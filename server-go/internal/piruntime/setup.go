package piruntime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const piNpmPackage = "@mariozechner/pi-coding-agent"

// SetupStatus describes the preflight health of the Pi Agent environment.
type SetupStatus struct {
	Installed        bool     `json:"installed"`
	BinaryPath       string   `json:"binaryPath,omitempty"`
	ManagedInstall   bool     `json:"managedInstall"`
	Version          string   `json:"version,omitempty"`
	NodeInstalled    bool     `json:"nodeInstalled"`
	NpmInstalled     bool     `json:"npmInstalled"`
	AuthConfigured   bool     `json:"authConfigured"`
	PiOAuthProviders []string `json:"piOAuthProviders,omitempty"`
	AlmaProviders    []string `json:"almaProviders,omitempty"`
	EnvProviders     []string `json:"envProviders,omitempty"`
	Missing          []string `json:"missing,omitempty"`
	Installing       bool     `json:"installing"`
	LastInstallError string   `json:"lastInstallError,omitempty"`
}

var (
	installMu        sync.Mutex
	installingFlag   bool
	lastInstallError string
)

// ManagedDir is where Alma installs its self-contained copy of @mariozechner/pi-coding-agent
// so users never hit global PATH or permission issues on Windows, macOS, or Linux VPS.
func (m *Manager) ManagedDir() string {
	base := m.dataDir
	if base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "pi-cli")
}

// resolveManagedPi checks Alma's own managed <dataDir>/pi-cli install.
func resolveManagedPi(dataDir string) (exe string, prefixArgs []string, binPath string) {
	if dataDir == "" {
		return "", nil, ""
	}
	root := filepath.Join(dataDir, "pi-cli")

	// 1. Check package.json "bin" directly and invoke with node (most reliable on Windows & Unix).
	pkgJSON := filepath.Join(root, "node_modules", "@mariozechner", "pi-coding-agent", "package.json")
	if raw, err := os.ReadFile(pkgJSON); err == nil {
		var pkg struct {
			Bin any `json:"bin"`
		}
		if json.Unmarshal(raw, &pkg) == nil {
			var rel string
			switch b := pkg.Bin.(type) {
			case string:
				rel = b
			case map[string]any:
				if v, ok := b["pi"].(string); ok {
					rel = v
				} else {
					for _, val := range b {
						if s, ok := val.(string); ok && s != "" {
							rel = s
							break
						}
					}
				}
			}
			if rel != "" {
				script := filepath.Join(filepath.Dir(pkgJSON), filepath.FromSlash(rel))
				if fileExists(script) {
					if node, err := exec.LookPath("node"); err == nil {
						return node, []string{script}, script
					}
				}
			}
		}
	}

	// 2. Fallback to node_modules/.bin/pi[.cmd].
	binName := "pi"
	if runtime.GOOS == "windows" {
		binName = "pi.cmd"
	}
	cand := filepath.Join(root, "node_modules", ".bin", binName)
	if fileExists(cand) {
		if runtime.GOOS == "windows" {
			if node, script := unwrapWindowsCmdShim(cand); node != "" && script != "" {
				return node, []string{script}, cand
			}
		}
		return cand, nil, cand
	}
	return "", nil, ""
}

func piAgentDir() string {
	if custom := strings.TrimSpace(os.Getenv("PI_CODING_AGENT_DIR")); custom != "" {
		return custom
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".pi", "agent")
}

// PiAuthCredential represents a validated credential entry in ~/.pi/agent/auth.json.
type PiAuthCredential struct {
	Provider string
	IsOAuth  bool
}

