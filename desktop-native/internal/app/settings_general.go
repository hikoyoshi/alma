package app

import (
	"context"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// GeneralSettings, regrouped after T3Code's settings: a few titled groups
// of rows (title left, control right) and an Advanced fold, closed by
// default, for what is seldom changed.

// translateTargets is TRANSLATE_TARGETS, each named in itself.
var translateTargets = []selOpt{
	{"zh-CN", "简体中文"}, {"zh-TW", "繁體中文"}, {"en", "English"}, {"ja", "日本語"},
	{"ko", "한국어"}, {"fr", "Français"}, {"de", "Deutsch"}, {"es", "Español"},
}

// uiLanguageSystem is the Language row's value for following the system
// language; general.language stores "" for it.
const uiLanguageSystem = "system"

// uiLanguages is getSupportedLanguages().
var uiLanguages = []selOpt{{"en", "English"}, {"zh", "简体中文"}, {"zh-TW", "繁體中文"}, {"ja", "日本語"}, {"ru", "Русский"}, {"ko", "한국어"}, {"vi", "Tiếng Việt"}, {"tr", "Türkçe"}}

// uiLanguageStored maps the Language row's value to general.language:
// System is stored as "" (no explicit language).
func uiLanguageStored(v string) string {
	if v == uiLanguageSystem {
		return ""
	}
	return v
}

// uiLanguageValue is the Language row's value: System when this computer's
// general.language names no language (unset, "", "auto" or "system"), else
// the option its tag reads ("zh-CN" is 简体中文). On a remote computer's settings page it is this
// computer's, as the words are.
func (a *App) uiLanguageValue() string {
	var g map[string]any
	if a.rcRemote() {
		if t := a.rcRoot().localTree(); t != nil {
			g, _ = t["general"].(map[string]any)
		}
	} else if a.sw.local != nil {
		g, _ = a.sw.local["general"].(map[string]any)
	} else if t := a.localTree(); t != nil {
		g, _ = t["general"].(map[string]any)
	}
	v, _ := g["language"].(string)
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "auto", "system":
		return uiLanguageSystem
	}
	return i18n.CatalogOf(v)
}

// generalAdvancedAnchors are the rows inside General's Advanced fold; a
// search jump to one opens the fold.
var generalAdvancedAnchors = map[string]bool{
	"settings-general-start-minimized":       true,
	"settings-general-hide-dock-icon":        true,
	"settings-general-dock-icon-with-windows": true,
	"settings-general-hide-tray-icon":        true,
	"settings-general-tray-icon-style":       true,
	"settings-general-windows-shell":         true,
	"settings-general-screen-context":        true,
	"settings-general-ambient-mode":          true,
	"settings-general-title-follows":         true,
	"settings-general-title-instructions":    true,
	"settings-general-auto-resume-limit":     true,
	"settings-general-app-icon":              true,
	"settings-general-analytics":             true,
	"settings-general-logs":                  true,
}

// mantyProfileState holds the editable draft for the Assistant Profile card
// at the top of Settings → General.
type mantyProfileState struct {
	syncedID   string
	baseName   string
	baseDesc   string
	baseAvatar string
	baseColor  string

	name       string
	desc       string
	avatar     string
	color      string
	pickerOpen bool
	picker     botAvatarPickerState
	saving     bool
	savedMsg   string
	errMsg     string
}

func mantyDisplayDefaultName(raw string) string {
	n := strings.TrimSpace(raw)
	if n == "" || strings.EqualFold(n, "Alma") {
		return "Manty"
	}
	return n
}

func (st *mantyProfileState) dirty() bool {
	return st.name != st.baseName ||
		st.desc != st.baseDesc ||
		st.avatar != st.baseAvatar ||
		st.color != st.baseColor
}

func (st *mantyProfileState) syncFrom(bot *api.BotProfile) {
	name := mantyDisplayDefaultName(bot.Name)
	avatar := "f:pebble:calm"
	if bot.Avatar != nil && strings.TrimSpace(*bot.Avatar) != "" {
		avatar = strings.TrimSpace(*bot.Avatar)
	}
	color := strings.TrimSpace(bot.Color)
	if color == "" {
		color = botAvatarDefaultColor
	}
	desc := bot.Description
	if st.syncedID == bot.ID {
		// Re-sync automatically if the bot changed elsewhere and the user has
		// no unsaved local edits in this card.
		if !st.dirty() && (name != st.baseName || desc != st.baseDesc || avatar != st.baseAvatar || color != st.baseColor) {
			st.baseName, st.baseDesc, st.baseAvatar, st.baseColor = name, desc, avatar, color
			st.name, st.desc, st.avatar, st.color = name, desc, avatar, color
			st.picker.syncedFor = ""
		}
		return
	}
	st.syncedID = bot.ID
	st.baseName, st.baseDesc, st.baseAvatar, st.baseColor = name, desc, avatar, color
	st.name, st.desc, st.avatar, st.color = name, desc, avatar, color
	st.picker.syncedFor = ""
}

