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
}

var gwsServiceCatalog = []gwsServiceMeta{
	{
		id:           "gmail",
		labelKey:     "settings.google.svcGmail",
		labelDefault: "Gmail",
		descKey:      "settings.google.svcGmailDesc",
		descDefault:  "Read, search, draft, label, and send emails.",
	},
	{
		id:           "drive",
		labelKey:     "settings.google.svcDrive",
		labelDefault: "Google Drive",
		descKey:      "settings.google.svcDriveDesc",
		descDefault:  "Browse, search, upload, download, and organize Drive files.",
	},
	{
		id:           "docs",
		labelKey:     "settings.google.svcDocs",
		labelDefault: "Google Docs",
		descKey:      "settings.google.svcDocsDesc",
		descDefault:  "Read, create, and append content to Google Docs.",
	},
	{
		id:           "sheets",
		labelKey:     "settings.google.svcSheets",
		labelDefault: "Google Sheets",
		descKey:      "settings.google.svcSheetsDesc",
		descDefault:  "Read, create, update, and append spreadsheet rows.",
	},
	{
		id:           "calendar",
		labelKey:     "settings.google.svcCalendar",
		labelDefault: "Google Calendar",
		descKey:      "settings.google.svcCalendarDesc",
		descDefault:  "View, create, update, and delete calendar events.",
	},
}

type chGoogleState struct {
	loaded       bool
	busy         bool
	status       api.GoogleWorkspaceStatus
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
			if st.NeedsReauth {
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
			g.msg = i18n.T("settings.google.msgSaved", "Saved Google OAuth configuration.")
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
			g.msg = i18n.T("settings.google.msgJsonImported", "Imported Google OAuth credentials from JSON.")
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
			g.msg = i18n.T("settings.google.msgAuthStarted", "Authorization URL ready. Complete sign-in in your browser, or paste the callback URL / code below on a headless VPS.")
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
			g.msg = i18n.T("settings.google.msgConnected", "Connected Google Workspace account.")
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
			g.msg = i18n.T("settings.google.msgDisconnected", "Disconnected Google Workspace.")
		})
	}()
}

