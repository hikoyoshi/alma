// Package piruntime runs `pi --mode rpc` subprocesses as a first-class Bot
// Runtime inside Alma's unified Bot Rooms and Bot DMs — without herdr, PTYs,
// or separate Coding Agent pages, and fully compatible with Linux headless VPS
// deployments.
package piruntime

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Config holds the per-bot pi CLI configuration (stored in bots.runtime_config).
type Config struct {
	Binary   string            `json:"binary,omitempty"`   // default "pi"
	Cwd      string            `json:"cwd,omitempty"`      // working directory for pi
	Provider string            `json:"provider,omitempty"` // optional --provider override
	Model    string            `json:"model,omitempty"`    // optional --model override
	Thinking string            `json:"thinking,omitempty"` // optional --thinking override (off|minimal|low|medium|high|xhigh)
	Args     []string          `json:"args,omitempty"`     // extra CLI args passed to pi
	Env      map[string]string `json:"env,omitempty"`      // extra env vars (e.g. API keys inherited from Alma providers)
	UnsetEnv []string          `json:"unsetEnv,omitempty"` // env var names stripped before spawn (prevents shell API keys from hijacking OAuth)
}

// ParseConfig decodes a raw map or JSON object into Config.
func ParseConfig(raw map[string]any) Config {
	var cfg Config
	if len(raw) == 0 {
		return cfg
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(b, &cfg)
	cfg.Binary = strings.TrimSpace(cfg.Binary)
	cfg.Cwd = strings.TrimSpace(cfg.Cwd)
	cfg.Provider = strings.TrimSpace(cfg.Provider)
	cfg.Model = strings.TrimSpace(cfg.Model)
	cfg.Thinking = strings.TrimSpace(cfg.Thinking)
	return cfg
}

func (c Config) fingerprint(systemAppend string) string {
	b, _ := json.Marshal(struct {
		Config
		SystemAppend string
	}{c, systemAppend})
	return string(b)
}

// ToolCall records one tool execution observed during a pi turn.
type ToolCall struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Args    any    `json:"args,omitempty"`
	Result  any    `json:"result,omitempty"`
	IsError bool   `json:"isError,omitempty"`
}

// TurnRequest configures a single prompt turn executed against a pi session.
type TurnRequest struct {
	ThreadID        string
	BotID           string
	Prompt          string
	SystemAppend    string
	Config          Config
	OnTextDelta     func(delta string)
	OnThinkingDelta func(delta string)
	OnToolStart     func(tc ToolCall)
	OnToolEnd       func(tc ToolCall)
}

// TurnResult is the settled output of a completed or stopped pi turn.
type TurnResult struct {
	Text      string
	Thinking  string
	ToolCalls []ToolCall
	Stopped   bool
}

type procEvent struct {
	raw []byte
	err error
}

type piProc struct {
	cmd         *exec.Cmd
	stdin       io.WriteCloser
	events      chan procEvent
	done        chan struct{}
	fingerprint string
	lastUsed    time.Time
	writeMu     sync.Mutex
	closeOnce   sync.Once
}

func (p *piProc) sendJSON(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	_, err = p.stdin.Write(b)
	return err
}

func (p *piProc) alive() bool {
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

func (p *piProc) close() {
	p.closeOnce.Do(func() {
		_ = p.stdin.Close()
		select {
		case <-p.done:
			return
		case <-time.After(1500 * time.Millisecond):
		}
		if p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
		select {
		case <-p.done:
		case <-time.After(2 * time.Second):
		}
	})
}

type activeTurn struct {
	cancel context.CancelFunc
	proc   *piProc
	abort  func()
}

// Manager manages per-thread pi --mode rpc subprocesses and active turns.
type Manager struct {
	dataDir     string
	idleTimeout time.Duration

	mu     sync.Mutex
	procs  map[string]*piProc
	active map[string]*activeTurn
	closed bool
	stopCh chan struct{}
}

// NewManager creates a Manager storing pi session files under <dataDir>/pi-sessions.
func NewManager(dataDir string) *Manager {
	m := &Manager{
		dataDir:     dataDir,
		idleTimeout: 15 * time.Minute,
		procs:       map[string]*piProc{},
		active:      map[string]*activeTurn{},
		stopCh:      make(chan struct{}),
	}
	go m.reapLoop()
	return m
}

func (m *Manager) reapLoop() {
	t := time.NewTicker(2 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-m.stopCh:
			return
		case <-t.C:
			m.reapIdle()
		}
	}
}

func (m *Manager) reapIdle() {
	now := time.Now()
	var stale []*piProc
	m.mu.Lock()
	for tid, p := range m.procs {
		if _, busy := m.active[tid]; busy {
			continue
		}
		if !p.alive() || now.Sub(p.lastUsed) > m.idleTimeout {
			stale = append(stale, p)
			delete(m.procs, tid)
		}
	}
	m.mu.Unlock()
	for _, p := range stale {
		p.close()
	}
}

