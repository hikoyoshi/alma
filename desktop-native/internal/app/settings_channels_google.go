package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

type gwsServiceMeta struct {
	id           string
	labelKey     string
	labelDefault string
	descKey      string
	descDefault  string
	webURL       string
}

var gwsServiceCatalog = []gwsServiceMeta{
	{
		id:           "gmail",
		labelKey:     "settings.google.svcGmail",
		labelDefault: "Gmail",
		descKey:      "settings.google.svcGmailDesc",
		descDefault:  "Read, search, draft, label, and send emails.",
		webURL:       "https://mail.google.com/",
	},
	{
		id:           "drive",
		labelKey:     "settings.google.svcDrive",
		labelDefault: "Google Drive",
		descKey:      "settings.google.svcDriveDesc",
		descDefault:  "Browse, search, upload, download, and organize Drive files.",
		webURL:       "https://drive.google.com/drive/my-drive",
	},
	{
		id:           "docs",
		labelKey:     "settings.google.svcDocs",
		labelDefault: "Google Docs",
		descKey:      "settings.google.svcDocsDesc",
		descDefault:  "Read, create, and edit Google Docs.",
		webURL:       "https://docs.google.com/document/",
	},
	{
		id:           "sheets",
		labelKey:     "settings.google.svcSheets",
		labelDefault: "Google Sheets",
		descKey:      "settings.google.svcSheetsDesc",
		descDefault:  "Read, create, update, and append spreadsheet rows.",
		webURL:       "https://docs.google.com/spreadsheets/",
	},
	{
		id:           "calendar",
		labelKey:     "settings.google.svcCalendar",
		labelDefault: "Google Calendar",
		descKey:      "settings.google.svcCalendarDesc",
		descDefault:  "View, create, update, and delete calendar events.",
		webURL:       "https://calendar.google.com/",
	},
}

type chGoogleState struct {
	loaded       bool
	busy         bool
	status       api.GoogleWorkspaceStatus
	authMode     string // "browser" | "oauth"
	selected     map[string]bool
	clientID     string
	clientSecret string
	redirectURI  string
	jsonPaste    string
	authURL      string
	authState    string
	manualCode   string
	msg          string
	err          string
}

func (g *chGoogleState) syncFromStatus(st api.GoogleWorkspaceStatus) {
	g.status = st
	if st.AuthMode == "oauth" || st.AuthMode == "browser" {
		g.authMode = st.AuthMode
	} else if g.authMode == "" {
		g.authMode = "browser"
	}
	if g.selected == nil {
		g.selected = map[string]bool{}
	}
	for k := range g.selected {
		delete(g.selected, k)
	}
	for _, id := range st.EnabledServices {
		g.selected[id] = true
	}
	if g.clientID == "" || st.ClientID != "" {
		g.clientID = st.ClientID
	}
	if g.redirectURI == "" {
		g.redirectURI = st.RedirectURI
	}
}

func (g *chGoogleState) effectiveMode() string {
	if g.authMode == "oauth" || g.authMode == "browser" {
		return g.authMode
	}
	if g.status.AuthMode == "oauth" || g.status.AuthMode == "browser" {
		return g.status.AuthMode
	}
	return "browser"
}

func (g *chGoogleState) selectedList() []string {
	out := make([]string, 0, len(gwsServiceCatalog))
	for _, svc := range gwsServiceCatalog {
		if g.selected[svc.id] {
			out = append(out, svc.id)
		}
	}
	return out
}

func (g *chGoogleState) hasGranted(id string) bool {
	for _, s := range g.status.GrantedServices {
		if s == id {
			return true
		}
	}
	return false
}

func gwsServiceLabel(id string) string {
	for _, svc := range gwsServiceCatalog {
		if svc.id == id {
			return i18n.T(svc.labelKey, svc.labelDefault)
		}
	}
	return id
}

func gwsJoinServiceLabels(ids []string) string {
	labels := make([]string, 0, len(ids))
	for _, id := range ids {
		labels = append(labels, gwsServiceLabel(id))
	}
	return strings.Join(labels, ", ")
}

