package app

// art_md_tabs.go: direct Markdown & document tab support in the right-side dock.
//
// Users can open local .md files (via Cmd/Ctrl+O, the sidebar/dock open button,
// drag-and-drop, chat links, composer/message chips, or inline data: attachments)
// directly into switchable tabs in the right-side panel, with or without an
// attached project workspace — including from the Home screen, personal chats,
// Bot DMs, and Bot Rooms.

import (
	"fmt"
	"net/url"
	"os"
	pathpkg "path"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

const artLocalReadMaxBytes = 5 << 20 // 5 MB safety limit for direct local fallback reads

// artOpenTab represents one file open in the right-side document tab strip.
type artOpenTab struct {
	path          string // workspace-relative, absolute path, or inline key ("inline:<name>")
	title         string // filename displayed on the tab
	inline        bool   // true for in-memory data: attachments
	inlineContent string // raw text content when inline == true
}

// artTabKeySame reports whether two document tab paths refer to the same file.
func artTabKeySame(a, b string) bool {
	if a == b {
		return true
	}
	na := strings.ReplaceAll(strings.TrimSpace(a), `\`, "/")
	nb := strings.ReplaceAll(strings.TrimSpace(b), `\`, "/")
	if na == nb {
		return true
	}
	if runtime.GOOS == "windows" || c1ArtIsWinPath(na) || c1ArtIsWinPath(nb) {
		return strings.EqualFold(na, nb)
	}
	return false
}

// hasOpenDocTabs reports whether the dock currently holds an open document
// (file tab, external absolute file, or inline Markdown attachment) so the
// right-side dock can remain open even on Home or chats without a workspace.
func (s *artState) hasOpenDocTabs() bool {
	if s == nil {
		return false
	}
	return len(s.files.openTabs) > 0 || s.files.view.inline || c1ArtIsAbs(s.files.view.path) || c1ArtIsAbs(s.files.pending)
}

func artDocTabTitle(p string) string {
	s := strings.TrimPrefix(p, "inline:")
	s = strings.ReplaceAll(s, `\`, "/")
	base := pathpkg.Base(strings.TrimRight(s, "/"))
	if base == "" || base == "." || base == "/" {
		return s
	}
	return base
}

// artNormalizeLocalFilePath cleans a raw path or file:// URL (including Windows
// drive letters like file:///D:/notes.md and ~/...) into a normalized path.
func artNormalizeLocalFilePath(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	if rest, ok := strings.CutPrefix(p, "file://"); ok {
		if i := strings.IndexAny(rest, "?#"); i >= 0 {
			rest = rest[:i]
		}
		if i := strings.IndexByte(rest, '/'); i > 0 {
			rest = rest[i:]
		}
		if len(rest) >= 3 && rest[0] == '/' && openPathASCIIAlpha(rest[1]) && rest[2] == ':' {
			rest = rest[1:]
		}
		if unesc, err := url.PathUnescape(rest); err == nil {
			rest = unesc
		}
		p = rest
	}
	p = fileLinkClean(p)
	if m := tsLineSuffix.FindStringIndex(p); m != nil {
		p = p[:m[0]]
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				p = home
			} else {
				p = filepath.Join(home, p[2:])
			}
		}
	}
	return strings.TrimSpace(p)
}

// artCanOpenDirectFile resolves raw to a local regular previewable file path
// (such as .md, .markdown, .mdx, or any supported text/image/pdf document) that
// can be opened directly in the right-side dock even without a workspace.
func (a *App) artCanOpenDirectFile(s *artState, raw string) string {
	if webBuild || a.artWorkspaceIsRemote(s) {
		return ""
	}
	p := artNormalizeLocalFilePath(raw)
	if p == "" || !c1ArtIsAbs(p) || hdcRunsWhenOpened(p) || artIsBundleExt(p) {
		return ""
	}
	if artPreviewKind(p) == artKindUnsupported {
		return ""
	}
	fi, err := os.Stat(p)
	if err != nil || fi.IsDir() || !fi.Mode().IsRegular() {
		return ""
	}
	return filepath.Clean(p)
}

// artEnsureOpenTab registers path in the right-side document tab strip if it is
// not already present.
func (a *App) artEnsureOpenTab(s *artState, path string) {
	if s == nil || path == "" || strings.HasPrefix(path, "inline:") {
		return
	}
	st := &s.files
	for i := range st.openTabs {
		if !st.openTabs[i].inline && artTabKeySame(st.openTabs[i].path, path) {
			st.openTabs[i].path = path
			st.openTabs[i].title = artDocTabTitle(path)
			return
		}
	}
	st.openTabs = append(st.openTabs, artOpenTab{
		path:  path,
		title: artDocTabTitle(path),
	})
}

// artRemoveOpenTab removes path from openTabs and returns the index it occupied
// (-1 if not found).
func (st *artFilesState) removeOpenTab(path string) int {
	for i := range st.openTabs {
		if artTabKeySame(st.openTabs[i].path, path) {
			st.openTabs = append(st.openTabs[:i], st.openTabs[i+1:]...)
			return i
		}
	}
	return -1
}

// artOpenMarkdownTab opens a local or workspace file (especially .md/.markdown/.mdx)
// directly in a right-side dock tab, working with or without a workspace and even
// from the Home screen.
func (a *App) artOpenMarkdownTab(raw string) {
	p := artNormalizeLocalFilePath(raw)
	if p == "" {
		return
	}
	a = a.artHost()
	s := a.artS()
	dockPath := a.c1ArtFilePath(strings.TrimPrefix(p, "./"))
	if dockPath == "" {
		return
	}
	a.artEnsureOpenTab(s, dockPath)
	a.artOpen(artTabFiles)
	// When no workspace is bound, fold the empty explorer so the document fills
	// the right-side tab cleanly.
	if s.wsID == "" {
		a.artSetExplorerCollapsed(s, true)
	}
	if c1ArtIsAbs(dockPath) || s.files.loaded {
		s.files.pending = ""
		a.artSelectFile(s, dockPath)
		return
	}
	s.files.pending = dockPath
}

// artOpenInlineMarkdownTab opens an in-memory Markdown/text attachment (such as
// a data: URL in chat or Bot DM) directly in a right-side tab.
func (a *App) artOpenInlineMarkdownTab(name, content string) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "document.md"
	}
	key := "inline:" + name
	a = a.artHost()
	s := a.artS()
	st := &s.files
	found := false
	for i := range st.openTabs {
		if st.openTabs[i].inline && st.openTabs[i].path == key {
			st.openTabs[i].inlineContent = content
			st.openTabs[i].title = name
			found = true
			break
		}
	}
	if !found {
		st.openTabs = append(st.openTabs, artOpenTab{
			path:          key,
			title:         name,
			inline:        true,
			inlineContent: content,
		})
	}
	a.artOpen(artTabFiles)
	if s.wsID == "" {
		a.artSetExplorerCollapsed(s, true)
	}
	a.artActivateInlineTab(s, key, name, content)
}

func (a *App) artActivateInlineTab(s *artState, key, name, content string) {
	st := &s.files
	if st.editing && st.view.path != key {
		st.editing, st.saveErr = false, ""
	}
	st.selected = key
	st.mdCode = false
	v := &st.view
	v.seq++
	seq := v.seq
	if v.path != key {
		artSwapPlace(st, v.path, key)
	}
	*v = artFileView{
		path:   key,
		kind:   artKindText,
		seq:    seq,
		inline: true,
		content: &api.ArtFileContent{
			Content:  content,
			Language: artLangForExt(name),
			Size:     int64(len(content)),
			Path:     name,
		},
	}
}

// artActivateTab switches the active preview to tab t.
func (a *App) artActivateTab(s *artState, t artOpenTab) {
	if t.inline {
		a.artActivateInlineTab(s, t.path, t.title, t.inlineContent)
		return
	}
	a.artSelectFile(s, t.path)
}

// artCloseOpenTab closes one document tab in the right-side tab strip. If other
// tabs remain open, it activates the neighboring tab; otherwise it closes the
// active file (and auto-closes the dock if the explorer is collapsed).
func (a *App) artCloseOpenTab(s *artState, path string) {
	st := &s.files
	wasActive := artTabKeySame(st.view.path, path)
	idx := st.removeOpenTab(path)
	if !wasActive {
		return
	}
	if len(st.openTabs) > 0 {
		next := idx
		if next < 0 || next >= len(st.openTabs) {
			next = len(st.openTabs) - 1
		}
		a.artActivateTab(s, st.openTabs[next])
		return
	}
	a.artUserCloseFile(s)
}

// artPickMarkdownFiles opens the native OS file picker (filtered to Markdown
// files by default, with All Files available) and opens every selected file
// directly in right-side tabs.
func (a *App) artPickMarkdownFiles() {
	if webBuild || !mygo.App.IsReady() {
		return
	}
	win := a.win
	title := i18n.T("artifactsUi.openMarkdownFile", "Open Markdown File")
	mdName := i18n.T("artifactsUi.markdownFilesFilter", "Markdown Files")
	allName := i18n.T("artifactsUi.allFilesFilter", "All Files")
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   win,
			Title:    title,
			Multiple: true,
			Filters: []mygo.FileFilter{
				{Name: mdName, Extensions: []string{"md", "markdown", "mdx", "txt"}},
				{Name: allName, Extensions: []string{"*"}},
			},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		a.update(func() {
			for _, p := range paths {
				a.artOpenMarkdownTab(p)
			}
		})
	}()
}

// artHandleDockFileDrop opens local files dragged onto the right-side dock
// directly in document tabs.
func (a *App) artHandleDockFileDrop(box ui.Element, s *artState) {
	if files := box.DroppedFiles(); len(files) > 0 {
		for _, f := range files {
			if abs := a.artCanOpenDirectFile(s, f); abs != "" {
				a.artOpenMarkdownTab(abs)
			}
		}
	}
}

// artDocTabStrip renders the horizontal tab bar of open files at the top of the
// right-side preview pane, with per-tab close buttons and a "+" button to open
// additional Markdown files directly.
func (a *App) artDocTabStrip(c *ui.Context, p *theme.Palette, s *artState) {
	st := &s.files
	if len(st.openTabs) == 0 {
		return
	}
	ui.Row(c.Key("art-doc-tabs")).Height(30).Shrink(0).FillWidth().AlignItems(ui.Center).
		Background(p.Muted.Alpha(0.2)).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Padding(0, 6).Gap(2).Children(func() {
		ui.ScrollHorizontal(c.Key("art-doc-tabs-sc")).Grow(1).MinWidth(0).FillHeight().TrackScroll(&st.tabScroll).Children(func() {
			ui.Row(c.Key("art-doc-tabs-row")).FillHeight().AlignItems(ui.Center).Gap(2).Children(func() {
				// Snapshot slice because a click can mutate st.openTabs.
				tabs := append([]artOpenTab(nil), st.openTabs...)
				for _, tab := range tabs {
					t := tab
					active := artTabKeySame(st.view.path, t.path)
					tip := t.path
					if t.inline {
						tip = t.title
					}
					item := ui.Row(c.Key("dt:"+t.path)).Height(24).Shrink(0).Padding(0, 6, 0, 8).Gap(5).
						AlignItems(ui.Center).Radius(radiusSm).Cursor(ui.CursorPointer).Tooltip(tip)
					hov := item.Hovered()
					fg := p.MutedForeground
					switch {
					case active:
						item.Background(p.Background).Border(1, p.Border.Alpha(0.85))
						fg = p.Foreground
					case hov:
						item.Background(rowHover(p))
						fg = p.Foreground
					}
					item.Transition(colorFade(hoverDuration))
					closed := false
					item.Children(func() {
						icColor := fg
						if artIsMarkdown(t.title) {
							icColor = p.Primary
						}
						ui.Icon(c, artFileIcon(t.title)).Size(12, 12).Shrink(0).TextColor(icColor)
						ui.Text(c, t.title).FontSize(textXs).LineHeight(lhXs).
							FontWeight(map[bool]int{true: 500, false: 400}[active]).
							TextColor(fg).MaxWidth(156).SingleLine().Ellipsis("…").Unselectable()
						xb := ui.ButtonBase(c.Key("dtx:" + t.path)).Size(15, 15).Radius(radiusXs).
							Justify(ui.Center).AlignItems(ui.Center).Shrink(0).
							Label(i18n.T("artifactsUi.closeFile", "Close file"))
						xfg := p.MutedForeground
						if xb.Hovered() {
							xb.Background(p.Muted)
							xfg = p.Foreground
						}
						if !active && !hov && !xb.Hovered() {
							xb.Opacity(0.45)
						}
						xb.Children(func() {
							ui.Icon(c, artFIX).Size(9.5, 9.5).TextColor(xfg)
						})
						if xb.Clicked() {
							closed = true
							a.artCloseOpenTab(s, t.path)
						}
					})
					if !closed && item.Clicked() {
						a.artActivateTab(s, t)
					}
					if !closed && item.MiddleClicked() {
						a.artCloseOpenTab(s, t.path)
					}
				}
			})
		})
		if !webBuild {
			openTip := i18n.T("artifactsUi.openMarkdownShortcut", "Open Markdown file ({{shortcut}})", "shortcut", artOpenShortcutLabel())
			pb := (artFIBtn{size: 22, radius: radiusSm, icon: 12.5, fg: p.MutedForeground, hoverFg: p.Foreground}).
				build(c.Key("art-doc-open-md"), p, cmpPlus, openTip)
			if pb.Clicked() {
				a.artPickMarkdownFiles()
			}
		}
	})
}

func artOpenShortcutLabel() string {
	if runtime.GOOS == "darwin" {
		return "⌘O"
	}
	return "Ctrl+O"
}

// artReadLocalFallback reads a local text file directly from disk on desktop
// builds when the HTTP /api/files-abs endpoint is unavailable or defers.
func artReadLocalFallback(abs string, unlimited bool) (*api.ArtFileContent, error) {
	if webBuild {
		return nil, fmt.Errorf("local disk read unavailable in web build")
	}
	fi, err := os.Stat(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, &api.Error{Status: 404, Message: "File not found"}
		}
		return nil, err
	}
	if fi.IsDir() {
		return nil, &api.Error{Status: 400, Message: "Path is a directory"}
	}
	if !unlimited && fi.Size() > artLocalReadMaxBytes {
		return &api.ArtFileContent{
			Size:     fi.Size(),
			TooLarge: true,
			Path:     abs,
			Language: artLangForExt(abs),
		}, nil
	}
	b, err := os.ReadFile(abs)
	if err != nil {
		return nil, err
	}
	return &api.ArtFileContent{
		Content:  string(b),
		Language: artLangForExt(abs),
		Size:     int64(len(b)),
		Path:     abs,
	}, nil
}

// artWriteLocalFile writes edited content back to a local absolute file path on
// desktop builds.
func artWriteLocalFile(abs, content string) error {
	if webBuild {
		return fmt.Errorf("local disk write unavailable in web build")
	}
	return os.WriteFile(abs, []byte(content), 0o644)
}

func artLangForExt(p string) string {
	switch artExt(p) {
	case "md", "markdown", "mdx":
		return "markdown"
	case "json":
		return "json"
	case "yaml", "yml":
		return "yaml"
	case "go":
		return "go"
	case "ts", "tsx":
		return "typescript"
	case "js", "jsx":
		return "javascript"
	case "py":
		return "python"
	case "html", "htm":
		return "html"
	case "css":
		return "css"
	default:
		return "plaintext"
	}
}