// mantyProfileCard is the editable Assistant Profile card at the top of
// Settings → General so users can change Manty's photo, avatar, name, and bio
// at any time.
func (a *App) mantyProfileCard(c *ui.Context, p *theme.Palette) {
	T := i18n.T
	st := pageState[mantyProfileState](&a.sw, "manty-profile")
	if !a.bots.loaded && !a.bots.loading && a.client != nil {
		a.botsRefresh()
	}
	bot := a.botDefault()
	sgSection(c.Key("profile-sec"), p, T("settings.profile.section", "Assistant Profile"), func() {
		a2Card("settings-general-profile", c.Key("manty-profile"), p, func() {
			if bot == nil {
				ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(sgRowGapX).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(sgStep12).Grow(1).MinWidth(0).Children(func() {
						defAv := "f:pebble:calm"
						botAvatar(c.Key("mp-placeholder-av"), p, &defAv, botAvatarDefaultColor, "manty", 48, false)
						ui.Column(c).Gap(sgTextY).Grow(1).MinWidth(0).Children(func() {
							sH3(c, p, T("settings.profile.defaultName", "Manty"), 0)
							msg := T("settings.profile.loading", "Loading assistant profile…")
							if a.bots.loaded {
								msg = T("settings.profile.subtitle", "Personalize your assistant's photo, name, and bio.")
							}
							sDesc(c, p, msg, 0)
						})
					})
					if a.bots.loaded && a.client != nil {
						if sButton(c.Key("mp-reload"), p, btnOutlineSm, T("common.retry", "Retry"), a.bots.loading).Shrink(0).Clicked() {
							a.botsRefresh()
						}
					}
				})
				return
			}

			a.botPicNeed(bot.Avatar)
			st.syncFrom(bot)

			av := st.avatar
			a.botPicNeed(&av)
			displayName := strings.TrimSpace(st.name)
			if displayName == "" {
				displayName = T("settings.profile.defaultName", "Manty")
			}

			// Top identity preview + quick Upload Photo / Customize Avatar controls
			ui.Row(c).AlignItems(ui.Center).Gap(sgStep16).Wrap().Children(func() {
				avBtn := ui.ButtonBase(c.Key("mp-av-btn")).Size(64, 64).Shrink(0).Radius(16).
					AlignItems(ui.Center).Justify(ui.Center).
					Background(p.Muted.Alpha(0.45)).
					Label(T("settings.profile.customizeAvatar", "Customize Avatar")).
					Tooltip(T("settings.profile.avatarTooltip", "Click to customize avatar or upload a photo"))
				if st.pickerOpen {
					avBtn.Border(1.5, p.Primary)
				} else if avBtn.Hovered() {
					avBtn.Border(1.5, p.Primary.Alpha(0.6))
				} else {
					avBtn.Border(1, p.Border)
				}
				avBtn.Transition(colorFade(hoverDuration))
				if avBtn.Clicked() {
					st.pickerOpen = !st.pickerOpen
				}
				avBtn.Children(func() {
					botAvatar(c.Key("mp-av"), p, &av, st.color, bot.Slug, 52, false)
				})

				ui.Column(c).Grow(1).MinWidth(200).Gap(sgStep6).Children(func() {
					ui.Column(c).Gap(sgTextY).Children(func() {
						sH3(c, p, displayName, 0)
						sDesc(c, p, T("settings.profile.subtitle", "Personalize your assistant's photo, name, and bio."), 0)
					})
					ui.Row(c).Gap(sgInlineX).Wrap().AlignItems(ui.Center).Children(func() {
						if sButton(c.Key("mp-upload"), p, btnOutlineSm, T("settings.profile.uploadPhoto", "Upload Photo"), st.saving).Clicked() {
							a.botPicPick(func(id string) {
								face := botAvatarToken(st.picker.lastShape, st.picker.lastExpr)
								st.picker.picture = id
								st.picker.picMode = true
								st.picker.emojiMode = false
								st.avatar = face + ":" + id
								st.savedMsg, st.errMsg = "", ""
							})
						}
						pickLbl := T("settings.profile.customizeAvatar", "Customize Avatar")
						if st.pickerOpen {
							pickLbl = T("settings.profile.hideAvatarPicker", "Hide Avatar Picker")
						}
						if sButton(c.Key("mp-toggle-picker"), p, btnGhost, pickLbl, false).Clicked() {
							st.pickerOpen = !st.pickerOpen
						}
					})
				})
			})

			// Expandable avatar studio (shapes, expressions, emoji, picture, colors)
			if st.pickerOpen {
				botAvatarPicker(c, p, "mp-picker-"+bot.ID, a.botPicPick, &st.picker, &st.avatar, &st.color, bot.Slug)
			}

			// Name + Short Bio inputs
			ui.Row(c).Gap(sgStep12).Wrap().AlignItems(ui.End).Children(func() {
				ui.Column(c).Width(220).MinWidth(180).Gap(sgStep4).Children(func() {
					sLabel(c, p, T("settings.profile.nameLabel", "Assistant Name"))
					nameIn := g3ShellInput(c.Key("mp-name"), p, &st.name, T("settings.profile.namePlaceholder", "Manty"))
					if nameIn.Changed() {
						st.savedMsg, st.errMsg = "", ""
					}
					if nameIn.Submitted() && !st.saving && strings.TrimSpace(st.name) != "" {
						a.mantyProfileSave(st, bot.ID)
					}
				})
				ui.Column(c).Grow(1).MinWidth(220).Gap(sgStep4).Children(func() {
					sLabel(c, p, T("settings.profile.bioLabel", "Short Bio"))
					descIn := g3ShellInput(c.Key("mp-desc"), p, &st.desc, T("settings.profile.bioPlaceholder", "Personal assistant for planning, emails, docs, and research"))
					if descIn.Changed() {
						st.savedMsg, st.errMsg = "", ""
					}
					if descIn.Submitted() && !st.saving && strings.TrimSpace(st.name) != "" {
						a.mantyProfileSave(st, bot.ID)
					}
				})
			})

			// Footer status + Save button
			ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(sgStep12).Children(func() {
				ui.Box(c).Grow(1).MinWidth(0).Children(func() {
					switch {
					case st.errMsg != "":
						ui.Text(c, st.errMsg).FontSize(textXs).LineHeight(lhXs).TextColor(p.Destructive)
					case st.savedMsg != "":
						ui.Text(c, st.savedMsg).FontSize(textXs).LineHeight(lhXs).TextColor(p.Primary)
					}
				})
				saveLbl := T("settings.profile.save", "Save Profile")
				if st.saving {
					saveLbl = T("settings.profile.saving", "Saving…")
				}
				canSave := !st.saving && strings.TrimSpace(st.name) != "" && st.dirty()
				if sButton(c.Key("mp-save"), p, btnPrimary, saveLbl, !canSave).Shrink(0).Clicked() && canSave {
					a.mantyProfileSave(st, bot.ID)
				}
			})
		})
	})
}

func (a *App) mantyProfileSave(st *mantyProfileState, botID string) {
	if a.client == nil || st.saving {
		return
	}
	name := strings.TrimSpace(st.name)
	if name == "" {
		return
	}
	avatar := strings.TrimSpace(st.avatar)
	color := strings.TrimSpace(st.color)
	desc := strings.TrimSpace(st.desc)
	patch := map[string]any{
		"name":        name,
		"avatar":      avatar,
		"color":       color,
		"description": desc,
	}
	st.saving, st.errMsg, st.savedMsg = true, "", ""
	go func() {
		b, err := a.client.UpdateBot(a.ctx, botID, patch)
		a.update(func() {
			st.saving = false
			if err != nil {
				st.errMsg = err.Error()
				return
			}
			a.botPut(b)
			st.baseName, st.baseDesc, st.baseAvatar, st.baseColor = name, desc, avatar, color
			st.name, st.desc, st.avatar, st.color = name, desc, avatar, color
			st.savedMsg = i18n.T("settings.profile.saved", "Profile updated")
			a.botsChanged()
			a.invalidateAll()
		})
	}()
}

