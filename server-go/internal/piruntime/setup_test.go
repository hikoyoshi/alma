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

func TestReadPiAuthCredentialsAndUnsetEnv(t *testing.T) {
	agentDir := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", agentDir)

	authJSON := `{
		"anthropic": {"type": "oauth", "access": "ant-oauth-tok", "refresh": "ant-ref"},
		"openai-codex": {"type": "oauth", "access": "oa-oauth-tok"},
		"google": {"type": "api_key", "key": "AIza-saved"},
		"empty-provider": {},
		"broken-oauth": {"type": "oauth", "access": ""}
	}`
	if err := os.WriteFile(filepath.Join(agentDir, "auth.json"), []byte(authJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentDir, "settings.json"), []byte(`{"defaultProvider":"anthropic"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	creds := ReadPiAuthCredentials()
	if len(creds) != 3 {
		t.Fatalf("expected 3 valid auth entries, got %+v", creds)
	}
	oauth := ReadPiOAuthProviders()
	if len(oauth) != 2 || oauth[0] != "anthropic" || oauth[1] != "openai-codex" {
		t.Fatalf("expected [anthropic openai-codex] oauth providers, got %v", oauth)
	}
	if def := ReadPiDefaultProvider(); def != "anthropic" {
		t.Fatalf("expected defaultProvider=anthropic, got %q", def)
	}

	// Verify UnsetEnv actually removes conflicting host env vars from spawned pi subprocess.
	t.Setenv("ANTHROPIC_API_KEY", "host-stale-key")
	fakePi := filepath.Join(t.TempDir(), "env-echo-pi")
	script := `#!/usr/bin/env bash
set -euo pipefail
while IFS= read -r line; do
  if [[ "$line" == *'"type":"prompt"'* ]]; then
    val="${ANTHROPIC_API_KEY:-UNSET}"
    printf '%s\n' '{"type":"response","command":"prompt","success":true}'
    printf '{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"ANTHROPIC_API_KEY=%s"}]}}\n' "$val"
    printf '%s\n' '{"type":"agent_end","messages":[]}'
  fi
done
`
	if err := os.WriteFile(fakePi, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(t.TempDir())
	defer mgr.Close()
	res, err := mgr.RunTurn(context.Background(), TurnRequest{
		ThreadID: "th_unset_env",
		Prompt:   "check env",
		Config: Config{
			Binary:   fakePi,
			Cwd:      t.TempDir(),
			UnsetEnv: []string{"ANTHROPIC_API_KEY"},
		},
	})
	if err != nil {
		t.Fatalf("RunTurn failed: %v", err)
	}
	if res.Text != "ANTHROPIC_API_KEY=UNSET" {
		t.Fatalf("expected ANTHROPIC_API_KEY to be stripped, got %q", res.Text)
	}
}

func TestParseListModelsAndDefaults(t *testing.T) {
	sample := "\x1b[1mprovider       model              context  max-out  thinking  images\x1b[0m\n" +
		"--------------------------------------------------------------------\n" +
		"openai-codex   gpt-5.3-codex      272K     128K     yes       yes\n" +
		"openai-codex   gpt-5.2-codex      272K     128K     yes       yes\n" +
		"anthropic      claude-sonnet-4-5  200K     64K      yes       yes\n"
	opts := parseListModelsOutput(sample)
	if len(opts) != 3 {
		t.Fatalf("expected 3 parsed models, got %+v", opts)
	}
	if opts[0].ID != "openai-codex/gpt-5.3-codex" || opts[2].ID != "anthropic/claude-sonnet-4-5" {
		t.Fatalf("unexpected parsed model IDs: %+v", opts)
	}

	dir := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"defaultProvider":"openai-codex","defaultModel":"gpt-5.3-codex"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p, m := ReadPiDefaults()
	if p != "openai-codex" || m != "gpt-5.3-codex" {
		t.Fatalf("expected openai-codex/gpt-5.3-codex, got %q / %q", p, m)
	}
}