// Close shuts down every managed pi subprocess.
func (m *Manager) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	close(m.stopCh)
	var active []*activeTurn
	for _, a := range m.active {
		active = append(active, a)
	}
	var procs []*piProc
	for _, p := range m.procs {
		procs = append(procs, p)
	}
	m.active = map[string]*activeTurn{}
	m.procs = map[string]*piProc{}
	m.mu.Unlock()

	for _, a := range active {
		a.cancel()
	}
	for _, p := range procs {
		p.close()
	}
}

// IsGenerating reports whether threadID currently has a pi turn in flight.
func (m *Manager) IsGenerating(threadID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.active[threadID]
	return ok
}

// Stop aborts an in-flight pi turn on threadID, returning true if one was running.
func (m *Manager) Stop(threadID string) bool {
	m.mu.Lock()
	a := m.active[threadID]
	m.mu.Unlock()
	if a == nil {
		return false
	}
	a.abort()
	return true
}

func safeSessionName(threadID string) string {
	var b strings.Builder
	for _, r := range threadID {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "default"
	}
	return b.String()
}

func (m *Manager) sessionPath(threadID string) string {
	base := m.dataDir
	if base == "" {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "pi-sessions")
	_ = os.MkdirAll(dir, 0o755)
	return filepath.Join(dir, safeSessionName(threadID)+".jsonl")
}

func (m *Manager) getOrSpawn(threadID string, cfg Config, systemAppend string) (*piProc, error) {
	fp := cfg.fingerprint(systemAppend)
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, errors.New("pi runtime is closed")
	}
	if existing, ok := m.procs[threadID]; ok {
		if existing.alive() && existing.fingerprint == fp {
			existing.lastUsed = time.Now()
			m.mu.Unlock()
			return existing, nil
		}
		delete(m.procs, threadID)
		m.mu.Unlock()
		existing.close()
	} else {
		m.mu.Unlock()
	}

	p, err := m.spawn(threadID, cfg, systemAppend, fp)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		p.close()
		return nil, errors.New("pi runtime is closed")
	}
	m.procs[threadID] = p
	m.mu.Unlock()
	return p, nil
}

func (m *Manager) spawn(threadID string, cfg Config, systemAppend, fp string) (*piProc, error) {
	resolved, prefixArgs, err := m.resolveCommand(cfg.Binary)
	if err != nil {
		return nil, err
	}

	args := append(append([]string(nil), prefixArgs...), "--mode", "rpc", "--session", m.sessionPath(threadID))
	if cfg.Provider != "" {
		args = append(args, "--provider", cfg.Provider)
	}
	if cfg.Model != "" {
		args = append(args, "--model", cfg.Model)
	}
	if cfg.Thinking != "" {
		args = append(args, "--thinking", cfg.Thinking)
	}
	if strings.TrimSpace(systemAppend) != "" {
		args = append(args, "--append-system-prompt", systemAppend)
	}
	args = append(args, cfg.Args...)

	cmd := exec.Command(resolved, args...)
	if len(cfg.Env) > 0 || len(cfg.UnsetEnv) > 0 {
		unset := make(map[string]bool, len(cfg.UnsetEnv))
		for _, k := range cfg.UnsetEnv {
			if tk := strings.ToUpper(strings.TrimSpace(k)); tk != "" {
				unset[tk] = true
			}
		}
		base := os.Environ()
		present := make(map[string]bool, len(base))
		env := make([]string, 0, len(base)+len(cfg.Env))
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
		for k, v := range cfg.Env {
			if k == "" || v == "" {
				continue
			}
			uk := strings.ToUpper(k)
			if unset[uk] || present[uk] {
				continue
			}
			env = append(env, k+"="+v)
		}
		cmd.Env = env
	}
	if cfg.Cwd != "" {
		if st, err := os.Stat(cfg.Cwd); err == nil && st.IsDir() {
			cmd.Dir = cfg.Cwd
		} else {
			return nil, fmt.Errorf("pi working directory %q does not exist", cfg.Cwd)
		}
	} else if home, err := os.UserHomeDir(); err == nil && home != "" {
		cmd.Dir = home
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("pi stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("pi stdout pipe: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("pi stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("start pi (%s): %w", resolved, err)
	}

	p := &piProc{
		cmd:         cmd,
		stdin:       stdin,
		events:      make(chan procEvent, 256),
		done:        make(chan struct{}),
		fingerprint: fp,
		lastUsed:    time.Now(),
	}

	// Drain stderr to logs so the subprocess can never block on a full pipe.
	go func() {
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 0, 16*1024), 256*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line != "" {
				log.Printf("[PiRuntime:%s] stderr: %s", threadID, line)
			}
		}
	}()

	// Read stdout JSONL frames without 64KB line limits.
	go func() {
		defer close(p.done)
		defer close(p.events)
		br := bufio.NewReaderSize(stdout, 64*1024)
		for {
			line, rerr := br.ReadBytes('\n')
			trimmed := strings.TrimSpace(string(line))
			if trimmed != "" {
				p.events <- procEvent{raw: []byte(trimmed)}
			}
			if rerr != nil {
				if !errors.Is(rerr, io.EOF) {
					p.events <- procEvent{err: rerr}
				}
				break
			}
		}
		_ = cmd.Wait()
	}()

	return p, nil
}

