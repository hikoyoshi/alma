package app

// Pi Agent Bot DM composer controls: in a 1:1 DM with a Pi-runtime bot,
// replace the Alma LLM model & reasoning pickers with Pi's own model and
// --thinking selectors, writing changes directly to the bot's runtimeConfig
// so they take effect immediately on the next turn without leaving chat.

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

type cmpPiState struct {
	status        api.PiSetupStatus
	loaded        bool
	loading       bool
	loadedAt      time.Time
	loadedBin     string
	saving        bool
	modelP        cmpHover
	modelSkipClk  bool
	thinkP        cmpHover
	thinkSkipClk  bool
}

type piThinkingOpt struct {
	value string
	label string
	short string
}

var piThinkingOpts = []piThinkingOpt{
	{value: "", label: "Pi Default", short: "Auto"},
	{value: "off", label: "Off", short: "Off"},
	{value: "minimal", label: "Minimal", short: "Min"},
	{value: "low", label: "Low", short: "Low"},
	{value: "medium", label: "Medium", short: "Med"},
	{value: "high", label: "High", short: "High"},
	{value: "xhigh", label: "Extra High", short: "XHigh"},
}

func piThinkingShort(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	for _, o := range piThinkingOpts {
		if o.value == v {
			return o.short
		}
	}
	if v == "" {
		return "Auto"
	}
	return v
}

// piDMBot returns the Pi-runtime BotProfile if threadID is a 1:1 DM with a Pi bot.
// Bot rooms and standard Alma-runtime bots return nil.
func (a *App) piDMBot(threadID string) *api.BotProfile {
	if threadID == "" || a.botRoomFor(threadID) != nil {
		return nil
	}
	b := a.botDMFor(threadID)
	if b == nil || !strings.EqualFold(strings.TrimSpace(b.Runtime), "pi") {
		return nil
	}
	return b
}

func piBotModel(bot *api.BotProfile) string {
	if bot == nil || bot.RuntimeConfig == nil {
		return ""
	}
	m, _ := bot.RuntimeConfig["model"].(string)
	m = strings.TrimSpace(m)
	p, _ := bot.RuntimeConfig["provider"].(string)
	p = strings.TrimSpace(p)
	if p != "" && m != "" && !strings.Contains(m, "/") {
		return p + "/" + m
	}
	return m
}

func piBotThinking(bot *api.BotProfile) string {
	if bot == nil || bot.RuntimeConfig == nil {
		return ""
	}
	t, _ := bot.RuntimeConfig["thinking"].(string)
	return strings.ToLower(strings.TrimSpace(t))
}

func piBotBinary(bot *api.BotProfile) string {
	if bot == nil || bot.RuntimeConfig == nil {
		return ""
	}
	b, _ := bot.RuntimeConfig["binary"].(string)
	return strings.TrimSpace(b)
}

func (a *App) cmpEnsurePiStatus(customBin string, force bool) {
	if a.client == nil {
		return
	}
	ps := &a.cmp.pi
	if ps.loading {
		return
	}
	if !force && ps.loaded && ps.loadedBin == customBin && time.Since(ps.loadedAt) < 60*time.Second {
		return
	}
	ps.loading = true
	ps.loadedBin = customBin
	client := a.client
	go func() {
		st, err := client.PiRuntimeStatus(a.ctx, customBin)
		a.update(func() {
			ps.loading = false
			if err == nil {
				ps.status = st
				ps.loaded = true
				ps.loadedAt = time.Now()
			}
		})
	}()
}

