package piruntime

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

var npmCmdTargetRe = regexp.MustCompile(`"%dp0%\\([^"]+\.(?:m?js|cjs))"`)

// resolvePiCommand locates the pi CLI executable (searching PATH plus common
// Windows/Unix npm, pnpm, yarn, and bun global bin directories) and on Windows
// unwraps npm/pnpm `.cmd` shims so `node <script.js>` is executed directly
// without cmd.exe mangling multiline --append-system-prompt arguments.
func resolvePiCommand(bin string) (exe string, prefixArgs []string, err error) {
	if strings.TrimSpace(bin) == "" {
		bin = "pi"
	}
	resolved, lookErr := exec.LookPath(bin)
	if lookErr != nil {
		if found := findPiInCommonDirs(bin); found != "" {
			resolved = found
			lookErr = nil
		}
	}
	if lookErr != nil {
		return "", nil, fmt.Errorf("pi CLI %q not found in PATH: install with `npm install -g @mariozechner/pi-coding-agent` (then restart Alma) or set the full pi path in Bot settings (%w)", bin, lookErr)
	}

	// Unwrap Windows npm/pnpm .cmd shims to invoke node directly so multiline
	// system prompts and JSON args are never corrupted by cmd.exe.
	if strings.EqualFold(filepath.Ext(resolved), ".cmd") || strings.EqualFold(filepath.Ext(resolved), ".bat") {
		if nodeExe, script := unwrapWindowsCmdShim(resolved); nodeExe != "" && script != "" {
			return nodeExe, []string{script}, nil
		}
	}
	return resolved, nil, nil
}

func findPiInCommonDirs(bin string) string {
	// Only probe standard global directories when the user didn't give an explicit path.
	if strings.ContainsAny(bin, `/\`) {
		return ""
	}
	var dirs []string
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "windows" {
		if appData := os.Getenv("APPDATA"); appData != "" {
			dirs = append(dirs, filepath.Join(appData, "npm"))
		}
		if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
			dirs = append(dirs, filepath.Join(localAppData, "pnpm"))
			dirs = append(dirs, filepath.Join(localAppData, "Volta", "bin"))
		}
		if home != "" {
			dirs = append(dirs,
				filepath.Join(home, "AppData", "Roaming", "npm"),
				filepath.Join(home, "AppData", "Local", "pnpm"),
				filepath.Join(home, ".bun", "bin"),
				filepath.Join(home, ".volta", "bin"),
			)
		}
		exts := []string{"", ".cmd", ".exe", ".bat"}
		if filepath.Ext(bin) != "" {
			exts = []string{""}
		}
		for _, dir := range dirs {
			for _, ext := range exts {
				cand := filepath.Join(dir, bin+ext)
				if st, err := os.Stat(cand); err == nil && !st.IsDir() {
					return cand
				}
			}
		}
		return ""
	}

	if home != "" {
		dirs = append(dirs,
			filepath.Join(home, ".npm-global", "bin"),
			filepath.Join(home, ".local", "share", "pnpm"),
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".bun", "bin"),
			filepath.Join(home, ".volta", "bin"),
		)
	}
	dirs = append(dirs, "/usr/local/bin", "/opt/homebrew/bin")
	for _, dir := range dirs {
		cand := filepath.Join(dir, bin)
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand
		}
	}
	return ""
}

func unwrapWindowsCmdShim(cmdPath string) (nodeExe, scriptPath string) {
	raw, err := os.ReadFile(cmdPath)
	if err != nil {
		return "", ""
	}
	m := npmCmdTargetRe.FindSubmatch(raw)
	if len(m) < 2 {
		return "", ""
	}
	rel := strings.ReplaceAll(string(m[1]), `\`, string(filepath.Separator))
	target := filepath.Join(filepath.Dir(cmdPath), rel)
	if st, err := os.Stat(target); err != nil || st.IsDir() {
		return "", ""
	}
	// Prefer sibling node.exe if npm bundled one, else node on PATH.
	if sib := filepath.Join(filepath.Dir(cmdPath), "node.exe"); fileExists(sib) {
		return sib, target
	}
	if node, err := exec.LookPath("node"); err == nil {
		return node, target
	}
	return "", ""
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