func (a *App) settingsGeneral(c *ui.Context, p *theme.Palette) {
	if a.swClientOnly() {
		a.settingsGeneralClient(c, p) // gd1_client_settings.go
		return
	}
	s := &a.sw
	s.loadProviders(a)
	mac := runtime.GOOS == "darwin"
	T := i18n.T
	sgStack(c, func() {
		// 1. Assistant Profile (Photo, Avatar, Name & Short Bio)
		a.mantyProfileCard(c, p)

		// 2. Language & Basics
		sGroup(c.Key("basics"), p, T("settings.generalGroups.basics", "Language & Basics"), func() {
			a.generalLanguageRow(c, p)
			opts := append([]selOpt{{"auto", T("settings.translateTo.auto", "Auto")}}, translateTargets...)
			a2Mark(c, p, "settings-general-translate-to", sRowOf(c.Key("translate-to"), p, sRowSpec{
				title: T("settings.translateTo.title", "Translate To"), reset: s.resetFor("general.translateTo"),
				control: func() {
					if v, ok := s.rowSelect(c, p, "translate-to", s.str("general.translateTo"), opts); ok {
						s.set("general.translateTo", v)
					}
				}}))
			s.toggleRow(c, p, "settings-general-permissions", "security.autoApproveToolRequests",
				T("settings.general.permissionRequest.autoApprove", "Auto-approve all tool requests"),
				T("settings.generalShort.autoApprove", "Tools run without asking"), false)
			if !s.on("security.autoApproveToolRequests") {
				s.toggleRow(c, p, "settings-general-high-risk-only", "security.askOnlyForHighRiskCommands",
					T("settings.general.permissionRequest.highRiskOnly", "Ask only for high-risk commands"),
					T("settings.generalShort.highRiskOnly", "Commands the tool model rates low or medium risk run without asking"), false)
			}
			a.generalConfirmRows(c, p, false)
			s.toggleRow(c, p, "settings-general-quick-chat", "general.quickChatHideOnBlur",
				T("settings.quickChat.hideOnBlur", "Hide quick chat on blur"), "", false)
		})

		// 3. Startup & Notifications
		sGroup(c.Key("startup-notify"), p, T("settings.generalGroups.startupNotify", "Startup & Notifications"), func() {
			s.toggleRow(c, p, "settings-general-startup", "general.autoStart",
				T("settings.startup.autoStart", "Launch at login"), "", false)
			a.settingsDaemonRow(c, p) // settings_daemon.go: persistent launchd/systemd background daemon
			s.toggleRow(c, p, "settings-general-window", minimizeToTrayPath,
				T("settings.window.minimizeToTray", "Minimize to tray"), "", false)
			s.toggleRow(c, p, "settings-general-close-to-tray", "general.closeToTray",
				T("settings.window.closeToTray", "Close to tray"), "", false)
			s.toggleRow(c, p, "settings-general-chat-notifications", "general.chatNotifications",
				T("herdr.notify.chat", "Notify when a chat finishes"), "", false)
			s.toggleRow(c, p, "settings-general-notification-sound", "general.notificationSound",
				T("herdr.notify.sound", "Notification sound"), "", false)
			if hdnGOOS == "darwin" {
				s.toggleRow(c, p, "settings-general-system-notifications", "general.systemNotifications",
					T("herdr.notify.system", "Use macOS notifications"), "", false)
			}
			if !(hdnGOOS == "darwin" && s.on("general.systemNotifications")) {
				s.toggleRow(c, p, "settings-general-notifications-stay", "general.notificationsStay",
					T("herdr.notify.stay", "Keep notifications on screen"), "", false)
			}
			s.toggleRow(c, p, "settings-general-keep-awake", "general.keepAwakeWhileAgentsWork",
				T("settings.general.keepAwake", "Keep the computer awake while agents work"), "", false)
		})

		// 4. Default Helper Models
		sGroup(c.Key("models"), p, T("settings.generalGroups.helperModels", "Default Helper Models"), func() {
			a2Mark(c, p, "settings-general-tool-model", sRowOf(c.Key("tool-model"), p, sRowSpec{
				title: T("settings.toolModel.title", "Tool Model"),
				desc:  T("settings.generalShort.toolModel", "For titles, memory and other background tasks"),
				reset: a.modelReset(toolModelPath),
				below: func() {
					a.modelSelector(c, p, &s.toolPick, false)
					s.toolThinkingRow(c, p)
				},
			}))
			vision := s.on("visionModel.enabled")
			spec := sRowSpec{
				title: T("settings.visionModel.title", "Vision Model"),
				desc:  T("settings.generalShort.visionModel", "Describes images for models that can't see them"),
				control: func() {
					if sSwitch(c, p, T("settings.visionModel.title", "Vision Model"), vision) {
						s.set("visionModel.enabled", !vision)
					}
				},
			}
			if vision {
				spec.below = func() { a.modelSelector(c, p, &s.visionPick, true) }
			}
			a2Mark(c, p, "settings-general-vision-model", sRowOf(c.Key("vision-model"), p, spec))
		})

		// 5. Advanced (seldom-changed system & behavior tweaks)
		sAdvanced(c, p, "general", generalAdvancedAnchors, func() {
			s.toggleRow(c, p, "settings-general-start-minimized", "general.startMinimized",
				T("settings.startup.startMinimized", "Start minimized"), "", false)
			hideTray := s.on("general.hideTrayIcon")
			if mac {
				s.toggleRow(c, p, "settings-general-hide-dock-icon", "general.hideDockIcon",
					T("settings.window.hideDockIcon", "Hide Dock icon"), "", hideTray)
				if s.on("general.hideDockIcon") {
					s.toggleRow(c, p, "settings-general-dock-icon-with-windows", "general.dockIconWithWindows",
						T("settings.window.dockIconWithWindows", "Show in Dock while a window is open"), "", false)
				}
			}
			key := "settings.window.hideTrayIcon"
			if mac {
				key = "settings.window.hideMenuBarIcon"
			}
			s.toggleRow(c, p, "settings-general-hide-tray-icon", "general.hideTrayIcon",
				T(key, "Hide tray icon"), "", mac && s.on("general.hideDockIcon"))
			if runtime.GOOS == "windows" {
				styles := []selOpt{
					{trayIconStyleOriginal, T("settings.trayIconStyle.original", "Original portrait")},
					{trayIconStyleMonochrome, T("settings.trayIconStyle.monochrome", "Monochrome silhouette")},
				}
				a2Mark(c, p, "settings-general-tray-icon-style", sRowOf(c.Key("tray-icon-style"), p, sRowSpec{
					title: T("settings.trayIconStyle.title", "Tray icon style"),
					desc:  T("settings.generalShort.trayIconStyle", "Icon shown in the Windows notification area"),
					reset: s.resetFor("general.trayIconStyle"),
					control: func() {
						if v, ok := s.rowSelect(c, p, "tray-icon-style", normalizeTrayIconStyle(s.str("general.trayIconStyle")), styles); ok {
							s.set("general.trayIconStyle", v)
							if !a.rcRemote() {
								setTrayIconStyle(v)
							}
						}
					}}))
				shells := []selOpt{
					{"auto", T("settings.windowsShell.auto", "Auto")},
					{"gitbash", T("settings.windowsShell.gitbash", "Git Bash")},
					{"powershell", T("settings.windowsShell.powershell", "PowerShell")},
				}
				a2Mark(c, p, "settings-general-windows-shell", sRow(c.Key("windows-shell"), p, T("settings.windowsShell.title", "Shell"),
					T("settings.generalShort.windowsShell", "The shell the Bash tool runs commands in"), func() {
						if v, ok := s.rowSelect(c, p, "windows-shell", s.str("general.windowsShell"), shells); ok {
							s.set("general.windowsShell", v)
						}
					}))
			}
			quick := T("settings.quickChat.title", "Quick Chat")
			if mac {
				s.toggleRow(c, p, "settings-general-screen-context", "general.quickChatInjectScreenContext",
					T("settings.generalUi.injectScreenContext", "Inject live screen context"), quick, false)
			}
			s.toggleRow(c, p, "settings-general-ambient-mode", "general.quickChatClickThroughDefault",
				T("settings.generalUi.ambientMode", "Start in ambient (click-through) mode"), quick, false)
			s.toggleRow(c, p, "settings-general-title-follows", "chat.titleFollowsConversation",
				T("settings.toolModel.titleFollows", "Update titles as the conversation moves on"), "", false)
			a.ux25TitleInstructions(c, p) // ux25_titleprompt.go
			s.toggleRow(c, p, "settings-general-auto-resume-limit", "general.autoResumeUsageLimit",
				T("settings.general.autoResumeUsageLimit", "Resume after usage limits"),
				T("settings.generalShort.autoResumeUsageLimit", "Automatically snooze rate-limited chats and send Continue when the limit resets"), false)
			a.generalAppIconRow(c, p)
			s.toggleRow(c, p, "settings-general-analytics", "general.analyticsEnabled",
				T("settings.general.analytics.enable", "Enable anonymous analytics"), "", false)
			a.generalLogsRow(c, p)
		})
	})
}