// chGoogleAskAlmaSetup opens a fresh Alma chat pre-filled with a guided setup
// prompt for Google Workspace, respecting the user's selected services so Alma
// never enables or links unwanted services.
func (a *App) chGoogleAskAlmaSetup(g *chGoogleState) {
	selected := g.selectedList()
	redir := strings.TrimSpace(g.redirectURI)
	if redir == "" {
		redir = g.status.RedirectURI
	}
	if redir == "" {
		redir = "http://127.0.0.1:23001/api/google-workspace/auth/callback"
	}

	var prompt string
	if len(selected) > 0 {
		prompt = i18n.T(
			"settings.google.askAlmaPromptSelected",
			"Please use the google-workspace skill to help me set up and install Google Workspace integration step by step. Only enable and connect these selected services: {{services}} (do NOT connect unselected Google services). My callback Redirect URI is {{redirectUri}}. Check current status first (`node scripts/gws.mjs status`), help me enable only the needed Google Cloud APIs and OAuth credentials (or import client_secret.json), and start authorization when ready.",
			"services", strings.Join(selected, ", "),
			"redirectUri", redir,
		)
	} else {
		prompt = i18n.T(
			"settings.google.askAlmaPromptChoose",
			"Please use the google-workspace skill to help me set up Google Workspace integration step by step. First ask me which specific services I want to connect (Gmail, Google Drive, Google Docs, Google Sheets, Google Calendar — do NOT connect all of them at once), save my choices via `node scripts/gws.mjs services`, then help me set up OAuth credentials (Redirect URI: {{redirectUri}}) or browser automation fallback and complete authorization.",
			"redirectUri", redir,
		)
	}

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

	// Card 1: Connection Status + Alma-Assisted Setup Preflight
	sCard(c.Key("gws-status"), p, func() {
		ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(10).Wrap().Children(func() {
			ui.Column(c).Gap(2).Grow(1).MinWidth(220).Children(func() {
				d6H3(c, p, T("settings.google.heading", "Google Workspace"))
				if g.status.Connected {
					lbl := T("settings.google.connected", "Connected")
					if g.status.Email != "" {
						lbl += " — " + g.status.Email
					}
					if len(g.status.GrantedServices) > 0 {
						lbl += " (" + gwsJoinServiceLabels(g.status.GrantedServices) + ")"
					}
					ui.Text(c, lbl).FontSize(textXs).TextColor(chEmerald)
				} else {
					d6Xs(c, p, T("settings.google.notConnected", "Not connected via OAuth. Choose the services you want below, or let Alma guide you through setup."))
				}
			})
			ui.Row(c).Gap(6).Shrink(0).Wrap().Children(func() {
				askStyle := btnPrimary
				if g.status.Connected && !g.status.NeedsReauth {
					askStyle = btnOutline
				}
				if d6SmButton(c.Key("gws-ask-alma"), p, askStyle, T("settings.google.askAlmaBtn", "Ask Alma to Set Up"), false).Clicked() {
					a.chGoogleAskAlmaSetup(g)
				}
				if d6SmButton(c.Key("gws-refresh"), p, btnOutline, T("common.refresh", "Refresh"), g.busy).Clicked() {
					a.chGoogleRefresh(g)
				}
				if g.status.Connected {
					if d6SmButton(c.Key("gws-disconnect"), p, btnOutline, T("settings.google.disconnect", "Disconnect"), g.busy).Clicked() {
						a.chGoogleDisconnect(g)
					}
				}
			})
		})

		// Preflight setup checklist
		ui.Column(c.Key("gws-preflight")).Margin(10, 0, 0, 0).Gap(5).Padding(10, 12).Radius(radiusMd).
			Border(1, p.Border).Background(p.Muted.Alpha(.35)).Children(func() {
			d6Sm(c, p, T("settings.google.setupCheckHeading", "Google Workspace Setup Guide"))
			// 1. Selected services
			if len(selected) > 0 {
				ui.Text(c, "✓ "+T("settings.google.checkServicesOk", "Selected services: {{services}}", "services", gwsJoinServiceLabels(selected))).
					FontSize(textXs).TextColor(chEmerald)
			} else {
				ui.Text(c, "! "+T("settings.google.checkServicesMissing", "No Google services selected yet — toggle only the services you want to connect below.")).
					FontSize(textXs).TextColor(p.Destructive)
			}
			// 2. OAuth credentials
			if g.status.Configured {
				ui.Text(c, "✓ "+T("settings.google.checkCredsOk", "OAuth2 Client credentials configured")).
					FontSize(textXs).TextColor(chEmerald)
			} else {
				ui.Text(c, "! "+T("settings.google.checkCredsMissing", "OAuth2 credentials not set yet — click \"Ask Alma to Set Up\" for guided installation, or paste client_secret.json below.")).
					FontSize(textXs).TextColor(p.Destructive)
			}
			// 3. Account authorization
			if g.status.Connected && !g.status.NeedsReauth {
				ui.Text(c, "✓ "+T("settings.google.checkAuthOk", "Account authorized and synced with selected services")).
					FontSize(textXs).TextColor(chEmerald)
			} else if g.status.Connected && g.status.NeedsReauth {
				ui.Text(c, "! "+T("settings.google.checkAuthReauth", "Selected services changed — click \"Update Authorization\" below to apply new permissions.")).
					FontSize(textXs).TextColor(p.Destructive)
			} else {
				ui.Text(c, "! "+T("settings.google.checkAuthMissing", "Google account not authorized yet — connect after selecting services and saving credentials.")).
					FontSize(textXs).TextColor(p.MutedForeground)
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

	// Card 2: Choose Individual Google Services to Connect
	sCard(c.Key("gws-services"), p, func() {
		ui.Column(c).Gap(6).Children(func() {
			d6H3(c, p, T("settings.google.servicesHeading", "Choose Services to Connect"))
			d6Xs(c, p, T("settings.google.servicesHint", "Only connect the Google services you actually need. Unselected services will not be requested during OAuth and cannot be called by API."))
			for _, svc := range gwsServiceCatalog {
				id := svc.id
				checked := g.selected[id]
				granted := g.hasGranted(id)
				title := T(svc.labelKey, svc.labelDefault)
				if granted && checked {
					title += "  ·  " + T("settings.google.svcStatusAuthorized", "Authorized")
				} else if checked && g.status.Connected && !granted {
					title += "  ·  " + T("settings.google.svcStatusPendingAuth", "Pending re-auth")
				} else if !checked && granted {
					title += "  ·  " + T("settings.google.svcStatusWillRemove", "Will remove on re-auth")
				}
				desc := T(svc.descKey, svc.descDefault)
				if d6SwitchRow(c.Key("gws-svc-"+id), p, title, desc, checked) {
					a.chGoogleToggleService(g, id)
				}
			}
		})
	})

	// Card 3: OAuth2 Client Credentials + JSON Quick Import
	sCard(c.Key("gws-oauth-config"), p, func() {
		ui.Column(c).Gap(8).Children(func() {
			d6H3(c, p, T("settings.google.oauthHeading", "OAuth2 Credentials"))
			d6Xs(c, p, T("settings.google.oauthHint", "Create a Desktop or Web OAuth client in Google Cloud Console (or click \"Ask Alma to Set Up\" above), then paste the downloaded client_secret.json or fill in the fields below."))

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

	// Card 4: Connect Selected Services & Headless VPS Manual Code Exchange
	sCard(c.Key("gws-auth"), p, func() {
		ui.Column(c).Gap(8).Children(func() {
			d6H3(c, p, T("settings.google.authorizeHeading", "Authorize Account"))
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