// ReadPiAuthCredentials inspects ~/.pi/agent/auth.json (or $PI_CODING_AGENT_DIR/auth.json)
// and returns every provider with a valid non-empty OAuth or API-key credential.
func ReadPiAuthCredentials() []PiAuthCredential {
	dir := piAgentDir()
	if dir == "" {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, "auth.json"))
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil {
		return nil
	}
	var out []PiAuthCredential
	for k, v := range obj {
		prov := strings.TrimSpace(k)
		if prov == "" || v == nil {
			continue
		}
		switch entry := v.(type) {
		case string:
			if strings.TrimSpace(entry) != "" {
				out = append(out, PiAuthCredential{Provider: prov, IsOAuth: false})
			}
		case map[string]any:
			if len(entry) == 0 {
				continue
			}
			typ, _ := entry["type"].(string)
			typ = strings.ToLower(strings.TrimSpace(typ))
			switch typ {
			case "oauth":
				access, _ := entry["access"].(string)
				refresh, _ := entry["refresh"].(string)
				if strings.TrimSpace(access) != "" || strings.TrimSpace(refresh) != "" {
					out = append(out, PiAuthCredential{Provider: prov, IsOAuth: true})
				}
			case "api_key":
				key, _ := entry["key"].(string)
				if strings.TrimSpace(key) != "" {
					out = append(out, PiAuthCredential{Provider: prov, IsOAuth: false})
				}
			default:
				// Accept any other non-empty token object (e.g. access/refresh/token/key).
				hasOAuth := false
				if s, _ := entry["access"].(string); strings.TrimSpace(s) != "" {
					hasOAuth = true
				}
				if s, _ := entry["refresh"].(string); strings.TrimSpace(s) != "" {
					hasOAuth = true
				}
				hasKey := false
				if s, _ := entry["key"].(string); strings.TrimSpace(s) != "" {
					hasKey = true
				}
				if s, _ := entry["apiKey"].(string); strings.TrimSpace(s) != "" {
					hasKey = true
				}
				if hasOAuth || hasKey {
					out = append(out, PiAuthCredential{Provider: prov, IsOAuth: hasOAuth})
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Provider < out[j].Provider })
	return out
}

// ReadPiAuthProviders inspects ~/.pi/agent/auth.json for all configured providers.
func ReadPiAuthProviders() []string {
	creds := ReadPiAuthCredentials()
	if len(creds) == 0 {
		return nil
	}
	out := make([]string, 0, len(creds))
	for _, c := range creds {
		out = append(out, c.Provider)
	}
	return out
}

// ReadPiOAuthProviders returns providers in ~/.pi/agent/auth.json authenticated via OAuth subscription.
func ReadPiOAuthProviders() []string {
	creds := ReadPiAuthCredentials()
	var out []string
	for _, c := range creds {
		if c.IsOAuth {
			out = append(out, c.Provider)
		}
	}
	return out
}

// ReadPiDefaultProvider returns defaultProvider from ~/.pi/agent/settings.json if configured.
func ReadPiDefaultProvider() string {
	dir := piAgentDir()
	if dir == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return ""
	}
	var obj struct {
		DefaultProvider string `json:"defaultProvider"`
	}
	if json.Unmarshal(raw, &obj) != nil {
		return ""
	}
	return strings.TrimSpace(obj.DefaultProvider)
}

func detectEnvProviders() []string {
	mapping := []struct{ env, name string }{
		{"ANTHROPIC_API_KEY", "anthropic"},
		{"OPENAI_API_KEY", "openai"},
		{"GEMINI_API_KEY", "gemini"},
		{"GOOGLE_API_KEY", "google"},
		{"OPENROUTER_API_KEY", "openrouter"},
		{"DEEPSEEK_API_KEY", "deepseek"},
		{"XAI_API_KEY", "xai"},
		{"GROQ_API_KEY", "groq"},
		{"MISTRAL_API_KEY", "mistral"},
		{"ZAI_API_KEY", "zai"},
		{"KIMI_API_KEY", "kimi-coding"},
		{"MOONSHOT_API_KEY", "moonshot"},
		{"OPENCODE_API_KEY", "opencode-go"},
	}
	var out []string
	for _, it := range mapping {
		if strings.TrimSpace(os.Getenv(it.env)) != "" {
			out = append(out, it.name)
		}
	}
	return out
}

// CheckSetup inspects whether Node/npm, pi CLI, and model credentials are ready.
func (m *Manager) CheckSetup(ctx context.Context, customBinary string, almaProviders []string) SetupStatus {
	st := SetupStatus{
		AlmaProviders:    almaProviders,
		PiOAuthProviders: ReadPiAuthProviders(),
		EnvProviders:     detectEnvProviders(),
	}
	_, nodeErr := exec.LookPath("node")
	st.NodeInstalled = nodeErr == nil
	_, npmErr := exec.LookPath("npm")
	st.NpmInstalled = npmErr == nil

	if exe, prefix, err := m.resolveCommand(customBinary); err == nil {
		st.Installed = true
		if len(prefix) > 0 {
			st.BinaryPath = prefix[0]
		} else {
			st.BinaryPath = exe
		}
		st.ManagedInstall = strings.HasPrefix(st.BinaryPath, m.ManagedDir())
		vCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		vArgs := append(append([]string(nil), prefix...), "--version")
		if out, err := exec.CommandContext(vCtx, exe, vArgs...).Output(); err == nil {
			st.Version = strings.TrimSpace(string(out))
		}
		cancel()
	}

	st.AuthConfigured = len(st.PiOAuthProviders) > 0 || len(st.AlmaProviders) > 0 || len(st.EnvProviders) > 0

	if !st.NodeInstalled || !st.NpmInstalled {
		st.Missing = append(st.Missing, "node_npm")
	}
	if !st.Installed {
		st.Missing = append(st.Missing, "pi_cli")
	}
	if !st.AuthConfigured {
		st.Missing = append(st.Missing, "auth")
	}

	installMu.Lock()
	st.Installing = installingFlag
	st.LastInstallError = lastInstallError
	installMu.Unlock()
	return st
}