func (a *App) chGoogleRefresh(g *chGoogleState) {
	if a.client == nil {
		return
	}
	g.loaded = true
	g.busy = true
	client := a.client
	go func() {
		st, err := client.GoogleWorkspaceStatus(a.ctx)
		a.update(func() {
			g.busy = false
			if err != nil {
				g.err = err.Error()
				return
			}
			g.syncFromStatus(st)
		})
	}()
}

func (a *App) chGoogleSetMode(g *chGoogleState, mode string, browserSignedIn *bool, successMsg string) {
	if a.client == nil || g.busy {
		return
	}
	if mode != "" {
		g.authMode = mode
	}
	g.busy, g.err, g.msg = true, "", ""
	client := a.client
	go func() {
		st, err := client.SaveGoogleWorkspaceMode(a.ctx, mode, browserSignedIn)
		a.update(func() {
			g.busy = false
			if err != nil {
				g.err = err.Error()
				return
			}
			g.syncFromStatus(st)
			if successMsg != "" {
				g.msg = successMsg
			}
		})
	}()
}

func (a *App) chGoogleOpenBrowserSignIn(g *chGoogleState, targetURL string) {
	if targetURL == "" {
		selected := g.selectedList()
		if len(selected) > 0 {
			for _, svc := range gwsServiceCatalog {
				if svc.id == selected[0] {
					targetURL = svc.webURL
					break
				}
			}
		}
		if targetURL == "" {
			targetURL = "https://drive.google.com/drive/my-drive"
		}
	}
	g.msg = i18n.T("settings.google.msgBrowserOpened", "Opened Alma sign-in window. Sign in with your personal @gmail.com account and close the window when done — cookies will sync automatically.")
	g.err = ""
	a.gwOpenPersonalGoogleSignIn(targetURL, func() {
		signedIn := true
		a.chGoogleSetMode(g, "browser", &signedIn, i18n.T("settings.google.msgBrowserSynced", "Personal Google browser session synced to Alma In-App Browser."))
	})
}

func (a *App) chGoogleToggleService(g *chGoogleState, id string) {
	if a.client == nil || g.busy {
		return
	}
	if g.selected == nil {
		g.selected = map[string]bool{}
	}
	g.selected[id] = !g.selected[id]
	services := g.selectedList()
	g.busy, g.err, g.msg = true, "", ""
	client := a.client
	go func() {
		st, err := client.SaveGoogleWorkspaceServices(a.ctx, services)
		a.update(func() {
			g.busy = false
			if err != nil {
				g.err = err.Error()
				return
			}
			g.syncFromStatus(st)
			if g.effectiveMode() == "oauth" && st.NeedsReauth {
				g.msg = i18n.T("settings.google.msgServicesChangedReauth", "Service selection saved. Click Update Authorization below to apply the updated Google permissions.")
			} else {
				g.msg = i18n.T("settings.google.msgServicesSaved", "Saved selected Google services.")
			}
		})
	}()
}

func (a *App) chGoogleSaveConfig(g *chGoogleState) {
	if a.client == nil {
		return
	}
	g.busy, g.err, g.msg = true, "", ""
	client := a.client
	cid, sec, redir := strings.TrimSpace(g.clientID), strings.TrimSpace(g.clientSecret), strings.TrimSpace(g.redirectURI)
	services := g.selectedList()
	go func() {
		st, err := client.SaveGoogleWorkspaceConfig(a.ctx, cid, sec, redir, services)
		a.update(func() {
			g.busy = false
			if err != nil {
				g.err = err.Error()
				return
			}
			g.syncFromStatus(st)
			g.clientSecret = ""
			g.redirectURI = st.RedirectURI
			g.msg = i18n.T("settings.google.msgSaved", "Saved personal Google OAuth configuration.")
		})
	}()
}

func (a *App) chGoogleImportJSON(g *chGoogleState) {
	if a.client == nil {
		return
	}
	raw := strings.TrimSpace(g.jsonPaste)
	if raw == "" {
		return
	}
	g.busy, g.err, g.msg = true, "", ""
	client := a.client
	redir := strings.TrimSpace(g.redirectURI)
	services := g.selectedList()
	go func() {
		st, err := client.ImportGoogleWorkspaceJSON(a.ctx, raw, redir, services)
		a.update(func() {
			g.busy = false
			if err != nil {
				g.err = err.Error()
				return
			}
			g.syncFromStatus(st)
			g.jsonPaste = ""
			g.clientSecret = ""
			g.redirectURI = st.RedirectURI
			g.msg = i18n.T("settings.google.msgJsonImported", "Imported personal Google OAuth credentials from JSON.")
		})
	}()
}

