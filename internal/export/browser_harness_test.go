package export

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestBrowserHarnessSkipAndSelfCheck keeps the optional Headless Chrome harness
// honest without making it a build dependency: the script must validate itself
// without a browser, and it must report an explicit skip (never a failure and
// never a silent pass) when the configured browser is missing.
func TestBrowserHarnessSkipAndSelfCheck(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available; browser harness self-check skipped")
	}
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(repoRoot, "scripts", "verify_browser.py")
	if _, err := os.Stat(script); err != nil {
		t.Fatalf("browser harness script missing: %v", err)
	}

	selfCheck := exec.Command(python, script, "--self-check")
	if output, err := selfCheck.CombinedOutput(); err != nil {
		t.Fatalf("verify_browser.py --self-check failed: %v\n%s", err, output)
	}

	page := filepath.Join(t.TempDir(), "page.html")
	if err := os.WriteFile(page, []byte("<!doctype html><html><body><p>offline</p></body></html>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	skip := exec.Command(python, script, "--html", page, "--chrome", filepath.Join(t.TempDir(), "missing-chrome"), "--require-browser")
	var stderr strings.Builder
	skip.Stderr = &stderr
	err = skip.Run()
	exitErr, ok := err.(*exec.ExitError)
	if !ok || exitErr.ExitCode() != 2 {
		t.Fatalf("missing-browser run should exit 2, got %v (stderr: %s)", err, stderr.String())
	}
	if !strings.Contains(stderr.String(), "SKIP") {
		t.Fatalf("missing-browser run should print an explicit SKIP message, got: %s", stderr.String())
	}
}

// TestBrowserHarnessControls runs the audit's positive and negative controls
// through the real harness: a known-good three-chapter page must pass --strict
// with zero findings (including chapter stepping, cold-start deep links,
// reload, back/forward, language modes, focus, and print media), and a
// known-bad page must fail with all four visual defects reported. Without an
// installed browser the case skips, exactly like the harness itself.
func TestBrowserHarnessControls(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available; browser harness controls skipped")
	}
	chrome := findChromeBinary()
	if chrome == "" {
		t.Skip("no Chrome/Chromium installed; browser harness controls skipped")
	}
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(repoRoot, "scripts", "verify_browser.py")
	cmd := exec.Command(python, script, "--self-check", "--require-browser", "--chrome", chrome)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("verify_browser.py --self-check --require-browser failed: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), "negative control: every required defect found") {
		t.Fatalf("harness controls did not report the negative-control defects:\n%s", output)
	}
}

// findChromeBinary mirrors the harness's discovery order so the Go test and the
// script agree on what counts as an installed browser.
func findChromeBinary() string {
	candidates := []string{
		os.Getenv("CHROME_BIN"),
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
		"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		"google-chrome",
		"google-chrome-stable",
		"chromium",
		"chromium-browser",
		"chrome",
		"msedge",
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return candidate
		}
		if path, err := exec.LookPath(candidate); err == nil {
			return path
		}
	}
	return ""
}
