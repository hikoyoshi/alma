package app

import (
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The Settings sidebar's grouping and its search of single settings
// (after T3Code's SettingsSidebarNav and settingsSearch): the sections sit
// under a few headings, and while the search box has text, the settings
// that match replace the section list. Each result is the setting's title
// over its section's name; choosing one opens the section and scrolls to
// the setting's card, which pulses (a2_anchor.go).

// settingsNavGroup is one run of sections in the sidebar, under a heading
// unless key is empty. A folded group sits under More (settingsNavFold).
type settingsNavGroup struct {
	key, fallback string
	ids           []string
	folded        bool
}

// settingsNavGroups organizes the Settings sidebar into 4 clear personal
// assistant sections with no buried "More" drawer. Legacy/dev tabs stay
// registered in settingsPages so deep links never break, while only these
// curated sections appear in the sidebar and search results.
var settingsNavGroups = []settingsNavGroup{
	{"settings.nav.assistant", "Assistant", []string{"general", "ui", "bots"}, false},
	{"settings.nav.aiTools", "AI & Capabilities", []string{"providers", "skills", "mcp", "memory", "cron", "whisper"}, false},
	{"settings.nav.connections", "Connections", []string{"channels", "websearch"}, false},
	{"settings.nav.system", "System", []string{"data", "network", "keybindings", "permissions", "about"}, false},
}

// settingsTabInNav reports whether id is shown in the streamlined Manty
// Settings sidebar and search index.
func settingsTabInNav(id string) bool {
	for _, g := range settingsNavGroups {
		for _, x := range g.ids {
			if x == id {
				return true
			}
		}
	}
	return false
}

// settingsTabFolded: the section is under More.
func settingsTabFolded(id string) bool {
	for _, g := range settingsNavGroups {
		if !g.folded {
			continue
		}
		for _, x := range g.ids {
			if x == id {
				return true
			}
		}
	}
	return false
}

// settingsFoldPref keeps More open or closed across windows and launches,
// as it was last clicked.
const settingsFoldPref = "alma:settings-nav-more-open"

// settingsTabByID finds a section by id.
func settingsTabByID(id string) (settingsTab, bool) {
	for _, t := range settingsTabs {
		if t.id == id {
			return t, true
		}
	}
	return settingsTab{}, false
}

// settingsNavList draws the grouped section list.
func (a *App) settingsNavList(c *ui.Context, p *theme.Palette) {
	list := ui.Column(c.Key("nav-list"))
	a.sw.glide.begin(p, mgRowRadius) // the sliding selection (mg_glide.go)
	list.Children(func() { a.settingsNavRows(c, p) })
	a.sw.glide.end(list)
}

func (a *App) settingsNavRows(c *ui.Context, p *theme.Palette) {
	if a.swClientOnly() { // six sections: nothing to group or fold
		for _, id := range gd1ClientTabs {
			if t, ok := settingsTabByID(id); ok {
				if id == "about" {
					ui.Box(c.Key("about-gap")).Height(sgStep10)
				}
				a.settingsNavRow(c, p, t)
			}
		}
		return
	}
	shownGroups := 0
	for gi, g := range settingsNavGroups {
		if !slices.ContainsFunc(g.ids, a.swTabShown) {
			continue // none of it here (a remote chat's Settings): no heading either
		}
		if g.key != "" {
			top := float32(sgStep16)
			if shownGroups == 0 {
				top = sgStep6
			}
			settingsNavHeadingAt(c.Key(gi), p, i18n.T(g.key, g.fallback), top)
		} else if shownGroups > 0 {
			ui.Box(c.Key(gi)).Height(sgStep10)
		}
		shownGroups++
		for _, id := range g.ids {
			if t, ok := settingsTabByID(id); ok && a.swTabShown(id) {
				a.settingsNavRow(c, p, t)
			}
		}
	}
	a.swMineRows(c, p) // rc_settings_pick.go
}

// settingsNavHeading is a crisp 11px uppercase muted section label,
// aligned with the nav rows' icons.
func settingsNavHeading(c *ui.Context, p *theme.Palette, label string) {
	settingsNavHeadingAt(c, p, label, sgStep16)
}

func settingsNavHeadingAt(c *ui.Context, p *theme.Palette, label string, top float32) {
	ui.Text(c, strings.ToUpper(label)).Padding(top, sgStep10+sgStep8, sgStep4, sgStep10+sgStep8).FontSize(11).LineHeight(1.35).FontWeight(600).
		LetterSpacing(0.05 * 11).TextColor(p.MutedForeground).TextAlign(ui.Start).MaxLines(1).Ellipsis("…")
}

// ---- search ----

// settingsHit is one searchable setting: its title, the section it is in,
// the card anchor it scrolls to (a2Card / a2Mark ids, or none), and for a
// provider the one to select.
type settingsHit struct {
	id, title, tab, anchor, provider string
	page                             bool // the section itself
	hay                              string
}

// settingsExtra are settings with their own anchor or line that the
// command palette's deep links (paletteDeep) do not name.
var settingsExtra = []struct {
	tab, anchor, key, fallback, keywords string
	goos                                 string // only on this OS, when set
}{
	{"general", "settings-general-profile", "settings.profile.section", "Assistant Profile", "profile photo avatar name manty bio 個人資料 照片 頭像 名稱 簡介 头像 名称", ""},
	{"general", "settings-general-vision-model", "settings.visionModel.title", "Vision Model", "image vision model", ""},
	{"general", "settings-general-translate-to", "settings.translateTo.title", "Translate To", "translate translation", ""},
	{"general", "settings-general-startup", "settings.startup.autoStart", "Launch at login", "startup boot autostart login", ""},
	{"general", "settings-general-daemon", "settings.daemon.title", "Background daemon", "daemon headless background service launchd systemd quit channels cron 后台 常驻 守护进程 退出 保持运行 バックグラウンド デーモン фоновая служба демон", ""},
	{"general", "settings-general-start-minimized", "settings.startup.startMinimized", "Start minimized", "startup minimized hidden", ""},
	{"general", "settings-general-window", "settings.window.minimizeToTray", "Minimize to tray", "window tray minimize", ""},
	{"general", "settings-general-close-to-tray", "settings.window.closeToTray", "Close to tray", "window tray close", ""},
	{"general", "settings-general-hide-dock-icon", "settings.window.hideDockIcon", "Hide Dock icon", "dock icon hide", "darwin"},
	{"general", "settings-general-dock-icon-with-windows", "settings.window.dockIconWithWindows", "Show in Dock while a window is open", "dock icon window open", "darwin"},
	{"general", "settings-general-hide-tray-icon", "settings.window.hideTrayIcon", "Hide tray icon", "tray menu bar icon hide", ""},
	{"general", "settings-general-tray-icon-style", "settings.trayIconStyle.title", "Tray icon style", "tray icon style monochrome silhouette portrait original 托盘 图标 样式 剪影 黑白 トレイ アイコン", "windows"},
	{"general", "settings-general-confirm-quit", "settings.window.confirmQuit", "Hold ⌘Q or press it twice to quit", "quit cmd q confirm", "darwin"},
	{"general", "settings-general-windows-shell", "settings.windowsShell.title", "Windows Shell", "shell bash powershell git", "windows"},
	{"general", "settings-general-chat-notifications", "herdr.notify.chat", "Notify when a chat finishes", "chat reply notification notifications desktop manty 對話 對話回覆 通知 提醒 对话 回复 完成 通知 チャット 返信 通知", ""},
	{"general", "settings-general-keep-awake", "settings.general.keepAwake", "Keep the computer awake while agents work", "keep awake sleep prevent caffeinate power laptop idle", ""},
	{"general", "settings-general-auto-resume-limit", "settings.general.autoResumeUsageLimit", "Resume after usage limits", "rate limit usage limit 429 snooze auto resume continue 限流 额度 延后 自动恢复 继续 上限 スヌーズ 再開", ""},
	{"general", "settings-general-notification-sound", "herdr.notify.sound", "Notification sound", "notification sound chime", ""},
	{"general", "settings-general-screen-context", "settings.generalUi.injectScreenContext", "Inject live screen context", "quick chat screen context ocr", "darwin"},
	{"general", "settings-general-ambient-mode", "settings.generalUi.ambientMode", "Start in ambient (click-through) mode", "quick chat ambient click-through", ""},
	{"general", "settings-general-title-follows", "settings.toolModel.titleFollows", "Update titles as the conversation moves on", "thread title follows conversation rename auto", ""},
	{"general", "settings-general-title-instructions", "settings.toolModel.titleInstructions", "Title instructions", "thread title naming prompt", ""},
	{"general", "settings-general-tool-thinking", "settings.toolModel.thinking", "Tool model thinking", "tool model thinking reasoning effort 工具模型 工具模型思考强度 思考 强度 推理 思考レベル", ""},
	{"general", "settings-general-logs", "settings.general.openLogFolder", "Open Log Folder", "logs log folder debug crash 日志 ログ", ""},
	{"about", "settings-about-update-schedule", "settings.about.schedule.title", "Check for updates", "update updates schedule daily time interval manual 更新 检查 每天 アップデート 毎日", ""},
	{"about", "settings-about-auto-restart", "settings.about.autoRestart", "Restart automatically after updating", "update restart relaunch automatic 更新 重启 自动 再起動", ""},
	{"about", "settings-about-auto-download", "settings.about.autoDownload", "Download updates automatically", "update download automatic 更新 下载 ダウンロード", ""},
	{"general", "settings-general-analytics", "settings.general.analytics.enable", "Enable anonymous analytics", "analytics telemetry privacy", ""},
	{"network", "settings-network-llm", "settings.network.llmTimeouts", "LLM Timeouts", "timeout stream idle llm tool model background 超时 工具模型 后台 タイムアウト", ""},
	{"network", "settings-network-remote-routes", "settings.network.remoteRoutes", "Remote computers", "remote computer route lan local network tailscale tailnet vpn easytier zerotier wireguard relay direct 虚拟局域网 远程 路线 中继 リモート", ""},
	{"ui", "settings-ui-haptics", "settings.ui.haptics", "Trackpad Haptics", "haptics trackpad feedback", "darwin"},
	{"ui", "settings-ui-haptics-style", "settings.ui.hapticsStyle", "Ratchet style", "haptics trackpad style", "darwin"},
	{"ui", "settings-ui-haptics-strength", "settings.ui.hapticsStrength", "Strength", "haptics trackpad strength", "darwin"},
	{"ui", "settings-ui-code-font", "settings.ui.codeFontFamily", "Code Font", "code font monospace mono inline block 代码字体 代码 等宽 コードフォント моноширинный", ""},
	{"ui", "settings-ui-font-size", "settings.ui.fontSize", "Font Size", "font size text", ""},
	{"ui", "settings-ui-chat-width", "settings.ui.chatWidth", "Chat Width", "chat width column max narrow wide centre center layout 聊天宽度 居中 收窄 布局", ""},
	{"ui", "settings-ui-reply-style", "settings.ui.replyStyle", "Reply Style", "reply style classic reading typography font size line height compact 回复排版 经典 阅读 字号 行距 紧凑", ""},
	{"ui", "settings-ui-strong-color", "settings.ui.strongColor", "Bold Text Color", "bold strong text color colour highlight emphasis 加粗 粗体 文字 颜色 强调", ""},
	{"ui", "settings-ui-large-corners", "settings.ui.largeWindowCorners", "Large Window Corners (26px)", "window corners radius rounded large 26 窗口 圆角 大圆角", "darwin"},
	{"ui", "settings-ui-reset-layout", "layout.reset", "Reset Layout", "layout reset width panel", ""},
	{"whisper", "settings-whisper-enabled", "settings.whisper.enableWhisper", "Enable Speech Input", "speech voice input microphone whisper", ""},
	{"whisper", "settings-whisper-language", "settings.whisper.language", "Recognition Language", "speech language whisper", ""},
	{"whisper", "settings-tts-auto-read", "settings.readAloud.autoReadReplies", "Auto-read chat replies", "read aloud tts speak replies", ""},
	{"whisper", "settings-tts-read-notifications", "settings.readAloud.readNotifications", "Read notifications aloud", "read aloud tts notifications", ""},
	{"bots", "settings-bots-roster", "settings.bots.heading", "Personal Bots", "personal bots soul persona dm template pi agent manty 个人 机器人 人格 私聊 模板 助理 ボット боты", ""},
	{"bots", "settings-bots-rooms", "settings.bots.roomsHeading", "Collaborative Bot Rooms", "bot rooms collaborative group goal board 协作 房间 群聊 目标看板 ルーム комнаты", ""},
}

// settingsDeepAnchors moves the command palette's deep links (paletteDeep,
// generated) from the old cards to the rows that now hold each setting.
var settingsDeepAnchors = map[string]string{
	"deep:chat.streaming":         "settings-chat-streaming",
	"deep:chat.tokenUsage":        "settings-chat-token-usage",
	"deep:chat.markdown":          "settings-chat-markdown",
	"deep:chat.singleDollarMath":  "settings-chat-single-dollar",
	"deep:chat.infographic":       "settings-chat-infographic",
	"deep:chat.autoSuggestions":   "settings-chat-suggestions",
	"deep:ui.density":             "settings-ui-density",
	"deep:ui.sidebarWidth":        "settings-ui-sidebar-width",
	"deep:ui.lineNumbers":         "settings-ui-line-numbers",
	"deep:ui.wordWrap":            "settings-ui-word-wrap",
	"deep:ui.minimap":             "settings-ui-minimap",
	"deep:ui.systemCaret":         "settings-ui-system-caret",
	"deep:ui.toolCardExpand":      "settings-chat-tool-calls",
	"deep:ui.persistTerminals":    "settings-ui-persist-terminal",
	"deep:ui.terminalCursorBlink": "settings-ui-cursor-blink",
	"deep:whisper.model":          "settings-whisper-model",
	"deep:tts.provider":           "settings-tts-provider",
}

// deepAnchor is it's anchor on the page as drawn now.
func deepAnchor(it paletteDeepItem) string {
	if a, ok := settingsDeepAnchors[it.id]; ok {
		return a
	}
	return it.anchor
}

// settingsIndex is every searchable setting, in the language in use:
// the sections, the cards and lines with anchors, the shortcuts and the
// providers the window has loaded.
func (a *App) settingsIndex() []settingsHit {
	var out []settingsHit
	add := func(h settingsHit, kw ...string) {
		if !settingsTabInNav(h.tab) || (!a.swTabShown(h.tab) && !a.swMineTab(h.tab)) || !a.swAnchorShown(h.tab, h.anchor) {
			return
		}
		pageName := ""
		if t, ok := settingsTabByID(h.tab); ok {
			pageName = t.name()
		}
		h.hay = strings.ToLower(h.title + " " + pageName + " " + strings.Join(kw, " "))
		out = append(out, h)
	}
	for _, t := range settingsTabs {
		add(settingsHit{id: "page:" + t.id, title: t.name(), tab: t.id, page: true}, t.id, settingsSearchKeywords[t.id])
	}
	for _, it := range paletteDeep {
		if it.id == "deep:general.codingAgent" {
			continue
		}
		add(settingsHit{id: it.id, title: i18n.T(it.labelKey, it.label), tab: it.tab, anchor: deepAnchor(it)}, it.keywords...)
	}
	for _, it := range settingsExtra {
		if it.goos != "" && it.goos != runtime.GOOS ||
			it.anchor == "settings-ui-large-corners" && !n1LargeCornersOffered() ||
			it.anchor == "settings-general-daemon" && !a.daemonRowShown() {
			continue
		}
		add(settingsHit{id: "extra:" + it.key, title: i18n.T(it.key, it.fallback), tab: it.tab, anchor: it.anchor}, it.keywords, it.fallback)
	}
	for _, k := range kbSConfigs {
		name, _ := k.name()
		add(settingsHit{id: "kb:" + k.id, title: name, tab: "keybindings"}, "shortcut keybinding", k.label)
	}
	// Each scheduled task by its name, so a search for it lands on its card
	// (beyond T3Code #35715, which finds the page). The list loads with the
	// first search, as it does when the page opens.
	cs := pageState[cronState](&a.sw, "cron")
	if !cs.asked && a.client != nil {
		cs.asked = true
		a.cronLoad(cs)
	}
	for _, j := range cs.jobs {
		if j.Name != "" {
			add(settingsHit{id: "cron:" + j.ID, title: j.Name, tab: "cron", anchor: "settings-cron-" + j.ID}, "scheduled task cron")
		}
	}
	for _, pr := range a.sw.providers {
		if pr.Name != "" {
			add(settingsHit{id: "provider:" + pr.ID, title: pr.Name, tab: "providers", provider: pr.ID}, pr.ID, pr.Type)
		}
	}
	return out
}

// settingsSearch is the index's hits for query: every term in the title,
// the section's name or the keywords; titles that start with the query
// come first, then titles that hold it, then the rest, in index order.
func (a *App) settingsSearch(query string) []settingsHit {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	terms := strings.Fields(q)
	var hits []settingsHit
	var rank []int
	seen := map[string]bool{}
next:
	for _, h := range a.settingsIndex() {
		for _, term := range terms {
			if !strings.Contains(h.hay, term) {
				continue next
			}
		}
		key := h.tab + "\x00" + h.title
		if seen[key] {
			continue
		}
		seen[key] = true
		title := strings.ToLower(h.title)
		r := 2
		switch {
		case strings.HasPrefix(title, q):
			r = 0
		case strings.Contains(title, q):
			r = 1
		}
		hits = append(hits, h)
		rank = append(rank, r)
	}
	idx := make([]int, len(hits))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(i, j int) bool { return rank[idx[i]] < rank[idx[j]] })
	out := make([]settingsHit, len(hits))
	for i, k := range idx {
		out[i] = hits[k]
	}
	return out
}

