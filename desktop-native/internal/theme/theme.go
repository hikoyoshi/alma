// Package theme carries Alma's design tokens (src/index.css :root and
// .dark) into MyGo themes, so the native app looks like the Electron one.
package theme

import "github.com/egoist/mygo/ui"

// Palette is the set of Alma tokens the views use beyond ui.Theme's.
type Palette struct {
	Dark bool

	tip *ui.TooltipLook

	Background, Foreground      ui.Color
	Card, CardForeground        ui.Color
	Popover, PopoverForeground  ui.Color
	Primary, PrimaryForeground  ui.Color
	Secondary, SecondaryFg      ui.Color
	Muted, MutedForeground      ui.Color
	Accent, AccentForeground    ui.Color
	Destructive                 ui.Color
	Border, Input, Ring         ui.Color
	Sidebar, SidebarForeground  ui.Color
	SidebarAccent, SidebarAccFg ui.Color
	SidebarBorder               ui.Color
	ChatUserBg, ChatUserFg      ui.Color
	Scrollbar                   ui.Color
	Sel                         ui.Color // a picked list row's wash (menus, pickers); zero: derived from Primary

	// Measured from the Electron renderer (scripts/reference.mjs).
	CardEdge      ui.Color // the floating sidebar's and rail's 1px edge
	CardShadow    ui.Color // a floating pill's shadow (the sidebar card: sbCardShadow)
	RowFg         ui.Color // an unselected sidebar row's title
	CodeBlockBg   ui.Color
	CodeBlockEdge ui.Color
	ComposerBg    ui.Color // the home composer's muted wash

	// InlineCodeBg and InlineCodeFg are a theme's own fill and ink for
	// inline code in chat (base30 inline_code_bg / inline_code_fg); zero:
	// derived from Foreground (fb1_markdown.go fb1InlineCode).
	InlineCodeBg, InlineCodeFg ui.Color

	Radius   float32
	FontSize float32
}

// Light is Manty's minimalist light look (Antigravity-inspired): clean
// off-white chrome, pure white cards/canvas, cool-slate sidebar, hairline
// borders, crisp ink text, and a calm cobalt-slate primary.
func Light() *Palette {
	return &Palette{
		Background: ui.Hex("#f7f8fa"), Foreground: ui.Hex("#12151c"),
		Card: ui.Hex("#ffffff"), CardForeground: ui.Hex("#12151c"),
		Popover: ui.Hex("#ffffff"), PopoverForeground: ui.Hex("#12151c"),
		Primary: ui.Hex("#2b5bb5"), PrimaryForeground: ui.Hex("#ffffff"),
		Secondary: ui.Hex("#eff2f7"), SecondaryFg: ui.Hex("#3b4252"),
		Muted: ui.Hex("#eff2f7"), MutedForeground: ui.Hex("#646c7c"),
		Accent: ui.Hex("#e6eaf2"), AccentForeground: ui.Hex("#12151c"),
		Destructive: ui.Hex("#d64545"),
		Border:      ui.Hex("#e5e8f0"), Input: ui.Hex("#e5e8f0"), Ring: ui.Hex("#2b5bb5"),
		Sidebar: ui.Hex("#f3f5f8"), SidebarForeground: ui.Hex("#454d5e"),
		SidebarAccent: ui.Hex("#ffffff"), SidebarAccFg: ui.Hex("#12151c"),
		SidebarBorder: ui.Hex("#e5e8f0"),
		ChatUserBg:    ui.Hex("#eef2fa"), ChatUserFg: ui.Hex("#12151c"),
		Scrollbar: ui.Hex("#bdc4d1"),
		Sel:       ui.Hex("#e8ecf4"),
		CardEdge:  ui.Hex("#e5e8f0"), CardShadow: ui.RGBA(18, 21, 28, 0.12),
		RowFg:       ui.Hex("#454d5e"),
		CodeBlockBg: ui.Hex("#f7f8fa"), CodeBlockEdge: ui.Hex("#e5e8f0"),
		ComposerBg: ui.Hex("#ffffff"),
		Radius:     10, FontSize: 13,
	}
}

// Dark is Manty's minimalist dark look (Antigravity-inspired): deep
// graphite-obsidian canvas, elevated matte cards, subtle hairline borders,
// crisp off-white ink, and a luminous calm blue primary.
func Dark() *Palette {
	return &Palette{
		Dark:       true,
		Background: ui.Hex("#111318"), Foreground: ui.Hex("#f0f2f7"),
		Card: ui.Hex("#171a22"), CardForeground: ui.Hex("#f0f2f7"),
		Popover: ui.Hex("#1b1f29"), PopoverForeground: ui.Hex("#f0f2f7"),
		Primary: ui.Hex("#6699ff"), PrimaryForeground: ui.Hex("#0e1117"),
		Secondary: ui.Hex("#1d222d"), SecondaryFg: ui.Hex("#c4cad6"),
		Muted: ui.Hex("#1d222d"), MutedForeground: ui.Hex("#8c94a6"),
		Accent: ui.Hex("#252b38"), AccentForeground: ui.Hex("#f0f2f7"),
		Destructive: ui.Hex("#f28b82"),
		Border:      ui.Hex("#252a36"), Input: ui.Hex("#252a36"), Ring: ui.Hex("#6699ff"),
		Sidebar: ui.Hex("#0d0f14"), SidebarForeground: ui.Hex("#b8c0cf"),
		SidebarAccent: ui.Hex("#191d26"), SidebarAccFg: ui.Hex("#f0f2f7"),
		SidebarBorder: ui.Hex("#252a36"),
		ChatUserBg:    ui.Hex("#1d2538"), ChatUserFg: ui.Hex("#f0f2f7"),
		Scrollbar: ui.Hex("#495163"),
		Sel:       ui.Hex("#222836"),
		CardEdge:  ui.Hex("#252a36"), CardShadow: ui.RGBA(0, 0, 0, 0.55),
		RowFg:       ui.Hex("#b8c0cf"),
		CodeBlockBg: ui.Hex("#14171e"), CodeBlockEdge: ui.Hex("#232834"),
		ComposerBg: ui.Hex("#171a22"),
		Radius:     10, FontSize: 13,
	}
}

