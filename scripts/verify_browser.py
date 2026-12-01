#!/usr/bin/env python3
"""Optional Headless Chrome acceptance harness for offline deepread exports.

The harness is a developer/CI tool. It is never a runtime dependency of the
`deepread` Go binary: it only drives a locally installed Chrome/Chromium over
the Chrome DevTools Protocol using the Python standard library (no third-party
packages, no Node).

What it checks, for every supplied offline export, at 360/390/768/1440px and in
each reading mode the document actually offers (plus a scripting-disabled pass
with --no-js):

  * horizontal document overflow and horizontally clipped text,
  * SVG label clipping and label overlap measured in one common screen
    coordinate space (`getBoundingClientRect()` of every `<text>` against its
    `<svg>` and against sibling `<text>` elements),
  * every visible text node (walked element by element, no `TreeWalker`
    callback, so the scripting-disabled pass can measure too) below 12px,
    and SVG type below 12 effective screen pixels,
  * the language-branch prose sampled from the delivery's reading face when it
    ships one, so a dual-face export's pre-rendered GenUI surface cannot make the
    bilingual co-display check vacuous,
  * WCAG AA contrast with alpha *and* ancestor `opacity` compositing,
  * touch targets below 44x44 CSS pixels (standalone list links are measured,
    inline links inside running prose are not),
  * duplicate DOM ids,
  * chapter table-of-contents targets, next/previous stepping inside the active
    chapter, cold-start `#cXX` deep links, reload, and browser back/forward,
  * focus visibility on every reachable keyboard stop, compared against the
    element's own pre-focus computed style,
  * indicator images under emulated `print` media,
  * remote requests: any request that is not `file:`/`data:`/`blob:` is a hard
    failure, so an export can never silently depend on the network.

Language switching uses the real visible UI controls. A document that lacks a
language branch is reported as *not measured* for that mode, never as a checked
pass. With --no-js the harness never mutates `data-lang-mode` or `hidden`: it
measures the static DOM of each supplied export exactly as shipped.

Known baseline defects are reported, not hidden: the default exit code is 0 so
the harness can audit a commit that still reproduces #21-#27. Pass --strict to
make findings fatal once the fixing slices land.

Usage:
    go run ./internal/testkit/synthbook -o /tmp/deepread-synth
    python3 scripts/verify_browser.py --html /tmp/deepread-synth/export/translated.html
    python3 scripts/verify_browser.py --html out.html --no-js --strict --json report.json
    python3 scripts/verify_browser.py --self-check   # unit checks, plus real
                                                     # Chrome positive/negative
                                                     # controls when available
"""
from __future__ import annotations

import argparse
import base64
import hashlib
import json
import os
import secrets
import shutil
import socket
import struct
import subprocess
import sys
import tempfile
import time
import urllib.request
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any, Iterable
from urllib.parse import unquote, urlparse

WIDTHS = (360, 390, 768, 1440)
MODES = ("translated", "original", "bilingual")
VIEWPORT_HEIGHT = 900
MIN_FONT_PX = 12.0
MIN_TOUCH_PX = 44.0


# ---------------------------------------------------------------------------
# Chrome discovery and launch
# ---------------------------------------------------------------------------

CHROME_CANDIDATES = (
    "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
    "/Applications/Chromium.app/Contents/MacOS/Chromium",
    "/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
    "google-chrome",
    "google-chrome-stable",
    "chromium",
    "chromium-browser",
    "chrome",
    "msedge",
)


def _usable_chrome(candidate: str) -> str | None:
    path = Path(candidate).expanduser()
    if path.is_file() and os.access(path, os.X_OK):
        return str(path)
    return shutil.which(candidate)


def find_chrome(explicit: str | None = None) -> str | None:
    """Return a usable Chrome/Chromium path, or None when none is installed.

    An explicit --chrome or CHROME_BIN value is authoritative: when it does not
    resolve, the harness reports a skip instead of silently using another
    browser, so CI provisioning mistakes stay visible.
    """
    if explicit:
        return _usable_chrome(explicit)
    env = os.environ.get("CHROME_BIN")
    if env:
        return _usable_chrome(env)
    for candidate in CHROME_CANDIDATES:
        resolved = _usable_chrome(candidate)
        if resolved:
            return resolved
    return None


def free_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
        sock.bind(("127.0.0.1", 0))
        return int(sock.getsockname()[1])


