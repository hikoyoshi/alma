package piruntime

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUnwrapWindowsCmdShim(t *testing.T) {
	dir := t.TempDir()
	cliJS := filepath.Join(dir, "node_modules", "@mariozechner", "pi-coding-agent", "dist", "cli.js")
	if err := os.MkdirAll(filepath.Dir(cliJS), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cliJS, []byte("console.log('hi')"), 0o644); err != nil {
		t.Fatal(err)
	}
	shim := filepath.Join(dir, "pi.cmd")
	shimBody := `@ECHO off
GOTO start
:find_dp0
SET dp0=%~dp0
EXIT /b
:start
SETLOCAL
CALL :find_dp0
"%_prog%"  "%dp0%\node_modules\@mariozechner\pi-coding-agent\dist\cli.js" %*
`
	if err := os.WriteFile(shim, []byte(shimBody), 0o644); err != nil {
		t.Fatal(err)
	}

	nodeExe, script := unwrapWindowsCmdShim(shim)
	if nodeExe == "" || script != cliJS {
		t.Fatalf("expected unwrapped node + %q, got node=%q script=%q", cliJS, nodeExe, script)
	}
}