// cmpPiUpdateConfig updates a Pi bot's runtimeConfig.model and/or
// runtimeConfig.thinking via PATCH /api/bots/:id while preserving all other
// runtimeConfig keys (cwd, binary, env, args, etc.).
func (a *App) cmpPiUpdateConfig(bot *api.BotProfile, modelPtr, thinkingPtr *string) {
	if a.client == nil || bot == nil {
		return
	}
	cfg := map[string]any{}
	for k, v := range bot.RuntimeConfig {
		cfg[k] = v
	}
	if modelPtr != nil {
		v := strings.TrimSpace(*modelPtr)
		delete(cfg, "provider") // let resolvePiConfig split provider/model cleanly
		if v == "" {
			delete(cfg, "model")
		} else {
			cfg["model"] = v
		}
	}
	if thinkingPtr != nil {
		v := strings.ToLower(strings.TrimSpace(*thinkingPtr))
		if v == "" {
			delete(cfg, "thinking")
		} else {
			cfg["thinking"] = v
		}
	}
	// Optimistic update so the composer chip updates immediately.
	if len(cfg) == 0 {
		bot.RuntimeConfig = nil
	} else {
		bot.RuntimeConfig = cfg
	}
	var patchVal any
	if len(cfg) > 0 {
		patchVal = cfg
	}
	patch := map[string]any{"runtimeConfig": patchVal}
	botID := bot.ID
	client := a.client
	a.cmp.pi.saving = true
	go func() {
		updated, err := client.UpdateBot(a.ctx, botID, patch)
		a.update(func() {
			a.cmp.pi.saving = false
			if err != nil {
				a.showToast(err.Error())
				return
			}
			if updated != nil {
				a.botPut(updated)
				a.botsChanged()
			}
		})
	}()
}

// cmpPiThinking renders the Pi --thinking strength trigger & popover in a Pi Bot DM.
func (a *App) cmpPiThinking(c *ui.Context, p *theme.Palette, key string, bot *api.BotProfile) {
	cur := piBotThinking(bot)
	active := cur != "" && cur != "off"
	fg := p.MutedForeground
	if active {
		fg = p.Foreground.Alpha(0.85)
	}
	h := &a.cmp.pi.thinkP
	h.top = true
	mine := h.owner == key
	label := i18n.T("bots.pi.thinking", "Pi Thinking")
	b := cmpAction(c.Key("pi-think-btn"), p, label, false)
	if (b.Hovered() || (h.open && mine)) && fg != p.Foreground {
		fg = p.Foreground
	}
	if h.open && mine {
		b.Background(rowHover(p))
	}
	b.Tooltip(label + ": " + piThinkingShort(cur)).Children(func() {
		ui.Icon(c, cmpLightbulb).Size(13, 13).TextColor(fg)
		ui.Text(c, piThinkingShort(cur)).FontSize(11).FontWeight(500).LineHeight(1).TextColor(fg)
	})
	if b.Clicked() {
		switch {
		case a.cmp.pi.thinkSkipClk && mine:
			a.cmp.pi.thinkSkipClk = false
		case !mine:
			a.cmp.pi.thinkSkipClk = false
			h.owner, h.open = key, true
			h.gen++
		default:
			h.open = !h.open
			h.gen++
		}
	}
	if h.owner != key {
		return
	}
	wasOpen := h.open
	a.cmpCard(c.Key("pi-think-card"), p, b, h, 224, 8, func(panel ui.Element) {
		panel.Children(func() {
			ui.Column(c).Padding(9.75, 13).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
				ui.Text(c, label).FontSize(textSm).FontWeight(500).LineHeight(1.25).TextColor(p.Foreground)
				ui.Text(c, i18n.T("bots.pi.thinkingDesc", "Sets Pi --thinking level for this bot (applies immediately on the next reply).")).
					FontSize(textXs).LineHeight(1.375).TextColor(p.MutedForeground).Margin(3.25, 0, 0, 0)
			})
			ui.Column(c).Padding(6.5, 13).Gap(2).Children(func() {
				for _, opt := range piThinkingOpts {
					o := opt
					sel := cur == o.value
					row := ui.ButtonBase(c.Key("pi-th-"+o.short)).Margin(0, -6.5).Padding(5.5, 6.5).Gap(8).Radius(radiusMd).
						AlignItems(ui.Center).Label(o.label)
					if row.Hovered() {
						row.Background(rowHover(p))
					}
					row.Transition(colorFade(hoverDuration)).Children(func() {
						cmpCheckBox(c, p, sel)
						ui.Text(c, o.label).FontSize(textSm).FontWeight(500).LineHeight(1.25).TextColor(p.Foreground)
					})
					if row.Clicked() {
						val := o.value
						h.open = false
						h.gen++
						if !sel {
							a.cmpPiUpdateConfig(bot, nil, &val)
						}
					}
				}
			})
		})
	})
	if wasOpen && !h.open && b.Hovered() {
		a.cmp.pi.thinkSkipClk = true
	}
}