func (a *App) chGoogleStartAuth(g *chGoogleState) {
	if a.client == nil {
		return
	}
	services := g.selectedList()
	if len(services) == 0 {
		g.err = i18n.T("settings.google.errSelectService", "Please select at least one Google service above before connecting.")
		return
	}
	g.busy, g.err, g.msg = true, "", ""
	client := a.client
	redir := strings.TrimSpace(g.redirectURI)
	go func() {
		res, err := client.StartGoogleWorkspaceAuth(a.ctx, redir, services)
		a.update(func() {
			g.busy = false
			if err != nil {
				g.err = err.Error()
				return
			}
			g.authURL = res.AuthURL
			g.authState = res.State
			g.msg = i18n.T("settings.google.msgAuthStarted", "Authorization URL ready. Complete sign-in in your browser with your personal Google account, or paste the callback URL / code below on a headless VPS.")
			if res.AuthURL != "" {
				go openExternal(res.AuthURL)
			}
		})
	}()
}

func (a *App) chGoogleExchange(g *chGoogleState) {
	if a.client == nil {
		return
	}
	code := strings.TrimSpace(g.manualCode)
	if code == "" {
		return
	}
	g.busy, g.err, g.msg = true, "", ""
	client := a.client
	state, redir := g.authState, strings.TrimSpace(g.redirectURI)
	go func() {
		st, err := client.ExchangeGoogleWorkspaceCode(a.ctx, code, state, redir)
		a.update(func() {
			g.busy = false
			if err != nil {
				g.err = err.Error()
				return
			}
			g.syncFromStatus(st)
			g.manualCode = ""
			g.authURL = ""
			g.msg = i18n.T("settings.google.msgConnected", "Connected personal Google account.")
		})
	}()
}

func (a *App) chGoogleDisconnect(g *chGoogleState) {
	if a.client == nil {
		return
	}
	g.busy, g.err, g.msg = true, "", ""
	client := a.client
	go func() {
		st, err := client.DisconnectGoogleWorkspace(a.ctx)
		a.update(func() {
			g.busy = false
			if err != nil {
				g.err = err.Error()
				return
			}
			g.syncFromStatus(st)
			g.authURL = ""
			g.msg = i18n.T("settings.google.msgDisconnected", "Disconnected personal Google OAuth.")
		})
	}()
}

// chGoogleAskAlmaSetup opens a fresh Alma chat pre-filled with a personal-account
// guided setup prompt (strictly for free personal @gmail.com accounts, never
// enterprise Workspace Internal mode).
func (a *App) chGoogleAskAlmaSetup(g *chGoogleState) {
	selected := g.selectedList()
	mode := g.effectiveMode()
	apiBase := "http://127.0.0.1:23001"
	if a.client != nil && strings.TrimSpace(a.client.Base) != "" {
		apiBase = strings.TrimRight(strings.TrimSpace(a.client.Base), "/")
	}
	redir := strings.TrimSpace(g.redirectURI)
	if redir == "" {
		redir = g.status.RedirectURI
	}
	if redir == "" {
		redir = apiBase + "/api/google-workspace/auth/callback"
	}

	var prompt string
	if mode == "browser" {
		svcText := strings.Join(selected, ", ")
		if svcText == "" {
			svcText = "the services I choose"
		}
		prompt = i18n.T(
			"settings.google.askAlmaPromptBrowser",
			"Please help me set up Personal Google Services using Zero-Setup Browser Sign-in mode (free personal @gmail.com account, no Google Cloud Console). Selected services: {{services}}. Check current status (`node scripts/gws.mjs status`), verify my browser login session for those services via `alma iab`, and confirm how to search/read/use them.",
			"services", svcText,
		)
	} else if len(selected) > 0 {
		prompt = i18n.T(
			"settings.google.askAlmaPromptSelected",
			"Please use the google-workspace skill to help me connect my FREE PERSONAL @gmail.com Google account (NOT enterprise Workspace) via OAuth API step by step. Only enable and connect these selected services: {{services}} (do NOT connect unselected services). Remember: for personal @gmail.com accounts, on OAuth Consent Screen choose External (NOT Internal) and add my @gmail.com under Test users. My callback Redirect URI is {{redirectUri}}. Check current status first (`node scripts/gws.mjs status`), help me enable only the needed APIs and import client_secret.json, then start authorization.",
			"services", strings.Join(selected, ", "),
			"redirectUri", redir,
		)
	} else {
		prompt = i18n.T(
			"settings.google.askAlmaPromptChoose",
			"Please use the google-workspace skill to help me connect my FREE PERSONAL @gmail.com Google account (NOT enterprise Workspace) step by step. First ask me which specific services I want to connect (Gmail, Google Drive, Google Docs, Google Sheets, Google Calendar — do NOT connect all at once) and whether I prefer Zero-Setup Browser Sign-in or free personal OAuth API (External + Test users, Redirect URI: {{redirectUri}}), save my choices via `node scripts/gws.mjs services`, and guide me through setup.",
			"redirectUri", redir,
		)
	}
	prompt += fmt.Sprintf("\n\n(Alma local API: %s — run `scripts/gws.mjs` from the `google-workspace` skill directory with `ALMA_API_URL=%s`, or call `%s/api/google-workspace/*` directly.)", apiBase, apiBase, apiBase)

	if a.draft == nil {
		a.draft = map[string]string{}
	}
	a.menusNewChatLink(prompt)
	a.closeSettings()
	a.rcRoot().menusShowWindow()
}

