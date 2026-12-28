package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// general.herdrEnabled, Settings → General → Use Herdr (Discord: OverStep:
// a switch for people who never use Herdr). Off, the sidebar's toggle has
// no Herdr tab (Alma and Remote Desktop stay), ⌘⇧A stays on Alma, a Herdr
// route goes back to Alma's side, herdr's agents add nothing to the Dock
// badge, and the server does not start Herdr Core
// (server-go g23_herdrwatch.go, electron/herdr/index.ts).
//
// general.almaEnabled is the other way round (X: @MINGIEGIE1, "能支持把
// alma 隐藏只用 herdr 吗"). Off, the toggle has no Alma tab (Herdr and
// Remote Desktop stay), the window opens on Herdr, ⌘⇧A goes between Herdr
// and Remote Desktop, an Alma route (a menu, a notification, a deep link,
// Back) goes to Herdr's side, and Alma's threads add nothing to the Dock
// badge. The server runs as before: Herdr is served by it. Both are one
// choice in Settings (hdsMode), so the two are never off together; a
// settings file that has them so anyway keeps Alma.

// hdsHerdrOn is permanently false on this personal assistant fork (herdr removed;
// pi-agent runs directly inside unified Bot Rooms).
func (a *App) hdsHerdrOn() bool {
	return false
}

// hdsAlmaOn is always true on this personal assistant fork.
func (a *App) hdsAlmaOn() bool {
	return true
}

// hdsUseOf locks every host to Alma-only mode (no separate Herdr tab).
func hdsUseOf(_, _ any) [2]bool {
	return [2]bool{true, false}
}

// hdsShownUse always keeps Alma on and Herdr off.
func (a *App) hdsShownUse() (almaOn, herdrOn bool) {
	return true, false
}

// hdsShownAlmaOn and hdsShownHerdrOn are hdsShownUse's halves.
func (a *App) hdsShownAlmaOn() bool {
	return true
}

func (a *App) hdsShownHerdrOn() bool {
	return false
}

// hdsOnScreen: route is Remote Desktop's side, which stays.
func hdsOnScreen(route string) bool {
	_, _, screen := hdsRouteOf(route)
	return screen
}

// hdsAlmaRoute: route is one of Alma's side.
func hdsAlmaRoute(route string) bool { return !herdr.IsAgentsPath(route) }

// The choices of Settings → General → Use.
const (
	hdsModeBoth  = "both"
	hdsModeAlma  = "alma"
	hdsModeHerdr = "herdr"
)

// hdsMode is the choice the two settings make.
func hdsMode(almaOn, herdrOn bool) string {
	switch {
	case !herdrOn:
		return hdsModeAlma
	case !almaOn:
		return hdsModeHerdr
	}
	return hdsModeBoth
}

// hdsModeSettings is what mode sets general.almaEnabled and
// general.herdrEnabled to.
func hdsModeSettings(mode string) (almaOn, herdrOn bool) {
	return mode != hdsModeHerdr, mode != hdsModeAlma
}

// hdsModeRow is hidden on this personal assistant fork (Herdr removed).
func (a *App) hdsModeRow(_ *ui.Context, _ *theme.Palette) {}