// InstallManaged installs @mariozechner/pi-coding-agent into Alma's managed <dataDir>/pi-cli
// directory using npm (no global PATH or sudo permissions needed).
func (m *Manager) InstallManaged(ctx context.Context) error {
	installMu.Lock()
	if installingFlag {
		installMu.Unlock()
		return errors.New("pi CLI installation is already in progress")
	}
	installingFlag = true
	lastInstallError = ""
	installMu.Unlock()

	defer func() {
		installMu.Lock()
		installingFlag = false
		installMu.Unlock()
	}()

	npmBin, err := exec.LookPath("npm")
	if err != nil {
		msg := "npm not found in PATH — please install Node.js 20+ first"
		setLastInstallError(msg)
		return errors.New(msg)
	}
	dir := m.ManagedDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		setLastInstallError(err.Error())
		return err
	}
	// Ensure a minimal package.json exists so npm --prefix stays cleanly scoped to dir.
	pkgFile := filepath.Join(dir, "package.json")
	if !fileExists(pkgFile) {
		_ = os.WriteFile(pkgFile, []byte(`{"name":"alma-pi-cli","private":true}`+"\n"), 0o644)
	}

	installCtx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(installCtx, npmBin, "install", "--no-audit", "--no-fund", "--prefix", dir, piNpmPackage)
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		tail := strings.TrimSpace(out.String())
		if len(tail) > 500 {
			tail = tail[len(tail)-500:]
		}
		msg := fmt.Sprintf("npm install %s failed: %v", piNpmPackage, err)
		if tail != "" {
			msg += "\n" + tail
		}
		setLastInstallError(msg)
		return errors.New(msg)
	}
	if exe, _, _ := resolveManagedPi(m.dataDir); exe == "" {
		msg := "npm install completed, but pi CLI binary was not found in " + dir
		setLastInstallError(msg)
		return errors.New(msg)
	}
	return nil
}

// EnsureInstalled returns immediately if pi is already available; otherwise,
// unless ALMA_PI_AUTO_INSTALL=0 or a custom binary path was specified, installs
// @mariozechner/pi-coding-agent into Alma's managed directory automatically.
func (m *Manager) EnsureInstalled(ctx context.Context, customBinary string, onProgress func(msg string)) error {
	if _, _, err := m.resolveCommand(customBinary); err == nil {
		return nil
	}
	if strings.TrimSpace(customBinary) != "" && strings.TrimSpace(customBinary) != "pi" {
		return fmt.Errorf("custom pi CLI path %q not found", customBinary)
	}
	if strings.TrimSpace(os.Getenv("ALMA_PI_AUTO_INSTALL")) == "0" {
		return errors.New("pi CLI is not installed (auto-install disabled via ALMA_PI_AUTO_INSTALL=0)")
	}
	if onProgress != nil {
		onProgress("偵測到尚未安裝 Pi Agent CLI，正在自動安裝 @mariozechner/pi-coding-agent（僅首次需要，約 15–30 秒）…")
	}
	return m.InstallManaged(ctx)
}

func (m *Manager) resolveCommand(bin string) (exe string, prefixArgs []string, err error) {
	if exe, prefix, err := resolvePiCommand(bin); err == nil {
		return exe, prefix, nil
	}
	if strings.TrimSpace(bin) == "" || strings.TrimSpace(bin) == "pi" {
		if exe, prefix, _ := resolveManagedPi(m.dataDir); exe != "" {
			return exe, prefix, nil
		}
	}
	return resolvePiCommand(bin)
}

func setLastInstallError(msg string) {
	installMu.Lock()
	lastInstallError = msg
	installMu.Unlock()
}
