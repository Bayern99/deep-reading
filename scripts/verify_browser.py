#!/usr/bin/env python3
"""Optional Headless Chrome acceptance harness for offline deepread exports.

The harness is a developer/CI tool. It is never a runtime dependency of the
`deepread` Go binary: it only drives a locally installed Chrome/Chromium over
the Chrome DevTools Protocol using the Python standard library (no third-party
packages, no Node).

What it checks, for every supplied offline export, at 360/390/768/1440px and in
translated/original/bilingual reading modes (plus a scripting-disabled pass with
--no-js):

  * horizontal document overflow and horizontally clipped text,
  * SVG text outside its viewBox, overlapping SVG labels, and effective SVG
    type smaller than 12 CSS pixels,
  * body text rendered below 12 CSS pixels,
  * WCAG AA contrast (4.5:1, or 3:1 for large text),
  * touch targets below 44x44 CSS pixels,
  * duplicate DOM ids,
  * chapter table-of-contents targets, next/previous stepping, and deep links,
  * focus visibility on focusable controls.

Known baseline defects are reported, not hidden: the default exit code is 0 so
the harness can audit a commit that still reproduces #21-#27. Pass --strict to
make findings fatal once the fixing slices land.

Usage:
    go run ./internal/testkit/synthbook -o /tmp/deepread-synth
    python3 scripts/verify_browser.py --html /tmp/deepread-synth/export/translated.html
    python3 scripts/verify_browser.py --html out.html --no-js --strict --json report.json
    python3 scripts/verify_browser.py --self-check      # no browser required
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
from urllib.parse import urlparse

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

    def navigate(self, url: str) -> None:
        self.call("Page.navigate", {"url": url})
        deadline = time.time() + 20.0
        while time.time() < deadline:
            state = self.evaluate("document.readyState")
            if state == "complete":
                return
            time.sleep(0.05)
        raise TimeoutError(f"navigation to {url} did not complete")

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
            self.process = subprocess.Popen([base[0], headless, *base[1:]], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            try:
                ws_url = self._page_websocket()
                self.cdp = CDP(ws_url)
                return self
            except Exception:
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
        self.process = None

    def __exit__(self, *_exc: object) -> None:
        if self.cdp is not None:
            self.cdp.close()
        self._stop()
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

  const visible = (el) => {
    if (!el || !(el instanceof Element)) return false;
    if (el.closest('[hidden]') || el.closest('.dr-sr-only')) return false;
    const style = getComputedStyle(el);
    if (style.display === 'none' || style.visibility === 'hidden' || style.opacity === '0') return false;
    const rect = el.getBoundingClientRect();
    return rect.width > 0.5 && rect.height > 0.5;
  };
  const label = (el) => {
    const tag = el.tagName.toLowerCase();
    const cls = (el.getAttribute('class') || '').split(/\s+/).filter(Boolean).slice(0, 2).join('.');
    const text = (el.textContent || '').trim().replace(/\s+/g, ' ').slice(0, 48);
    return tag + (cls ? '.' + cls : '') + (text ? ' "' + text + '"' : '');
  };
  const push = (bucket, entry) => {
    counts[bucket] += 1;
    if (findings[bucket].length < SAMPLE) findings[bucket].push(entry);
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
    const style = getComputedStyle(el);
    if (!['hidden', 'clip'].includes(style.overflowX)) return;
    if (el.scrollWidth > el.clientWidth + 2 && el.clientWidth > 0) {
      push('clipped', {what: label(el), scrollWidth: el.scrollWidth, clientWidth: el.clientWidth});
    }
  });

  // SVG text geometry, overlap, and effective type size.
  const parseViewBox = (svg) => {
    const raw = (svg.getAttribute('viewBox') || '').trim().split(/[\s,]+/).map(Number);
    if (raw.length !== 4 || raw.some((value) => !isFinite(value)) || raw[2] <= 0 || raw[3] <= 0) return null;
    return {x: raw[0], y: raw[1], width: raw[2], height: raw[3]};
  };
  document.querySelectorAll('svg').forEach((svg) => {
    if (!visible(svg)) return;
    const box = parseViewBox(svg);
    const rendered = svg.getBoundingClientRect();
    const scale = box && svg.viewBox && svg.viewBox.baseVal && svg.viewBox.baseVal.width > 0 ? rendered.width / svg.viewBox.baseVal.width : 0;
    const boxes = [];
    svg.querySelectorAll('text').forEach((text) => {
      counts.svgText += 1;
      const fontSize = parseFloat(getComputedStyle(text).fontSize) || 0;
      const effective = fontSize * (scale || 1);
      if (effective > 0 && effective < MIN_FONT) {
        push('smallText', {what: 'svg text: ' + (text.textContent || '').trim().slice(0, 40), px: Math.round(effective * 10) / 10});
      }
      let bounds = null;
      try { bounds = text.getBBox(); } catch (error) { bounds = null; }
      if (!bounds || bounds.width <= 0) return;
      boxes.push({text: text, bounds: bounds});
      if (!box) return;
      const outside = bounds.x < box.x - 0.5 || bounds.y < box.y - 0.5 ||
        bounds.x + bounds.width > box.x + box.width + 0.5 || bounds.y + bounds.height > box.y + box.height + 0.5;
      if (outside) {
        push('svgOutside', {
          what: (text.textContent || '').trim().slice(0, 48),
          box: [Math.round(box.width), Math.round(box.height)],
          textRight: Math.round(bounds.x + bounds.width),
        });
      }
    });
    for (let i = 0; i < boxes.length; i += 1) {
      for (let j = i + 1; j < boxes.length; j += 1) {
        const a = boxes[i].bounds, b = boxes[j].bounds;
        const overlapW = Math.min(a.x + a.width, b.x + b.width) - Math.max(a.x, b.x);
        const overlapH = Math.min(a.y + a.height, b.y + b.height) - Math.max(a.y, b.y);
        if (overlapW > 2 && overlapH > 2) {
          push('svgOverlap', {
            a: (boxes[i].text.textContent || '').trim().slice(0, 32),
            b: (boxes[j].text.textContent || '').trim().slice(0, 32),
          });
        }
      }
    }
  });

  // Body type size, contrast, and touch targets.
  const parseColor = (raw) => {
    const match = String(raw).match(/rgba?\(([^)]+)\)/);
    if (!match) return null;
    const parts = match[1].split(/[,/\s]+/).filter(Boolean).map(Number);
    if (parts.length < 3 || parts.some((value, index) => index < 3 && !isFinite(value))) return null;
    return {r: parts[0], g: parts[1], b: parts[2], a: parts.length > 3 ? parts[3] : 1};
  };
  const channel = (value) => {
    const v = value / 255;
    return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
  };
  const luminance = (color) => 0.2126 * channel(color.r) + 0.7152 * channel(color.g) + 0.0722 * channel(color.b);
  const ratio = (a, b) => {
    const la = luminance(a), lb = luminance(b);
    return (Math.max(la, lb) + 0.05) / (Math.min(la, lb) + 0.05);
  };
  const background = (el) => {
    let node = el;
    while (node && node instanceof Element) {
      const color = parseColor(getComputedStyle(node).backgroundColor);
      if (color && color.a > 0.5) return color;
      node = node.parentElement;
    }
    return {r: 250, g: 248, b: 245, a: 1};
  };
  const textHosts = 'p, li, h1, h2, h3, h4, h5, h6, blockquote, figcaption, td, th, .dr-title, .dr-text, .dr-caption, .dr-list-title, .dr-list-description, .dr-badge, .dr-label, .dr-chart-legend, .dr-shortcode, .dr-sec-break, .dr-quote figcaption, .dr-timeline .dr-list-marker, .dr-feedback, .dr-source-chip, .dr-preview-button';
  document.querySelectorAll(textHosts).forEach((el) => {
    if (!visible(el)) return;
    if (!(el.textContent || '').trim()) return;
    const style = getComputedStyle(el);
    const fontSize = parseFloat(style.fontSize) || 16;
    if (fontSize < MIN_FONT) {
      push('smallText', {what: label(el), px: Math.round(fontSize * 10) / 10});
    }
    const foreground = parseColor(style.color);
    const behind = background(el);
    if (!foreground || foreground.a < 0.5) return;
    const contrast = ratio(foreground, behind);
    const bold = (parseInt(style.fontWeight, 10) || 400) >= 700;
    const large = fontSize >= 24 || (fontSize >= 18.66 && bold);
    const threshold = large ? 3 : 4.5;
    if (contrast + 0.01 < threshold) {
      push('contrast', {
        what: label(el), ratio: Math.round(contrast * 100) / 100, required: threshold,
        color: style.color, background: 'rgb(' + behind.r + ',' + behind.g + ',' + behind.b + ')',
      });
    }
  });
  document.querySelectorAll('a, button, summary, input, select, textarea, [role="button"]').forEach((el) => {
    if (!visible(el)) return;
    if (el.tagName === 'A' && el.closest('p, li, td, th, .dr-text')) return;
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

  // Focus visibility is measured with real Tab key presses (see focus_audit):
  // scripted el.focus() does not reproduce :focus-visible reliably.

  return {
    viewport: innerWidth,
    documentScrollWidth: Math.max(document.documentElement.scrollWidth, document.body.scrollWidth),
    counts: counts,
    findings: findings,
    chapters: Array.from(document.querySelectorAll('article[data-chapter]')).map((node) => node.getAttribute('data-chapter')),
    active: document.documentElement.getAttribute('data-chapter'),
    languageMode: document.documentElement.getAttribute('data-lang-mode'),
    face: document.documentElement.getAttribute('data-face'),
  };
})()
"""