// settingsSearchState is the search box's: the keyboard's row, the query
// it was for, and requests to focus the box or bring the row into view.
type settingsSearchState struct {
	sel    int
	query  string
	focus  bool
	scroll bool
	hits   []settingsHit // this frame's results
}

// settingsSearchKeys is / and ⌘F: the search box takes the focus, on /
// only when no text field has it (it is typed there), on ⌘F from
// anywhere.
func (a *App) settingsSearchKeys(c *ui.Context) {
	if c.Shortcut(ui.Cmd, ui.KeyF) || (!c.TextFocused() && c.Shortcut(0, ui.KeySlash)) {
		a.sw.srch.focus = true
	}
}

// settingsJump opens a hit: its section, its card (scrolled to and
// pulsed), and for a provider that provider. The results stay, as macOS
// Settings keeps them (Discord: Ian): the hit opened is the row marked,
// another is one click away, and Esc or the box's × ends the search.
func (a *App) settingsJump(h settingsHit) {
	s := &a.sw
	if a.swMineTab(h.tab) {
		a.swSwitchTo(herdr.LocalHostID, h.tab, h.anchor) // rc_settings_pick.go
		return
	}
	s.tab, a.settingsTab = h.tab, h.tab
	a.settingsAnchor = h.anchor
	if h.provider != "" {
		st := pageState[provState](s, "providers")
		st.active, st.activeInit = h.provider, true
	}
	for i, x := range s.srch.hits {
		if x.id == h.id {
			s.srch.sel = i
		}
	}
	if s.win != nil {
		s.win.Invalidate()
	}
}