// RunTurn sends a prompt to the thread's pi RPC session and streams back events
// until the agent finishes, errors, or is stopped.
func (m *Manager) RunTurn(ctx context.Context, req TurnRequest) (TurnResult, error) {
	if req.ThreadID == "" {
		return TurnResult{}, errors.New("threadId is required")
	}

	p, err := m.getOrSpawn(req.ThreadID, req.Config, req.SystemAppend)
	if err != nil {
		return TurnResult{}, err
	}

	turnCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var abortOnce sync.Once
	aborted := make(chan struct{})
	doAbort := func() {
		abortOnce.Do(func() {
			close(aborted)
			_ = p.sendJSON(map[string]any{"type": "abort"})
			// Give pi a brief moment to emit agent_end after abort before forcing cancel.
			go func() {
				select {
				case <-turnCtx.Done():
				case <-time.After(3 * time.Second):
					cancel()
				}
			}()
		})
	}

	m.mu.Lock()
	if _, busy := m.active[req.ThreadID]; busy {
		m.mu.Unlock()
		return TurnResult{}, fmt.Errorf("pi thread %s is busy", req.ThreadID)
	}
	m.active[req.ThreadID] = &activeTurn{cancel: cancel, proc: p, abort: doAbort}
	m.mu.Unlock()

	defer func() {
		m.mu.Lock()
		delete(m.active, req.ThreadID)
		if cur, ok := m.procs[req.ThreadID]; ok && cur == p {
			cur.lastUsed = time.Now()
		}
		m.mu.Unlock()
	}()

	// Drain any stale buffered events before issuing the new prompt.
drain:
	for {
		select {
		case _, ok := <-p.events:
			if !ok {
				// Process died before we sent the prompt; respawn once.
				p, err = m.getOrSpawn(req.ThreadID, req.Config, req.SystemAppend)
				if err != nil {
					return TurnResult{}, err
				}
				break drain
			}
		default:
			break drain
		}
	}

	if err := p.sendJSON(map[string]any{
		"type":    "prompt",
		"message": req.Prompt,
	}); err != nil {
		m.dropProc(req.ThreadID, p)
		return TurnResult{}, fmt.Errorf("send prompt to pi: %w", err)
	}

	var (
		textBuf     strings.Builder
		thinkingBuf strings.Builder
		finalText   string
		toolIndex   = map[string]int{}
		toolCalls   []ToolCall
		sawEvent    bool
	)

	isAborted := func() bool {
		select {
		case <-aborted:
			return true
		default:
			return false
		}
	}

	for {
		select {
		case <-turnCtx.Done():
			stopped := isAborted() || errors.Is(ctx.Err(), context.Canceled)
			if !stopped {
				_ = p.sendJSON(map[string]any{"type": "abort"})
			}
			// If we had to force-cancel before agent_end, drop the proc so the next turn starts clean.
			m.dropProc(req.ThreadID, p)
			return TurnResult{
				Text:      resolveResultText(textBuf.String(), finalText),
				Thinking:  thinkingBuf.String(),
				ToolCalls: toolCalls,
				Stopped:   stopped,
			}, turnCtx.Err()

		case ev, ok := <-p.events:
			if !ok {
				m.dropProc(req.ThreadID, p)
				out := TurnResult{
					Text:      resolveResultText(textBuf.String(), finalText),
					Thinking:  thinkingBuf.String(),
					ToolCalls: toolCalls,
					Stopped:   isAborted(),
				}
				if out.Stopped {
					return out, nil
				}
				if sawEvent && out.Text != "" {
					return out, nil
				}
				return out, errors.New("pi process exited unexpectedly")
			}
			if ev.err != nil {
				m.dropProc(req.ThreadID, p)
				return TurnResult{
					Text:      resolveResultText(textBuf.String(), finalText),
					Thinking:  thinkingBuf.String(),
					ToolCalls: toolCalls,
				}, fmt.Errorf("read pi output: %w", ev.err)
			}

			var msg map[string]any
			if err := json.Unmarshal(ev.raw, &msg); err != nil {
				continue
			}
			typ, _ := msg["type"].(string)
			sawEvent = true

			switch typ {
			case "response":
				if cmdName, _ := msg["command"].(string); cmdName == "prompt" {
					if okVal, has := msg["success"].(bool); has && !okVal {
						errMsg, _ := msg["error"].(string)
						if errMsg == "" {
							errMsg = "pi prompt rejected"
						}
						return TurnResult{
							Text:      resolveResultText(textBuf.String(), finalText),
							Thinking:  thinkingBuf.String(),
							ToolCalls: toolCalls,
						}, errors.New(errMsg)
					}
				}

			case "message_update":
				sub, _ := msg["assistantMessageEvent"].(map[string]any)
				if sub == nil {
					continue
				}
				st, _ := sub["type"].(string)
				switch st {
				case "text_delta":
					if d, _ := sub["delta"].(string); d != "" {
						textBuf.WriteString(d)
						if req.OnTextDelta != nil {
							req.OnTextDelta(d)
						}
					}
				case "thinking_delta":
					if d, _ := sub["delta"].(string); d != "" {
						thinkingBuf.WriteString(d)
						if req.OnThinkingDelta != nil {
							req.OnThinkingDelta(d)
						}
					}
				case "error":
					if errMsg := extractErrorReason(sub); errMsg != "" {
						return TurnResult{
							Text:      resolveResultText(textBuf.String(), finalText),
							Thinking:  thinkingBuf.String(),
							ToolCalls: toolCalls,
						}, errors.New(errMsg)
					}
				}

			case "tool_execution_start":
				id, _ := msg["toolCallId"].(string)
				name, _ := msg["toolName"].(string)
				tc := ToolCall{ID: id, Name: name, Args: msg["args"]}
				toolIndex[id] = len(toolCalls)
				toolCalls = append(toolCalls, tc)
				if req.OnToolStart != nil {
					req.OnToolStart(tc)
				}

			case "tool_execution_end":
				id, _ := msg["toolCallId"].(string)
				name, _ := msg["toolName"].(string)
				isErr, _ := msg["isError"].(bool)
				if idx, ok := toolIndex[id]; ok {
					toolCalls[idx].Result = msg["result"]
					toolCalls[idx].IsError = isErr
					if req.OnToolEnd != nil {
						req.OnToolEnd(toolCalls[idx])
					}
				} else {
					tc := ToolCall{ID: id, Name: name, Result: msg["result"], IsError: isErr}
					toolIndex[id] = len(toolCalls)
					toolCalls = append(toolCalls, tc)
					if req.OnToolEnd != nil {
						req.OnToolEnd(tc)
					}
				}

			case "message_end":
				if mobj, _ := msg["message"].(map[string]any); mobj != nil {
					if role, _ := mobj["role"].(string); role == "assistant" {
						if txt := extractAssistantText(mobj); txt != "" {
							finalText = txt
						}
						if errMsg, _ := mobj["errorMessage"].(string); errMsg != "" && !isAborted() {
							return TurnResult{
								Text:      resolveResultText(textBuf.String(), finalText),
								Thinking:  thinkingBuf.String(),
								ToolCalls: toolCalls,
							}, errors.New(errMsg)
						}
					}
				}

			case "agent_end":
				return TurnResult{
					Text:      resolveResultText(textBuf.String(), finalText),
					Thinking:  thinkingBuf.String(),
					ToolCalls: toolCalls,
					Stopped:   isAborted(),
				}, nil
			}
		}
	}
}