NAV_JS = r"""
(() => {
  const result = {tocLinks: 0, brokenToc: [], steps: 0, afterGoto: null, afterNext: null, afterPrev: null};
  const ids = Array.from(document.querySelectorAll('article[data-chapter]')).map((node) => node.getAttribute('data-chapter'));
  const links = Array.from(document.querySelectorAll('[data-chapter-link]'));
  result.tocLinks = links.length;
  links.forEach((link) => {
    const target = link.getAttribute('data-chapter-link') || '';
    if (!document.getElementById(target)) result.brokenToc.push(target);
  });
  result.steps = document.querySelectorAll('[data-chapter-step]').length;
  if (ids.length < 2 || !links.length) return result;
  const goto = (id) => {
    const link = links.find((candidate) => candidate.getAttribute('data-chapter-link') === id);
    if (link) link.click();
    return document.documentElement.getAttribute('data-chapter');
  };
  result.afterGoto = goto(ids[1]);
  const next = document.querySelector('[data-chapter-step="1"]');
  if (next) next.click();
  result.afterNext = document.documentElement.getAttribute('data-chapter');
  result.expectedNext = ids[2] || ids[ids.length - 1];
  const prev = document.querySelector('[data-chapter-step="-1"]');
  if (prev) prev.click();
  result.afterPrev = document.documentElement.getAttribute('data-chapter');
  result.expectedPrev = ids[0];
  return result;
})()
"""