// generalConfirmRows are the switches of the questions the app asks before
// it closes something; agents adds the agent tabs'.
func (a *App) generalConfirmRows(c *ui.Context, p *theme.Palette, agents bool) {
	T := i18n.T
	delLabel := T("settings.general.confirmThreadDelete", "Ask before deleting a chat") // sb_delskip.go
	a2Mark(c, p, "settings-general-confirm-delete", sRow(c.Key("confirm-delete"), p, delLabel, "", func() {
		if sSwitch(c, p, delLabel, sbDelConfirmOn()) {
			sbDelConfirmSet(!sbDelConfirmOn())
		}
	}))
	if agents { // hds_closeskip.go
		closeLabel := T("settings.general.confirmHerdrTabClose", "Ask before closing an agent tab")
		a2Mark(c, p, "settings-general-confirm-tab-close", sRow(c.Key("confirm-tab-close"), p, closeLabel, "", func() {
			if sSwitch(c, p, closeLabel, hdsCloseConfirmOn()) {
				hdsCloseConfirmSet(!hdsCloseConfirmOn())
			}
		}))
	}
	if runtime.GOOS == "darwin" && !a.rcRemote() { // this computer's ⌘Q
		label := T("settings.window.confirmQuit", "Hold ⌘Q or press it twice to quit")
		a2Mark(c, p, "settings-general-confirm-quit", sRow(c.Key("confirm-quit"), p, label, "", func() {
			if sSwitch(c, p, label, a.qhOn()) {
				a.qhSet(!a.qhOn())
			}
		}))
	}
}

// generalLanguageRow is the language of the app's words.
func (a *App) generalLanguageRow(c *ui.Context, p *theme.Palette) {
	s, T := &a.sw, i18n.T
	// System first: the default follows the system language until a
	// language is picked. The words are this computer's, on a remote
	// computer's page too.
	opts := append([]selOpt{{uiLanguageSystem, T("settings.languageSystem", "System")}}, uiLanguages...)
	lang := a.uiLanguageValue()
	a2Mark(c, p, "settings-general-language", sRow(c.Key("language"), p, T("settings.language", "Language"), "", func() {
		if v, ok := s.rowSelect(c, p, "language", lang, opts); ok {
			a.setUILanguage(v)
			a.invalidateAll()
		}
	}))
}

func (a *App) generalAppIconRow(c *ui.Context, p *theme.Palette) {
	s, T := &a.sw, i18n.T
	a2Mark(c, p, "settings-general-app-icon", sRow(c.Key("app-icon"), p, T("settings.appIcon.title", "App Icon"), "", func() {
		for _, ic := range []struct{ key, label string }{
			{"default", T("settings.generalUi.iconDefault", "Default")},
			{"alt1", T("settings.generalUi.iconAlt", "Alternative")},
		} {
			if appIconChoice(c.Key("icon-"+ic.key), p, ic.key, ic.label, s.str("general.appIcon") == ic.key) {
				s.set("general.appIcon", ic.key)
				if !a.rcRemote() {
					setAppIcon(ic.key)
				}
			}
		}
	}))
}

func (a *App) generalLogsRow(c *ui.Context, p *theme.Palette) {
	T := i18n.T
	logs := T("settings.general.logs", "Logs")
	a2Mark(c, p, "settings-general-logs", sRow(c.Key("logs"), p, logs, "", func() {
		if sButton(c.Key("open-logs"), p, btnOutlineSm, T("settings.general.openLogFolder", "Open Log Folder"), false).Shrink(0).Clicked() {
			fa6OpenLogs() // fa6_logs.go
		}
	}))
}

