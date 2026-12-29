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

	// 3. Provider key inheritance: official Alma providers flow into pi's env,
	// while custom/local OpenAI-compatible proxies (like a LAN server) and ACP
	// providers are excluded so they never poison OPENAI_API_KEY with 401s.
	t.Setenv("HOME", t.TempDir()) // isolate from host ~/.pi/agent/auth.json
	if _, err := db.ExecContext(ctx, `
		INSERT INTO providers (id, name, type, api_key, base_url, models, enabled, created_at, updated_at) VALUES
		('p_anth', 'Anthropic', 'anthropic', 'sk-ant-test', '', '[]', 1, '2026-12-28T00:00:00Z', '2026-12-28T00:00:00Z'),
		('p_imac', 'Imac', 'openai-compatible', 'ae15f15700000000dbb8', 'http://192.168.1.50:11434/v1', '[]', 1, '2026-12-28T00:00:02Z', '2026-12-28T00:00:02Z'),
		('p_oa_custom', 'Custom Proxy', 'openai', 'proxy-key-bad', 'https://my-proxy.example.com/v1', '[]', 1, '2026-12-28T00:00:01Z', '2026-12-28T00:00:01Z'),
		('p_oa', 'OpenAI', 'openai', 'sk-oa-test', 'https://api.openai.com/v1', '[]', 1, '2026-12-28T00:00:00Z', '2026-12-28T00:00:00Z'),
		('p_gem', 'Gemini', 'google', 'AIza-test', '', '[]', 1, '2026-12-28T00:00:00Z', '2026-12-28T00:00:00Z')`); err != nil {
		t.Fatalf("seed providers: %v", err)
	}
	piCfg := s.resolvePiConfig(ctx, piBot)
	if piCfg.Env["ANTHROPIC_API_KEY"] != "sk-ant-test" ||
		piCfg.Env["OPENAI_API_KEY"] != "sk-oa-test" ||
		piCfg.Env["GEMINI_API_KEY"] != "AIza-test" {
		t.Fatalf("unexpected inherited provider env: %+v", piCfg.Env)
	}

	// 3b. When ~/.pi/agent/auth.json has subscription OAuth (e.g. openai-codex),
	// pi MUST pin the OAuth provider and NOT inject Alma API keys into env.
	oauthHome := t.TempDir()
	t.Setenv("HOME", oauthHome)
	authPath := filepath.Join(oauthHome, ".pi", "agent", "auth.json")
	if err := os.MkdirAll(filepath.Dir(authPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(authPath, []byte(`{"openai-codex":{"type":"oauth","access":"tok"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	staleModel := "p_imac:gpt-5.4"
	piBotWithStale := *piBot
	piBotWithStale.Model = &staleModel
	oauthCfg := s.resolvePiConfig(ctx, &piBotWithStale)
	if oauthCfg.Provider != "openai-codex" || oauthCfg.Model != "" || len(oauthCfg.Env) != 0 {
		t.Fatalf("expected OAuth priority with no leaked Alma env/model, got: %+v", oauthCfg)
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