// SoftDark is Dark lifted a step for long reading (preserved for existing
// soft-dark preferences), aligned with the minimalist graphite-slate palette.
func SoftDark() *Palette {
	return &Palette{
		Dark:       true,
		Background: ui.Hex("#171a22"), Foreground: ui.Hex("#e8ecf4"),
		Card: ui.Hex("#1f232e"), CardForeground: ui.Hex("#e8ecf4"),
		Popover: ui.Hex("#242936"), PopoverForeground: ui.Hex("#e8ecf4"),
		Primary: ui.Hex("#6699ff"), PrimaryForeground: ui.Hex("#0e1117"),
		Secondary: ui.Hex("#252a38"), SecondaryFg: ui.Hex("#c4cad6"),
		Muted: ui.Hex("#252a38"), MutedForeground: ui.Hex("#959db0"),
		Accent: ui.Hex("#2c3242"), AccentForeground: ui.Hex("#e8ecf4"),
		Destructive: ui.Hex("#f28b82"),
		Border:      ui.Hex("#2d3342"), Input: ui.Hex("#2d3342"), Ring: ui.Hex("#6699ff"),
		Sidebar: ui.Hex("#13161c"), SidebarForeground: ui.Hex("#b8c0cf"),
		SidebarAccent: ui.Hex("#1f232e"), SidebarAccFg: ui.Hex("#e8ecf4"),
		SidebarBorder: ui.Hex("#2d3342"),
		ChatUserBg:    ui.Hex("#222b40"), ChatUserFg: ui.Hex("#e8ecf4"),
		Scrollbar: ui.Hex("#515a6e"),
		Sel:       ui.Hex("#293040"),
		CardEdge:  ui.Hex("#2d3342"), CardShadow: ui.RGBA(0, 0, 0, 0.55),
		RowFg:       ui.Hex("#b8c0cf"),
		CodeBlockBg: ui.Hex("#1b1f29"), CodeBlockEdge: ui.Hex("#2a303e"),
		ComposerBg: ui.Hex("#1f232e"),
		Radius:     10, FontSize: 13,
	}
}

// For returns the palette for an appearance.
func For(dark bool) *Palette {
	if dark {
		return Dark()
	}
	return Light()
}

// UI builds the MyGo theme from a palette. Menu/dropdown hovers use Muted,
// never Accent (CLAUDE.md: the dark accent is a bright green).
func (p *Palette) UI() *ui.Theme {
	var t *ui.Theme
	if p.Dark {
		t = ui.DarkTheme()
	} else {
		t = ui.LightTheme()
	}
	t.Background = p.Background
	t.Surface = p.Card
	t.SurfaceHover = p.Muted
	t.SurfacePressed = p.Secondary
	t.Border = p.Border
	t.Text = p.Foreground
	t.TextMuted = p.MutedForeground
	t.Accent = p.Primary
	t.AccentHover = p.Primary.Mix(p.Foreground, 0.08)
	t.AccentPressed = p.Primary.Mix(p.Foreground, 0.16)
	t.AccentText = p.PrimaryForeground
	t.Danger = p.Destructive
	t.Selection = r3Selection(p)
	t.SelectionText = s1SelectionText(p)
	t.Focus = p.Ring
	t.Scrollbar = p.Scrollbar
	// --scrollbar-size is 8px, but its thumb has a 2px transparent border
	// (background-clip: padding-box): what shows is 4px wide.
	t.ScrollbarWidth = 4
	t.Radius = 6
	t.Spacing = 4
	t.FontSize = p.FontSize
	t.Tooltip = p.tipLook()
	return t
}

// Tooltip draws Element.Tooltip's tip in the app's look, set by package
// app; until then the same box without its motion. mygo's own is the
// inverse box, light in a dark theme, unlike every TooltipContent origin
// draws.
var Tooltip func(c *ui.Context, p *Palette, anchor ui.Element, text string)

// tipLook is the palette's Element.Tooltip look, made once so the themes
// UI builds from one palette stay equal.
func (p *Palette) tipLook() *ui.TooltipLook {
	if p.tip == nil {
		p.tip = &ui.TooltipLook{Show: func(c *ui.Context, anchor ui.Element, text string) {
			if Tooltip != nil { // read late: package vars build themes before init runs
				Tooltip(c, p, anchor, text)
				return
			}
			ui.TooltipBase(c, anchor, func(tip ui.Element) {
				tip.Margin(0, 0, 6, 0).MaxWidth(320).Padding(4.875, 9.75).Radius(6.5).
					Background(p.Popover).Border(1, p.Border).Shadow(0, 4, 6, -1, ui.RGBA(0, 0, 0, 0.1))
				tip.Children(func() { ui.Text(c, text).FontSize(p.FontSize * 0.75).TextColor(p.PopoverForeground) })
			})
		}}
	}
	return p.tip
}