// toggleRow is a row whose control is a Switch bound to path, under the
// anchor id; dim is opacity-50 and disabled.
func (s *settingsWindow) toggleRow(c *ui.Context, p *theme.Palette, id, path, title, desc string, dim bool) {
	var reset func()
	if !dim {
		reset = s.resetFor(path) // settings_reset.go
	}
	a2Mark(c, p, id, sRowOf(c.Key(path), p, sRowSpec{title: title, desc: desc, reset: reset, control: func() {
		on := s.on(path)
		box := ui.Box(c)
		if dim {
			box.Opacity(0.5)
		}
		box.Children(func() {
			if sSwitch(c, p, title, on) && !dim {
				s.flip(path)
			}
		})
	}}))
}

// checkbox is one labelled Checkbox bound to path; dim is opacity-50 and
// disabled.
func (s *settingsWindow) checkbox(c *ui.Context, p *theme.Palette, path, label string, dim bool) {
	if sCheckbox(c.Key(path), p, label, s.on(path), dim) && !dim {
		s.flip(path)
	}
}

// flip turns the boolean at path over, and applies the settings the app
// reflects at once.
func (s *settingsWindow) flip(path string) {
	v := !s.on(path)
	s.set(path, v)
	switch path {
	case "general.autoStart":
		setAutoStart(v)
	case "general.hideDockIcon":
		setDockVisible(!v)
		dockWindowsChanged() // dock_follow.go
	case "general.dockIconWithWindows":
		dockWindowsChanged()
	case "general.hideTrayIcon":
		setTrayVisible(!v)
	}
}

// appIconChoice is one App Icon button: rounded-lg border-2 p-3, a 52px
// rounded-xl image over its text-xs name, border-primary bg-primary/5
// with a check badge when selected, hover:border-primary/50 otherwise.
func appIconChoice(c *ui.Context, p *theme.Palette, key, label string, selected bool) bool {
	b := ui.ButtonBase(c).Padding(sgListItemPad).Gap(sgIconX).Column().AlignItems(ui.Center).Radius(sgRadius).Label(label)
	border := p.Border
	switch {
	case selected:
		border = p.Primary
		b.Background(p.Primary.Alpha(0.05))
	case b.Hovered():
		border = p.Primary.Alpha(0.5)
	}
	b.Border(sgSelected, border).Transition(colorFade(hoverDuration))
	b.Children(func() {
		ui.Image(c, theme.AppIcon(key)).Size(52, 52).Radius(swCardRadius)
		ui.Text(c, label).FontSize(textXs).FontWeight(500).LineHeight(lhXs).TextColor(p.Foreground)
		if selected {
			ui.Box(c).Absolute().Right(-sgIconX).Top(-sgIconX).Size(sgCheckBadge, sgCheckBadge).Radius(sgCheckBadge / 2).Background(p.Primary).
				Justify(ui.Center).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, siCheck).Size(9.75, 9.75).TextColor(p.PrimaryForeground)
			})
		}
	})
	return b.Clicked()
}

// loadProviders fetches the provider list once per window.
func (s *settingsWindow) loadProviders(a *App) {
	if s.providersAsked || a.client == nil {
		return
	}
	s.providersAsked = true
	client := a.client
	go func() {
		ps, err := client.Providers(a.ctx)
		if err != nil {
			return
		}
		a.update(func() { s.providers = ps })
	}()
}

// ---- ToolModelSelector / VisionModelSelector ----

type modelPick struct {
	open   bool
	pres   presence
	search string
	hi     int
	h      float32

	focused bool
	testing bool
	testSeq int
	result  *api.ToolModelTest
	testErr string
	lastEff string
	seenEff bool

	// path / placeholder override the tool picker's toolModel.model and
	// "Select Tool Model" (Memory's memory.toolModel); with a path set the
	// auto-detected tool model is not the effective one.
	path, placeholder string

	// pick takes the chosen model instead of a setting's path; width is the
	// popover's when its trigger is only a button.
	pick  func(api.Model)
	width float32
}

type pickRow struct {
	header    string
	favorites bool
	model     *api.Model
	useNone   bool
	selected  bool
	auto      bool

	provType, provIcon string // w7: the group header's ProviderLogo

	// pid is a provider header's key in collapsedModelProviders: a click
	// folds its models, here and in the composer's picker (X: @0x0000001b).
	pid    string
	folded bool
}

// modelSelector is the shared shape of ToolModelSelector and
// VisionModelSelector: an outline lg combobox trigger (h-10, flex-1)
// opening a trigger-wide popover with a search row over a 300px list of
// provider groups; the tool picker adds the flask Test button and its
// result card.
func (a *App) modelSelector(c *ui.Context, p *theme.Palette, st *modelPick, vision bool) {
	s := &a.sw
	T := i18n.T
	path := "toolModel.model"
	if vision {
		path = "visionModel.model"
	}
	if st.path != "" {
		path = st.path
	}
	if a.a2PickGate(c, p, vision, st.path == "") { // a2_modelpick.go: loading / no providers
		return
	}
	value := s.str(path)
	eff := value
	if eff == "" && !vision { // a2: value || autoDetectedModel in every ToolModelSelector
		eff = a.toolModel
	}
	// A new effective model is tested right away (not on first mount).
	if !vision {
		if !st.seenEff {
			st.seenEff, st.lastEff = true, eff
		} else if st.lastEff != eff {
			st.lastEff = eff
			st.result, st.testErr = nil, ""
			if eff != "" {
				a.testToolModel(st, eff)
			}
		}
	}
	models := a.a2PickModels(vision) // a2_modelpick.go: ready providers' available models
	var selected *api.Model
	for i := range models {
		if models[i].Key() == eff {
			selected = &models[i]
		}
	}
	display := ""
	switch {
	case selected != nil:
		display = selected.ID
	case eff != "":
		display = eff[strings.Index(eff, ":")+1:]
	}

	ui.Column(c).Gap(sgIconX).Children(func() {
		ui.Row(c).Gap(sgInlineX).AlignItems(ui.Stretch).Children(func() {
			trig := ui.ButtonBase(c.Key("pick-trigger")).Grow(1).MinWidth(0).Height(32.5).Padding(0, sgInputPadX).Radius(swCardRadius).
				AlignItems(ui.Center).Justify(ui.SpaceBetween).Label(display)
			outlineSurface(trig, p)
			trig.Children(func() {
				ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).MinWidth(0).Children(func() {
					if display == "" {
						ph := T("settings.toolModel.selectModel", "Select Tool Model")
						if vision {
							ph = T("settings.visionModel.selectModel", "Select Vision Model")
						}
						if st.placeholder != "" {
							ph = st.placeholder
						}
						ui.Text(c, ph).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground).MaxLines(1)
						return
					}
					if selected != nil { // w7: ProviderLogo (size-4 text-foreground/40)
						provLogo(c, p, selected.ProviderType, selected.ProviderIcon, 13, p.Foreground.Alpha(0.4))
					}
					ui.Text(c, display).Font(theme.FontMono).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).MaxLines(1).Ellipsis("…")
					if !vision && value == "" && a.toolModel != "" {
						ui.Text(c, "("+T("settings.toolModel.autoDetected", "auto-detected")+")").Shrink(0).
							FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
					}
				})
				ui.Icon(c, siChevronDown).Size(13, 13).Shrink(0).Margin(0, 0, 0, sgIconX).TextColor(p.Foreground).Opacity(0.5)
			})
			if trig.Clicked() || sTakeEnter() {
				st.open = !st.open
				if st.open {
					st.search, st.hi, st.focused = "", 0, false
				}
			}
			a.modelPopover(c, p, st, trig, models, value, eff, vision)

			if !vision {
				test := ui.ButtonBase(c.Key("pick-test")).Width(31.9).Shrink(0).Radius(swCardRadius).Justify(ui.Center).AlignItems(ui.Center).
					Label(T("settings.toolModel.test", "Test")).Tooltip(T("settings.toolModel.test", "Test")).
					Disabled(st.testing || eff == "")
				outlineSurface(test, p) // Disabled is the opacity-50.
				// z6: the retro bevel (win98 raised, XP/Longhorn gradient)
				tfg := w3Button(test, btnOutline, test.Hovered(), test.Pressed(), p.Foreground)
				test.Children(func() {
					if st.testing {
						ui.Icon(c, siLoaderCircle).Size(13, 13).TextColor(tfg).SpinningOf(test, "spin", time.Second)
					} else {
						ui.Icon(c, siFlaskConical).Size(13, 13).TextColor(tfg)
					}
				})
				if test.Clicked() && !st.testing && eff != "" {
					a.testToolModel(st, eff)
				}
			}
		})
		if !vision {
			if st.result != nil || st.testErr != "" {
				toolTestCard(c, p, st)
			}
			if value == "" && a.toolModel != "" && st.path != "" { // General's trigger says "(Auto)" already
				sDesc(c, p, T("settings.toolModel.autoDetectedDesc", ""), 0)
			}
		}
	})
}