// cmpPiModelChip renders the Pi bot's active model chip & picker popover in a Pi Bot DM.
func (a *App) cmpPiModelChip(c *ui.Context, p *theme.Palette, key string, bot *api.BotProfile, showLabel bool) {
	bin := piBotBinary(bot)
	a.cmpEnsurePiStatus(bin, false)
	ps := &a.cmp.pi

	cur := piBotModel(bot)
	defModel := strings.TrimSpace(ps.status.DefaultModel)
	if defModel != "" && ps.status.DefaultProvider != "" && !strings.HasPrefix(defModel, ps.status.DefaultProvider+"/") {
		defModel = ps.status.DefaultProvider + "/" + defModel
	}

	display := cur
	if display == "" {
		if defModel != "" {
			display = defModel
		} else {
			display = i18n.T("bots.pi.defaultShort", "Pi default")
		}
	}
	chipLabel := display
	if _, short, ok := strings.Cut(chipLabel, "/"); ok && short != "" {
		chipLabel = short
	}

	h := &a.cmp.pi.modelP
	h.top = true
	mine := h.owner == key
	open := h.open && mine

	b := ui.ButtonBase(c.Key("pi-model-btn")).Height(29.3).Radius(radiusMd).PaddingStart(8).PaddingEnd(9.8).
		AlignItems(ui.Center).Label("Pi Model: " + display).Tooltip("Pi: " + display).MinWidth(0).Shrink(1)
	fg := p.Foreground.Alpha(0.85)
	if b.Hovered() || open {
		b.Background(rowHover(p))
		fg = p.Foreground
	}
	mgPress(b, .97, b.Pressed())
	b.Transition(colorFade(150 * time.Millisecond)).Children(func() {
		ui.Box(c.Key("pi-tag")).Padding(1.5, 5).Radius(4).Background(p.Primary.Alpha(0.14)).Shrink(0).Children(func() {
			ui.Text(c, "Pi").FontSize(10.5).FontWeight(600).LineHeight(1.1).TextColor(p.Primary)
		})
		if showLabel || chipLabel != "" {
			ui.Text(c.Key("lbl"), chipLabel).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(fg).
				MarginStart(5).MaxLines(1).Ellipsis("…").MaxWidth(200).MinWidth(0)
		}
		if showLabel {
			ch := ui.Icon(c.Key("chev"), luChevronDown).Size(iconSize, iconSize).TextColor(p.Foreground).Opacity(0.4).MarginStart(4.9).Shrink(0)
			mcChevron(c, ch, open)
		}
	})
	if b.Clicked() {
		switch {
		case a.cmp.pi.modelSkipClk && mine:
			a.cmp.pi.modelSkipClk = false
		case !mine:
			a.cmp.pi.modelSkipClk = false
			h.owner, h.open = key, true
			h.gen++
			a.cmpEnsurePiStatus(bin, false)
		default:
			h.open = !h.open
			h.gen++
			if h.open {
				a.cmpEnsurePiStatus(bin, false)
			}
		}
	}
	if h.owner != key {
		return
	}
	wasOpen := h.open
	a.cmpCard(c.Key("pi-model-card"), p, b, h, 300, 8, func(panel ui.Element) {
		panel.Children(func() {
			ui.Row(c).Padding(9.75, 13).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Column(c).Children(func() {
					ui.Text(c, i18n.T("bots.pi.modelTitle", "Pi Model")).FontSize(textSm).FontWeight(500).LineHeight(1.25).TextColor(p.Foreground)
					ui.Text(c, i18n.T("bots.pi.modelDesc", "Applies directly to this Pi bot.")).
						FontSize(textXs).LineHeight(1.3).TextColor(p.MutedForeground).Margin(2, 0, 0, 0)
				})
				ref := ui.ButtonBase(c.Key("pi-model-refresh")).Padding(3, 7).Radius(radiusSm).Border(1, p.Border).
					Label(i18n.T("common.refresh", "Refresh")).Disabled(ps.loading)
				if ref.Hovered() && !ps.loading {
					ref.Background(rowHover(p))
				}
				ref.Children(func() {
					lbl := i18n.T("common.refresh", "Refresh")
					if ps.loading {
						lbl = "…"
					}
					ui.Text(c, lbl).FontSize(textXs).TextColor(p.MutedForeground)
				})
				if ref.Clicked() && !ps.loading {
					a.cmpEnsurePiStatus(bin, true)
				}
			})

			type piItem struct {
				id    string
				label string
				sub   string
			}
			defItemLabel := i18n.T("settings.bots.piModelDefault", "Pi default (settings.json)")
			if defModel != "" {
				defItemLabel = i18n.T("settings.bots.piModelDefaultNamed", "Pi default ({{model}})", "model", defModel)
			}
			items := []piItem{{id: "", label: defItemLabel}}
			seen := map[string]bool{"": true}
			for _, m := range ps.status.Models {
				if m.ID == "" || seen[m.ID] {
					continue
				}
				seen[m.ID] = true
				lbl := m.Model
				if lbl == "" {
					lbl = m.ID
				}
				items = append(items, piItem{id: m.ID, label: lbl, sub: m.Provider})
			}
			if cur != "" && !seen[cur] {
				prov, mod, _ := strings.Cut(cur, "/")
				if mod == "" {
					mod, prov = cur, ""
				}
				items = append(items, piItem{id: cur, label: mod, sub: prov})
			}

			ui.Scroll(c).MaxHeight(300).Children(func() {
				ui.Column(c).Padding(6.5, 13).Gap(2).Children(func() {
					for i, it := range items {
						item := it
						sel := cur == item.id
						row := ui.ButtonBase(c.Key("pi-m-"+itoa(i))).Margin(0, -6.5).Padding(5.5, 6.5).Gap(8).Radius(radiusMd).
							AlignItems(ui.Center).Label(item.label)
						if row.Hovered() {
							row.Background(rowHover(p))
						}
						row.Transition(colorFade(hoverDuration)).Children(func() {
							cmpCheckBox(c, p, sel)
							ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
								ui.Text(c, item.label).FontSize(textSm).FontWeight(500).LineHeight(1.25).TextColor(p.Foreground).MaxLines(1).Ellipsis("…")
								if item.sub != "" {
									ui.Text(c, item.sub).FontSize(11).LineHeight(1.2).TextColor(p.MutedForeground).MaxLines(1).Ellipsis("…")
								}
							})
						})
						if row.Clicked() {
							val := item.id
							h.open = false
							h.gen++
							if !sel {
								a.cmpPiUpdateConfig(bot, &val, nil)
							}
						}
					}
					if ps.loading && len(ps.status.Models) == 0 {
						ui.Text(c, i18n.T("bots.pi.loadingModels", "Loading Pi models…")).
							FontSize(textXs).TextColor(p.MutedForeground).Padding(4, 0)
					}
				})
			})
		})
	})
	if wasOpen && !h.open && b.Hovered() {
		a.cmp.pi.modelSkipClk = true
	}
}
