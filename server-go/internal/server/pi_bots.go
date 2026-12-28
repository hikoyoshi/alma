package server

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/bots"
	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/msgtree"
	"github.com/yetone/alma/server-go/internal/piruntime"
)

func (s *Server) piRuntime() *piruntime.Manager {
	if s.PiRuntime == nil {
		s.PiRuntime = piruntime.NewManager(s.cfg.DataDir)
	}
	return s.PiRuntime
}

func (s *Server) resolvePiConfig(ctx context.Context, bot *bots.BotProfile) piruntime.Config {
	cfg := piruntime.ParseConfig(bot.RuntimeConfig)
	// If the bot points to an Alma workspace and cwd wasn't explicitly set,
	// resolve that workspace's path on disk as pi's working directory.
	if cfg.Cwd == "" && bot.WorkspaceID != nil && strings.TrimSpace(*bot.WorkspaceID) != "" {
		if db := s.DB(); db != nil {
			var p string
			if db.QueryRowContext(ctx, `SELECT path FROM workspaces WHERE id = ?`, strings.TrimSpace(*bot.WorkspaceID)).Scan(&p) == nil && strings.TrimSpace(p) != "" {
				cfg.Cwd = strings.TrimSpace(p)
			}
		}
	}
	if cfg.Model == "" && bot.Model != nil && strings.TrimSpace(*bot.Model) != "" {
		m := strings.TrimSpace(*bot.Model)
		// Strip Alma's "providerId:modelId" prefix only if it's a UUID-like provider id.
		if _, rest, ok := strings.Cut(m, ":"); ok && rest != "" && !strings.Contains(m, "/") {
			cfg.Model = rest
		} else {
			cfg.Model = m
		}
	}
	return cfg
}

func (s *Server) piSystemAppend(bot *bots.BotProfile, ephemeralContext string) string {
	var sections []string
	if s.Bots != nil && bot != nil {
		if soul := strings.TrimSpace(s.Bots.Registry.ReadSoul(bot)); soul != "" {
			sections = append(sections, soul)
		}
	}
	if strings.TrimSpace(ephemeralContext) != "" {
		sections = append(sections, strings.TrimSpace(ephemeralContext))
	}
	return strings.Join(sections, "\n\n")
}

func buildPiAssistantMessage(uiID, thinking, text string, tools []piruntime.ToolCall) *jsonx.Object {
	parts := make([]any, 0, len(tools)+2)
	if strings.TrimSpace(thinking) != "" {
		r := jsonx.NewObject()
		r.Set("type", "reasoning")
		r.Set("text", thinking)
		parts = append(parts, r)
	}
	for _, tc := range tools {
		tp := jsonx.NewObject()
		tp.Set("type", "dynamic-tool")
		tp.Set("toolName", tc.Name)
		tp.Set("toolCallId", tc.ID)
		if tc.Args != nil {
			tp.Set("input", tc.Args)
		}
		if tc.Result != nil {
			if tc.IsError {
				tp.Set("state", "output-error")
				tp.Set("errorText", stringifyToolResult(tc.Result))
			} else {
				tp.Set("state", "output-available")
				tp.Set("output", tc.Result)
			}
		} else {
			tp.Set("state", "input-available")
		}
		parts = append(parts, tp)
	}
	if text != "" || len(parts) == 0 {
		t := jsonx.NewObject()
		t.Set("type", "text")
		t.Set("text", text)
		parts = append(parts, t)
	}
	msg := jsonx.NewObject()
	msg.Set("id", uiID)
	msg.Set("role", "assistant")
	msg.Set("parts", parts)
	return msg
}

