package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/bots"
	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/msgtree"
	"github.com/yetone/alma/server-go/internal/piruntime"
	"github.com/yetone/alma/server-go/internal/router"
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
	// If the user wrote "provider/model" in Pi model (e.g. "openai-codex/gpt-5.3-codex"),
	// split out --provider explicitly so pi never falls back to an unrelated API-key provider.
	if cfg.Provider == "" && cfg.Model != "" {
		if prov, mod, ok := strings.Cut(cfg.Model, "/"); ok && strings.TrimSpace(prov) != "" && strings.TrimSpace(mod) != "" {
			cfg.Provider = strings.TrimSpace(prov)
			cfg.Model = strings.TrimSpace(mod)
		}
	}

	// Prioritize pi's native subscription OAuth (~/.pi/agent/auth.json) whenever configured.
	oauthProviders := piruntime.ReadPiAuthProviders()
	hasOAuth := func(prov string) bool {
		for _, p := range oauthProviders {
			if strings.EqualFold(p, prov) {
				return true
			}
		}
		return false
	}

	usingPiOAuth := false
	if len(oauthProviders) > 0 {
		if cfg.Provider == "" {
			defProv := piruntime.ReadPiDefaultProvider()
			if defProv != "" && hasOAuth(defProv) {
				usingPiOAuth = true
			} else if defProv == "" {
				// Pin the logged-in OAuth provider explicitly (e.g. openai-codex) so
				// stray OPENAI_API_KEY env vars can never hijack subscription auth.
				cfg.Provider = oauthProviders[0]
				usingPiOAuth = true
			}
		} else if hasOAuth(cfg.Provider) {
			usingPiOAuth = true
		}
	}

	// Only inherit official Alma API keys when pi is not using its own OAuth credentials.
	if !usingPiOAuth {
		if env := s.resolvePiProviderEnv(ctx, bot); len(env) > 0 {
			if cfg.Env == nil {
				cfg.Env = map[string]string{}
			}
			for k, v := range env {
				if cfg.Env[k] == "" {
					cfg.Env[k] = v
				}
			}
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

		if err := mgr.EnsureInstalled(turnCtx, cfg.Binary, nil); err != nil {
			log.Printf("[PiBot:%s] room lane %s install error: %v", bot.Slug, opts.ThreadID, err)
			ev := jsonx.NewObject()
			ev.Set("threadId", opts.ThreadID)
			ev.Set("error", err.Error())
			s.notifyBotsEvent("generation_error", ev)
			return
		}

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

	var installBanner bool
	installErr := s.piRuntime().EnsureInstalled(turnCtx, cfg.Binary, func(status string) {
		mu.Lock()
		installBanner = true
		textBuf.Reset()
		textBuf.WriteString(status)
		mu.Unlock()
		flush(true)
	})
	var res piruntime.TurnResult
	var err error
	if installErr != nil {
		err = installErr
	} else {
		if installBanner {
			mu.Lock()
			textBuf.Reset()
			installBanner = false
			mu.Unlock()
		}
		res, err = s.piRuntime().RunTurn(turnCtx, piruntime.TurnRequest{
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
	}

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

func isOfficialOrEmptyBaseURL(raw string, allowedDomains ...string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return false
	}
	for _, d := range allowedDomains {
		d = strings.ToLower(d)
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

func isPlaceholderAPIKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	if k == "" {
		return true
	}
	switch k {
	case "none", "dummy", "ollama", "lm-studio", "lmstudio", "local", "not-needed", "oauth", "empty", "test":
		return true
	}
	return false
}

// piInheritableProviderEnv maps an enabled Alma provider row to standard pi CLI
// env vars ONLY if it targets an official built-in endpoint. Local / custom
// OpenAI-compatible proxies (e.g. Ollama, LAN servers) and ACP CLI providers
// are excluded because pi's built-in openai/anthropic providers only talk to
// official endpoints and would fail with 401 on custom keys.
func piInheritableProviderEnv(typ, key, baseURL string) (map[string]string, bool) {
	key = strings.TrimSpace(key)
	baseURL = strings.TrimSpace(baseURL)
	if isPlaceholderAPIKey(key) {
		return nil, false
	}
	switch strings.ToLower(strings.TrimSpace(typ)) {
	case "anthropic":
		if !isOfficialOrEmptyBaseURL(baseURL, "anthropic.com") {
			return nil, false
		}
		return map[string]string{"ANTHROPIC_API_KEY": key}, true
	case "openai":
		if !isOfficialOrEmptyBaseURL(baseURL, "openai.com") {
			return nil, false
		}
		return map[string]string{"OPENAI_API_KEY": key}, true
	case "google", "gemini":
		if !isOfficialOrEmptyBaseURL(baseURL, "googleapis.com") {
			return nil, false
		}
		return map[string]string{"GEMINI_API_KEY": key, "GOOGLE_API_KEY": key}, true
	case "openrouter":
		if !isOfficialOrEmptyBaseURL(baseURL, "openrouter.ai") {
			return nil, false
		}
		return map[string]string{"OPENROUTER_API_KEY": key}, true
	case "deepseek":
		if !isOfficialOrEmptyBaseURL(baseURL, "deepseek.com") {
			return nil, false
		}
		return map[string]string{"DEEPSEEK_API_KEY": key}, true
	case "xai":
		if !isOfficialOrEmptyBaseURL(baseURL, "x.ai") {
			return nil, false
		}
		return map[string]string{"XAI_API_KEY": key}, true
	case "groq":
		if !isOfficialOrEmptyBaseURL(baseURL, "groq.com") {
			return nil, false
		}
		return map[string]string{"GROQ_API_KEY": key}, true
	case "mistral":
		if !isOfficialOrEmptyBaseURL(baseURL, "mistral.ai") {
			return nil, false
		}
		return map[string]string{"MISTRAL_API_KEY": key}, true
	default:
		// Exclude openai-compatible, custom, azure, acp, codex, claude-code, etc.
		return nil, false
	}
}

// resolvePiProviderEnv reads enabled official LLM providers from Alma's
// providers table and maps their API keys into the standard environment
// variables read by pi CLI, without leaking local/custom/ACP provider keys.
func (s *Server) resolvePiProviderEnv(ctx context.Context, bot *bots.BotProfile) map[string]string {
	db := s.DB()
	if db == nil {
		return nil
	}
	rows, err := db.QueryContext(ctx, `
		SELECT type, COALESCE(api_key, ''), COALESCE(base_url, '')
		FROM providers
		WHERE enabled = 1 AND api_key IS NOT NULL AND api_key != ''
		ORDER BY updated_at DESC`)
	if err != nil {
		return nil
	}
	defer rows.Close()

	env := map[string]string{}
	for rows.Next() {
		var typ, key, baseURL string
		if rows.Scan(&typ, &key, &baseURL) != nil {
			continue
		}
		mapped, ok := piInheritableProviderEnv(typ, key, baseURL)
		if !ok {
			continue
		}
		for k, v := range mapped {
			if env[k] == "" {
				env[k] = v
			}
		}
	}
	return env
}

type piBackgroundDispatch struct {
	Title          string
	Task           string
	CallerLabel    string
	SourceThreadID string
	RoomThreadID   string
	ReportThreadID string
	GoalTaskID     string
}

// dispatchPiBackgroundTask runs an async delegated task (`alma bot ask` or
// Goal Blackboard `alma room goal start`) on a pi-runtime bot in an isolated
// background thread, then reports the concise completion summary back to the
// Goal Blackboard or calling room/thread without leaking raw tool noise.
func (s *Server) dispatchPiBackgroundTask(ctx context.Context, bot *bots.BotProfile, in piBackgroundDispatch) (*bots.DispatchedRunInfo, error) {
	if bot == nil {
		return nil, errors.New("pi bot not found")
	}
	s.openDB()
	db := s.DB()
	runID := "run_pi_" + dbrow.NewID()
	bgThreadID := "th_pi_" + dbrow.NewID()
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = "Pi task (" + bot.Name + ")"
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if db != nil {
		meta := jsonx.NewObject()
		meta.Set("botId", bot.ID)
		meta.Set("backgroundTask", true)
		if in.RoomThreadID != "" {
			meta.Set("roomThreadId", in.RoomThreadID)
		}
		if in.GoalTaskID != "" {
			meta.Set("goalTaskId", in.GoalTaskID)
		}
		_, _ = db.ExecContext(ctx, `
			INSERT OR IGNORE INTO chat_threads (id, title, model, created_at, updated_at, metadata)
			VALUES (?, ?, 'pi', ?, ?, ?)`,
			bgThreadID, title, now, now, jsonx.MarshalString(meta))
	}

	cfg := s.resolvePiConfig(ctx, bot)
	sysAppend := s.piSystemAppend(bot, "You are executing a delegated background task. Complete the work thoroughly in your working directory, verify builds/tests when applicable, and reply with a crisp, concise summary (changes made, verification result, and any open issues).")
	prompt := strings.TrimSpace(in.Task)
	if in.CallerLabel != "" {
		prompt = fmt.Sprintf("[Delegated by %s — %s]\n\n%s", in.CallerLabel, title, prompt)
	}

	go func() {
		bgCtx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()

		mgr := s.piRuntime()
		var res piruntime.TurnResult
		var err error
		if installErr := mgr.EnsureInstalled(bgCtx, cfg.Binary, nil); installErr != nil {
			err = installErr
		} else {
			res, err = mgr.RunTurn(bgCtx, piruntime.TurnRequest{
				ThreadID:     bgThreadID,
				BotID:        bot.ID,
				Prompt:       prompt,
				SystemAppend: sysAppend,
				Config:       cfg,
			})
		}

		status := "completed"
		errText := ""
		summary := strings.TrimSpace(res.Text)
		if res.Stopped {
			status = "stopped"
			errText = "stopped"
		} else if err != nil {
			status = "failed"
			errText = err.Error()
		}

		// Save full transcript (including tool calls) inside the isolated background thread.
		if db != nil {
			s.insertPiAssistantMessage(bgCtx, bgThreadID, bot, "bot-bg-task", res, false)
		}

		// 1. Goal Blackboard task: notify orchestrator so the DAG updates and cascades.
		if in.GoalTaskID != "" && in.RoomThreadID != "" && s.Bots != nil {
			if summary == "" && errText != "" {
				summary = "Pi Agent failed: " + errText
			}
			s.Bots.OnBackgroundRunFinished(bgCtx, in.RoomThreadID, in.GoalTaskID, runID, bgThreadID, status, summary, errText)
			return
		}

		// 2. Direct `alma bot ask`: post only the concise summary back to the report/source thread.
		reportID := strings.TrimSpace(in.ReportThreadID)
		if reportID == "" {
			reportID = strings.TrimSpace(in.RoomThreadID)
		}
		if reportID == "" {
			reportID = strings.TrimSpace(in.SourceThreadID)
		}
		if reportID != "" && db != nil {
			reportText := summary
			if errText != "" {
				if reportText != "" {
					reportText += "\n\nError: " + errText
				} else {
					reportText = fmt.Sprintf("**%s** failed: %s", title, errText)
				}
			}
			if reportText == "" {
				reportText = fmt.Sprintf("**%s** completed.", title)
			}
			// Keep the report message lean (no raw tool logs) to protect caller context tokens.
			reportRes := piruntime.TurnResult{Text: fmt.Sprintf("**[%s]** %s", title, reportText)}
			s.insertPiAssistantMessage(bgCtx, reportID, bot, "bot-ask-report", reportRes, true)
		}
	}()

	return &bots.DispatchedRunInfo{
		ID:       runID,
		ThreadID: bgThreadID,
		Status:   "running",
		Raw: map[string]any{
			"id":       runID,
			"threadId": bgThreadID,
			"status":   "running",
			"runtime":  "pi",
		},
	}, nil
}

// registerPiRuntimeRoutes mounts preflight check and one-click install routes
// for Pi Agent CLI (@mariozechner/pi-coding-agent).
func (s *Server) registerPiRuntimeRoutes(r *router.Registry) {
	const group = "pi-runtime"

	r.Handle(http.MethodGet, "/api/pi-runtime/status", group, false, func(w http.ResponseWriter, req *http.Request, _ []byte, _ bool) error {
		bin := strings.TrimSpace(req.URL.Query().Get("binary"))
		st := s.piRuntime().CheckSetup(req.Context(), bin, s.enabledAlmaProviderNames(req.Context()))
		httpx.JSON(w, req, http.StatusOK, st)
		return nil
	})

	r.Handle(http.MethodPost, "/api/pi-runtime/install", group, true, func(w http.ResponseWriter, req *http.Request, body []byte, _ bool) error {
		var in struct {
			Binary string `json:"binary"`
		}
		_ = json.Unmarshal(body, &in)
		if err := s.piRuntime().InstallManaged(req.Context()); err != nil {
			httpx.Error(w, req, http.StatusBadRequest, err.Error())
			return nil
		}
		st := s.piRuntime().CheckSetup(req.Context(), strings.TrimSpace(in.Binary), s.enabledAlmaProviderNames(req.Context()))
		httpx.JSON(w, req, http.StatusOK, st)
		return nil
	})
}

// enabledAlmaProviderNames returns deduplicated names/types of enabled official
// Alma LLM providers whose API keys can be safely inherited by pi CLI.
func (s *Server) enabledAlmaProviderNames(ctx context.Context) []string {
	s.openDB()
	db := s.DB()
	if db == nil {
		return nil
	}
	rows, err := db.QueryContext(ctx, `
		SELECT COALESCE(NULLIF(TRIM(name), ''), type), type, COALESCE(api_key, ''), COALESCE(base_url, '')
		FROM providers
		WHERE enabled = 1 AND api_key IS NOT NULL AND TRIM(api_key) != ''
		ORDER BY updated_at DESC`)
	if err != nil {
		return nil
	}
	defer rows.Close()

	seen := map[string]bool{}
	var out []string
	for rows.Next() {
		var name, typ, key, baseURL string
		if rows.Scan(&name, &typ, &key, &baseURL) != nil {
			continue
		}
		if _, ok := piInheritableProviderEnv(typ, key, baseURL); !ok {
			continue
		}
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

// unused guard for sql.NullString if needed
var _ = sql.ErrNoRows