// settingsSearchInputKeys is the search box's Up, Down, Enter and Esc.
func (a *App) settingsSearchInputKeys(in ui.Element) {
	s := &a.sw
	in.OnTextKey(func(k ui.TextKey) bool {
		if k.Mods != 0 {
			return false
		}
		n := len(s.srch.hits)
		switch k.Key {
		case ui.KeyDown:
			if n > 0 {
				s.srch.sel = (s.srch.sel + 1) % n
				s.srch.scroll = true
			}
		case ui.KeyUp:
			if n > 0 {
				s.srch.sel = (s.srch.sel - 1 + n) % n
				s.srch.scroll = true
			}
		case ui.KeyEnter:
			if s.srch.sel < n {
				a.settingsJump(s.srch.hits[s.srch.sel])
			}
		case ui.KeyEscape:
			if s.search == "" {
				return false // the window's Esc closes it
			}
			s.search = ""
		default:
			return false
		}
		return true
	})
}

// settingsResults draws the hits in place of the section list.
func (a *App) settingsResults(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	s.loadProviders(a) // providers are searchable too
	if s.search != s.srch.query {
		s.srch.query, s.srch.sel = s.search, 0
	}
	s.srch.hits = a.settingsSearch(s.search)
	if s.srch.sel >= len(s.srch.hits) {
		s.srch.sel = 0
	}
	if len(s.srch.hits) == 0 {
		ui.Text(c, i18n.T("settings.noSettingsFound", "No settings found")).Padding(sgStep12, sgStep20).
			FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground).TextAlign(ui.Start)
		return
	}
	ui.Column(c).Padding(0, 0, sgStep6, 0).Children(func() {
		for i, h := range s.srch.hits {
			a.settingsResultRow(c.Key("hit-"+h.id), p, h, i == s.srch.sel)
		}
	})
	s.srch.scroll = false
}

func (a *App) settingsResultRow(c *ui.Context, p *theme.Palette, h settingsHit, sel bool) {
	s := &a.sw
	b := ui.ButtonBase(c).Padding(sgStep6, sgStep20).Gap(sgStep2).Column().AlignItems(ui.Stretch).Label(h.title)
	fg := p.SidebarForeground
	if sel || b.Hovered() {
		b.Background(p.SidebarAccent)
		fg = p.SidebarAccFg
	}
	b.Transition(colorFade(hoverDuration))
	if sel && s.srch.scroll {
		b.ScrollIntoView()
	}
	b.Children(func() {
		ui.Text(c, h.title).FontSize(textSm).FontWeight(500).LineHeight(1.25).LetterSpacing(-0.025 * textSm).
			TextColor(fg).TextAlign(ui.Start).MaxLines(2).Ellipsis("…")
		if !h.page {
			if t, ok := settingsTabByID(h.tab); ok {
				ui.Text(c, t.name()).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).
					TextAlign(ui.Start).MaxLines(1).Ellipsis("…")
			}
		}
	})
	if b.Clicked() {
		a.settingsJump(h)
	}
}