// outlineSurface paints Button variant="outline"'s surface on b.
func outlineSurface(b ui.Element, p *theme.Palette) {
	if p.Dark {
		bg := p.Input.Alpha(0.3)
		if b.Hovered() {
			bg = p.Input.Alpha(0.5)
		}
		b.Background(bg).Border(1, p.Input)
	} else {
		b.Background(p.Background).Border(1, p.Border)
		if b.Hovered() {
			b.Background(hoverFill(p))
		}
	}
	b.Transition(colorFade(hoverDuration))
}

func (a *App) modelPopover(c *ui.Context, p *theme.Palette, st *modelPick, trig ui.Element, models []api.Model, value, eff string, vision bool) {
	s := &a.sw
	T := i18n.T
	open := st.open
	shown := st.pres.shown(open)
	if !shown {
		return
	}
	// flatItems: use-default, favorites, then provider groups with the
	// selected provider (and model) first.
	q := strings.ToLower(strings.TrimSpace(st.search))
	var filtered []api.Model
	for _, m := range models {
		if modelMatch(q, m.ID, m.DisplayName(), m.ProviderName) {
			filtered = append(filtered, m)
		}
	}
	selProv := ""
	for _, m := range models {
		if m.Key() == eff {
			selProv = m.ProviderID
		}
	}
	var rows []pickRow
	if value != "" && q == "" {
		rows = append(rows, pickRow{useNone: true})
	}
	isAuto := func(m api.Model) bool { return !vision && value == "" && a.toolModel == m.Key() }
	var favs []pickRow
	for _, f := range a.favoriteModel {
		for i := range filtered {
			if filtered[i].Key() == f {
				m := filtered[i]
				favs = append(favs, pickRow{model: &m, selected: m.Key() == eff, auto: isAuto(m)})
			}
		}
	}
	if len(favs) > 0 {
		rows = append(rows, pickRow{header: T("chat.modelPicker.favorites", "Favorites"), favorites: true})
		rows = append(rows, favs...)
	}
	var order []string
	groups := map[string][]api.Model{}
	names := map[string]string{}
	for _, m := range filtered {
		if _, ok := groups[m.ProviderID]; !ok {
			order = append(order, m.ProviderID)
			names[m.ProviderID] = m.ProviderName
		}
		groups[m.ProviderID] = append(groups[m.ProviderID], m)
	}
	for i, id := range order {
		if id == selProv && i > 0 {
			order = append([]string{id}, append(order[:i:i], order[i+1:]...)...)
			break
		}
	}
	for _, id := range order {
		h := pickRow{header: names[id], provType: groups[id][0].ProviderType, provIcon: groups[id][0].ProviderIcon}
		if q == "" { // a search shows every match
			h.pid, h.folded = id, a.cmpProviderCollapsed(id)
		}
		rows = append(rows, h)
		if h.folded {
			continue
		}
		g := groups[id]
		for i := range g {
			if g[i].Key() == eff && i > 0 {
				m := g[i]
				g = append([]api.Model{m}, append(g[:i:i], g[i+1:]...)...)
				break
			}
		}
		for i := range g {
			m := g[i]
			rows = append(rows, pickRow{model: &m, selected: m.Key() == eff, auto: isAuto(m)})
		}
	}
	var selectable []int
	for i, r := range rows {
		if r.header == "" {
			selectable = append(selectable, i)
		}
	}
	reveal := w7PickTrack(st) // w7_pickers.go: a search change resets the highlight
	if st.hi >= len(selectable) {
		st.hi = max(len(selectable)-1, 0)
	}
	choose := func(r pickRow) {
		path := "toolModel.model"
		if vision {
			path = "visionModel.model"
		}
		if st.path != "" {
			path = st.path
		}
		if st.pick != nil {
			if r.model != nil {
				st.pick(*r.model)
			}
		} else if r.useNone {
			a.clearModel(path) // settings_reset.go
		} else if r.model != nil {
			s.set(path, r.model.Key())
		}
		st.open = false
	}

	sPopUp(st.open)
	ui.PopoverBase(c, trig, &shown, func(panel ui.Element) {
		panel.Margin(sgTight, 0, 0, 0)
		popShadow(panel.Width(max(trig.Bounds().W, st.width)).Radius(radiusMd).Clip().Background(p.Popover).Border(1, p.Border), p)
		_, wh := c.Size()
		ab := trig.Bounds()
		if h := panel.Bounds().H; h > 0 {
			st.h = h
		}
		if st.h > 0 && ab.Y+ab.H+sgTight+st.h > wh {
			st.pres.radix(panel, open, 0, slide, 0, 1)
		} else {
			st.pres.radix(panel, open, 0, -slide, 0, 0)
		}
		panel.Children(func() {
			ui.Row(c).Padding(0, sgListItemPad).AlignItems(ui.Center).BorderWidth(0, 0, sgRule, 0).BorderColor(p.Border).Children(func() {
				ui.Icon(c, siSearch).Size(13, 13).Shrink(0).TextColor(p.Foreground).Opacity(0.5)
				in := ui.TextInputBase(c.Key("pick-search"), &st.search).PlainSelection().Placeholder(T("settings.toolModel.searchModels", "Search models...")).
					PlaceholderColor(p.MutedForeground).TextColor(p.Foreground).FontSize(textSm).LineHeight(lhSm).
					Grow(1).Height(32.5).Padding(0, sgIconX).Background(ui.Transparent).BorderWidth(0)
				if !st.focused {
					in.Focus()
					st.focused = true
				}
				in.OnTextKey(func(k ui.TextKey) bool {
					if k.Mods != 0 {
						return false
					}
					switch k.Key {
					case ui.KeyDown:
						st.hi = min(st.hi+1, len(selectable)-1)
					case ui.KeyUp:
						st.hi = max(st.hi-1, 0)
					case ui.KeyEnter:
						if st.hi < len(selectable) {
							choose(rows[selectable[st.hi]])
						}
					case ui.KeyEscape:
						st.open = false
					default:
						return false
					}
					return true
				})
			})
			ui.Scroll(c.Key("pick-list")).MaxHeight(300).Padding(sgTight).Children(func() {
				if len(rows) == 0 {
					msg := T("settings.toolModel.noResults", "No models found")
					if q == "" && a.a2PickSt().acpOnly { // tool-model.ts skips ACP agents
						msg = T("settings.toolModel.acpOnly", "ACP agents can't run background tasks. Add an API provider to pick a tool model.")
					}
					ui.Text(c, msg).Padding(sgEmptyPadY, sgListItemPad).TextAlign(ui.Center).
						FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
					return
				}
				si := 0
				for i, r := range rows {
					if r.header != "" {
						hdr := a.pickHeader(c, p, st, r, fmt.Sprint("h", i))
						hdr.Height(32).Padding(0, sgIconX).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
							if r.favorites {
								ui.Icon(c, siStar).Size(13, 13).Padding(sgTextY).TextColor(p.MutedForeground)
							} else {
								provLogo(c, p, r.provType, r.provIcon, 13, p.Foreground.Alpha(0.4)) // w7
							}
							ui.Text(c, r.header).FontSize(textXs).FontWeight(500).LineHeight(lhXs).TextColor(p.MutedForeground)
							if r.pid != "" {
								ic := luChevronDown
								if r.folded {
									ic = luChevronRight
								}
								ui.Spacer(c)
								ui.Icon(c, ic).Size(12, 12).Shrink(0).TextColor(p.MutedForeground)
							}
						})
						continue
					}
					idx := si
					si++
					hi := idx == st.hi
					wrap := ui.ButtonBase(c.Key(fmt.Sprint("r", i))).Height(36).Padding(sgRule, 0).Label(rowLabel(r))
					if r.useNone {
						wrap.BorderWidth(0, 0, sgRule, 0).BorderColor(p.Border.Alpha(0.4))
					}
					if hi && reveal {
						wrap.ScrollIntoView() // w7: virtualizer.scrollToIndex(align: 'auto')
					}
					if wrap.Hovered() && st.hi != idx {
						st.hi = idx
					}
					wrap.Children(func() {
						inner := ui.Row(c).Grow(1).AlignSelf(ui.Stretch).Padding(0, sgIconX).Gap(sgIconX).AlignItems(ui.Center).Radius(radiusSm) // h-full: ButtonBase centres its children, so the highlight would only cover the text line
						switch {
						case hi:
							inner.Background(p.Muted.Alpha(0.5))
						case r.selected:
							inner.Background(p.Muted.Alpha(0.6))
						}
						inner.Children(func() {
							if r.useNone {
								icon, l := siKbRotateCcw, T("settings.toolModel.useDefault", "Use Default Tool Model")
								switch {
								case vision:
									icon, l = siX, T("settings.visionModel.disable", "None")
								case st.path == "": // the tool model itself: Alma picks one
									l = T("settings.toolModel.automatic", "Pick automatically")
								}
								ui.Icon(c, icon).Size(13, 13).Shrink(0).TextColor(p.MutedForeground)
								ui.Text(c, l).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
								return
							}
							op := float32(0)
							if r.selected {
								op = 1
							}
							ui.Icon(c, siCheck).Size(13, 13).Shrink(0).TextColor(p.Foreground).Opacity(op)
							ui.Text(c, r.model.ID).Font(theme.FontMono).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).
								MaxLines(1).Ellipsis("…").Grow(1).TextAlign(ui.Start)
							if r.auto {
								ui.Text(c, "("+T("settings.toolModel.recommended", "recommended")+")").Shrink(0).
									FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
							}
						})
					})
					if wrap.Clicked() && open {
						choose(r)
					}
				}
			})
		})
	})
	if open && !shown {
		st.open = false
	}
}

