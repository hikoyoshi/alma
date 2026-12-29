package piruntime

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// ModelOption represents one selectable provider/model pair reported by Pi CLI.
type ModelOption struct {
	ID       string `json:"id"`       // "provider/model"
	Provider string `json:"provider"` // e.g. "openai-codex", "anthropic", "google"
	Model    string `json:"model"`    // e.g. "gpt-5.3-codex", "claude-sonnet-4-5"
	Label    string `json:"label"`    // human-readable label for UI dropdowns
}

var ansiEscapeRE = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)

// ReadPiDefaults returns defaultProvider and defaultModel from ~/.pi/agent/settings.json.
func ReadPiDefaults() (provider, model string) {
	dir := piAgentDir()
	if dir == "" {
		return "", ""
	}
	raw, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return "", ""
	}
	var obj struct {
		DefaultProvider string `json:"defaultProvider"`
		DefaultModel    string `json:"defaultModel"`
	}
	if json.Unmarshal(raw, &obj) != nil {
		return "", ""
	}
	return strings.TrimSpace(obj.DefaultProvider), strings.TrimSpace(obj.DefaultModel)
}

// ReadPiDefaultProvider returns defaultProvider from ~/.pi/agent/settings.json if configured.
func ReadPiDefaultProvider() string {
	prov, _ := ReadPiDefaults()
	return prov
}

func makeModelOption(prov, mod string) ModelOption {
	prov = strings.TrimSpace(prov)
	mod = strings.TrimSpace(mod)
	id := mod
	if prov != "" && !strings.HasPrefix(mod, prov+"/") {
		id = prov + "/" + mod
	}
	lbl := id
	if prov != "" && mod != "" {
		lbl = mod + " (" + prov + ")"
	}
	return ModelOption{
		ID:       id,
		Provider: prov,
		Model:    mod,
		Label:    lbl,
	}
}

// parseListModelsOutput parses `pi --list-models` stdout table lines.
func parseListModelsOutput(stdout string) []ModelOption {
	clean := ansiEscapeRE.ReplaceAllString(stdout, "")
	lines := strings.Split(clean, "\n")
	seen := map[string]bool{}
	var out []ModelOption

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "-") || strings.HasPrefix(line, "=") || strings.HasPrefix(line, "─") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		// Skip header line ("provider  model  context  max-out  thinking  images")
		if strings.EqualFold(fields[0], "provider") && len(fields) >= 2 && strings.EqualFold(fields[1], "model") {
			continue
		}
		// Skip informational sentences (e.g. "No models available...", "Available models:")
		if strings.HasSuffix(fields[0], ":") || strings.EqualFold(fields[0], "no") || strings.EqualFold(fields[0], "available") || strings.EqualFold(fields[0], "warning:") || strings.EqualFold(fields[0], "error:") {
			continue
		}

		var prov, mod string
		if len(fields) >= 2 {
			prov = fields[0]
			mod = fields[1]
		} else if p, m, ok := strings.Cut(fields[0], "/"); ok && p != "" && m != "" {
			prov, mod = p, m
		} else {
			continue
		}
		if strings.ContainsAny(prov, "()[]{}") || strings.ContainsAny(mod, "()[]{}") {
			continue
		}
		opt := makeModelOption(prov, mod)
		if opt.ID == "" || seen[opt.ID] {
			continue
		}
		seen[opt.ID] = true
		out = append(out, opt)
	}
	return out
}

func readCustomModelsJSON() []ModelOption {
	dir := piAgentDir()
	if dir == "" {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, "models.json"))
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var doc struct {
		Providers map[string]struct {
			Models []struct {
				ID string `json:"id"`
			} `json:"models"`
		} `json:"providers"`
	}
	if json.Unmarshal(raw, &doc) != nil || len(doc.Providers) == 0 {
		return nil
	}
	provNames := make([]string, 0, len(doc.Providers))
	for p := range doc.Providers {
		provNames = append(provNames, p)
	}
	sort.Strings(provNames)
	var out []ModelOption
	for _, p := range provNames {
		for _, m := range doc.Providers[p].Models {
			if id := strings.TrimSpace(m.ID); id != "" {
				out = append(out, makeModelOption(p, id))
			}
		}
	}
	return out
}

func buildFilteredEnv(extra map[string]string, unsetList []string) []string {
	if len(extra) == 0 && len(unsetList) == 0 {
		return nil
	}
	unset := make(map[string]bool, len(unsetList))
	for _, k := range unsetList {
		if tk := strings.ToUpper(strings.TrimSpace(k)); tk != "" {
			unset[tk] = true
		}
	}
	base := os.Environ()
	present := make(map[string]bool, len(base))
	env := make([]string, 0, len(base)+len(extra))
	for _, kv := range base {
		k, v, ok := strings.Cut(kv, "=")
		if ok {
			uk := strings.ToUpper(k)
			if unset[uk] {
				continue
			}
			if strings.TrimSpace(v) != "" {
				present[uk] = true
			}
		}
		env = append(env, kv)
	}
	for k, v := range extra {
		if k == "" || v == "" {
			continue
		}
		uk := strings.ToUpper(k)
		if unset[uk] || present[uk] {
			continue
		}
		env = append(env, k+"="+v)
	}
	return env
}

// ListModels queries `pi --list-models` (stdout only) and merges defaults from
// ~/.pi/agent/settings.json and custom entries from ~/.pi/agent/models.json.
func (m *Manager) ListModels(ctx context.Context, customBinary string, extraEnv map[string]string, unsetEnv []string) []ModelOption {
	seen := map[string]bool{}
	var out []ModelOption
	add := func(opt ModelOption) {
		if opt.ID == "" || seen[opt.ID] {
			return
		}
		seen[opt.ID] = true
		out = append(out, opt)
	}

	defProv, defModel := ReadPiDefaults()
	if defModel != "" {
		add(makeModelOption(defProv, defModel))
	}

	if exe, prefix, err := m.resolveCommand(customBinary); err == nil {
		listCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		args := append(append([]string(nil), prefix...), "--list-models")
		cmd := exec.CommandContext(listCtx, exe, args...)
		if env := buildFilteredEnv(extraEnv, unsetEnv); env != nil {
			cmd.Env = env
		}
		// Use Output() (stdout only) so warnings printed to stderr never pollute the model list.
		if rawOut, err := cmd.Output(); err == nil {
			for _, opt := range parseListModelsOutput(string(rawOut)) {
				add(opt)
			}
		}
		cancel()
	}

	for _, opt := range readCustomModelsJSON() {
		add(opt)
	}
	return out
}