func (a *App) chGoogle(c *ui.Context, p *theme.Palette, st *chState) {
	T := i18n.T
	g := &st.gws
	if !g.loaded {
		a.chGoogleRefresh(g)
	}
	selected := g.selectedList()
	mode := g.effectiveMode()

	// Card 1: Connection Status + Mode Switcher + Alma-Assisted Setup
	sCard(c.Key("gws-status"), p, func() {
		ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(10).Wrap().Children(func() {
			ui.Column(c).Gap(2).Grow(1).MinWidth(220).Children(func() {
				d6H3(c, p, T("settings.google.heading", "Personal Google Services"))
				switch {
				case g.status.Connected:
					lbl := T("settings.google.connectedOAuth", "Connected (Personal OAuth API)")
					if g.status.Email != "" {
						lbl += " — " + g.status.Email
					}
					if len(g.status.GrantedServices) > 0 {
						lbl += " (" + gwsJoinServiceLabels(g.status.GrantedServices) + ")"
					}
					ui.Text(c, lbl).FontSize(textXs).TextColor(chEmerald)
				case mode == "browser" && g.status.BrowserSignedIn:
					lbl := T("settings.google.connectedBrowser", "Ready (Browser Sign-in Mode)")
					if len(selected) > 0 {
						lbl += " (" + gwsJoinServiceLabels(selected) + ")"
					}
					ui.Text(c, lbl).FontSize(textXs).TextColor(chEmerald)
				default:
					d6Xs(c, p, T("settings.google.notConnected", "Connect your personal @gmail.com services (no enterprise Google Workspace required). Choose a mode and select only the services you want below."))
				}
			})
			ui.Row(c).Gap(6).Shrink(0).Wrap().Children(func() {
				askStyle := btnPrimary
				if (mode == "oauth" && g.status.Connected && !g.status.NeedsReauth) || (mode == "browser" && g.status.BrowserSignedIn && len(selected) > 0) {
					askStyle = btnOutline
				}
				if d6SmButton(c.Key("gws-ask-alma"), p, askStyle, T("settings.google.askAlmaBtn", "Ask Alma to Set Up"), false).Clicked() {
					a.chGoogleAskAlmaSetup(g)
				}
				if d6SmButton(c.Key("gws-refresh"), p, btnOutline, T("common.refresh", "Refresh"), g.busy).Clicked() {
					a.chGoogleRefresh(g)
				}
				if g.status.Connected {
					if d6SmButton(c.Key("gws-disconnect"), p, btnOutline, T("settings.google.disconnect", "Disconnect OAuth"), g.busy).Clicked() {
						a.chGoogleDisconnect(g)
					}
				}
			})
		})

		// Mode selector bar: Browser Sign-in (Zero Setup) vs Personal OAuth API (Free @gmail.com)
		ui.Column(c.Key("gws-mode-box")).Margin(10, 0, 0, 0).Gap(6).Padding(10, 12).Radius(radiusMd).
			Border(1, p.Border).Background(p.Muted.Alpha(.35)).Children(func() {
			d6Sm(c, p, T("settings.google.modeHeading", "Connection Mode (Free Personal @gmail.com Supported)"))
			ui.Row(c).Gap(8).Wrap().Children(func() {
				brStyle := btnOutline
				if mode == "browser" {
					brStyle = btnPrimary
				}
				if d6SmButton(c.Key("gws-mode-browser"), p, brStyle, T("settings.google.modeBrowserBtn", "1. Browser Sign-in (Zero Setup)"), g.busy).Clicked() && mode != "browser" {
					a.chGoogleSetMode(g, "browser", nil, T("settings.google.msgModeBrowser", "Switched to Browser Sign-in mode (zero Google Cloud setup)."))
				}
				oaStyle := btnOutline
				if mode == "oauth" {
					oaStyle = btnPrimary
				}
				if d6SmButton(c.Key("gws-mode-oauth"), p, oaStyle, T("settings.google.modeOAuthBtn", "2. Personal Google OAuth API (Free, Full Read/Write)"), g.busy).Clicked() && mode != "oauth" {
					a.chGoogleSetMode(g, "oauth", nil, T("settings.google.msgModeOAuth", "Switched to Personal Google OAuth API mode (works with free @gmail.com — no enterprise Workspace needed)."))
				}
			})
			if mode == "browser" {
				d6Xs(c, p, T("settings.google.modeBrowserHint", "Easiest: sign in once inside Alma's built-in browser. Great for searching/reading Google Drive, Gmail, and Calendar. For heavy online editing of Google Docs/Sheets or Linux headless VPS, switch to Mode 2 (Personal OAuth API)."))
			} else {
				d6Xs(c, p, T("settings.google.modeOAuthHint", "Best for direct online editing of Google Docs/Sheets, fast Gmail/Calendar API, and Linux headless VPS. Works with any free personal @gmail.com account (no credit card or paid Google Workspace needed)."))
			}
		})

		if g.err != "" {
			ui.Text(c, g.err).Margin(8, 0, 0, 0).FontSize(textXs).TextColor(p.Destructive)
		} else if g.status.LastError != "" {
			ui.Text(c, g.status.LastError).Margin(8, 0, 0, 0).FontSize(textXs).TextColor(p.Destructive)
		} else if g.msg != "" {
			ui.Text(c, g.msg).Margin(8, 0, 0, 0).FontSize(textXs).TextColor(p.MutedForeground)
		}
	})

	// Card 2: Choose Individual Google Services (Applies to BOTH modes)
	sCard(c.Key("gws-services"), p, func() {
		ui.Column(c).Gap(6).Children(func() {
			d6H3(c, p, T("settings.google.servicesHeading", "Choose Services to Connect"))
			d6Xs(c, p, T("settings.google.servicesHint", "Only enable the personal Google services you want your assistant to access. Unselected services will not be requested or used."))
			for _, svc := range gwsServiceCatalog {
				id := svc.id
				checked := g.selected[id]
				granted := g.hasGranted(id)
				title := T(svc.labelKey, svc.labelDefault)
				if mode == "oauth" {
					if granted && checked {
						title += "  ·  " + T("settings.google.svcStatusAuthorized", "Authorized")
					} else if checked && g.status.Connected && !granted {
						title += "  ·  " + T("settings.google.svcStatusPendingAuth", "Pending re-auth")
					} else if !checked && granted {
						title += "  ·  " + T("settings.google.svcStatusWillRemove", "Will remove on re-auth")
					}
				} else if checked && g.status.BrowserSignedIn {
					title += "  ·  " + T("settings.google.svcStatusBrowserReady", "Browser ready")
				}
				desc := T(svc.descKey, svc.descDefault)
				if d6SwitchRow(c.Key("gws-svc-"+id), p, title, desc, checked) {
					a.chGoogleToggleService(g, id)
				}
			}
		})
	})

	// Mode 1: Zero-Setup Personal Browser Sign-in
	if mode == "browser" {
		sCard(c.Key("gws-browser-mode"), p, func() {
			ui.Column(c).Gap(8).Children(func() {
				d6H3(c, p, T("settings.google.browserHeading", "Personal Google Browser Sign-in (Zero Setup)"))
				d6Xs(c, p, T("settings.google.browserDesc", "Click below to sign in with your personal @gmail.com account inside Alma's browser window. Close the window after signing in — your session cookies sync automatically to Alma's In-App Browser."))

				ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
					if d6SmButton(c.Key("gws-browser-signin"), p, btnPrimary, T("settings.google.browserSignInBtn", "Sign in with Personal Google Account"), g.busy).Clicked() {
						a.chGoogleOpenBrowserSignIn(g, "")
					}
					if g.status.BrowserSignedIn {
						if d6SmButton(c.Key("gws-browser-clear"), p, btnOutline, T("settings.google.browserClearBtn", "Mark Not Signed In"), g.busy).Clicked() {
							f := false
							a.chGoogleSetMode(g, "browser", &f, T("settings.google.msgBrowserCleared", "Marked browser session as not signed in."))
						}
					} else {
						if d6SmButton(c.Key("gws-browser-mark"), p, btnOutline, T("settings.google.browserMarkReadyBtn", "Already Signed In"), g.busy).Clicked() {
							t := true
							a.chGoogleSetMode(g, "browser", &t, T("settings.google.msgBrowserSynced", "Personal Google browser session marked ready."))
						}
					}
				})

				// Quick-open buttons for selected services
				if len(selected) > 0 {
					ui.Column(c).Margin(4, 0, 0, 0).Gap(4).Children(func() {
						d6Xs(c, p, T("settings.google.browserQuickOpen", "Or open a specific service directly in Alma's browser to verify login:"))
						ui.Row(c).Gap(6).Wrap().Children(func() {
							for _, svc := range gwsServiceCatalog {
								if !g.selected[svc.id] {
									continue
								}
								s := svc
								if d6SmButton(c.Key("gws-open-"+s.id), p, btnOutline, T(s.labelKey, s.labelDefault), g.busy).Clicked() {
									a.chGoogleOpenBrowserSignIn(g, s.webURL)
								}
							}
						})
					})
				}

				ui.Column(c).Margin(4, 0, 0, 0).Gap(3).Padding(8, 10).Radius(radiusMd).
					Border(1, p.Border).Background(p.Muted.Alpha(.25)).Children(func() {
					d6Xs(c, p, T("settings.google.browserCapTitle", "What works in Browser Mode vs Personal OAuth API:"))
					d6Xs(c, p, T("settings.google.browserCapGood", "• Great in Browser Mode: searching & listing Google Drive, exporting/reading Docs & Sheets, checking Gmail & Calendar."))
					d6Xs(c, p, T("settings.google.browserCapLimit", "• Direct online editing of Google Docs / Google Sheets: Browser Mode can only do light canvas clicks or download-edit-reupload. For fast, accurate cell/document editing (or Linux headless VPS), switch to Mode 2 (Personal OAuth API)."))
				})
			})
		})
		return
	}

	// Mode 2: Free Personal @gmail.com OAuth API
	sCard(c.Key("gws-oauth-config"), p, func() {
		ui.Column(c).Gap(8).Children(func() {
			d6H3(c, p, T("settings.google.oauthHeading", "Personal Google OAuth2 Credentials (Free @gmail.com)"))

			// Personal account checklist (so users never get stuck on Enterprise/Internal!)
			ui.Column(c.Key("gws-personal-guide")).Gap(3).Padding(10, 12).Radius(radiusMd).
				Border(1, p.Border).Background(p.Muted.Alpha(.35)).Children(func() {
				d6Sm(c, p, T("settings.google.personalGuideTitle", "Personal @gmail.com Setup Tips (No Enterprise Workspace Needed)"))
				d6Xs(c, p, T("settings.google.personalGuideStep1", "1. Free Google Cloud Console project — no credit card or Workspace subscription required."))
				d6Xs(c, p, T("settings.google.personalGuideStep2", "2. On OAuth Consent Screen, pick \"External\" (NOT \"Internal\", which is enterprise-only), then add your own @gmail.com under \"Test users\"."))
				d6Xs(c, p, T("settings.google.personalGuideStep3", "3. Create a Desktop or Web OAuth Client ID, download client_secret_*.json, and paste it below (or click \"Ask Alma to Set Up\")."))
			})

			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				g3ShellInput(c.Key("gws-json-paste"), p, &g.jsonPaste, T("settings.google.jsonPastePlaceholder", "Paste downloaded client_secret_*.json here for one-click import")).Grow(1).MinWidth(200)
				if d6SmButton(c.Key("gws-json-import"), p, btnOutline, T("settings.google.importJsonBtn", "Import JSON"), g.busy || strings.TrimSpace(g.jsonPaste) == "").Clicked() {
					a.chGoogleImportJSON(g)
				}
			})

			g3ShellInput(c.Key("gws-cid"), p, &g.clientID, T("settings.google.clientId", "Google OAuth Client ID")).FillWidth()
			secPlaceholder := T("settings.google.clientSecret", "Google OAuth Client Secret")
			if g.status.HasClientSecret {
				secPlaceholder = T("settings.google.clientSecretSaved", "Saved (leave blank to keep existing secret)")
			}
			g3ShellInput(c.Key("gws-csec"), p, &g.clientSecret, secPlaceholder).FillWidth()
			g3ShellInput(c.Key("gws-redir"), p, &g.redirectURI, T("settings.google.redirectUri", "Redirect URI (default: http://127.0.0.1:23001/api/google-workspace/auth/callback)")).FillWidth()
			ui.Row(c).Justify(ui.End).Gap(8).Children(func() {
				if d6SmButton(c.Key("gws-save"), p, btnPrimary, T("settings.google.saveConfig", "Save Credentials"), g.busy).Clicked() {
					a.chGoogleSaveConfig(g)
				}
			})
		})
	})

	// Card 4: Authorize Personal Account & Headless VPS Manual Code Exchange
	sCard(c.Key("gws-auth"), p, func() {
		ui.Column(c).Gap(8).Children(func() {
			d6H3(c, p, T("settings.google.authorizeHeading", "Authorize Personal Google Account"))
			d6Xs(c, p, T("settings.google.authorizeHint", "On desktop, clicking Connect opens your browser and requests only your selected services. On a headless Linux VPS, open the generated URL on any device and paste the final redirected URL or code below."))

			connectLabel := T("settings.google.connectBtn", "Connect Selected Services")
			if g.status.Connected && g.status.NeedsReauth {
				connectLabel = T("settings.google.updateAuthBtn", "Update Authorization")
			} else if g.status.Connected {
				connectLabel = T("settings.google.reauthBtn", "Re-authorize Selected")
			}
			if len(selected) > 0 {
				connectLabel = fmt.Sprintf("%s (%d)", connectLabel, len(selected))
			}

			ui.Row(c).AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
				if d6SmButton(c.Key("gws-connect"), p, btnPrimary, connectLabel, g.busy || !g.status.Configured || len(selected) == 0).Clicked() {
					a.chGoogleStartAuth(g)
				}
				if len(selected) == 0 {
					d6Xs(c, p, T("settings.google.selectServiceHint", "Select at least one service above to enable authorization."))
				} else if !g.status.Configured {
					d6Xs(c, p, T("settings.google.saveCredsFirstHint", "Save OAuth credentials above (or ask Alma to set up) first."))
				}
			})
			if g.authURL != "" {
				ui.Box(c).FillWidth().Radius(radiusMd).Border(1, p.Border).Background(p.Muted.Alpha(.35)).Padding(6, 8).Children(func() {
					ui.Text(c, g.authURL).Font(theme.FontMono).FontSize(textXs).TextColor(p.Foreground).Selectable()
				})
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				g3ShellInput(c.Key("gws-code"), p, &g.manualCode, T("settings.google.manualCodePlaceholder", "Paste callback URL or authorization code (headless VPS)")).Grow(1).MinWidth(200)
				if d6SmButton(c.Key("gws-exchange"), p, btnOutline, T("settings.google.completeAuth", "Complete Auth"), g.busy || strings.TrimSpace(g.manualCode) == "").Clicked() {
					a.chGoogleExchange(g)
				}
			})
		})
	})
}