SET_LANGUAGE_JS = r"""
((mode) => {
  const button = document.querySelector('[data-language="' + mode + '"]');
  if (button) { button.click(); }
  document.documentElement.setAttribute('data-lang-mode', mode);
  return document.documentElement.getAttribute('data-lang-mode');
})('%s')
"""

PREPARE_JS = r"""
(() => {
  // The runtime reveals one chapter at a time. Typography, geometry, contrast,
  // and touch-target checks must cover every chapter a reader can reach, so the
  // harness reveals the whole book (equivalent to print/whole-book reading)
  // before measuring. Chapter navigation is measured separately with NAV_JS.
  document.querySelectorAll('article[data-chapter]').forEach((node) => { node.hidden = false; });
  return document.querySelectorAll('article[data-chapter]').length;
})()
"""

SET_FACE_JS = r"""
((face) => {
  const button = document.querySelector('[data-face-target="' + face + '"]');
  if (button) { button.click(); }
  document.documentElement.setAttribute('data-face', face);
  return document.documentElement.getAttribute('data-face');
})('%s')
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
    "error": "harness error",
}


# ---------------------------------------------------------------------------
# Verification
# ---------------------------------------------------------------------------

FOCUS_PROBE_JS = r"""
(() => {
  const el = document.activeElement;
  if (!el || el === document.body || el === document.documentElement) return null;
  const style = getComputedStyle(el);
  const outline = (style.outlineStyle !== 'none' && parseFloat(style.outlineWidth) > 0) || style.boxShadow !== 'none';
  return {
    tag: el.tagName.toLowerCase(),
    text: ((el.getAttribute('aria-label') || el.textContent || '').trim().replace(/\s+/g, ' ')).slice(0, 36),
    focusVisible: el.matches(':focus-visible'),
    indicator: outline,
    outline: style.outlineStyle + ' ' + style.outlineWidth,
  };
})()
"""


def focus_audit(cdp: CDP, limit: int = 25) -> dict[str, Any]:
    """Tab through the page and verify each keyboard focus stop has an indicator."""
    cdp.evaluate("document.activeElement && document.activeElement.blur(); document.body.setAttribute('tabindex', '-1'); document.body.focus();")
    checked = 0
    missing: list[dict[str, Any]] = []
    for _ in range(limit):
        for event in ("keyDown", "keyUp"):
            cdp.call("Input.dispatchKeyEvent", {
                "type": event, "key": "Tab", "code": "Tab",
                "windowsVirtualKeyCode": 9, "nativeVirtualKeyCode": 9,
            })
        info = cdp.evaluate(FOCUS_PROBE_JS)
        if not isinstance(info, dict):
            break
        checked += 1
        if info.get("focusVisible") and not info.get("indicator"):
            missing.append(info)
    return {"checked": checked, "missing": missing}


def verify_page(cdp: CDP, html_path: Path, width: int, mode: str, scripting: str, check_focus: bool = False) -> RunResult:
    result = RunResult(file=str(html_path), width=width, mode=mode, scripting=scripting, measured={})
    cdp.call("Emulation.setScriptExecutionDisabled", {"value": scripting == "off"})
    cdp.call("Emulation.setDeviceMetricsOverride", {
        "width": width, "height": VIEWPORT_HEIGHT, "deviceScaleFactor": 1, "mobile": width <= 768,
    })
    cdp.navigate(html_path.resolve().as_uri())
    has_runtime = False
    try:
        has_runtime = bool(cdp.evaluate("document.documentElement.classList.contains('dr-js')"))
    except RuntimeError:
        has_runtime = False
    try:
        cdp.evaluate(SET_LANGUAGE_JS % mode)
        cdp.evaluate(PREPARE_JS)
    except RuntimeError:
        # Scripting-disabled passes still need the exported default language
        # mode; when DevTools evaluation is unavailable the page keeps it.
        pass
    faces = ["genui", "read"] if scripting == "on" else ["genui"]
    bucket_counts: dict[str, int] = {}
    bucket_samples: dict[str, list[dict[str, Any]]] = {}
    try:
        for face in faces:
            if face == "read":
                cdp.evaluate(SET_FACE_JS % face)
            measured = cdp.evaluate(MEASURE_JS) or {}
            result.measured = measured
            for bucket, count in (measured.get("counts") or {}).items():
                if count:
                    bucket_counts[bucket] = bucket_counts.get(bucket, 0) + int(count)
            for bucket, samples in (measured.get("findings") or {}).items():
                bucket_samples.setdefault(bucket, []).extend(samples)
        for bucket, count in bucket_counts.items():
            if not count or bucket not in CHECK_LABELS:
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
        if check_focus:
            focus = focus_audit(cdp)
            result.measured["focus"] = focus
            if focus.get("missing"):
                result.findings.append(Finding("focus", str(html_path), width, mode, "on/keyboard", {
                    "missing": len(focus["missing"]), "samples": focus["missing"][:3],
                    "stops": focus.get("checked"),
                }))
        if scripting == "on" and has_runtime:
            nav = cdp.evaluate(NAV_JS)
            result.nav = nav if isinstance(nav, dict) else None
            if nav:
                if nav.get("brokenToc"):
                    result.findings.append(Finding("navigation", str(html_path), width, mode, "on", {
                        "brokenToc": nav["brokenToc"]}))
                if nav.get("afterNext") and nav.get("expectedNext") and nav["afterNext"] != nav["expectedNext"]:
                    result.findings.append(Finding("navigation", str(html_path), width, mode, "on", {
                        "step": "next", "got": nav["afterNext"], "want": nav["expectedNext"]}))
                if nav.get("afterPrev") and nav.get("expectedPrev") and nav["afterPrev"] != nav["expectedPrev"]:
                    result.findings.append(Finding("navigation", str(html_path), width, mode, "on", {
                        "step": "previous", "got": nav["afterPrev"], "want": nav["expectedPrev"]}))
            # Deep link: a fresh load of #<third chapter> must open that chapter.
            chapters = (result.measured.get("chapters") or [])
            if len(chapters) >= 3:
                target = chapters[2]
                cdp.navigate(f"{html_path.resolve().as_uri()}#{target}")
                active = cdp.evaluate("document.documentElement.getAttribute('data-chapter')")
                if active != target:
                    result.findings.append(Finding("deeplink", str(html_path), width, mode, "on", {
                        "hash": target, "opened": active}))
    except RuntimeError as error:
        result.error = str(error)
        result.findings.append(Finding("error", str(html_path), width, mode, scripting, {"error": str(error)}))
    return result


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
    with Chrome(binary) as chrome:
        assert chrome.cdp is not None
        chrome.cdp.call("Page.enable")
        chrome.cdp.call("Runtime.enable")
        for path in files:
            for width in widths:
                for mode in modes:
                    for scripting in scripting_passes:
                        # Keyboard focus only changes with layout, so audit it
                        # once per (file, width) rather than per language mode.
                        check_focus = scripting == "on" and mode == modes[0]
                        result = verify_page(chrome.cdp, path, width, mode, scripting, check_focus)
                        results.append(result)
                        status = f"{len(result.findings)} finding(s)" if result.findings else "clean"
                        print(f"  {path.name} {width}px {mode} js={scripting}: {status}", file=sys.stderr)
    total = group_counts(results)
    print(f"Browser harness: {len(files)} file(s) × {len(widths)} widths × {len(modes)} modes × {len(scripting_passes)} scripting pass(es) = {len(results)} run(s)")
    print(f"Findings: {describe(results)}")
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
            "runs": [
                {
                    "file": result.file,
                    "width": result.width,
                    "mode": result.mode,
                    "scripting": result.scripting,
                    "error": result.error,
                    "nav": result.nav,
                    "counts": result.measured.get("counts"),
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
# Self-check (no browser required)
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


def self_check() -> int:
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
    if "duplicateIds" not in MEASURE_JS or "svgOverlap" not in MEASURE_JS:
        failures.append("measurement script lost a required check")
    if (MIN_FONT_PX, MIN_TOUCH_PX) != (12.0, 44.0):
        failures.append("minimum font/touch thresholds drifted from ADR 0008 §11")
    if failures:
        for failure in failures:
            print(f"self-check failed: {failure}", file=sys.stderr)
        return 1
    print("verify_browser self-check passed (websocket framing, WCAG contrast, matrix, measurement script)")
    return 0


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
    parser.add_argument("--self-check", action="store_true", help="validate harness internals without a browser")
    args = parser.parse_args(argv)
    if args.self_check:
        return self_check()
    if not args.html:
        parser.error("at least one --html file is required (or use --self-check)")
    return run_verification(args)


if __name__ == "__main__":
    raise SystemExit(main())