func (m *Manager) dropProc(threadID string, p *piProc) {
	m.mu.Lock()
	if cur, ok := m.procs[threadID]; ok && cur == p {
		delete(m.procs, threadID)
	}
	m.mu.Unlock()
	p.close()
}

func resolveResultText(streamed, final string) string {
	if strings.TrimSpace(streamed) != "" {
		return streamed
	}
	return final
}

func extractAssistantText(msg map[string]any) string {
	content, ok := msg["content"].([]any)
	if !ok {
		if s, ok := msg["content"].(string); ok {
			return s
		}
		return ""
	}
	var out strings.Builder
	for _, item := range content {
		blk, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if t, _ := blk["type"].(string); t == "text" {
			if txt, _ := blk["text"].(string); txt != "" {
				out.WriteString(txt)
			}
		}
	}
	return out.String()
}

func extractErrorReason(sub map[string]any) string {
	if s, _ := sub["error"].(string); s != "" {
		return s
	}
	if errObj, _ := sub["error"].(map[string]any); errObj != nil {
		if s, _ := errObj["errorMessage"].(string); s != "" {
			return s
		}
		if s, _ := errObj["message"].(string); s != "" {
			return s
		}
	}
	if s, _ := sub["reason"].(string); s != "" && s != "aborted" {
		return s
	}
	return ""
}
