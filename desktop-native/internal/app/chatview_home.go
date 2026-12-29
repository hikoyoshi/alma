package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

var (
	cvHomeIPlan  = lucideStroke(`<path d="M8 2v4"></path><path d="M16 2v4"></path><rect width="18" height="18" x="3" y="4" rx="2"></rect><path d="M3 10h18"></path><path d="m9 16 2 2 4-4"></path>`, "1.8")
	cvHomeIMail  = lucideStroke(`<rect width="20" height="16" x="2" y="4" rx="2"></rect><path d="m22 7-8.97 5.7a1.94 1.94 0 0 1-2.06 0L2 7"></path>`, "1.8")
	cvHomeIDrive = lucideStroke(`<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"></path><path d="M14 2v4a2 2 0 0 0 2 2h4"></path><path d="M10 9H8"></path><path d="M16 13H8"></path><path d="M16 17H8"></path>`, "1.8")
	cvHomeIWeb   = lucideStroke(`<circle cx="12" cy="12" r="10"></circle><path d="M12 2a14.5 14.5 0 0 0 0 20 14.5 14.5 0 0 0 0-20"></path><path d="M2 12h20"></path>`, "1.8")
)

// cvNoModelCTA is the home screen's guidance when no model is usable
// (Main.tsx's hasNoProviders block); a thread's composer has a line for it
// (cmpNoModelHint). Providers are refetched whenever the model list changes
// (a provider was added or removed), the stand-in for useProviders' SWR
// revalidation, and when a provider change was seen on the socket.
func (a *App) cvNoModelCTA(c *ui.Context, p *theme.Palette) {
	if a.client == nil || a.routed != "" {
		return // a secondary split pane gets the composer hint only
	}
	a.cvProvCheck()
	a.cvNoModelGuide(c, p)
}

// cvProvCheck refreshes the provider list when the model list changed or
// providers may have changed, so the guidance knows whether to offer
// connecting a provider or enabling a model.
func (a *App) cvProvCheck() {
	cl := a.client
	if cl == nil {
		return
	}
	if a.cv.provChecked && a.cv.provModels == len(a.models) && !a.cv.provDirty {
		return
	}
	a.cv.provChecked, a.cv.provModels, a.cv.provDirty = true, len(a.models), false
	go func() {
		ps, err := cl.Providers(a.ctx)
		a.update(func() {
			if err == nil {
				a.cv.provNone = len(ps) == 0
			}
			a.cv.provKnown = true
		})
	}()
}

// cvNoModel reports whether there is no usable model: the model list has
// loaded empty, or there are no providers at all.
func (a *App) cvNoModel() bool {
	if len(a.models) > 0 {
		return false
	}
	return a.modelsLoaded || (a.cv.provKnown && a.cv.provNone)
}

// cvNoModelGuide renders the friendly Manty setup banner with 1-click buttons
// to configure AI models or set up a Pi subscription assistant, plus the
// one-step quick setup card when no providers exist yet.
func (a *App) cvNoModelGuide(c *ui.Context, p *theme.Palette) {
	if !a.cvNoModel() {
		return
	}
	name := a.mantyName()
	title := i18n.T("main.setupBannerTitle", "Connect an AI model to wake up {{name}}", "name", name)
	desc := i18n.T("main.setupBannerDesc", "Add an AI provider API key, sign in, or set up a Pi subscription assistant to start chatting.")
	if a.cv.provKnown && !a.cv.provNone {
		title = i18n.T("main.quickSetup.noEnabledTitle", "No models are enabled")
		desc = i18n.T("main.setupBannerEnableDesc", "Enable at least one model in Settings, or set up a Pi subscription assistant.")
	}
	ui.Column(c.Key("manty-setup-banner")).WidthPercent(100).MaxWidth(560).MinWidth(0).Margin(20, 0, 0, 0).
		Padding(16, 18).Gap(10).Radius(radiusXl).Background(p.Card).Border(1, p.Border).Children(func() {
		ui.Column(c).Gap(3).Children(func() {
			ui.Text(c, title).FontSize(textSm).FontWeight(600).LineHeight(lhSm).TextColor(p.Foreground)
			ui.Text(c, desc).FontSize(textXs).LineHeight(1.45).TextColor(p.MutedForeground)
		})
		ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
			if sButton(c.Key("manty-setup-models"), p, btnPrimary, i18n.T("main.setupModelsBtn", "Configure AI Models"), false).Clicked() {
				a.showSettings("providers", "")
			}
			if sButton(c.Key("manty-setup-pi"), p, btnOutline, i18n.T("main.setupPiBtn", "Set up Pi Assistant"), false).Clicked() {
				a.showSettings("bots", "")
			}
		})
	})
	if a.cv.provKnown && a.cv.provNone {
		a.frQuickSetup(c, p) // fr_quicksetup.go: connect a local provider or paste API key in one step
	}
}

