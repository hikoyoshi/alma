package piruntime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFakeManagedPi(t *testing.T, dataDir string) string {
	t.Helper()
	pkgDir := filepath.Join(dataDir, "pi-cli", "node_modules", "@mariozechner", "pi-coding-agent")
	cliPath := filepath.Join(pkgDir, "dist", "cli.js")
	if err := os.MkdirAll(filepath.Dir(cliPath), 0o755); err != nil {
		t.Fatal(err)
	}
	pkgJSON := `{"name":"@mariozechner/pi-coding-agent","version":"0.0.1-test","bin":{"pi":"dist/cli.js"}}`
	if err := os.WriteFile(filepath.Join(pkgDir, "package.json"), []byte(pkgJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	script := `if (process.argv.includes("--version")) { console.log("0.0.1-test"); process.exit(0); }` + "\n"
	if err := os.WriteFile(cliPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return cliPath
}

func TestResolveManagedPiAndCheckSetup(t *testing.T) {
	dataDir := t.TempDir()
	cliPath := writeFakeManagedPi(t, dataDir)

	exe, prefix, binPath := resolveManagedPi(dataDir)
	if exe == "" || len(prefix) != 1 || prefix[0] != cliPath || binPath != cliPath {
		t.Fatalf("unexpected managed pi resolution: exe=%q prefix=%v binPath=%q", exe, prefix, binPath)
	}

	mgr := NewManager(dataDir)
	st := mgr.CheckSetup(context.Background(), "", []string{"OpenAI"})
	if !st.Installed {
		t.Fatalf("expected Installed=true, got %+v", st)
	}
	if !st.ManagedInstall {
		t.Fatalf("expected ManagedInstall=true for %q (managedDir=%q)", st.BinaryPath, mgr.ManagedDir())
	}
	if st.Version != "0.0.1-test" {
		t.Fatalf("expected version 0.0.1-test, got %q", st.Version)
	}
	if !st.AuthConfigured {
		t.Fatalf("expected AuthConfigured=true when AlmaProviders is non-empty")
	}
	if len(st.Missing) != 0 {
		t.Fatalf("expected no missing items, got %v", st.Missing)
	}

	// EnsureInstalled should return immediately without trying npm install.
	if err := mgr.EnsureInstalled(context.Background(), "", nil); err != nil {
		t.Fatalf("EnsureInstalled failed for existing managed pi: %v", err)
	}
}

func TestEnsureInstalledRespectsDisableAndCustomBinary(t *testing.T) {
	dataDir := t.TempDir()
	mgr := NewManager(dataDir)

	if err := mgr.EnsureInstalled(context.Background(), "/nonexistent/custom/pi-bin", nil); err == nil || !strings.Contains(err.Error(), "custom pi CLI path") {
		t.Fatalf("expected custom pi CLI path error, got: %v", err)
	}

	t.Setenv("ALMA_PI_AUTO_INSTALL", "0")
	// Only assert when pi isn't already installed globally in PATH.
	if _, _, err := resolvePiCommand(""); err != nil {
		err := mgr.EnsureInstalled(context.Background(), "", nil)
		if err == nil || !strings.Contains(err.Error(), "ALMA_PI_AUTO_INSTALL=0") {
			t.Fatalf("expected auto-install disabled error, got: %v", err)
		}
	}
}
