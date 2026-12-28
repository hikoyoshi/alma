package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

type chGoogleState struct {
	loaded       bool
	busy         bool
	status       api.GoogleWorkspaceStatus
	clientID     string
	clientSecret string
	redirectURI  string
	authURL      string
	authState    string
	manualCode   string
	msg          string
	err          string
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
			g.status = st
			if g.clientID == "" {
				g.clientID = st.ClientID
			}
			if g.redirectURI == "" {
				g.redirectURI = st.RedirectURI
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
	go func() {
		st, err := client.SaveGoogleWorkspaceConfig(a.ctx, cid, sec, redir)
		a.update(func() {
			g.busy = false
			if err != nil {
				g.err = err.Error()
				return
			}
			g.status = st
			g.clientSecret = ""
			g.redirectURI = st.RedirectURI
			g.msg = i18n.T("settings.google.msgSaved", "Saved Google OAuth configuration.")
		})
	}()
}

func (a *App) chGoogleStartAuth(g *chGoogleState) {
	if a.client == nil {
		return
	}
	g.busy, g.err, g.msg = true, "", ""
	client := a.client
	redir := strings.TrimSpace(g.redirectURI)
	go func() {
		res, err := client.StartGoogleWorkspaceAuth(a.ctx, redir)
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
			g.status = st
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
			g.status = st
			g.authURL = ""
			g.msg = i18n.T("settings.google.msgDisconnected", "Disconnected Google Workspace.")
		})
	}()
}

func (a *App) chGoogle(c *ui.Context, p *theme.Palette, st *chState) {
	T := i18n.T
	g := &st.gws
	if !g.loaded {
		a.chGoogleRefresh(g)
	}

	// Card 1: Connection Status
	sCard(c.Key("gws-status"), p, func() {
		ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(10).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				d6H3(c, p, T("settings.google.heading", "Google Workspace (Gmail, Drive, Docs, Sheets, Calendar)"))
				if g.status.Connected {
					lbl := T("settings.google.connected", "Connected")
					if g.status.Email != "" {
						lbl += " — " + g.status.Email
					}
					ui.Text(c, lbl).FontSize(textXs).TextColor(chEmerald)
				} else {
					d6Xs(c, p, T("settings.google.notConnected", "Not connected via OAuth. Assistants can still use browser automation as fallback."))
				}
			})
			ui.Row(c).Gap(6).Children(func() {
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
		if g.err != "" {
			ui.Text(c, g.err).Margin(8, 0, 0, 0).FontSize(textXs).TextColor(p.Destructive)
		} else if g.status.LastError != "" {
			ui.Text(c, g.status.LastError).Margin(8, 0, 0, 0).FontSize(textXs).TextColor(p.Destructive)
		} else if g.msg != "" {
			ui.Text(c, g.msg).Margin(8, 0, 0, 0).FontSize(textXs).TextColor(p.MutedForeground)
		}
	})

	// Card 2: OAuth2 Client Credentials
	sCard(c.Key("gws-oauth-config"), p, func() {
		ui.Column(c).Gap(8).Children(func() {
			d6H3(c, p, T("settings.google.oauthHeading", "OAuth2 Credentials"))
			d6Xs(c, p, T("settings.google.oauthHint", "Create a Desktop or Web OAuth client in Google Cloud Console and add the Redirect URI below."))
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

	// Card 3: Connect & Headless VPS Manual Code Exchange
	sCard(c.Key("gws-auth"), p, func() {
		ui.Column(c).Gap(8).Children(func() {
			d6H3(c, p, T("settings.google.authorizeHeading", "Authorize Account"))
			d6Xs(c, p, T("settings.google.authorizeHint", "On desktop, clicking Connect opens your browser and completes automatically. On a headless Linux VPS, open the generated URL on any device and paste the final redirected URL or code below."))
			ui.Row(c).Gap(8).Children(func() {
				if d6SmButton(c.Key("gws-connect"), p, btnPrimary, T("settings.google.connectBtn", "Connect Google Account"), g.busy || !g.status.Configured).Clicked() {
					a.chGoogleStartAuth(g)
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
