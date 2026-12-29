package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/bots"
	"github.com/yetone/alma/server-go/internal/genreg"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/threads"
	"github.com/yetone/alma/server-go/internal/threadshttp"
)

func writeFakePiCLI(t *testing.T, reply string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "fake-pi")
	script := `#!/usr/bin/env bash
set -euo pipefail
while IFS= read -r line; do
  if [[ "$line" == *'"type":"prompt"'* ]]; then
    printf '%s\n' '{"type":"response","command":"prompt","success":true}'
    printf '%s\n' '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":` + string(mustJSON(reply)) + `}}'
    printf '%s\n' '{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":` + string(mustJSON(reply)) + `}]}}'
    printf '%s\n' '{"type":"agent_end","messages":[]}'
  fi
done
`
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func mustJSON(s string) []byte {
	b, _ := json.Marshal(s)
	return b
}

func TestPiBotInSharedBotRoomAndDM(t *testing.T) {
	ctx := context.Background()
	db, dir := openBotsServerTestDB(t)
	t.Setenv("ALMA_USER_DATA_DIR", dir)

	var (
		mu       sync.Mutex
		events   []string
		dmDoneCh = make(chan string, 1)
	)

	s := &Server{cfg: Config{DataDir: dir}, db: db}
	ths := &threadshttp.Service{DB: func() *sql.DB { return db }}
	s.botThreads = ths
	s.Threads = threads.New(func() string { return "" }, "", nil, nil, nil)
	s.Threads.EnableControls(&threads.Controls{Gen: &genreg.Registry{}, DB: s.DB})
	s.Threads.LocalHub = func() bool { return true }
	s.Threads.UserSave = func(uctx context.Context, in *jsonx.Object, _ func(context.Context, string, any) error, _ func(string, string, string)) *jsonx.Object {
		tid, _ := in.Val("threadId").(string)
		msg, _ := in.Val("message").(string)
		md, _ := in.Val("metadata").(string)
		id := tid + "--u1"
		_, _ = db.ExecContext(uctx, `INSERT INTO chat_messages (id, thread_id, message, metadata, created_at, slot_id) VALUES (?, ?, ?, ?, '2026-12-28T00:00:00.000Z', ?)`, id, tid, msg, md, id)
		out := jsonx.NewObject()
		out.Set("ok", true)
		out.Set("id", id)
		return out
	}
	s.Threads.OnBroadcast = func(raw []byte) {
		var env struct {
			Type string `json:"type"`
			Data struct {
				ThreadID           string `json:"threadId"`
				AssistantMessageID string `json:"assistantMessageId"`
			} `json:"data"`
		}
		if json.Unmarshal(raw, &env) == nil {
			mu.Lock()
			events = append(events, env.Type)
			mu.Unlock()
			if env.Type == "generation_completed" {
				select {
				case dmDoneCh <- env.Data.AssistantMessageID:
				default:
				}
			}
		}
	}

	reg := bots.NewRegistry(func() *sql.DB { return db }, dir)
	orch := bots.NewOrchestrator(reg)
	host := &serverBotHost{s: s, ths: ths}
	orch.Attach(host)
	s.Bots = orch
	defer func() {
		if s.PiRuntime != nil {
			s.PiRuntime.Close()
		}
	}()

	if _, err := reg.EnsureDefaultBot(ctx, "th_main"); err != nil {
		t.Fatal(err)
	}

	fakePi := writeFakePiCLI(t, "Pi agent here, ready in the room!")
	piBot, err := reg.CreateBotFromTemplate(ctx, "pi-agent", bots.CreateBotInput{
		RuntimeConfig: map[string]any{
			"binary": fakePi,
			"cwd":    t.TempDir(),
		},
	})
	if err != nil {
		t.Fatalf("CreateBotFromTemplate(pi-agent): %v", err)
	}
	if piBot.Runtime != bots.RuntimePi {
		t.Fatalf("runtime = %q, want %q", piBot.Runtime, bots.RuntimePi)
	}

	// 1. Direct Bot DM test via handleBotRoomSend (same entry point as Web / Desktop / Mobile / Telegram).
	dmID := "th_pi_dm"
	if _, err := db.ExecContext(ctx, `INSERT INTO chat_threads (id, title, model, created_at, updated_at, metadata) VALUES (?, 'Pi DM', '', '2026-12-28T00:00:00Z', '2026-12-28T00:00:00Z', '{}')`, dmID); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.UpdateBot(ctx, piBot.ID, bots.UpdateBotInput{DmThreadID: &dmID}); err != nil {
		t.Fatal(err)
	}

	dmFrame := `{"type":"generate_response","data":{"threadId":"` + dmID + `","userMessage":{"role":"user","parts":[{"type":"text","text":"ping pi"}]}}}`
	if !s.handleBotRoomSend([]byte(dmFrame)) {
		t.Fatal("expected handleBotRoomSend to intercept pi Bot DM send")
	}

	select {
	case msgID := <-dmDoneCh:
		if msgID == "" {
			t.Fatal("expected non-empty assistantMessageId")
		}
		got := host.MessageText(ctx, msgID)
		if got != "Pi agent here, ready in the room!" {
			t.Fatalf("DM assistant message = %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for pi DM turn completion")
	}

	// 2. Bot Room lane turn test via host.StartBotTurn (same path as concurrent Bot Room!).
	roomLaneID := "th_room_pi_lane"
	if _, err := db.ExecContext(ctx, `INSERT INTO chat_threads (id, title, model, created_at, updated_at, metadata) VALUES (?, 'Room lane', '', '2026-12-28T00:00:00Z', '2026-12-28T00:00:00Z', '{}')`, roomLaneID); err != nil {
		t.Fatal(err)
	}

	if err := host.StartBotTurn(ctx, bots.StartBotTurnOpts{
		ThreadID:     roomLaneID,
		BotID:        piBot.ID,
		RoomThreadID: "th_room_1",
		Source:       "bot-room",
		UserText:     "@pi check status",
	}); err != nil {
		t.Fatalf("StartBotTurn for pi bot failed: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	var found string
	for time.Now().Before(deadline) {
		var raw string
		if db.QueryRowContext(ctx, `SELECT message FROM chat_messages WHERE thread_id = ? ORDER BY created_at DESC LIMIT 1`, roomLaneID).Scan(&raw) == nil && strings.Contains(raw, "Pi agent here") {
			found = raw
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if found == "" {
		t.Fatal("timed out waiting for pi Bot Room lane reply in chat_messages")
	}

	// 3. Provider key inheritance across all vendors: official Alma providers flow
	// into pi's env, while custom/local proxies (Imac, Ollama, custom base_url on
	// ANY vendor) and ACP/Alma-internal OAuth providers are strictly excluded.
	emptyAgentDir := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", emptyAgentDir)
	if _, err := db.ExecContext(ctx, `
		INSERT INTO providers (id, name, type, api_key, base_url, models, enabled, created_at, updated_at) VALUES
		('p_anth', 'Anthropic', 'anthropic', 'sk-ant-test', '', '[]', 1, '2026-12-28T00:00:00Z', '2026-12-28T00:00:00Z'),
		('p_anth_proxy', 'Anthropic Proxy', 'anthropic', 'bad-ant-proxy', 'https://relay.example.com', '[]', 1, '2026-12-28T00:00:05Z', '2026-12-28T00:00:05Z'),
		('p_imac', 'Imac', 'openai-compatible', 'ae15f15700000000dbb8', 'http://192.168.1.50:11434/v1', '[]', 1, '2026-12-28T00:00:05Z', '2026-12-28T00:00:05Z'),
		('p_ollama', 'Ollama', 'ollama', 'ollama', 'http://127.0.0.1:11434/v1', '[]', 1, '2026-12-28T00:00:05Z', '2026-12-28T00:00:05Z'),
		('p_acp', 'Codex CLI (ACP)', 'acp', 'acp-token', '', '[]', 1, '2026-12-28T00:00:05Z', '2026-12-28T00:00:05Z'),
		('p_csub', 'Claude Sub', 'claude-subscription', 'sub-token', '', '[]', 1, '2026-12-28T00:00:05Z', '2026-12-28T00:00:05Z'),
		('p_oa_custom', 'Custom Proxy', 'openai', 'proxy-key-bad', 'https://my-proxy.example.com/v1', '[]', 1, '2026-12-28T00:00:04Z', '2026-12-28T00:00:04Z'),
		('p_oa', 'OpenAI', 'openai', 'sk-oa-test', 'https://api.openai.com/v1', '[]', 1, '2026-12-28T00:00:00Z', '2026-12-28T00:00:00Z'),
		('p_gem_proxy', 'Gemini Proxy', 'google', 'bad-gem-proxy', 'https://gem-proxy.example.com', '[]', 1, '2026-12-28T00:00:05Z', '2026-12-28T00:00:05Z'),
		('p_gem', 'Gemini', 'google', 'AIza-test', '', '[]', 1, '2026-12-28T00:00:00Z', '2026-12-28T00:00:00Z'),
		('p_ds', 'DeepSeek', 'deepseek', 'sk-ds-test', '', '[]', 1, '2026-12-28T00:00:00Z', '2026-12-28T00:00:00Z'),
		('p_zai', 'ZAI', 'zai-coding-plan', 'sk-zai-test', '', '[]', 1, '2026-12-28T00:00:00Z', '2026-12-28T00:00:00Z'),
		('p_kimi', 'Kimi', 'kimi-coding-plan', 'sk-kimi-test', '', '[]', 1, '2026-12-28T00:00:00Z', '2026-12-28T00:00:00Z')`); err != nil {
		t.Fatalf("seed providers: %v", err)
	}
	piCfg := s.resolvePiConfig(ctx, piBot)
	if piCfg.Env["ANTHROPIC_API_KEY"] != "sk-ant-test" ||
		piCfg.Env["OPENAI_API_KEY"] != "sk-oa-test" ||
		piCfg.Env["GEMINI_API_KEY"] != "AIza-test" ||
		piCfg.Env["DEEPSEEK_API_KEY"] != "sk-ds-test" ||
		piCfg.Env["ZAI_API_KEY"] != "sk-zai-test" ||
		piCfg.Env["KIMI_API_KEY"] != "sk-kimi-test" {
		t.Fatalf("unexpected inherited provider env: %+v", piCfg.Env)
	}

	// 3a. Target-provider scoping + alias normalization: "gemini/gemini-2.5-pro"
	// resolves to provider="google", model="gemini-2.5-pro", injecting ONLY GEMINI_API_KEY.
	gemBot := *piBot
	gemBot.RuntimeConfig = map[string]any{"binary": fakePi, "model": "gemini/gemini-2.5-pro"}
	gemCfg := s.resolvePiConfig(ctx, &gemBot)
	if gemCfg.Provider != "google" || gemCfg.Model != "gemini-2.5-pro" ||
		gemCfg.Env["GEMINI_API_KEY"] != "AIza-test" || len(gemCfg.Env) != 1 {
		t.Fatalf("expected target-scoped google env only, got: %+v", gemCfg)
	}

	// 3b. Subscription OAuth priority + conflicting env stripping across vendors:
	// Claude Pro/Max ("anthropic"), OpenAI Codex ("openai-codex"), Google Gemini CLI, GitHub Copilot.
	oauthDir := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", oauthDir)
	authPath := filepath.Join(oauthDir, "auth.json")
	if err := os.WriteFile(authPath, []byte(`{
		"anthropic": {"type": "oauth", "access": "ant-tok"},
		"openai-codex": {"type": "oauth", "access": "codex-tok"},
		"google-gemini-cli": {"type": "oauth", "access": "gem-tok"},
		"github-copilot": {"type": "oauth", "access": "cop-tok"}
	}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// Default picks OAuth (anthropic first alphabetically), strips ANTHROPIC_API_KEY/BASE_URL, and injects no Alma keys.
	staleModel := "p_imac:gpt-5.4"
	piBotWithStale := *piBot
	piBotWithStale.Model = &staleModel
	antOAuthCfg := s.resolvePiConfig(ctx, &piBotWithStale)
	if antOAuthCfg.Provider != "anthropic" || antOAuthCfg.Model != "" || len(antOAuthCfg.Env) != 0 ||
		!strings.Contains(strings.Join(antOAuthCfg.UnsetEnv, ","), "ANTHROPIC_API_KEY") {
		t.Fatalf("expected Claude OAuth priority + ANTHROPIC_API_KEY unset, got: %+v", antOAuthCfg)
	}

	// Explicit alias "codex/gpt-5.3-codex" -> openai-codex OAuth + strips OPENAI_API_KEY.
	codexBot := *piBot
	codexBot.RuntimeConfig = map[string]any{"binary": fakePi, "model": "codex/gpt-5.3-codex"}
	codexCfg := s.resolvePiConfig(ctx, &codexBot)
	if codexCfg.Provider != "openai-codex" || codexCfg.Model != "gpt-5.3-codex" || len(codexCfg.Env) != 0 ||
		!strings.Contains(strings.Join(codexCfg.UnsetEnv, ","), "OPENAI_API_KEY") {
		t.Fatalf("expected Codex OAuth priority + OPENAI_API_KEY unset, got: %+v", codexCfg)
	}

	// Explicit "google-gemini-cli/gemini-2.5-pro" -> Google OAuth + strips GEMINI_API_KEY.
	gemOAuthBot := *piBot
	gemOAuthBot.RuntimeConfig = map[string]any{"binary": fakePi, "model": "google-gemini-cli/gemini-2.5-pro"}
	gemOAuthCfg := s.resolvePiConfig(ctx, &gemOAuthBot)
	if gemOAuthCfg.Provider != "google-gemini-cli" || len(gemOAuthCfg.Env) != 0 ||
		!strings.Contains(strings.Join(gemOAuthCfg.UnsetEnv, ","), "GEMINI_API_KEY") {
		t.Fatalf("expected Gemini OAuth priority + GEMINI_API_KEY unset, got: %+v", gemOAuthCfg)
	}

	// Explicit alias "copilot/gpt-4o" -> github-copilot OAuth + no Alma API keys leaked.
	copBot := *piBot
	copBot.RuntimeConfig = map[string]any{"binary": fakePi, "model": "copilot/gpt-4o"}
	copCfg := s.resolvePiConfig(ctx, &copBot)
	if copCfg.Provider != "github-copilot" || copCfg.Model != "gpt-4o" || len(copCfg.Env) != 0 {
		t.Fatalf("expected Copilot OAuth priority with no leaked env, got: %+v", copCfg)
	}

	// 4. Async `alma bot ask` background delegation to Pi Bot posts concise summary back to report thread.
	reportID := "th_ask_report"
	if _, err := db.ExecContext(ctx, `INSERT INTO chat_threads (id, title, model, created_at, updated_at, metadata) VALUES (?, 'Report Thread', '', '2026-12-28T00:00:00Z', '2026-12-28T00:00:00Z', '{}')`, reportID); err != nil {
		t.Fatal(err)
	}
	info, err := s.askBotDispatch(ctx, bots.AskBotRequest{
		Target:         piBot,
		Title:          "Fix build",
		Task:           "Run tests and summarize",
		CallerLabel:    "Alma",
		ReportThreadID: reportID,
	})
	if err != nil || info == nil || info.Status != "running" || info.ThreadID == "" {
		t.Fatalf("askBotDispatch(pi) failed: info=%+v err=%v", info, err)
	}

	deadline = time.Now().Add(5 * time.Second)
	var reportMsg string
	for time.Now().Before(deadline) {
		var raw string
		if db.QueryRowContext(ctx, `SELECT message FROM chat_messages WHERE thread_id = ? ORDER BY created_at DESC LIMIT 1`, reportID).Scan(&raw) == nil && strings.Contains(raw, "Fix build") && strings.Contains(raw, "Pi agent here") {
			reportMsg = raw
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if reportMsg == "" {
		t.Fatal("timed out waiting for askBotDispatch pi summary report in report thread")
	}

	// 5. Goal Blackboard DispatchTask routes Pi-owned tasks through PiRuntime.
	gInfo, err := host.DispatchTask(ctx, bots.DispatchGoalTaskInput{
		BotID:        piBot.ID,
		Title:        "Goal task",
		Task:         "Verify goal",
		RoomThreadID: "th_room_1",
		GoalTaskID:   "gt_1",
	})
	if err != nil || gInfo == nil || gInfo.Status != "running" || !strings.HasPrefix(gInfo.ID, "run_pi_") {
		t.Fatalf("DispatchTask(pi) failed: info=%+v err=%v", gInfo, err)
	}
}