func stringifyToolResult(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

func botAuthorJSON(author bots.BotAuthorMeta) *jsonx.Object {
	if author.BotID == "" && author.Name == "" {
		return nil
	}
	ba := jsonx.NewObject()
	ba.Set("botId", author.BotID)
	ba.Set("slug", author.Slug)
	ba.Set("name", author.Name)
	if author.Avatar != nil && *author.Avatar != "" {
		ba.Set("avatar", *author.Avatar)
	}
	ba.Set("color", author.Color)
	return ba
}

func (s *Server) notifyBotsEvent(typ string, data *jsonx.Object) {
	if s.Bots == nil {
		return
	}
	env := jsonx.NewObject()
	env.Set("type", typ)
	env.Set("data", data)
	s.Bots.ObserveThreadEvent(jsonx.Marshal(env))
}

// startPiBotRoomTurn executes a pi-runtime Bot's turn in its hidden room lane
// thread and delivers generation_completed / generation_stopped /
// generation_error back to the Bot Room orchestrator.
func (s *Server) startPiBotRoomTurn(ctx context.Context, bot *bots.BotProfile, opts bots.StartBotTurnOpts) error {
	mgr := s.piRuntime()
	if mgr.IsGenerating(opts.ThreadID) {
		return errors.New("thread " + opts.ThreadID + " is busy")
	}
	s.turnBots.set(opts.ThreadID, bot.ID, opts.RoomThreadID)

	cfg := s.resolvePiConfig(ctx, bot)
	sysAppend := s.piSystemAppend(bot, opts.EphemeralContext)
	prompt := strings.TrimSpace(opts.UserText)
	if prompt == "" {
		prompt = "Please review the latest room messages and reply concisely, or reply with exactly (no output) if nothing needs your input."
	}

	go func() {
		defer s.turnBots.clear(opts.ThreadID)

		turnCtx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()

		res, err := mgr.RunTurn(turnCtx, piruntime.TurnRequest{
			ThreadID:     opts.ThreadID,
			BotID:        bot.ID,
			Prompt:       prompt,
			SystemAppend: sysAppend,
			Config:       cfg,
		})

		if res.Stopped {
			ev := jsonx.NewObject()
			ev.Set("threadId", opts.ThreadID)
			s.notifyBotsEvent("generation_stopped", ev)
			return
		}
		if err != nil {
			log.Printf("[PiBot:%s] room lane %s error: %v", bot.Slug, opts.ThreadID, err)
			ev := jsonx.NewObject()
			ev.Set("threadId", opts.ThreadID)
			ev.Set("error", err.Error())
			s.notifyBotsEvent("generation_error", ev)
			return
		}

		rowID := s.insertPiAssistantMessage(context.Background(), opts.ThreadID, bot, opts.Source, res, false)
		ev := jsonx.NewObject()
		ev.Set("threadId", opts.ThreadID)
		ev.Set("assistantMessageId", rowID)
		ev.Set("model", "pi")
		s.notifyBotsEvent("generation_completed", ev)
	}()

	return nil
}

func (s *Server) insertPiAssistantMessage(ctx context.Context, threadID string, bot *bots.BotProfile, source string, res piruntime.TurnResult, broadcast bool) string {
	s.openDB()
	db := s.DB()
	if db == nil {
		return ""
	}
	uiID := dbrow.NewID()
	rowID := threadID + "--" + uiID
	msg := buildPiAssistantMessage(uiID, res.Thinking, res.Text, res.ToolCalls)
	md := jsonx.NewObject()
	md.Set("model", "pi")
	if source != "" {
		md.Set("source", source)
	}
	if s.Bots != nil && bot != nil {
		if ba := botAuthorJSON(s.Bots.Registry.AuthorOf(bot)); ba != nil {
			md.Set("botAuthor", ba)
		}
	}
	err := msgtree.Insert(ctx, db, msgtree.Request{
		ThreadID: threadID,
		Row: msgtree.Row{
			ID:       rowID,
			Message:  jsonx.MarshalString(msg),
			Metadata: jsonx.MarshalString(md),
			SlotID:   rowID,
		},
		AppendToActivePath: true,
		ParentFromPath:     true,
		KeepDepth:          true,
		Role:               "assistant",
	})
	if err != nil {
		log.Printf("[PiBot] insert assistant message on %s: %v", threadID, err)
		return ""
	}
	if broadcast && s.botThreads != nil && s.Threads != nil {
		if row := s.botThreads.TurnAssistantForBroadcast(ctx, rowID); row != nil {
			_ = s.Threads.Broadcast(ctx, "message_added", json.RawMessage(jsonx.Marshal(row)), nil)
		}
	}
	return rowID
}

// handlePiBotDMSend handles a direct message (from Desktop, Web, Mobile,
// Telegram, or Discord) to a Bot configured with runtime="pi".
func (s *Server) handlePiBotDMSend(ctx context.Context, bot *bots.BotProfile, threadID string, rawUserMessage, rawUserMeta json.RawMessage, fullFrame []byte) bool {
	if s.Threads == nil || s.Threads.UserSave == nil {
		return false
	}
	mgr := s.piRuntime()
	if mgr.IsGenerating(threadID) {
		mgr.Stop(threadID)
	}

	userMsgStr := string(rawUserMessage)
	if v, err := jsonx.Parse(rawUserMessage); err == nil {
		if uo, ok := jsonx.AsObject(v); ok && uo != nil {
			if id, _ := uo.Val("id").(string); id == "" {
				uo.Set("id", dbrow.NewID())
			}
			if role, _ := uo.Val("role").(string); role == "" {
				uo.Set("role", "user")
			}
			userMsgStr = jsonx.MarshalString(uo)
		}
	}

	in := jsonx.NewObject()
	in.Set("threadId", threadID)
	in.Set("message", userMsgStr)
	if len(rawUserMeta) > 0 && string(rawUserMeta) != "null" {
		in.Set("metadata", string(rawUserMeta))
	} else {
		in.Set("metadata", "{}")
	}
	in.Set("userParticipation", true)

	push := func(pctx context.Context, typ string, data any) error {
		return s.Threads.Broadcast(pctx, typ, json.RawMessage(jsonx.Marshal(data)), nil)
	}
	out := s.Threads.UserSave(ctx, in, push, nil)
	if out == nil || out.Val("ok") != true {
		log.Printf("[PiBot:%s] DM %s: UserSave failed", bot.Slug, threadID)
		return false
	}

	userText := idleMessageText(fullFrame)
	cfg := s.resolvePiConfig(ctx, bot)
	sysAppend := s.piSystemAppend(bot, "")

	go s.runPiBotDMTurn(bot, threadID, userText, sysAppend, cfg)
	return true
}

func (s *Server) runPiBotDMTurn(bot *bots.BotProfile, threadID, prompt, sysAppend string, cfg piruntime.Config) {
	ctx := context.Background()
	s.turnBots.set(threadID, bot.ID, "")
	defer s.turnBots.clear(threadID)

	genStart := jsonx.NewObject()
	genStart.Set("id", threadID)
	genStart.Set("isGenerating", true)
	if s.Bots != nil {
		if ba := botAuthorJSON(s.Bots.Registry.AuthorOf(bot)); ba != nil {
			genStart.Set("botAuthor", ba)
		}
	}
	_ = s.Threads.Broadcast(ctx, "thread_generating", json.RawMessage(jsonx.Marshal(genStart)), nil)

	// Insert initial assistant row so live deltas update in place across Desktop, Web, Mobile, and Telegram.
	rowID := s.insertPiAssistantMessage(ctx, threadID, bot, "", piruntime.TurnResult{}, true)
	uiID := strings.TrimPrefix(rowID, threadID+"--")

	var (
		mu          sync.Mutex
		textBuf     strings.Builder
		thinkingBuf strings.Builder
		tools       []piruntime.ToolCall
		toolIdx     = map[string]int{}
		lastFlush   time.Time
	)

	flush := func(force bool) {
		if rowID == "" {
			return
		}
		mu.Lock()
		now := time.Now()
		if !force && now.Sub(lastFlush) < 80*time.Millisecond {
			mu.Unlock()
			return
		}
		lastFlush = now
		msg := buildPiAssistantMessage(uiID, thinkingBuf.String(), textBuf.String(), append([]piruntime.ToolCall(nil), tools...))
		mu.Unlock()

		if db := s.DB(); db != nil {
			_, _ = db.ExecContext(ctx, `UPDATE "chat_messages" SET "message" = ? WHERE "id" = ?`, jsonx.MarshalString(msg), rowID)
		}
		if s.botThreads != nil && s.Threads != nil {
			if row := s.botThreads.TurnAssistantForBroadcast(ctx, rowID); row != nil {
				_ = s.Threads.Broadcast(ctx, "message_updated", json.RawMessage(jsonx.Marshal(row)), nil)
			}
		}
	}

	turnCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()

	res, err := s.piRuntime().RunTurn(turnCtx, piruntime.TurnRequest{
		ThreadID:     threadID,
		BotID:        bot.ID,
		Prompt:       prompt,
		SystemAppend: sysAppend,
		Config:       cfg,
		OnTextDelta: func(d string) {
			mu.Lock()
			textBuf.WriteString(d)
			mu.Unlock()
			flush(false)
		},
		OnThinkingDelta: func(d string) {
			mu.Lock()
			thinkingBuf.WriteString(d)
			mu.Unlock()
			flush(false)
		},
		OnToolStart: func(tc piruntime.ToolCall) {
			mu.Lock()
			toolIdx[tc.ID] = len(tools)
			tools = append(tools, tc)
			mu.Unlock()
			flush(true)
		},
		OnToolEnd: func(tc piruntime.ToolCall) {
			mu.Lock()
			if idx, ok := toolIdx[tc.ID]; ok {
				tools[idx] = tc
			} else {
				toolIdx[tc.ID] = len(tools)
				tools = append(tools, tc)
			}
			mu.Unlock()
			flush(true)
		},
	})

	if err != nil && !res.Stopped {
		errText := err.Error()
		mu.Lock()
		if textBuf.Len() == 0 {
			textBuf.WriteString("Pi Agent error: " + errText)
		}
		mu.Unlock()
		flush(true)
		ge := jsonx.NewObject()
		ge.Set("threadId", threadID)
		ge.Set("error", errText)
		_ = s.Threads.Broadcast(ctx, "generation_error", json.RawMessage(jsonx.Marshal(ge)), nil)
	} else {
		// Ensure settled final text is written even if pi emitted message_end without text_delta.
		mu.Lock()
		if textBuf.Len() == 0 && res.Text != "" {
			textBuf.WriteString(res.Text)
		}
		mu.Unlock()
		flush(true)
		if res.Stopped {
			gs := jsonx.NewObject()
			gs.Set("threadId", threadID)
			_ = s.Threads.Broadcast(ctx, "generation_stopped", json.RawMessage(jsonx.Marshal(gs)), nil)
		} else {
			gc := jsonx.NewObject()
			gc.Set("threadId", threadID)
			gc.Set("assistantMessageId", rowID)
			gc.Set("model", "pi")
			_ = s.Threads.Broadcast(ctx, "generation_completed", json.RawMessage(jsonx.Marshal(gc)), nil)
		}
	}

	genEnd := jsonx.NewObject()
	genEnd.Set("id", threadID)
	genEnd.Set("isGenerating", false)
	_ = s.Threads.Broadcast(ctx, "thread_generating", json.RawMessage(jsonx.Marshal(genEnd)), nil)
}
