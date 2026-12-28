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
}