// pickHeader is a header's row: a provider's folds its models on a click.
func (a *App) pickHeader(c *ui.Context, p *theme.Palette, st *modelPick, r pickRow, key string) ui.Element {
	if r.pid == "" {
		return ui.Row(c.Key(key))
	}
	b := ui.ButtonBase(c.Key(key)).Justify(ui.Start).Radius(radiusSm).Label(r.header)
	if b.Clicked() {
		a.cmpToggleProvider(r.pid)
		st.focused = false // typing goes on searching
	}
	if b.Hovered() {
		b.Background(p.Muted.Alpha(0.5))
	}
	return b
}

func rowLabel(r pickRow) string {
	if r.model != nil {
		return r.model.ID
	}
	return "none"
}

// testToolModel is handleTest: one POST /api/tool-model/test, the latest
// run winning, timed out after 100s.
func (a *App) testToolModel(st *modelPick, model string) {
	if a.client == nil {
		return
	}
	st.testSeq++
	seq := st.testSeq
	st.testing, st.result, st.testErr = true, nil, ""
	client := a.client
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 100*time.Second)
		defer cancel()
		r, err := client.TestToolModel(ctx, model)
		a.update(func() {
			if seq != st.testSeq {
				return
			}
			st.testing = false
			switch {
			case ctx.Err() == context.DeadlineExceeded:
				st.testErr = i18n.T("settings.toolModel.testTimedOut", "Test timed out")
			case err != nil:
				st.testErr = err.Error()
			default:
				st.result = r
			}
		})
	}()
}

