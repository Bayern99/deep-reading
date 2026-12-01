package export

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBinaryInfoPrefersInjectedMetadata(t *testing.T) {
	origV, origC := BuildVersion, BuildCommit
	t.Cleanup(func() {
		BuildVersion, BuildCommit = origV, origC
	})
	BuildVersion = "0.4.0-rc.1"
	BuildCommit = "abc123def4567890"
	version, commit := binaryInfo()
	if version != "0.4.0-rc.1" {
		t.Fatalf("Version = %q, want 0.4.0-rc.1", version)
	}
	if commit != "abc123def4567890" {
		t.Fatalf("Commit = %q, want injected SHA", commit)
	}
}

func TestBinaryInfoDefaultMatchesVERSIONFile(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "VERSION"))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.TrimSpace(string(raw))
	if Version() != want {
		t.Fatalf("Version() = %q, VERSION file = %q", Version(), want)
	}
}

