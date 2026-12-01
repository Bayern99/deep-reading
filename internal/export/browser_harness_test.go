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