class WebSocket:
    """Minimal RFC 6455 client, sufficient for the CDP flat protocol."""

    def __init__(self, url: str, timeout: float = 20.0) -> None:
        parsed = urlparse(url)
        if parsed.scheme != "ws" or not parsed.hostname:
            raise ValueError(f"unsupported websocket url: {url}")
        self.timeout = timeout
        self.sock = socket.create_connection((parsed.hostname, parsed.port or 80), timeout)
        self.sock.settimeout(timeout)
        path = parsed.path or "/"
        if parsed.query:
            path += "?" + parsed.query
        key = base64.b64encode(secrets.token_bytes(16)).decode()
        request = (
            f"GET {path} HTTP/1.1\r\n"
            f"Host: {parsed.hostname}:{parsed.port}\r\n"
            "Upgrade: websocket\r\n"
            "Connection: Upgrade\r\n"
            f"Sec-WebSocket-Key: {key}\r\n"
            "Sec-WebSocket-Version: 13\r\n\r\n"
        )
        self.sock.sendall(request.encode())
        header = self._read_until(b"\r\n\r\n")
        status = header.split(b"\r\n", 1)[0]
        if b"101" not in status:
            raise RuntimeError(f"websocket handshake failed: {status!r}")
        expected = base64.b64encode(hashlib.sha1((key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").encode()).digest()).decode()
        offered = [
            line.split(b":", 1)[1].strip().decode()
            for line in header.split(b"\r\n")
            if line.lower().startswith(b"sec-websocket-accept:")
        ]
        if offered and offered[0] != expected:
            raise RuntimeError("websocket accept digest mismatch")

    def _read_until(self, terminator: bytes) -> bytes:
        buffer = b""
        while terminator not in buffer:
            chunk = self.sock.recv(4096)
            if not chunk:
                raise RuntimeError("websocket closed during handshake")
            buffer += chunk
        return buffer

    def send_text(self, payload: str) -> None:
        self._send_frame(0x1, payload.encode("utf-8"))

    def _send_frame(self, opcode: int, payload: bytes) -> None:
        header = bytearray([0x80 | opcode])
        length = len(payload)
        if length < 126:
            header.append(0x80 | length)
        elif length < (1 << 16):
            header.append(0x80 | 126)
            header += struct.pack(">H", length)
        else:
            header.append(0x80 | 127)
            header += struct.pack(">Q", length)
        mask = secrets.token_bytes(4)
        header += mask
        masked = bytes(byte ^ mask[index % 4] for index, byte in enumerate(payload))
        self.sock.sendall(bytes(header) + masked)

    def _read_exact(self, count: int) -> bytes:
        buffer = b""
        while len(buffer) < count:
            chunk = self.sock.recv(count - len(buffer))
            if not chunk:
                raise RuntimeError("websocket closed")
            buffer += chunk
        return buffer

    def recv_text(self) -> str:
        fragments: list[bytes] = []
        while True:
            first, second = self._read_exact(2)
            fin = first & 0x80
            opcode = first & 0x0F
            masked = second & 0x80
            length = second & 0x7F
            if length == 126:
                length = struct.unpack(">H", self._read_exact(2))[0]
            elif length == 127:
                length = struct.unpack(">Q", self._read_exact(8))[0]
            mask = self._read_exact(4) if masked else None
            payload = self._read_exact(length) if length else b""
            if mask:
                payload = bytes(byte ^ mask[index % 4] for index, byte in enumerate(payload))
            if opcode == 0x8:
                raise RuntimeError("websocket closed by peer")
            if opcode == 0x9:
                self._send_frame(0xA, payload)
                continue
            if opcode == 0xA:
                continue
            fragments.append(payload)
            if fin:
                return b"".join(fragments).decode("utf-8", "replace")

    def close(self) -> None:
        try:
            self._send_frame(0x8, b"")
        except OSError:
            pass
        try:
            self.sock.close()
        except OSError:
            pass


def _same_url(actual: str, wanted: str) -> bool:
    """Compare two URLs the way a page reports them (fragment exact, path loose)."""
    acted, wanted_parts = urlparse(actual), urlparse(wanted)
    return (
        acted.scheme == wanted_parts.scheme
        and unquote(acted.path) == unquote(wanted_parts.path)
        and acted.fragment == wanted_parts.fragment
    )


class CDP:
    """One CDP page session with a small synchronous call/response loop."""

    def __init__(self, ws_url: str) -> None:
        self.ws = WebSocket(ws_url)
        self.next_id = 1
        self.pending: dict[int, dict[str, Any]] = {}
        self.events: list[dict[str, Any]] = []

    def call(self, method: str, params: dict[str, Any] | None = None, timeout: float = 20.0) -> dict[str, Any]:
        message_id = self.next_id
        self.next_id += 1
        self.ws.send_text(json.dumps({"id": message_id, "method": method, "params": params or {}}))
        deadline = time.time() + timeout
        while time.time() < deadline:
            message = json.loads(self.ws.recv_text())
            if message.get("id") == message_id:
                if "error" in message:
                    raise RuntimeError(f"{method} failed: {message['error']}")
                return message.get("result", {})
            if "method" in message:
                self.events.append(message)
        raise TimeoutError(f"{method} timed out")

    def evaluate(self, expression: str) -> Any:
        result = self.call("Runtime.evaluate", {
            "expression": expression,
            "returnByValue": True,
            "awaitPromise": True,
            "userGesture": True,
        })
        if "exceptionDetails" in result:
            raise RuntimeError(f"page evaluation failed: {result['exceptionDetails']}")
        return result.get("result", {}).get("value")

    def drain(self, method: str | None = None) -> list[dict[str, Any]]:
        """Consume buffered protocol events, optionally only one method's."""
        if method is None:
            drained, self.events = self.events, []
            return drained
        keep, out = [], []
        for event in self.events:
            if event.get("method") == method:
                out.append(event.get("params", {}))
            else:
                keep.append(event)
        self.events = keep
        return out

    def wait_ready(self, url: str, timeout: float = 20.0) -> None:
        deadline = time.time() + timeout
        while time.time() < deadline:
            try:
                state = self.evaluate("[document.readyState, location.href]")
            except RuntimeError:
                state = None
            if isinstance(state, list) and len(state) == 2:
                if state[0] == "complete" and _same_url(str(state[1]), url):
                    return
            time.sleep(0.03)
        raise TimeoutError(f"navigation to {url} did not complete")

    def navigate(self, url: str) -> None:
        self.call("Page.navigate", {"url": url})
        self.wait_ready(url)

    def reload(self) -> None:
        current = self.evaluate("location.href")
        self.call("Page.reload", {"ignoreCache": False})
        if isinstance(current, str):
            self.wait_ready(current)

    def wait_for(self, expression: str, timeout: float = 5.0) -> Any:
        """Poll expression until it is truthy, returning its last value."""
        deadline = time.time() + timeout
        last: Any = None
        while time.time() < deadline:
            try:
                last = self.evaluate(expression)
            except RuntimeError:
                last = None
            if last:
                return last
            time.sleep(0.03)
        return last

    def click_at(self, x: float, y: float) -> None:
        # `buttons` is the bitmask of buttons still held: 1 while pressed, 0 on
        # release. Leaving it at 1 makes Chrome believe the next press is a drag.
        for kind, held in (("mousePressed", 1), ("mouseReleased", 0)):
            self.call("Input.dispatchMouseEvent", {
                "type": kind, "x": x, "y": y, "button": "left", "buttons": held, "clickCount": 1,
            })

    def close(self) -> None:
        self.ws.close()


class Chrome:
    """A throwaway Headless Chrome instance with one page target."""

    def __init__(self, binary: str, timeout: float = 25.0) -> None:
        self.binary = binary
        self.timeout = timeout
        self.profile = tempfile.mkdtemp(prefix="deepread-chrome-")
        self.port = free_port()
        self.process: subprocess.Popen[bytes] | None = None
        self.cdp: CDP | None = None

    def __enter__(self) -> "Chrome":
        try:
            self._start()
        except BaseException:
            # A failed startup must never leave a Chrome process, a websocket,
            # or a temporary user-data profile behind.
            self._stop()
            shutil.rmtree(self.profile, ignore_errors=True)
            raise
        return self

    def _start(self) -> None:
        base = [
            self.binary,
            f"--remote-debugging-port={self.port}",
            f"--user-data-dir={self.profile}",
            "--no-first-run",
            "--no-default-browser-check",
            "--disable-extensions",
            "--disable-background-networking",
            "--disable-component-update",
            "--disable-sync",
            "--disable-features=Translate,MediaRouter",
            "--metrics-recording-only",
            "--mute-audio",
            "about:blank",
        ]
        for headless in ("--headless=new", "--headless"):
            self.process = subprocess.Popen(
                [base[0], headless, *base[1:]], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
            )
            try:
                ws_url = self._page_websocket()
                self.cdp = CDP(ws_url)
                return
            except Exception:
                if self.cdp is not None:
                    self.cdp.close()
                    self.cdp = None
                self._stop()
        raise RuntimeError("could not start Headless Chrome")

    def _page_websocket(self) -> str:
        deadline = time.time() + self.timeout
        version: dict[str, Any] = {}
        while time.time() < deadline:
            if self.process is not None and self.process.poll() is not None:
                raise RuntimeError("chrome exited during startup")
            try:
                with urllib.request.urlopen(f"http://127.0.0.1:{self.port}/json/version", timeout=1) as response:
                    version = json.loads(response.read().decode())
                break
            except Exception:
                time.sleep(0.1)
        if not version:
            raise TimeoutError("chrome devtools endpoint did not appear")
        with urllib.request.urlopen(f"http://127.0.0.1:{self.port}/json/list", timeout=5) as response:
            targets = json.loads(response.read().decode())
        for target in targets:
            if target.get("type") == "page" and target.get("webSocketDebuggerUrl"):
                return str(target["webSocketDebuggerUrl"])
        raise RuntimeError("chrome exposed no page target")

    def _stop(self) -> None:
        if self.process is not None and self.process.poll() is None:
            self.process.terminate()
            try:
                self.process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                self.process.kill()
                self.process.wait()
        elif self.process is not None:
            # Already exited, but still reap it so no zombie survives.
            self.process.wait()
        self.process = None

    def __exit__(self, *_exc: object) -> None:
        if self.cdp is not None:
            try:
                self.cdp.close()
            finally:
                self.cdp = None
        try:
            self._stop()
        finally:
            shutil.rmtree(self.profile, ignore_errors=True)


# ---------------------------------------------------------------------------
# In-page measurement
# ---------------------------------------------------------------------------

MEASURE_JS = r"""
(() => {
  const MIN_FONT = 12;
  const MIN_TOUCH = 44;
  const SAMPLE = 6;
  const findings = {overflow: [], clipped: [], svgOutside: [], svgOverlap: [], smallText: [], contrast: [], touch: [], duplicateIds: []};
  const counts = {overflow: 0, clipped: 0, svgOutside: 0, svgOverlap: 0, smallText: 0, contrast: 0, touch: 0, duplicateIds: 0, svgText: 0};
  const styleCache = new Map();
  const cs = (el) => {
    let style = styleCache.get(el);
    if (!style) { style = getComputedStyle(el); styleCache.set(el, style); }
    return style;
  };
  const push = (bucket, entry) => {
    counts[bucket] += 1;
    if (findings[bucket].length < SAMPLE) findings[bucket].push(entry);
  };
  const label = (el) => {
    const tag = el.tagName.toLowerCase();
    const cls = (el.getAttribute('class') || '').split(/\s+/).filter(Boolean).slice(0, 2).join('.');
    const text = (el.textContent || '').trim().replace(/\s+/g, ' ').slice(0, 48);
    return tag + (cls ? '.' + cls : '') + (text ? ' "' + text + '"' : '');
  };
  const inSvg = (el) => !!(el && el.closest && el.closest('svg'));
  const hiddenChain = (el) => {
    if (el.closest('[hidden]') || el.closest('.dr-sr-only')) return true;
    for (let node = el; node && node instanceof Element; node = node.parentElement) {
      // A closed <details> hides its content through ::details-content, which
      // never appears in an ancestor's computed display. Content behind a
      // disclosure is deferred reading, not a touch target or a layout defect.
      if (node.tagName === 'DETAILS' && !node.open) {
        const summary = Array.prototype.find.call(node.children, (child) => child.tagName === 'SUMMARY');
        if (!summary || !summary.contains(el)) return true;
      }
      const style = cs(node);
      if (style.display === 'none' || style.visibility === 'hidden') return true;
      const opacity = parseFloat(style.opacity);
      if (isFinite(opacity) && opacity <= 0.01) return true;
    }
    if (typeof el.checkVisibility === 'function' && !el.checkVisibility()) return true;
    return false;
  };
  const boxed = (el) => {
    const rect = el.getBoundingClientRect();
    return rect.width > 0.5 && rect.height > 0.5;
  };
  const visible = (el) => {
    if (!el || !(el instanceof Element)) return false;
    if (hiddenChain(el)) return false;
    return boxed(el);
  };
  const round = (value) => Math.round(value * 10) / 10;

  // Colour parsing, alpha compositing, and WCAG arithmetic.
  const parseColor = (raw) => {
    const match = String(raw).match(/rgba?\(([^)]+)\)/);
    if (!match) return null;
    const parts = match[1].split(/[,/\s]+/).filter(Boolean).map(Number);
    if (parts.length < 3 || parts.some((value, index) => index < 3 && !isFinite(value))) return null;
    return {r: parts[0], g: parts[1], b: parts[2], a: parts.length > 3 && isFinite(parts[3]) ? parts[3] : 1};
  };
  const blend = (top, bottom, alpha) => ({
    r: top.r * alpha + bottom.r * (1 - alpha),
    g: top.g * alpha + bottom.g * (1 - alpha),
    b: top.b * alpha + bottom.b * (1 - alpha),
    a: 1,
  });
  const channel = (value) => {
    const v = value / 255;
    return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
  };
  const luminance = (color) => 0.2126 * channel(color.r) + 0.7152 * channel(color.g) + 0.0722 * channel(color.b);
  const ratio = (a, b) => {
    const la = luminance(a), lb = luminance(b);
    return (Math.max(la, lb) + 0.05) / (Math.min(la, lb) + 0.05);
  };
  const PAGE_BASE = {r: 250, g: 248, b: 245, a: 1};
  // Composite every background layer from the nearest opaque ancestor down to
  // the element, so semi-transparent surfaces are not silently ignored.
  const background = (el) => {
    const layers = [];
    for (let node = el; node && node instanceof Element; node = node.parentElement) {
      const color = parseColor(cs(node).backgroundColor);
      if (color && color.a > 0) {
        layers.push(color);
        if (color.a >= 0.999) break;
      }
    }
    let base = PAGE_BASE;
    for (let index = layers.length - 1; index >= 0; index -= 1) {
      base = blend(layers[index], base, layers[index].a);
    }
    return base;
  };
  // Effective text alpha is the text colour alpha times every ancestor opacity
  // (including the element's own), which is what a reader actually sees.
  const effectiveAlpha = (el, color) => {
    let alpha = color.a;
    for (let node = el; node && node instanceof Element; node = node.parentElement) {
      const opacity = parseFloat(cs(node).opacity);
      if (isFinite(opacity)) alpha *= opacity;
    }
    return alpha;
  };

  // Horizontal overflow.
  if (document.documentElement.scrollWidth > innerWidth + 1 || document.body.scrollWidth > innerWidth + 1) {
    push('overflow', {what: 'document', scrollWidth: Math.max(document.documentElement.scrollWidth, document.body.scrollWidth), viewport: innerWidth});
  }
  document.querySelectorAll('body *').forEach((el) => {
    if (!visible(el)) return;
    const rect = el.getBoundingClientRect();
    if (rect.right > innerWidth + 1 && rect.width > 4) {
      push('overflow', {what: label(el), right: Math.round(rect.right), viewport: innerWidth});
    }
  });

  // Horizontally clipped text inside non-scrollable containers.
  const scrollHosts = '.dr-table-wrap, .dr-carousel, .dr-toc-drawer, pre, code, .dr-code';
  document.querySelectorAll('p, li, h1, h2, h3, h4, h5, h6, td, th, figcaption, div, span, a, button, summary').forEach((el) => {
    if (!visible(el)) return;
    if (el.closest(scrollHosts)) return;
    const style = cs(el);
    if (!['hidden', 'clip'].includes(style.overflowX)) return;
    if (el.scrollWidth > el.clientWidth + 2 && el.clientWidth > 0) {
      push('clipped', {what: label(el), scrollWidth: el.scrollWidth, clientWidth: el.clientWidth});
    }
  });

  // SVG geometry in one common screen space: every <text> bounding box is
  // compared with its <svg> box (clipping / viewBox overflow) and with its
  // sibling labels (true overlap), never with local user-unit numbers.
  document.querySelectorAll('svg').forEach((svg) => {
    if (!visible(svg)) return;
    const svgRect = svg.getBoundingClientRect();
    const viewBoxWidth = svg.viewBox && svg.viewBox.baseVal ? svg.viewBox.baseVal.width : 0;
    const scale = viewBoxWidth > 0 ? svgRect.width / viewBoxWidth : 1;
    const boxes = [];
    svg.querySelectorAll('text').forEach((text) => {
      counts.svgText += 1;
      const fontSize = parseFloat(cs(text).fontSize) || 0;
      const effective = fontSize * (scale || 1);
      if (effective > 0 && effective < MIN_FONT) {
        push('smallText', {what: 'svg text: ' + (text.textContent || '').trim().slice(0, 40), px: round(effective)});
      }
      const rect = text.getBoundingClientRect();
      if (rect.width <= 0 || rect.height <= 0) return;
      boxes.push({text: text, rect: rect});
      const outside =
        rect.left < svgRect.left - 0.5 || rect.top < svgRect.top - 0.5 ||
        rect.right > svgRect.right + 0.5 || rect.bottom > svgRect.bottom + 0.5;
      if (outside) {
        push('svgOutside', {
          what: (text.textContent || '').trim().slice(0, 48),
          svg: [Math.round(svgRect.width), Math.round(svgRect.height)],
          textLeft: round(rect.left - svgRect.left),
          textRight: round(rect.right - svgRect.left),
          textWidth: round(rect.width),
        });
      }
    });
    for (let i = 0; i < boxes.length; i += 1) {
      for (let j = i + 1; j < boxes.length; j += 1) {
        const a = boxes[i].rect, b = boxes[j].rect;
        const overlapW = Math.min(a.right, b.right) - Math.max(a.left, b.left);
        const overlapH = Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top);
        if (overlapW > 2 && overlapH > 2) {
          push('svgOverlap', {
            a: (boxes[i].text.textContent || '').trim().slice(0, 32),
            b: (boxes[j].text.textContent || '').trim().slice(0, 32),
            overlap: [Math.round(overlapW), Math.round(overlapH)],
          });
        }
      }
    }
  });

  // Every visible text node: minimum type size and effective contrast.
  // The traversal walks each element's direct child text nodes instead of a
  // TreeWalker with a custom NodeFilter callback, because a scripting-disabled
  // pass (`--no-js`) cannot run JavaScript callbacks even when DevTools is
  // driving the page. Every text node still has exactly one parent element, so
  // coverage is identical.
  const textParents = [];
  document.querySelectorAll('body *').forEach((element) => {
    if (/^(script|style|title|noscript|template|textarea)$/i.test(element.tagName)) return;
    for (let index = 0; index < element.childNodes.length; index += 1) {
      const child = element.childNodes[index];
      if (child.nodeType === 3 && child.nodeValue && child.nodeValue.trim()) {
        textParents.push(element);
        break;
      }
    }
  });
  textParents.forEach((el) => {
    if (!inSvg(el) && visible(el)) {
      const style = cs(el);
      const fontSize = parseFloat(style.fontSize) || 16;
      if (fontSize < MIN_FONT) {
        push('smallText', {what: label(el), px: round(fontSize)});
      }
      const foreground = parseColor(style.color);
      if (foreground) {
        const behind = background(el);
        const alpha = Math.max(0, Math.min(1, effectiveAlpha(el, foreground)));
        const seen = blend({r: foreground.r, g: foreground.g, b: foreground.b, a: 1}, behind, alpha);
        const contrast = ratio(seen, behind);
        const bold = (parseInt(style.fontWeight, 10) || 400) >= 700;
        const large = fontSize >= 24 || (fontSize >= 18.66 && bold);
        const threshold = large ? 3 : 4.5;
        if (contrast + 0.01 < threshold) {
          push('contrast', {
            what: label(el), ratio: round(contrast), required: threshold,
            color: style.color, alpha: round(alpha),
            background: 'rgb(' + Math.round(behind.r) + ',' + Math.round(behind.g) + ',' + Math.round(behind.b) + ')',
          });
        }
      }
    }
  });

  // Touch targets.
  document.querySelectorAll('a, button, summary, input, select, textarea, [role="button"]').forEach((el) => {
    if (!visible(el)) return;
    if (el.tagName === 'A') {
      // Inline links inside running prose are text, not touch targets. A
      // standalone navigation link inside a list item is still measured.
      if (el.closest('p, td, th, .dr-text, .dr-caption, blockquote, .dr-prose')) return;
      const item = el.closest('li');
      if (item) {
        const itemText = (item.textContent || '').replace(/\s+/g, ' ').trim();
        const linkText = (el.textContent || '').replace(/\s+/g, ' ').trim();
        if (itemText !== linkText) return;
      }
    }
    const rect = el.getBoundingClientRect();
    if (rect.width + 0.5 < MIN_TOUCH || rect.height + 0.5 < MIN_TOUCH) {
      push('touch', {what: label(el), width: Math.round(rect.width), height: Math.round(rect.height)});
    }
  });

  // Duplicate ids.
  const seen = new Map();
  document.querySelectorAll('[id]').forEach((el) => {
    const id = el.getAttribute('id');
    seen.set(id, (seen.get(id) || 0) + 1);
  });
  seen.forEach((count, id) => {
    if (count > 1) push('duplicateIds', {id: id, count: count});
  });

  // Visible prose, used to prove a language switch changed what is read.
  // Sample the reading face when the delivery carries one: a dual-face export
  // stacks the pre-rendered GenUI surface beside the reading surface, and only
  // the reading face is the prose the language mode actually governs.
  const prose = [];
  const readFace = Array.from(document.querySelectorAll('[data-face-panel="read"]'));
  const proseScope = readFace.length ? readFace : [document];
  const proseNodes = [];
  proseScope.forEach((scope) => {
    scope.querySelectorAll('article[data-chapter] p, main p, p.dr-reading-block').forEach((paragraph) => {
      if (!proseNodes.includes(paragraph)) proseNodes.push(paragraph);
    });
  });
  // Sample a bounded but representative set: the first six paragraphs can all
  // belong to one branch, which would make the bilingual co-display check
  // vacuous, so keep collecting until both branches are represented.
  proseNodes.forEach((paragraph) => {
    if (prose.length >= 24) return;
    if (!visible(paragraph)) return;
    const text = (paragraph.textContent || '').replace(/\s+/g, ' ').trim();
    if (!text) return;
    const branch = paragraph.closest('.dr-translated') ? 'translated'
      : paragraph.closest('.dr-orig') ? 'original' : 'single';
    const inline = Array.from(paragraph.querySelectorAll('.dr-orig-inline')).some((node) => {
      const style = getComputedStyle(node);
      const rect = node.getBoundingClientRect();
      return style.display !== 'none' && style.visibility !== 'hidden' && rect.width > 0.5 && rect.height > 0.5;
    });
    prose.push({branch: branch, inlineOriginal: inline, text: text.slice(0, 160)});
  });

  return {
    viewport: innerWidth,
    documentScrollWidth: Math.max(document.documentElement.scrollWidth, document.body.scrollWidth),
    counts: counts,
    findings: findings,
    chapters: Array.from(document.querySelectorAll('article[data-chapter]')).map((node) => node.getAttribute('data-chapter')),
    active: document.documentElement.getAttribute('data-active-chapter') || document.documentElement.getAttribute('data-chapter'),
    languageMode: document.documentElement.getAttribute('data-lang-mode'),
    face: document.documentElement.getAttribute('data-face'),
    prose: prose,
    images: document.images.length,
  };
})()
"""

CATALOG_JS = r"""
(() => {
  const buttons = Array.from(document.querySelectorAll('[data-language]'));
  return {
    hasScript: !!document.querySelector('script'),
    hasRuntime: document.documentElement.classList.contains('dr-js') || !!document.querySelector('script'),
    staticMode: document.documentElement.getAttribute('data-lang-mode') || '',
    languages: buttons.map((button) => button.getAttribute('data-language')).filter(Boolean),
    chapters: Array.from(document.querySelectorAll('article[data-chapter]')).map((node) => node.getAttribute('data-chapter')),
    tocLinks: Array.from(document.querySelectorAll('[data-chapter-link]')).map((link) => link.getAttribute('data-chapter-link')),
    steppers: document.querySelectorAll('[data-chapter-step]').length,
    translatedBranches: document.querySelectorAll('.dr-translated').length,
    originalBranches: document.querySelectorAll('.dr-orig').length,
    images: document.images.length,
    lang: document.documentElement.getAttribute('lang') || '',
    faces: Array.from(document.querySelectorAll('[data-face-target]')).map((button) => button.getAttribute('data-face-target')),
  };
})()
"""

PREPARE_JS = r"""
(() => {
  // The runtime reveals one chapter at a time. Typography, geometry, contrast,
  // and touch-target checks must cover every chapter a reader can reach, so the
  // harness reveals the whole book (equivalent to print/whole-book reading)
  // before measuring. Chapter navigation is measured separately on a fresh load.
  document.querySelectorAll('article[data-chapter]').forEach((node) => { node.hidden = false; });
  return document.querySelectorAll('article[data-chapter]').length;
})()
"""

SWITCH_LANGUAGE_JS = r"""
((mode) => {
  const button = document.querySelector('[data-language="' + mode + '"]');
  if (!button) return {applied: false, reason: 'no [data-language] control for ' + mode};
  const style = getComputedStyle(button);
  const rect = button.getBoundingClientRect();
  if (style.display === 'none' || style.visibility === 'hidden' || rect.width < 1 || rect.height < 1) {
    return {applied: false, reason: 'language control for ' + mode + ' is not visible'};
  }
  return {applied: true, x: rect.left + rect.width / 2, y: rect.top + rect.height / 2};
})('%s')
"""

LANGUAGE_STATE_JS = r"""
(() => {
  const pressed = Array.from(document.querySelectorAll('[data-language]'))
    .filter((button) => button.getAttribute('aria-pressed') === 'true')
    .map((button) => button.getAttribute('data-language'));
  return {mode: document.documentElement.getAttribute('data-lang-mode'), pressed: pressed};
})()
"""

SET_FACE_JS = r"""
((face) => {
  const button = document.querySelector('[data-face-target="' + face + '"]');
  if (button) { button.click(); }
  return document.documentElement.getAttribute('data-face');
})('%s')
"""

NAV_SETTLE_JS = r"""
((want) => {
  const chapters = Array.from(document.querySelectorAll('article[data-chapter]'));
  const shown = chapters.filter((el) => {
    if (el.hidden) return false;
    const style = getComputedStyle(el);
    if (style.display === 'none' || style.visibility === 'hidden') return false;
    const rect = el.getBoundingClientRect();
    return rect.width > 0.5 && rect.height > 0.5;
  }).map((el) => el.getAttribute('data-chapter'));
  if (shown.length !== 1 || shown[0] !== want) return false;
  const focus = document.activeElement;
  const chapter = focus && focus.closest ? focus.closest('[data-chapter]') : null;
  return !!(chapter && chapter.tagName.toLowerCase() !== 'html' &&
    chapter.getAttribute('data-chapter') === want);
})('%s')
"""

NAV_STATE_JS = r"""
(() => {
  const chapters = Array.from(document.querySelectorAll('article[data-chapter]'));
  const shown = chapters.filter((el) => {
    if (el.hidden) return false;
    const style = getComputedStyle(el);
    if (style.display === 'none' || style.visibility === 'hidden') return false;
    const rect = el.getBoundingClientRect();
    return rect.width > 0.5 && rect.height > 0.5;
  }).map((el) => el.getAttribute('data-chapter'));
  const focus = document.activeElement;
  const focusChapter = focus && focus.closest ? focus.closest('[data-chapter]') : null;
  return {
    chapters: chapters.map((el) => el.getAttribute('data-chapter')),
    visible: shown,
    root: document.documentElement.getAttribute('data-active-chapter') || document.documentElement.getAttribute('data-chapter'),
    hash: location.hash,
    toc: Array.from(document.querySelectorAll('[data-chapter-link]'))
      .filter((link) => {
        const current = link.getAttribute('aria-current');
        return current && current !== 'false';
      })
      .map((link) => link.getAttribute('data-chapter-link')),
    focusChapter: focusChapter && focusChapter.tagName.toLowerCase() !== 'html'
      ? focusChapter.getAttribute('data-chapter') : null,
    focusTag: focus ? focus.tagName.toLowerCase() : null,
  };
})()
"""

STEP_CENTER_JS = r"""
((delta) => {
  const chapters = Array.from(document.querySelectorAll('article[data-chapter]'));
  const active = chapters.find((el) => {
    if (el.hidden) return false;
    const style = getComputedStyle(el);
    if (style.display === 'none' || style.visibility === 'hidden') return false;
    const rect = el.getBoundingClientRect();
    return rect.width > 0.5 && rect.height > 0.5;
  });
  if (!active) return {error: 'no visible chapter to step from'};
  const button = active.querySelector('[data-chapter-step="' + delta + '"]');
  if (!button) return {error: 'no [data-chapter-step="' + delta + '"] inside the active chapter ' + active.getAttribute('data-chapter')};
  button.scrollIntoView({block: 'center', inline: 'nearest', behavior: 'instant'});
  const style = getComputedStyle(button);
  const rect = button.getBoundingClientRect();
  if (style.display === 'none' || style.visibility === 'hidden' || rect.width < 1 || rect.height < 1) {
    return {error: 'stepper inside ' + active.getAttribute('data-chapter') + ' is not visible'};
  }
  return {x: rect.left + rect.width / 2, y: rect.top + rect.height / 2, chapter: active.getAttribute('data-chapter')};
})(%d)
"""

FOCUS_BASELINE_JS = r"""
(() => {
  const selector = 'a[href], button, input, select, textarea, summary, [tabindex]:not([tabindex="-1"])';
  const signature = (el) => {
    const style = getComputedStyle(el);
    return [
      style.outlineStyle, style.outlineWidth, style.outlineColor, style.boxShadow,
      style.backgroundColor, style.color, style.borderTopWidth, style.borderTopColor,
      style.borderBottomWidth, style.borderBottomColor, style.textDecorationLine,
    ].join('|');
  };
  const isVisible = (el) => {
    if (el.closest('[hidden]') || el.closest('.dr-sr-only')) return false;
    const style = getComputedStyle(el);
    if (style.display === 'none' || style.visibility === 'hidden') return false;
    const rect = el.getBoundingClientRect();
    return rect.width > 0.5 && rect.height > 0.5;
  };
  const entries = [];
  Array.from(document.querySelectorAll(selector)).forEach((el, index) => {
    const id = 'dr-focus-' + index;
    el.setAttribute('data-dr-focus', id);
    entries.push({
      id: id,
      tag: el.tagName.toLowerCase(),
      text: ((el.getAttribute('aria-label') || el.textContent || '').trim().replace(/\s+/g, ' ')).slice(0, 36),
      visible: isVisible(el),
      baseline: signature(el),
    });
  });
  window.__drFocusBaseline = entries;
  return entries.filter((entry) => entry.visible).length;
})()
"""

FOCUS_PROBE_JS = r"""
(() => {
  const el = document.activeElement;
  if (!el || el === document.body || el === document.documentElement) return null;
  const style = getComputedStyle(el);
  return {
    id: el.getAttribute('data-dr-focus'),
    tag: el.tagName.toLowerCase(),
    text: ((el.getAttribute('aria-label') || el.textContent || '').trim().replace(/\s+/g, ' ')).slice(0, 36),
    focusVisible: el.matches(':focus-visible'),
    style: [
      style.outlineStyle, style.outlineWidth, style.outlineColor, style.boxShadow,
      style.backgroundColor, style.color, style.borderTopWidth, style.borderTopColor,
      style.borderBottomWidth, style.borderBottomColor, style.textDecorationLine,
    ].join('|'),
  };
})()
"""

PRINT_BASELINE_JS = r"""
// Screen-media baseline: an image the reader can see on screen must survive
// print. A branch the delivery deliberately hides in the current language mode
// is not a print regression, so it is not part of the baseline.
(() => {
  document.querySelectorAll('img').forEach((image) => {
    const style = getComputedStyle(image);
    const rect = image.getBoundingClientRect();
    const visible = style.display !== 'none' && style.visibility !== 'hidden' && rect.width > 0.5 && rect.height > 0.5;
    image.setAttribute('data-dr-print-baseline', visible ? '1' : '0');
  });
  return document.querySelectorAll('img[data-dr-print-baseline="1"]').length;
})()
"""

PRINT_PROBE_JS = r"""
// Emulated print media: every image the screen showed must still be rendered.
(() => {
  const images = Array.from(document.querySelectorAll('img[data-dr-print-baseline="1"]'))
    .filter((image) => !image.closest('.dr-image-lightbox'));
  return {
    total: images.length,
    visible: images.filter((image) => {
      const style = getComputedStyle(image);
      if (style.display === 'none' || style.visibility === 'hidden') return false;
      const rect = image.getBoundingClientRect();
      return rect.width > 0.5 && rect.height > 0.5;
    }).length,
    broken: images.filter((image) => image.complete && image.naturalWidth === 0).length,
  };
})()
"""


# ---------------------------------------------------------------------------
# Findings
# ---------------------------------------------------------------------------

@dataclass
class Finding:
    check: str
    file: str
    width: int
    mode: str
    scripting: str
    detail: dict[str, Any]

    def key(self) -> str:
        return f"{self.check}@{Path(self.file).name}:{self.width}:{self.mode}:{self.scripting}"

    def line(self) -> str:
        payload = json.dumps(self.detail, ensure_ascii=False)
        return f"  ! {self.check:12s} [{Path(self.file).name} {self.width}px {self.mode} js={self.scripting}] {payload}"


@dataclass
class RunResult:
    file: str
    width: int
    mode: str
    scripting: str
    measured: dict[str, Any]
    findings: list[Finding] = field(default_factory=list)
    nav: dict[str, Any] | None = None
    error: str | None = None
    skipped: dict[str, str] = field(default_factory=dict)


CHECK_LABELS = {
    "overflow": "horizontal overflow",
    "clipped": "clipped text",
    "svgOutside": "svg label outside viewBox",
    "svgOverlap": "svg label overlap",
    "smallText": "type below 12px",
    "contrast": "contrast below WCAG AA",
    "touch": "touch target below 44px",
    "duplicateIds": "duplicate DOM id",
    "focus": "missing focus indicator",
    "navigation": "chapter navigation",
    "deeplink": "deep link",
    "language": "language mode",
    "printImage": "print media image",
    "network": "offline isolation",
    "error": "harness error",
}

REMOTE_SCHEMES = ("file:", "data:", "blob:", "about:", "chrome:", "devtools:")
PROSE_CHECKS = ("overflow", "clipped", "svgOutside", "svgOverlap", "smallText", "contrast", "touch", "duplicateIds")


# ---------------------------------------------------------------------------
# Verification
# ---------------------------------------------------------------------------

def available_modes(catalog: dict[str, Any], scripting: str) -> list[str]:
    """Modes this document can actually show in this scripting pass.

    Without a live runtime only the statically exported mode exists; with one,
    the modes are the ones the visible language controls offer, plus the static
    default. A mode absent from both is never counted as checked.
    """
    static = str(catalog.get("staticMode") or "")
    runtime = scripting == "on" and bool(catalog.get("hasRuntime"))
    if not runtime:
        return [static] if static in MODES else []
    modes = [mode for mode in catalog.get("languages") or [] if mode in MODES]
    if static in MODES and static not in modes:
        modes.append(static)
    return modes


def catalog_document(cdp: CDP, html_path: Path) -> dict[str, Any]:
    """Probe one export with scripting enabled to learn what it offers."""
    cdp.call("Emulation.setScriptExecutionDisabled", {"value": False})
    cdp.call("Emulation.setDeviceMetricsOverride", {
        "width": 768, "height": VIEWPORT_HEIGHT, "deviceScaleFactor": 1, "mobile": False,
    })
    cdp.navigate(html_path.resolve().as_uri())
    info = cdp.evaluate(CATALOG_JS) or {}
    return info if isinstance(info, dict) else {}


def check_network(cdp: CDP) -> list[dict[str, Any]]:
    requests = cdp.drain("Network.requestWillBeSent")
    remote = []
    for request in requests:
        url = str(request.get("request", {}).get("url", ""))
        if url and not url.startswith(REMOTE_SCHEMES):
            remote.append({"url": url[:160]})
    return remote


def switch_language(cdp: CDP, mode: str) -> dict[str, Any]:
    """Activate the real visible language control and report what changed."""
    target = cdp.evaluate(SWITCH_LANGUAGE_JS % mode)
    if not isinstance(target, dict):
        return {"applied": False, "reason": "language probe failed"}
    if not target.get("applied"):
        return target
    cdp.click_at(float(target["x"]), float(target["y"]))
    state = cdp.evaluate(LANGUAGE_STATE_JS) or {}
    return {"applied": True, "state": state}


def measure_face(cdp: CDP, face: str) -> dict[str, Any]:
    if face != "genui":
        cdp.evaluate(SET_FACE_JS % face)
    return cdp.evaluate(MEASURE_JS) or {}


def focus_audit(cdp: CDP) -> dict[str, Any]:
    """Tab through every reachable focus stop and compare pre/post focus styles."""
    cdp.evaluate(
        "document.activeElement && document.activeElement.blur();"
        "document.body.setAttribute('tabindex', '-1'); document.body.focus();"
    )
    candidates = cdp.evaluate(FOCUS_BASELINE_JS) or 0
    baseline = cdp.evaluate(
        "(() => { const map = {}; (window.__drFocusBaseline || []).forEach((entry) => { map[entry.id] = entry; }); return map; })()"
    ) or {}
    if not isinstance(baseline, dict):
        baseline = {}
    reachable = sum(1 for entry in baseline.values() if entry.get("visible"))
    limit = max(int(reachable) + 2, 1)
    limit = min(limit, 500)
    checked = 0
    missing: list[dict[str, Any]] = []
    seen: set[str] = set()
    for _ in range(limit):
        for event in ("keyDown", "keyUp"):
            cdp.call("Input.dispatchKeyEvent", {
                "type": event, "key": "Tab", "code": "Tab",
                "windowsVirtualKeyCode": 9, "nativeVirtualKeyCode": 9,
            })
        info = cdp.evaluate(FOCUS_PROBE_JS)
        if not isinstance(info, dict):
            break
        identifier = str(info.get("id") or "")
        if identifier in seen:
            # The traversal wrapped around; every reachable stop was visited.
            break
        seen.add(identifier)
        entry = baseline.get(identifier)
        if not isinstance(entry, dict):
            continue
        checked += 1
        if entry.get("baseline") == info.get("style"):
            missing.append({
                "tag": info.get("tag"),
                "text": info.get("text"),
                "focusVisible": info.get("focusVisible"),
                "style": info.get("style"),
            })
    return {"candidates": int(candidates), "reachable": reachable, "checked": checked, "missing": missing}


def verify_page(
    cdp: CDP,
    html_path: Path,
    width: int,
    scripting: str,
    catalog: dict[str, Any],
    modes: list[str],
    check_focus: bool = False,
    check_print: bool = False,
) -> list[RunResult]:
    """Measure one (export, width, scripting) cell across every offered mode."""
    uri = html_path.resolve().as_uri()
    offered = available_modes(catalog, scripting)
    skipped: dict[str, str] = {}
    for mode in modes:
        if mode not in offered:
            if scripting == "off":
                skipped[mode] = f"static export declares {catalog.get('staticMode') or 'unknown'}; no script to switch modes"
            elif not catalog.get("hasRuntime"):
                skipped[mode] = f"document ships no script; static export declares {catalog.get('staticMode') or 'unknown'}"
            else:
                skipped[mode] = f"no visible language control for {mode}"
    measured_modes = [mode for mode in modes if mode in offered]
    results: dict[str, RunResult] = {}
    cdp.call("Emulation.setScriptExecutionDisabled", {"value": scripting == "off"})
    cdp.call("Emulation.setDeviceMetricsOverride", {
        "width": width, "height": VIEWPORT_HEIGHT, "deviceScaleFactor": 1, "mobile": width <= 768,
    })
    cdp.call("Emulation.setEmulatedMedia", {"media": ""})
    cdp.drain()
    cdp.navigate(uri)
    network = check_network(cdp)
    runtime = scripting == "on" and bool(catalog.get("hasRuntime"))
    faces = ["genui", "read"] if runtime and catalog.get("faces") else ["genui"]
    if not measured_modes:
        return []
    prose_by_mode: dict[str, list[dict[str, Any]]] = {}
    try:
        for mode in measured_modes:
            result = RunResult(file=str(html_path), width=width, mode=mode, scripting=scripting, measured={}, skipped=dict(skipped))
            results[mode] = result
            switch: dict[str, Any] = {"applied": True}
            if scripting == "on" and catalog.get("hasRuntime") and mode in (catalog.get("languages") or []):
                switch = switch_language(cdp, mode)
            if not switch.get("applied"):
                result.findings.append(Finding("language", str(html_path), width, mode, scripting, {
                    "mode": mode, "reason": switch.get("reason", "language control not usable")}))
                continue
            state = switch.get("state") or {}
            if state.get("mode") and state["mode"] != mode:
                result.findings.append(Finding("language", str(html_path), width, mode, scripting, {
                    "requested": mode, "active": state.get("mode")}))
            if state.get("pressed") is not None and mode in (catalog.get("languages") or []) and mode not in state.get("pressed", []):
                result.findings.append(Finding("language", str(html_path), width, mode, scripting, {
                    "requested": mode, "pressed": state.get("pressed")}))
            if scripting == "on" and switch.get("applied"):
                cdp.evaluate(PREPARE_JS)
            bucket_counts: dict[str, int] = {}
            bucket_samples: dict[str, list[dict[str, Any]]] = {}
            last_measured: dict[str, Any] = {}
            for face in faces:
                measured = measure_face(cdp, face)
                if not isinstance(measured, dict):
                    continue
                last_measured = measured
                for bucket, count in (measured.get("counts") or {}).items():
                    if count:
                        bucket_counts[bucket] = bucket_counts.get(bucket, 0) + int(count)
                for bucket, samples in (measured.get("findings") or {}).items():
                    bucket_samples.setdefault(bucket, []).extend(samples)
            result.measured = last_measured
            for bucket, count in bucket_counts.items():
                if not count or bucket not in PROSE_CHECKS:
                    continue
                unique: list[dict[str, Any]] = []
                seen_samples: set[str] = set()
                for sample in bucket_samples.get(bucket, []):
                    key = json.dumps(sample, sort_keys=True, ensure_ascii=False)
                    if key in seen_samples:
                        continue
                    seen_samples.add(key)
                    unique.append(sample)
                result.findings.append(Finding(bucket, str(html_path), width, mode, scripting, {
                    "count": count, "samples": unique[:3]}))
            result.measured["counts"] = bucket_counts
            prose_by_mode[mode] = list(last_measured.get("prose") or [])
            if face_counts := (last_measured.get("counts") or {}).get("svgText"):
                result.measured["svgText"] = face_counts
        # Language honesty: the switch must change the text a reader sees.
        check_language_transition(results, prose_by_mode, html_path, width, scripting)
        if check_focus and scripting == "on":
            cdp.drain()
            cdp.navigate(uri)
            focus = focus_audit(cdp)
            first = results[measured_modes[0]]
            first.measured["focus"] = focus
            if focus.get("missing"):
                first.findings.append(Finding("focus", str(html_path), width, measured_modes[0], "on/keyboard", {
                    "missing": len(focus["missing"]), "samples": focus["missing"][:3],
                    "stops": focus.get("checked"),
                }))
        if check_print and scripting == "on":
            cdp.drain()
            cdp.call("Emulation.setEmulatedMedia", {"media": ""})
            cdp.navigate(uri)
            cdp.evaluate(PREPARE_JS)
            cdp.evaluate(PRINT_BASELINE_JS)
            cdp.call("Emulation.setEmulatedMedia", {"media": "print"})
            probe = cdp.evaluate(PRINT_PROBE_JS) or {}
            cdp.call("Emulation.setEmulatedMedia", {"media": ""})
            first = results[measured_modes[0]]
            first.measured["print"] = probe
            if isinstance(probe, dict):
                if probe.get("broken"):
                    first.findings.append(Finding("printImage", str(html_path), width, measured_modes[0], "on/print", {
                        "broken": probe["broken"], "total": probe.get("total")}))
                hidden = int(probe.get("total") or 0) - int(probe.get("visible") or 0)
                if probe.get("total") and hidden > 0:
                    first.findings.append(Finding("printImage", str(html_path), width, measured_modes[0], "on/print", {
                        "notPrintable": hidden, "total": probe["total"]}))
        if runtime:
            cdp.drain()
            nav = verify_navigation(cdp, uri, html_path, width, results[measured_modes[0]], catalog)
            results[measured_modes[0]].nav = nav
        if network:
            for result in results.values():
                result.findings.append(Finding("network", str(html_path), width, result.mode, scripting, {
                    "requests": network[:3], "count": len(network)}))
    except Exception as error:  # CDP timeouts and page errors become findings
        for result in results.values() or [RunResult(str(html_path), width, measured_modes[0], scripting, {})]:
            result.error = str(error)
            result.findings.append(Finding("error", str(html_path), width, result.mode, scripting, {"error": str(error)}))
    for mode in measured_modes:
        results[mode].skipped = dict(skipped)
    return [results[mode] for mode in measured_modes]


def check_language_transition(
    results: dict[str, RunResult],
    prose_by_mode: dict[str, list[dict[str, Any]]],
    html_path: Path,
    width: int,
    scripting: str,
) -> None:
    """Compare visible prose per mode, so a no-op switch is never a pass."""
    translated = prose_by_mode.get("translated") or []
    original = prose_by_mode.get("original") or []
    bilingual = prose_by_mode.get("bilingual") or []
    original_result = results.get("original")
    if translated and original and "translated" in results and "original" in results:
        translated_text = " ".join(entry.get("text", "") for entry in translated)
        original_text = " ".join(entry.get("text", "") for entry in original)
        if translated_text and translated_text == original_text:
            results["translated"].findings.append(Finding("language", str(html_path), width, "translated", scripting, {
                "reason": "switching to original mode left the visible reading text unchanged",
                "text": translated_text[:120]}))
    if bilingual and "bilingual" in results:
        branches = {entry.get("branch") for entry in bilingual}
        inline = any(entry.get("inlineOriginal") for entry in bilingual)
        if not inline and not {"translated", "original"} <= branches:
            results["bilingual"].findings.append(Finding("language", str(html_path), width, "bilingual", scripting, {
                "reason": "bilingual mode does not co-display the original branch",
                "branches": sorted(branch for branch in branches if branch)}))
    if "original" in results and original:
        translated_only = [entry for entry in original if entry.get("branch") == "translated"]
        if len(translated_only) == len(original):
            original_result.findings.append(Finding("language", str(html_path), width, "original", scripting, {
                "reason": "original mode still shows only the translated branch",
                "text": original[0].get("text", "")[:120]}))
    if "translated" in results and translated:
        non_translated = [entry for entry in translated if entry.get("branch") == "original"]
        if len(non_translated) == len(translated):
            results["translated"].findings.append(Finding("language", str(html_path), width, "translated", scripting, {
                "reason": "translated mode shows only the original branch", "text": translated[0].get("text", "")[:120]}))


def verify_navigation(cdp: CDP, uri: str, html_path: Path, width: int, result: RunResult, catalog: dict[str, Any]) -> dict[str, Any]:
    """Cold start, step-through, deep link, reload, and browser history."""
    nav: dict[str, Any] = {"chapters": list(catalog.get("chapters") or []), "steps": [], "history": {}}
    chapters = nav["chapters"]
    if len(chapters) < 3:
        nav["skipped"] = "fewer than three chapters"
        return nav

    def finding(detail: dict[str, Any]) -> None:
        result.findings.append(Finding("navigation", str(html_path), width, result.mode, "on", detail))

    def link_finding(detail: dict[str, Any]) -> None:
        result.findings.append(Finding("deeplink", str(html_path), width, result.mode, "on", detail))

    def state() -> dict[str, Any]:
        return cdp.evaluate(NAV_STATE_JS) or {}

    # Broken table-of-contents targets.
    broken = [target for target in (catalog.get("tocLinks") or []) if target not in chapters]
    if broken:
        finding({"brokenToc": broken})

    # Cold start on chapter one: exactly one visible chapter.
    cdp.navigate(uri)
    cdp.wait_for(NAV_SETTLE_JS % chapters[0], 0.8)
    first = state()
    if first.get("visible") != [chapters[0]]:
        finding({"step": "cold-start", "visible": first.get("visible"), "want": [chapters[0]]})

    # Step forward twice, then back twice, always through the controls that
    # belong to the chapter the reader is currently looking at.
    expected_forward = (chapters[1], chapters[2])
    stepping_broken = False
    for index, want in enumerate(expected_forward):
        before = state()
        center = cdp.evaluate(STEP_CENTER_JS % 1)
        if not isinstance(center, dict) or center.get("error"):
            finding({"step": "next", "from": before.get("visible"), "error": (center or {}).get("error", "no stepper")})
            nav["steps"].append({"delta": 1, "from": before.get("visible"), "error": "no stepper"})
            stepping_broken = True
            break
        cdp.click_at(float(center["x"]), float(center["y"]))
        # Settle on the expected chapter *and* its keyboard focus: the runtime
        # (or the control page) may move focus one task after the click.
        cdp.wait_for(NAV_SETTLE_JS % want, 0.8)
        after = state()
        nav["steps"].append({"delta": 1, "from": before.get("visible"), "to": after.get("visible")})
        if after.get("visible") != [want]:
            finding({"step": "next", "from": before.get("visible"), "got": after.get("visible"), "want": [want], "center": center})
        if want not in (after.get("toc") or []):
            finding({"step": "next", "tocActive": after.get("toc"), "want": want})
        if after.get("focusChapter") != want:
            finding({"step": "next", "focus": after.get("focusChapter"), "focusTag": after.get("focusTag"), "want": want})
        if index == 0 and after.get("root") not in (None, want):
            finding({"step": "next", "root": after.get("root"), "want": want})
        if after.get("visible") != [want]:
            # The remaining steps cannot be evaluated meaningfully once the
            # reader cannot move forward at all.
            stepping_broken = True
            break

    for want in (() if stepping_broken else (chapters[1], chapters[0])):
        before = state()
        center = cdp.evaluate(STEP_CENTER_JS % -1)
        if not isinstance(center, dict) or center.get("error"):
            finding({"step": "previous", "from": before.get("visible"), "error": (center or {}).get("error", "no stepper")})
            nav["steps"].append({"delta": -1, "from": before.get("visible"), "error": "no stepper"})
            break
        cdp.click_at(float(center["x"]), float(center["y"]))
        cdp.wait_for(NAV_SETTLE_JS % want, 0.8)
        after = state()
        nav["steps"].append({"delta": -1, "from": before.get("visible"), "to": after.get("visible")})
        if after.get("visible") != [want]:
            finding({"step": "previous", "from": before.get("visible"), "got": after.get("visible"), "want": [want]})
        if after.get("focusChapter") != want:
            finding({"step": "previous", "focus": after.get("focusChapter"), "want": want})

    # True cold-start deep link, in a fresh browser context.
    target = chapters[1]
    cdp.navigate(f"{uri}#{target}")
    cdp.wait_for(NAV_SETTLE_JS % target, 0.8)
    opened = state()
    nav["history"]["coldStart"] = {"hash": target, "visible": opened.get("visible")}
    if opened.get("visible") != [target]:
        link_finding({"step": "cold-start", "hash": target, "visible": opened.get("visible")})

    # Reload must preserve the deep-linked chapter.
    cdp.reload()
    cdp.wait_for(NAV_SETTLE_JS % target, 0.8)
    reloaded = state()
    nav["history"]["reload"] = {"hash": reloaded.get("hash"), "visible": reloaded.get("visible")}
    if reloaded.get("visible") != [target]:
        link_finding({"step": "reload", "hash": target, "visible": reloaded.get("visible")})

    # Browser history: forward hash, back, forward.
    third = chapters[2]
    cdp.evaluate(f"location.hash = '#{third}'")
    cdp.wait_for(NAV_SETTLE_JS % third, 1.5)
    forward = state()
    nav["history"]["forwardHash"] = {"visible": forward.get("visible")}
    if forward.get("visible") != [third]:
        link_finding({"step": "hash-forward", "hash": third, "visible": forward.get("visible")})

    cdp.evaluate("history.back()")
    cdp.wait_for(NAV_SETTLE_JS % target, 1.5)
    back = state()
    nav["history"]["back"] = {"hash": back.get("hash"), "visible": back.get("visible")}
    if back.get("visible") != [target]:
        link_finding({"step": "back", "hash": target, "visible": back.get("visible")})

    cdp.evaluate("history.forward()")
    cdp.wait_for(NAV_SETTLE_JS % third, 1.5)
    again = state()
    nav["history"]["forward"] = {"hash": again.get("hash"), "visible": again.get("visible")}
    if again.get("visible") != [third]:
        link_finding({"step": "forward", "hash": third, "visible": again.get("visible")})
    return nav


def verify_wave1_integration(cdp: CDP, uri: str) -> list[dict[str, Any]]:
    """Exercise the real #30 + #31 mixed-book contract in the same Chrome.

    The Go integration test builds the EPUB and confirms its reading plan. This
    browser pass adds the assertions that cannot be proved by HTML substring
    checks: direct read-only rendering, native image dialog/zoom, print media,
    adjacent mixed-face stepping, and browser history.
    """
    findings: list[dict[str, Any]] = []

    def check(name: str, condition: bool, detail: Any = None) -> None:
        if not condition:
            findings.append({"integration": name, "observed": detail})

    cdp.navigate(uri)
    state = cdp.evaluate(r"""
(() => {
  const chapters = Array.from(document.querySelectorAll('article.dr-chapter[data-chapter]'));
  const indicator = document.querySelector('#c01');
  const readOnly = document.querySelector('#c02');
  const flagship = document.querySelector('#c03');
  const images = indicator ? Array.from(indicator.querySelectorAll('.dr-face-read img')) : [];
  return {
    chapters: chapters.map((chapter) => chapter.getAttribute('data-chapter')),
    active: document.documentElement.getAttribute('data-active-chapter'),
    face: document.documentElement.getAttribute('data-face'),
    groups: Array.from(document.querySelectorAll('[data-toc-group] > h2')).map((node) => node.textContent),
    promo: document.body.textContent.includes('Recommended apps'),
    indicatorTier: indicator && indicator.getAttribute('data-tier'),
    indicatorImages: images.length,
    realImages: images.every((image) => image.tagName === 'IMG' && image.src.startsWith('data:image/png;base64,')),
    readOnlyTier: readOnly && readOnly.getAttribute('data-tier'),
    readOnlyGenUI: readOnly && readOnly.querySelector('[data-face-panel="genui"]'),
    readOnlyProse: readOnly && readOnly.querySelector('[data-face-panel="read"]').textContent.trim().length,
    flagshipTier: flagship && flagship.getAttribute('data-tier'),
    flagshipGenUI: flagship && flagship.getAttribute('data-has-genui'),
  };
})()
""") or {}
    check("filtered physical chapters", state.get("chapters") == ["c01", "c02", "c03"], state.get("chapters"))
    check("initial indicator opens directly to prose", state.get("active") == "c01" and state.get("face") == "read", state)
    check("EPUB sections feed localized TOC groups", state.get("groups") == ["Business", "Culture"], state.get("groups"))
    check("promo excluded", not state.get("promo"), state.get("promo"))
    check("indicator remains read_only", state.get("indicatorTier") == "read_only", state.get("indicatorTier"))
    check("four real inline PNG images", state.get("indicatorImages") == 4 and state.get("realImages"), state)
    check("read-only chapter has no empty GenUI face", state.get("readOnlyTier") == "read_only" and not state.get("readOnlyGenUI") and (state.get("readOnlyProse") or 0) > 200, state)
    check("flagship keeps GenUI and tier", state.get("flagshipTier") == "flagship" and state.get("flagshipGenUI") == "true", state)

    cdp.evaluate("document.querySelector('#c01 .dr-face-read img').click()")
    lightbox = cdp.evaluate(r"""
(() => {
  const source = document.querySelector('#c01 .dr-face-read img');
  const dialog = document.querySelector('#dr-image-lightbox');
  return {open: dialog.open, sameSource: dialog.querySelector('[data-lightbox-image]').src === source.src};
})()
""") or {}
    check("native image lightbox reuses real source", lightbox.get("open") and lightbox.get("sameSource"), lightbox)
    cdp.evaluate("document.querySelector('[data-lightbox-zoom]').click()")
    zoom = cdp.evaluate("document.querySelector('#dr-image-lightbox').getAttribute('data-zoom')")
    check("lightbox supports natural-size zoom", zoom == "natural", zoom)
    cdp.evaluate("document.querySelector('[data-dialog-close]').click()")
    cdp.call("Emulation.setEmulatedMedia", {"media": "print"})
    printed = cdp.evaluate(r"""
(() => {
  const images = Array.from(document.querySelectorAll('#c01 .dr-face-read img'));
  const dialog = document.querySelector('#dr-image-lightbox');
  return {visible: images.filter((image) => image.getClientRects().length > 0 && image.getBoundingClientRect().width > 0).length,
    dialogVisible: getComputedStyle(dialog).display !== 'none'};
})()
""") or {}
    check("all four indicator images print", printed.get("visible") == 4 and not printed.get("dialogVisible"), printed)
    cdp.call("Emulation.setEmulatedMedia", {"media": ""})

    for delta, want, face in ((1, "c02", "read"), (1, "c03", "genui"), (-1, "c02", "read")):
        cdp.evaluate(f"document.querySelector('article.dr-chapter:not([hidden]) [data-chapter-step=\"{delta}\"]').click()")
        cdp.wait_for(NAV_SETTLE_JS % want, 1.5)
        actual = cdp.evaluate("({chapter:document.documentElement.getAttribute('data-active-chapter'),face:document.documentElement.getAttribute('data-face')})") or {}
        check(f"mixed chapter step {delta} to {want}", actual.get("chapter") == want and actual.get("face") == face, actual)
    cdp.evaluate("location.hash='#c03'")
    cdp.wait_for(NAV_SETTLE_JS % "c03", 1.5)
    cdp.evaluate("history.back()")
    cdp.wait_for(NAV_SETTLE_JS % "c02", 1.5)
    back = cdp.evaluate("document.documentElement.getAttribute('data-active-chapter')")
    check("browser Back restores mixed-book chapter", back == "c02", back)
    cdp.evaluate("history.forward()")
    cdp.wait_for(NAV_SETTLE_JS % "c03", 1.5)
    forward = cdp.evaluate("document.documentElement.getAttribute('data-active-chapter')")
    check("browser Forward restores mixed-book chapter", forward == "c03", forward)
    return findings


def finding_weight(finding: Finding) -> int:
    """One finding is one evidence record; geo/typography findings carry counts."""
    count = finding.detail.get("count")
    return int(count) if isinstance(count, int) and count > 0 else 1


def group_counts(results: Iterable[RunResult]) -> dict[str, int]:
    counts: dict[str, int] = {}
    for result in results:
        for finding in result.findings:
            counts[finding.check] = counts.get(finding.check, 0) + finding_weight(finding)
    return counts


def describe(results: list[RunResult]) -> str:
    counts = group_counts(results)
    lines = [f"{label}: {counts[check]}" for check, label in CHECK_LABELS.items() if counts.get(check)]
    return ", ".join(lines) if lines else "no findings"



def verify_signal_integration(cdp: CDP, uri: str) -> list[dict[str, Any]]:
    """Exercise the #38 declarative signal contract in the same Chrome.

    The Go suites prove the compiled markup; this pass proves the constant
    runtime: one executable script (the inert payload never runs), the evidence
    drawer with a real jump and focus return, the step ladder, the sticky
    scenario/probe frames, the deterministic sort, the voice filter, and
    state survival across a language switch.
    """
    findings: list[dict[str, Any]] = []

    def check(name: str, condition: Any, detail: Any = None) -> None:
        if not condition:
            findings.append({"signals": name, "observed": detail})

    cdp.call("Emulation.setScriptExecutionDisabled", {"value": False})
    cdp.call("Emulation.setDeviceMetricsOverride", {
        "width": 768, "height": VIEWPORT_HEIGHT, "deviceScaleFactor": 1, "mobile": False,
    })
    cdp.navigate(uri)
    if not cdp.evaluate("document.querySelectorAll('script').length"):
        return findings  # a --no-js export legitimately carries no script at all
    state = cdp.evaluate(r"""
(() => {
  const scripts = Array.from(document.querySelectorAll('script'));
  const executable = scripts.filter((node) => (node.getAttribute('type') || 'text/javascript') !== 'application/json');
  const inert = scripts.filter((node) => node.getAttribute('type') === 'application/json' && node.hasAttribute('data-dr-signals'));
  const csp = (document.querySelector('meta[http-equiv="Content-Security-Policy"]') || {}).content || '';
  return {
    executable: executable.length,
    inert: inert.length,
    inertParses: inert.every((node) => { try { return !!JSON.parse(node.textContent || '{}').signals; } catch (error) { return false; } }),
    runtimeRan: document.documentElement.classList.contains('dr-js'),
    cspPinsScript: /script-src 'sha256-[A-Za-z0-9+\/=]+'/.test(csp),
    payloadText: inert.length ? (inert[0].textContent || '').slice(0, 1) : '',
  };
})()
""") or {}
    check("one executable script", state.get("executable") == 1, state)
    check("inert payload parses", state.get("inert") == 1 and state.get("inertParses"), state)
    check("inert payload is JSON data", state.get("payloadText") == "{", state)
    check("CSP pins the runtime hash", state.get("cspPinsScript"), state)
    check("constant runtime executed", state.get("runtimeRan"), state)

    # Make the GenUI face visible if the export opens on prose.
    cdp.evaluate("(() => { const button = document.querySelector('[data-face-target=\"genui\"]'); if (button) button.click(); })()")
    cdp.evaluate("(() => { const marks = Array.from(document.querySelectorAll('[data-evidence-target][tabindex=\"0\"]')); const mark = marks.find((node) => node.getBoundingClientRect().width > 0); if (mark) { window.__drMark = mark; mark.focus(); } })()")
    opened = cdp.evaluate(r"""
(() => {
  const mark = window.__drMark;
  if (!mark) return { missing: true };
  mark.dispatchEvent(new KeyboardEvent('keydown', {key: 'Enter', bubbles: true, cancelable: true}));
  const drawer = document.querySelector('[data-evidence-drawer]');
  return {
    claim: mark.getAttribute('data-claim-id'),
    drawerOpen: drawer ? !drawer.hidden : false,
    excerpt: drawer ? (drawer.querySelector('[data-evidence-excerpt]').textContent || '').trim() : '',
    excerptMatches: drawer ? (drawer.querySelector('[data-evidence-excerpt]').textContent || '').trim().length > 20 : false,
    jumpHref: drawer ? drawer.querySelector('[data-evidence-jump]').getAttribute('href') : '',
  };
})()
""") or {}
    check("Enter opens the evidence drawer", not opened.get("missing") and opened.get("drawerOpen"), opened)
    check("drawer shows the localized evidence excerpt", opened.get("excerptMatches"), opened)
    check("jump targets a reading anchor", str(opened.get("jumpHref", "")).startswith("#"), opened)

    jumped = cdp.evaluate(r"""
(async () => {
  const drawer = document.querySelector('[data-evidence-drawer]');
  const link = drawer && drawer.querySelector('[data-evidence-jump]');
  if (!link) return { missing: true };
  const before = location.hash;
  link.click();
  await new Promise((resolve) => setTimeout(resolve, 400));
  return { before: before, after: location.hash, face: document.documentElement.getAttribute('data-face') };
})()
""") or {}
    check("jump to source moves the reading face", (not jumped.get("missing")) and jumped.get("after") != jumped.get("before"), jumped)
    returned = cdp.evaluate(r"""
(() => {
  const drawer = document.querySelector('[data-evidence-drawer]');
  const back = drawer && drawer.querySelector('[data-evidence-return]');
  if (!back) return { missing: true };
  back.click();
  const mark = window.__drMark;
  return { focused: document.activeElement === mark, closed: drawer.hidden };
})()
""") or {}
    check("return to mark restores focus", returned.get("focused") and returned.get("closed"), returned)

    cdp.evaluate("(() => { const button = document.querySelector('[data-face-target=\"genui\"]'); if (button) button.click(); })()")
    step = cdp.evaluate(r"""
(() => {
  const panel = document.querySelector('[data-signal-step]');
  if (!panel) return { missing: true };
  const frames = Array.from(panel.querySelectorAll('[data-step-frame]'));
  const activeOf = () => frames.findIndex((frame) => frame.getAttribute('aria-current') === 'step');
  const before = activeOf();
  panel.querySelector('[data-step-move="1"]').click();
  const after = activeOf();
  return {
    frames: frames.length,
    before: before,
    after: after,
    expected: Math.min(before + 1, frames.length - 1),
    status: (panel.querySelector('[data-step-status]') || {}).textContent || '',
  };
})()
""") or {}
    check("step control advances aria-current", step.get("frames", 0) >= 2 and step.get("before", -1) >= 0 and step.get("after") == step.get("expected"), step)
    check("step status reports the position", str(step.get("status", "")).startswith(str(int(step.get("after", 0)) + 1)), step)

    scenario = cdp.evaluate(r"""
(() => {
  const panel = document.querySelector('[data-signal-scenario]');
  if (!panel) return { missing: true };
  const options = Array.from(panel.querySelectorAll('[data-scenario-option]'));
  options[1].click();
  const frames = Array.from(panel.querySelectorAll('[data-scenario-frame]'));
  return { active: frames.map((frame) => frame.getAttribute('data-scenario-active')), value: (frames[1].textContent || '').trim().slice(0, 12) };
})()
""") or {}
    check("scenario switches the exact reported variant", scenario.get("active") == ["false", "true"] and "48.06" in str(scenario.get("value")), scenario)

    probe = cdp.evaluate(r"""
(() => {
  const panel = document.querySelector('[data-signal-probe]');
  if (!panel) return { missing: true };
  const frames = Array.from(panel.querySelectorAll('[data-probe-frame]'));
  const buttons = Array.from(panel.querySelectorAll('[data-probe-target]'));
  buttons[2].click();
  const text = (frames[2].textContent || '').trim();
  return { active: frames.map((frame) => frame.getAttribute('data-probe-active')), unreported: /未报告|Unreported/.test(text), text: text.slice(0, 24) };
})()
""") or {}
    check("probe snaps to the reported / unreported stop", probe.get("active") == ["false", "false", "true"] and probe.get("unreported"), probe)

    sorting = cdp.evaluate(r"""
(() => {
  const table = document.querySelector('[data-signal-sort]');
  if (!table) return { missing: true };
  const head = table.querySelector('th[data-sort-key="1"]');
  const first = () => (table.tBodies[0].rows[0].cells[0].textContent || '').trim();
  const before = first();
  head.click();
  return { before: before, after: first(), ariaSort: head.getAttribute('aria-sort') };
})()
""") or {}
    check("sortable header sorts deterministically", (not sorting.get("missing")) and sorting.get("ariaSort") == "ascending" and sorting.get("before") != sorting.get("after"), sorting)

    voices = cdp.evaluate(r"""
(() => {
  const panel = document.querySelector('[data-signal-voice]');
  if (!panel) return { missing: true };
  const button = panel.querySelector('[data-voice-target="v-worker"]');
  button.click();
  const items = Array.from(panel.querySelectorAll('[data-voice-item]'));
  const visible = items.filter((item) => getComputedStyle(item).display !== 'none').map((item) => item.getAttribute('data-voice-item'));
  return { filter: panel.getAttribute('data-voice-filter'), pressed: button.getAttribute('aria-pressed'), visible: visible };
})()
""") or {}
    check("voice filter focuses one voice", voices.get("filter") == "v-worker" and voices.get("pressed") == "true" and voices.get("visible") == ["v-worker"], voices)

    switched = cdp.evaluate(r"""
(() => {
  const target = document.querySelector('[data-language="original"]');
  if (!target) return { missing: true };
  target.click();
  const panel = document.querySelector('[data-signal-voice]');
  const drawer = document.querySelector('[data-evidence-drawer]');
  return {
    filter: panel ? panel.getAttribute('data-voice-filter') : '',
    lang: document.documentElement.getAttribute('data-lang-mode'),
    drawerText: drawer && !drawer.hidden ? (drawer.querySelector('[data-evidence-excerpt]').textContent || '').trim().slice(0, 32) : '',
  };
})()
""") or {}
    check("language switch preserves the voice state", switched.get("filter") == "v-worker" and switched.get("lang") == "original", switched)
    return findings

def run_verification(args: argparse.Namespace) -> int:
    files = [Path(path).expanduser() for path in args.html]
    missing = [str(path) for path in files if not path.is_file()]
    if missing:
        print("verify_browser: missing export(s): " + ", ".join(missing), file=sys.stderr)
        return 2
    binary = find_chrome(args.chrome)
    if not binary:
        print(
            "verify_browser: SKIP — no Chrome/Chromium found. This harness is an optional "
            "developer/CI tool; install Chrome or set CHROME_BIN to run it. "
            "The Go tests and the deepread binary do not require a browser.",
            file=sys.stderr,
        )
        return 2 if args.require_browser else 0
    try:
        widths = [int(value) for value in args.widths.split(",") if value.strip()]
    except ValueError:
        print("verify_browser: --widths must be a comma-separated list of integers", file=sys.stderr)
        return 2
    if not widths or any(width < 240 or width > 3840 for width in widths):
        print("verify_browser: --widths must stay within 240..3840 CSS pixels", file=sys.stderr)
        return 2
    modes = [value.strip() for value in args.modes.split(",") if value.strip()]
    unknown = [mode for mode in modes if mode not in MODES]
    if not modes or unknown:
        print(f"verify_browser: unknown --modes {unknown}; use {', '.join(MODES)}", file=sys.stderr)
        return 2
    scripting_passes = ["on", "off"] if args.no_js else ["on"]
    results: list[RunResult] = []
    coverage: list[dict[str, Any]] = []
    with Chrome(binary) as chrome:
        assert chrome.cdp is not None
        chrome.cdp.call("Page.enable")
        chrome.cdp.call("Runtime.enable")
        # Enable network observation BEFORE the first navigation so no request
        # can slip through unrecorded.
        chrome.cdp.call("Network.enable")
        for path in files:
            catalog = catalog_document(chrome.cdp, path)
            chrome.cdp.drain()
            for scripting in scripting_passes:
                offered = available_modes(catalog, scripting)
                for mode in modes:
                    if mode not in offered:
                        coverage.append({
                            "file": path.name, "mode": mode, "scripting": scripting,
                            "checked": False, "reason": (
                                "static export only" if scripting == "off" else "no language control in document"),
                        })
                print(
                    f"  {path.name} js={scripting}: modes checked={sorted(offered)} "
                    f"skipped={sorted(set(modes) - set(offered))}",
                    file=sys.stderr,
                )
            for width in widths:
                for scripting in scripting_passes:
                    check_focus = scripting == "on"
                    check_print = scripting == "on"
                    cell = verify_page(
                        chrome.cdp, path, width, scripting, catalog, modes,
                        check_focus=check_focus, check_print=check_print,
                    )
                    for result in cell:
                        results.append(result)
                        coverage.append({
                            "file": path.name, "mode": result.mode, "scripting": scripting,
                            "width": width, "checked": True,
                        })
                        status = f"{len(result.findings)} finding(s)" if result.findings else "clean"
                        skipped = f" (not measured: {', '.join(sorted(result.skipped))})" if result.skipped else ""
                        print(f"  {path.name} {width}px {result.mode} js={scripting}: {status}{skipped}", file=sys.stderr)
            if args.signals:
                signal_findings = verify_signal_integration(chrome.cdp, path.resolve().as_uri())
                if results:
                    for finding in signal_findings:
                        results[0].findings.append(Finding("signals", str(path), widths[0], "translated", "on", finding))
                print(f"  {path.name} signal contract: {len(signal_findings)} finding(s)", file=sys.stderr)
            if args.wave1_integration:
                integration_findings = verify_wave1_integration(chrome.cdp, path.resolve().as_uri())
                for detail in integration_findings:
                    results[0].findings.append(Finding("navigation", str(path), widths[0], "original", "on", detail))
                print(f"  {path.name} Wave 1 integration: {len(integration_findings)} finding(s)", file=sys.stderr)
    total = group_counts(results)
    print(f"Browser harness: {len(files)} file(s) × {len(widths)} widths × {len(modes)} modes × {len(scripting_passes)} scripting pass(es) = {len(results)} run(s)")
    print(f"Findings: {describe(results)}")
    unchecked = [entry for entry in coverage if not entry.get("checked")]
    if unchecked:
        print("Not measured (document offers no such mode): " + ", ".join(
            f"{entry['file']}:{entry['mode']}/js={entry['scripting']}" for entry in unchecked
        ))
    for result in results:
        for finding in result.findings:
            print(finding.line())
    if args.json:
        payload = {
            "files": [str(path) for path in files],
            "widths": widths,
            "modes": modes,
            "scripting": scripting_passes,
            "summary": total,
            "modeCoverage": coverage,
            "runs": [
                {
                    "file": result.file,
                    "width": result.width,
                    "mode": result.mode,
                    "scripting": result.scripting,
                    "error": result.error,
                    "nav": result.nav,
                    "skipped": result.skipped,
                    "counts": result.measured.get("counts"),
                    "print": result.measured.get("print"),
                    "focus": result.measured.get("focus"),
                    "findings": [
                        {"check": finding.check, "detail": finding.detail, "face": finding.scripting}
                        for finding in result.findings
                    ],
                }
                for result in results
            ],
        }
        Path(args.json).write_text(json.dumps(payload, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        print(f"JSON report: {args.json}")
    if any(result.error for result in results):
        print("verify_browser: harness errors occurred", file=sys.stderr)
        return 1
    if total and args.strict:
        print("verify_browser: --strict and findings present", file=sys.stderr)
        return 1
    return 0


# ---------------------------------------------------------------------------
# Self-check (no browser required for the unit half; real Chrome for controls)
# ---------------------------------------------------------------------------

def _unmask(payload: bytes, mask: bytes) -> bytes:
    return bytes(byte ^ mask[index % 4] for index, byte in enumerate(payload))


def wcag_contrast(foreground: tuple[int, int, int], background: tuple[int, int, int]) -> float:
    def channel(value: int) -> float:
        v = value / 255
        return v / 12.92 if v <= 0.03928 else ((v + 0.055) / 1.055) ** 2.4

    def luminance(rgb: tuple[int, int, int]) -> float:
        return 0.2126 * channel(rgb[0]) + 0.7152 * channel(rgb[1]) + 0.0722 * channel(rgb[2])

    high, low = sorted((luminance(foreground), luminance(background)), reverse=True)
    return (high + 0.05) / (low + 0.05)


def control_png(width: int, height: int, seed: int) -> bytes:
    """Build a small original PNG in pure Python (no Pillow, no assets)."""
    import zlib

    def chunk(tag: bytes, payload: bytes) -> bytes:
        body = tag + payload
        return struct.pack(">I", len(payload)) + body + struct.pack(">I", zlib.crc32(body) & 0xFFFFFFFF)

    rows = bytearray()
    for y in range(height):
        rows.append(0)  # filter type 0
        for x in range(width):
            band = (x * 5 + seed * 3) % 32
            shade = 40 + (y * 3) % 80
            rows += bytes((shade + band, 120 + (x % 40), 160 - band)) if (x // 8 + y // 8) % 2 else bytes((20, 40, 90))
    header = struct.pack(">IIBBBBB", width, height, 8, 2, 0, 0, 0)
    return (
        b"\x89PNG\r\n\x1a\n"
        + chunk(b"IHDR", header)
        + chunk(b"IDAT", zlib.compress(bytes(rows), 9))
        + chunk(b"IEND", b"")
    )


CONTROL_CSS = """
*{box-sizing:border-box}
html{background:#fff;color:#1a1a1a;font-family:-apple-system,system-ui,sans-serif;font-size:16px}
body{margin:0;padding:16px}
h1{font-size:24px;margin:0 0 12px;color:#1a1a1a}
h2{font-size:20px;margin:0 0 8px;color:#1a1a1a}
p{margin:0 0 12px;font-size:16px;line-height:1.6;color:#1a1a1a}
a{color:#123a6b}
a.nav,button{display:inline-flex;align-items:center;justify-content:center;min-width:44px;min-height:44px;
  padding:8px 12px;font-size:16px;border:1px solid #123a6b;border-radius:8px;background:#fff;color:#123a6b}
:focus-visible{outline:3px solid #b3261e;outline-offset:2px}
.topbar{display:flex;flex-wrap:wrap;gap:8px;align-items:center;margin:0 0 16px}
.langs{display:flex;flex-wrap:wrap;gap:8px}
article[data-chapter]{margin:0 0 24px}
html.js article[data-chapter][hidden]{display:none}
html.js[data-lang-mode="translated"] .dr-orig{display:none}
html.js[data-lang-mode="original"] .dr-translated{display:none}
img{display:block;max-width:100%;height:auto;margin:0 0 12px}
figure{margin:0 0 12px}
svg{display:block;width:288px;max-width:100%;height:auto}
.chapter-nav{display:flex;gap:8px}
@media print{article[data-chapter][hidden]{display:block !important}}
"""

CONTROL_SCRIPT = """
(function(){
  var d=document,root=d.documentElement;root.classList.add('js');
  var chapters=[].slice.call(d.querySelectorAll('article[data-chapter]'));
  var ids=chapters.map(function(c){return c.getAttribute('data-chapter');});
  function fromHash(){var h=(location.hash||'').replace('#','');return ids.indexOf(h)>=0?h:'';}
  function show(id,focus){
    if(ids.indexOf(id)<0)id=ids[0];
    root.setAttribute('data-chapter',id);
    chapters.forEach(function(c){
      if(c.getAttribute('data-chapter')===id){c.removeAttribute('hidden');}
      else{c.setAttribute('hidden','');}
    });
    [].slice.call(d.querySelectorAll('[data-chapter-link]')).forEach(function(a){
      if(a.getAttribute('data-chapter-link')===id){a.setAttribute('aria-current','location');}
      else{a.removeAttribute('aria-current');}
    });
    if(focus){
      var heading=chapters[ids.indexOf(id)].querySelector('h2');
      if(heading&&heading.focus)heading.focus();
    }
  }
  function lang(mode){
    root.setAttribute('data-lang-mode',mode);
    [].slice.call(d.querySelectorAll('[data-language]')).forEach(function(b){
      b.setAttribute('aria-pressed',b.getAttribute('data-language')===mode?'true':'false');
    });
  }
  [].slice.call(d.querySelectorAll('[data-language]')).forEach(function(b){
    b.addEventListener('click',function(){lang(b.getAttribute('data-language'));});
  });
  [].slice.call(d.querySelectorAll('[data-chapter-step]')).forEach(function(b){
    b.addEventListener('click',function(){
      var i=ids.indexOf(root.getAttribute('data-chapter'));
      var next=Math.max(0,Math.min(ids.length-1,i+Number(b.getAttribute('data-chapter-step'))));
      location.hash='#'+ids[next];
    });
  });
  function hashChanged(){var id=fromHash();if(id&&id!==root.getAttribute('data-chapter')){show(id,true);}else if(id){show(id,true);}}
  window.addEventListener('hashchange',hashChanged);
  window.addEventListener('popstate',hashChanged);
  lang(root.getAttribute('data-lang-mode')||'translated');
  show(fromHash()||ids[0],false);
})();
"""

def control_chapters() -> str:
    def chapter(index: int, title_en: str, title_zh: str, body_en: str, body_zh: str, images: int) -> str:
        chunk = [f'<article id="c{index:02d}" data-chapter="c{index:02d}">']
        chunk.append(f'<h2 tabindex="-1">{title_en} / {title_zh}</h2>')
        chunk.append(f'<div class="dr-translated" lang="zh-CN"><p>{body_zh}</p></div>')
        chunk.append(f'<div class="dr-orig" lang="en"><p>{body_en}</p></div>')
        if index == 1:
            # A standalone navigation link inside a list item: it is a touch
            # target, unlike an inline link inside running prose.
            chunk.append('<ul class="toc-list"><li><a class="nav" href="#c03">第三章</a></li></ul>')
        for image in range(images):
            payload = base64.b64encode(control_png(48, 32, index * 10 + image)).decode()
            chunk.append(
                f'<img alt="indicator table {index}-{image}" width="96" height="64" '
                f'src="data:image/png;base64,{payload}">'
            )
        chunk.append(
            '<figure class="chart"><svg viewBox="0 0 288 96" role="img" aria-label="indicator chart">'
            '<rect x="0" y="0" width="288" height="96" fill="#f4f1ec"/>'
            '<g font-family="sans-serif">'
            f'<text x="16" y="30" font-size="16" fill="#1a1a1a">Series {index}</text>'
            f'<text x="16" y="56" font-size="14" fill="#1a1a1a">Value {index * 7}</text>'
            '<text x="16" y="80" font-size="14" fill="#1a1a1a">Unit index</text>'
            '</g></svg></figure>'
        )
        chunk.append(
            '<nav class="chapter-nav" aria-label="Chapter navigation">'
            '<button type="button" data-chapter-step="-1">上一章</button>'
            '<button type="button" data-chapter-step="1">下一章</button>'
            '</nav></article>'
        )
        return "".join(chunk)

    return "".join([
        chapter(1, "Chapter one", "第一章",
                "The first control chapter states a plain readable sentence.",
                "第一章给出了一句可读的中文陈述。", 1),
        chapter(2, "Chapter two", "第二章",
                "The second control chapter states a second readable sentence.",
                "第二章给出了第二句可读的中文陈述。", 1),
        chapter(3, "Chapter three", "第三章",
                "The third control chapter states a third readable sentence.",
                "第三章给出了第三句可读的中文陈述。", 2),
    ])


def control_page(defects: str = "") -> str:
    toc = "".join(
        f'<a class="nav" href="#c{index:02d}" data-chapter-link="c{index:02d}">'
        f'{"一二三"[index - 1]}</a>'
        for index in (1, 2, 3)
    )
    return (
        "<!doctype html>\n<html lang=\"zh-CN\" data-lang-mode=\"translated\">\n<head>"
        "<meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">"
        "<title>Browser harness control reader</title>"
        f"<style>{CONTROL_CSS}</style>"
        "</head>\n<body>\n<nav class=\"topbar\" aria-label=\"Reader controls\">"
        f"{toc}"
        "<span class=\"langs\">"
        "<button type=\"button\" data-language=\"translated\" aria-pressed=\"true\">中文</button>"
        "<button type=\"button\" data-language=\"original\" aria-pressed=\"false\">EN</button>"
        "<button type=\"button\" data-language=\"bilingual\" aria-pressed=\"false\">双语</button>"
        "</span></nav>\n<main>\n"
        + control_chapters()
        + defects
        + "\n</main>\n<script>"
        + CONTROL_SCRIPT
        + "</script>\n</body>\n</html>\n"
    )


def negative_control_page() -> str:
    """The audit's negative control: known-bad shapes that must all be found."""
    payload = base64.b64encode(control_png(24, 24, 99)).decode()
    defects = (
        '<section class="defects">'
        # 1. 8px body text.
        '<p style="font-size:8px">Microscopic footnote text cannot be read.</p>'
        # 2. white-on-white-ish text at opacity 0.2.
        '<p style="font-size:16px;color:#fefefe;opacity:0.2">Almost invisible paragraph text.</p>'
        # 3. a label drawn past the SVG's 308px screen right edge (318px).
        '<svg viewBox="0 0 308 88" style="width:308px;height:88px" role="img" aria-label="clipped label">'
        '<rect x="0" y="0" width="308" height="88" fill="#f4f1ec"/>'
        '<text x="318" y="44" font-size="16" fill="#1a1a1a">Label past the right edge</text>'
        '</svg>'
        # 4. two SVG labels overlapping by roughly 29x18 screen pixels.
        '<svg viewBox="0 0 308 88" style="width:308px;height:88px" role="img" aria-label="overlapping labels">'
        '<rect x="0" y="0" width="308" height="88" fill="#f4f1ec"/>'
        '<text x="20" y="44" font-size="18" fill="#1a1a1a">Alpha</text>'
        '<text x="49" y="46" font-size="18" fill="#1a1a1a">Beta</text>'
        '</svg>'
        f'<img alt="negative control indicator" width="48" height="32" src="data:image/png;base64,{payload}">'
        # 5. a standalone list link that is too small to be a touch target.
        '<ul class="toc-list"><li><a href="#c01" style="font-size:13px;line-height:1.2">Small list link</a></li></ul>'
        '</section>'
    )
    return control_page(defects)


def _run_cli(argv: list[str]) -> tuple[int, str]:
    completed = subprocess.run(
        [sys.executable, str(Path(__file__).resolve()), *argv],
        capture_output=True, text=True,
    )
    return completed.returncode, completed.stdout + completed.stderr


def browser_controls(binary: str) -> list[str]:
    """Real Chrome positive/negative controls proving the checks discriminate."""
    failures: list[str] = []
    with tempfile.TemporaryDirectory(prefix="deepread-controls-") as work:
        workdir = Path(work)
        good = workdir / "positive-control.html"
        bad = workdir / "negative-control.html"
        good.write_text(control_page(), encoding="utf-8")
        bad.write_text(negative_control_page(), encoding="utf-8")
        good_json = workdir / "positive.json"
        bad_json = workdir / "negative.json"

        code, output = _run_cli([
            "--html", str(good),
            "--widths", ",".join(str(width) for width in WIDTHS),
            "--modes", ",".join(MODES),
            "--no-js", "--strict", "--chrome", binary, "--json", str(good_json),
        ])
        if code != 0:
            failures.append(f"positive control must pass --strict with 0 findings (exit {code})\n{output}")
        else:
            report = json.loads(good_json.read_text(encoding="utf-8"))
            if report.get("summary"):
                failures.append(f"positive control reported findings: {report['summary']}")
            checked = {(entry["file"], entry["mode"], entry["scripting"]) for entry in report.get("modeCoverage", []) if entry.get("checked")}
            for mode in MODES:
                if (good.name, mode, "on") not in checked:
                    failures.append(f"positive control never measured mode {mode} with scripting")
            if (good.name, "translated", "off") not in checked:
                failures.append("positive control never measured its static no-js mode")
            runs = report.get("runs", [])
            if not any(isinstance(run.get("nav"), dict) and run["nav"].get("steps") for run in runs):
                failures.append("positive control did not exercise chapter stepping")
            if not any(run.get("print", {}).get("visible") == 4 for run in runs if run.get("print")):
                failures.append("positive control print check did not confirm four printable images")

        code, output = _run_cli([
            "--html", str(bad), "--widths", "390", "--modes", "translated",
            "--strict", "--chrome", binary, "--json", str(bad_json),
        ])
        if code == 0:
            failures.append(f"negative control must fail --strict (exit 0)\n{output}")
        report = {}
        if bad_json.exists():
            report = json.loads(bad_json.read_text(encoding="utf-8"))
        found = set((report.get("summary") or {}).keys())
        for required in ("smallText", "contrast", "svgOutside", "svgOverlap", "touch"):
            if required not in found:
                failures.append(f"negative control did not report {required} (reported {sorted(found)})")
    return failures


def self_check(run_browser_controls: bool = False, binary: str | None = None) -> int:
    failures: list[str] = []
    payload = b'{"id":1,"method":"Runtime.enable"}'
    mask = bytes([0x12, 0x34, 0x56, 0x78])
    masked = bytes(byte ^ mask[index % 4] for index, byte in enumerate(payload))
    if _unmask(masked, mask) != payload:
        failures.append("websocket masking round-trip failed")
    if abs(wcag_contrast((0, 0, 0), (255, 255, 255)) - 21.0) > 0.01:
        failures.append("contrast black/white is not 21:1")
    if abs(wcag_contrast((255, 255, 255), (255, 255, 255)) - 1.0) > 0.01:
        failures.append("contrast white/white is not 1:1")
    if wcag_contrast((151, 144, 134), (250, 248, 245)) >= 4.5:
        failures.append("faint ink unexpectedly passes AA; the contrast check is not discriminating")
    if not (360 in WIDTHS and 390 in WIDTHS and 768 in WIDTHS and 1440 in WIDTHS):
        failures.append("width matrix is incomplete")
    if set(MODES) != {"translated", "original", "bilingual"}:
        failures.append("language mode matrix is incomplete")
    measurement = MEASURE_JS + PRINT_PROBE_JS
    for required in ("duplicateIds", "svgOverlap", "svgOutside", "childNodes", "opacity", "print"):
        if required not in measurement:
            failures.append(f"measurement script lost a required check: {required}")
    if "history.back()" not in inspect_source(verify_navigation):
        failures.append("deep-link check lost browser history assertions")
    if "Network.requestWillBeSent" not in inspect_source(check_network):
        failures.append("offline isolation no longer records network requests")
    if (MIN_FONT_PX, MIN_TOUCH_PX) != (12.0, 44.0):
        failures.append("minimum font/touch thresholds drifted from ADR 0008 §11")
    negative = negative_control_page()
    for marker in ("font-size:8px", "opacity:0.2", 'x="318"', 'x="49"', "Small list link"):
        if marker not in negative:
            failures.append(f"negative control lost its {marker} defect")
    if control_page().count('data-chapter-step') < 6:
        failures.append("positive control lost its per-chapter steppers")
    if failures:
        for failure in failures:
            print(f"self-check failed: {failure}", file=sys.stderr)
        return 1
    print("verify_browser self-check passed (websocket framing, WCAG contrast, matrix, measurement script, controls)")
    if not run_browser_controls:
        print("verify_browser self-check: browser controls not requested (use --self-check with Chrome installed)")
        return 0
    if not binary:
        print(
            "verify_browser self-check: SKIP browser controls — no Chrome/Chromium found.",
            file=sys.stderr,
        )
        return 0
    control_failures = browser_controls(binary)
    if control_failures:
        for failure in control_failures:
            print(f"self-check failed: {failure}", file=sys.stderr)
        return 1
    print("verify_browser self-check passed (real Chrome positive control: 0 findings; negative control: every required defect found)")
    return 0


def inspect_source(function: Any) -> str:
    import inspect

    try:
        return inspect.getsource(function)
    except (OSError, TypeError):
        return ""


# ---------------------------------------------------------------------------
# CLI
# ---------------------------------------------------------------------------

def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--html", action="append", default=[], help="exported offline HTML file (repeatable)")
    parser.add_argument("--widths", default=",".join(str(width) for width in WIDTHS), help="comma-separated viewport widths")
    parser.add_argument("--modes", default=",".join(MODES), help="comma-separated reading modes")
    parser.add_argument("--no-js", action="store_true", help="also run a scripting-disabled pass")
    parser.add_argument("--strict", action="store_true", help="exit 1 when findings are present")
    parser.add_argument("--json", default="", help="write a machine-readable report")
    parser.add_argument("--chrome", default="", help="explicit Chrome/Chromium binary")
    parser.add_argument("--require-browser", action="store_true", help="exit 2 instead of skipping when no Chrome is installed")
    parser.add_argument("--wave1-integration", action="store_true", help="verify the confirmed synthetic EPUB's mixed read-only/GenUI/lightbox contract")
    parser.add_argument("--signals", action="store_true", help="verify the declarative signal contract (drawer, step, scenario, probe, sort, voice) in real Chrome")
    parser.add_argument("--self-check", action="store_true", help="validate harness internals; runs real Chrome controls when a browser is available")
    args = parser.parse_args(argv)
    if args.self_check:
        binary = find_chrome(args.chrome)
        if args.require_browser and not binary:
            print(
                "verify_browser: --require-browser and no Chrome/Chromium found; "
                "refusing to skip the positive/negative controls.",
                file=sys.stderr,
            )
            return 2
        return self_check(run_browser_controls=True, binary=binary)
    if not args.html:
        parser.error("at least one --html file is required (or use --self-check)")
    return run_verification(args)


if __name__ == "__main__":
    raise SystemExit(main())