type mantyStarter struct {
	id         string
	icon       *ui.SVG
	titleKey   string
	titleDef   string
	descKey    string
	descDef    string
	promptKey  string
	promptDef  string
}

var mantyStarters = []mantyStarter{
	{
		id:        "plan",
		icon:      cvHomeIPlan,
		titleKey:  "main.starterPlanTitle",
		titleDef:  "Plan my day",
		descKey:   "main.starterPlanDesc",
		descDef:   "Interactive checklist & schedule",
		promptKey: "main.starterPlanPrompt",
		promptDef: "Help me plan my day with an interactive checklist and time-blocked schedule. Ask me about my top priorities first.",
	},
	{
		id:        "email",
		icon:      cvHomeIMail,
		titleKey:  "main.starterEmailTitle",
		titleDef:  "Draft an email",
		descKey:   "main.starterEmailDesc",
		descDef:   "Review & edit before sending",
		promptKey: "main.starterEmailPrompt",
		promptDef: "Help me draft an email. Ask me who it's for and the key points, then present an interactive confirmation card so I can review and edit before sending.",
	},
	{
		id:        "drive",
		icon:      cvHomeIDrive,
		titleKey:  "main.starterDriveTitle",
		titleDef:  "Organize Drive & docs",
		descKey:   "main.starterDriveDesc",
		descDef:   "Find files, summarize docs or sheets",
		promptKey: "main.starterDrivePrompt",
		promptDef: "Check my Google Drive to find recent documents or spreadsheets and help me organize or summarize what needs attention.",
	},
	{
		id:        "web",
		icon:      cvHomeIWeb,
		titleKey:  "main.starterWebTitle",
		titleDef:  "Research on the web",
		descKey:   "main.starterWebDesc",
		descDef:   "Search, compare & summarize",
		promptKey: "main.starterWebPrompt",
		promptDef: "Search the web to compare options and summarize key findings on a topic I choose. Ask me what I'd like to research today.",
	},
}

// cvMantyStarters renders a clean 2-column grid of one-click personal assistant
// starter cards under the Home composer.
func (a *App) cvMantyStarters(c *ui.Context, p *theme.Palette) {
	if a.client == nil || a.routed != "" {
		return
	}
	busy := a.cmp.submitting || a.pickModel() == ""
	ui.Column(c.Key("manty-starters")).WidthPercent(100).MaxWidth(560).MinWidth(0).Margin(18, 0, 0, 0).Gap(10).Children(func() {
		for rowIdx := 0; rowIdx < len(mantyStarters); rowIdx += 2 {
			end := min(rowIdx+2, len(mantyStarters))
			ui.Row(c.Key("manty-starter-row-"+itoa(rowIdx))).FillWidth().Gap(10).AlignItems(ui.Stretch).Children(func() {
				for _, st := range mantyStarters[rowIdx:end] {
					a.cvMantyStarterCard(c, p, st, busy)
				}
			})
		}
	})
}

func (a *App) cvMantyStarterCard(c *ui.Context, p *theme.Palette, st mantyStarter, busy bool) {
	title := i18n.T(st.titleKey, st.titleDef)
	desc := i18n.T(st.descKey, st.descDef)
	prompt := i18n.T(st.promptKey, st.promptDef)
	b := ui.ButtonBase(c.Key("manty-starter-"+st.id)).Grow(1).Basis(0).MinWidth(0).
		Padding(12, 14).Radius(radiusXl).AlignItems(ui.Start).Justify(ui.Start).
		Label(title).Tooltip(desc).Disabled(busy)
	hov := b.Hovered() && !busy
	bg, bd := p.Card, p.Border
	if hov {
		bg = rowHover(p)
		bd = p.Primary.Alpha(0.45)
	}
	b.Background(bg).Border(1, bd).Transition(colorFade(hoverDuration))
	mgPress(b, .98, b.Pressed() && !busy)
	b.Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Start).FillWidth().Children(func() {
			ui.Box(c).Size(28, 28).Radius(radiusMd).Background(p.Primary.Alpha(0.1)).
				AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
				ui.Icon(c, st.icon).Size(15, 15).TextColor(p.Primary)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, title).FontSize(textSm).FontWeight(500).LineHeight(1.35).
					TextColor(p.Foreground).TextAlign(ui.Start).MaxLines(1).Ellipsis("…")
				ui.Text(c, desc).FontSize(textXs).LineHeight(1.35).
					TextColor(p.MutedForeground).TextAlign(ui.Start).MaxLines(2).Ellipsis("…")
			})
		})
	})
	if b.Clicked() && !busy {
		if a.client == nil || a.socket == nil {
			a.showToast(i18n.T("chat.serverStarting", "Starting the Manty server…"))
			return
		}
		a.cmpCreateAndSend(prompt, nil)
	}
}