// toolTestCard is the test result: p-3 rounded-lg border bg-muted/30,
// a 13px status icon beside the verdict, the picked tools, time and price.
func toolTestCard(c *ui.Context, p *theme.Palette, st *modelPick) {
	T := i18n.T
	amberIcon, amberText := ui.Hex("#b08b70").Alpha(0.7), ui.Hex("#946e5a").Alpha(0.9)
	greenIcon, greenText := ui.Hex("#648c79").Alpha(0.7), ui.Hex("#4f7665").Alpha(0.9)
	redIcon, redText := p.Destructive.Alpha(0.7), p.Destructive.Alpha(0.9)
	if p.Dark {
		amberIcon, amberText = ui.Hex("#c8a986").Alpha(0.7), ui.Hex("#c8a986").Alpha(0.8)
		greenIcon, greenText = ui.Hex("#7ba791").Alpha(0.7), ui.Hex("#7ba791").Alpha(0.8)
		redText = p.Destructive.Alpha(0.8)
	}
	r := st.result
	icon, iconC, title, titleC := siCircleX, redIcon, T("settings.toolModel.testFailed", "Test failed"), redText
	var inPrice, outPrice *float64
	if r != nil && r.Pricing != nil {
		inPrice, outPrice = r.Pricing.Input, r.Pricing.Output
	}
	// A reply waits only budget for the tool pick, then goes on with the
	// everyday tools: a model slower than that passes the test yet never
	// picks a turn's tools (Discord: Serg).
	budget := 2000.0
	overBudget := false
	if r != nil && r.Metrics.InteractiveBudgetMs > 0 {
		budget = r.Metrics.InteractiveBudgetMs
	}
	if r != nil && r.Success {
		total := r.Metrics.TotalTimeMs
		overBudget = total > budget
		expensive := (inPrice != nil && *inPrice > 0.8) || (outPrice != nil && *outPrice > 4)
		switch {
		case total > 5000:
			title = T("settings.toolModel.testUnusable", "Too slow")
		case expensive:
			icon, iconC, title, titleC = siTriangleAlert, amberIcon, T("settings.toolModel.testExpensive", "Expensive"), amberText
		case overBudget:
			icon, iconC, title, titleC = siTriangleAlert, amberIcon, T("settings.toolModel.testSlow", "Slow"), amberText
		default:
			icon, iconC, title, titleC = siCircleCheck, greenIcon, T("settings.toolModel.testSuccess", "Test passed"), greenText
		}
	}
	ui.Row(c).Padding(sgListItemPad).Radius(sgRadius).Border(sgRule, p.Border).Background(p.Muted.Alpha(0.3)).Gap(sgIconX).AlignItems(ui.Start).Children(func() {
		ui.Icon(c, icon).Size(13, 13).Shrink(0).Margin(sgTextY, 0, 0, 0).TextColor(iconC)
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, title).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(titleC)
			if r == nil || !r.Success {
				msg := st.testErr
				if r != nil {
					msg = r.Error
				}
				sDesc(c, p, msg, 0).Margin(sgTight, 0, 0, 0)
				return
			}
			sDesc(c, p, T("settings.toolModel.selectedTools", "Selected tools")+": "+strings.Join(r.SelectedTools, ", "), 0).Margin(sgTight, 0, 0, 0)
			if overBudget {
				sDesc(c, p, strings.ReplaceAll(T("settings.toolModel.testOverBudget", "Replies wait {{seconds}}s for the tool pick; slower than that, they go on with the everyday tools."), "{{seconds}}", strconv.FormatFloat(budget/1000, 'f', -1, 64)), 0).Margin(sgTight, 0, 0, 0)
			}
			ui.Row(c).Wrap().GapY(sgTight).GapX(sgStackY).Margin(sgIconX, 0, 0, 0).Children(func() {
				sDesc(c, p, fmt.Sprintf("%s: %dms", T("settings.toolModel.totalTime", "Total time"), int(r.Metrics.TotalTimeMs)), 0)
				if inPrice != nil {
					sDesc(c, p, fmt.Sprintf("Input: $%.2f/M", *inPrice), 0)
				}
				if outPrice != nil {
					sDesc(c, p, fmt.Sprintf("Output: $%.2f/M", *outPrice), 0)
				}
			})
		})
	})
}

// toolThinkingRow is settings.toolModel.thinking: how much the tool model's
// calls (titles, tool picks, memory) may think. Least, the default, keeps
// them fast. Drawn right under the Tool Model picker inside the Tool Model
// row so it can be set alongside the model (Discord: tangcuyu).
func (s *settingsWindow) toolThinkingRow(c *ui.Context, p *theme.Palette) {
	T := i18n.T
	const path = "toolModel.thinking"
	cur := s.str(path)
	if cur != "medium" && cur != "high" && cur != "model" {
		cur = "least"
	}
	opts := []selOpt{
		{"least", T("settings.toolModel.thinkingLeast", "Least")},
		{"medium", T("settings.toolModel.thinkingMedium", "Medium")},
		{"high", T("settings.toolModel.thinkingHigh", "High")},
		{"model", T("settings.toolModel.thinkingModel", "Model default")},
	}
	row := ui.Row(c.Key("tool-thinking")).
		Gap(sgRowGapX).AlignItems(ui.Center).Justify(ui.SpaceBetween).MinHeight(swControlH).
		Padding(sgStep4, sgCardPadX).Margin(-sgStep4, -sgCardPadX).Radius(sgRadius)
	a2Mark(c, p, "settings-general-tool-thinking", row.Children(func() {
		sgMark(sgProbeRowText, ui.Column(c).Grow(1).Shrink(1).MinWidth(0)).Children(func() {
			ui.Text(c, T("settings.toolModel.thinking", "Tool model thinking")).
				FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground).TextAlign(ui.Start)
		})
		sgMark(sgProbeRowCtl, ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.End)).Children(func() {
			if v, ok := sSegmented(c, p, "settings-general-tool-thinking", cur, opts); ok && v != cur {
				s.set(path, v)
			}
		})
	}))
}
