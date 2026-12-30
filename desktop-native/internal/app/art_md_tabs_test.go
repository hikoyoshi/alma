package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestArtOpenMarkdownTabsWithoutWorkspace(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	dir := t.TempDir()
	md1 := filepath.Join(dir, "notes.md")
	md2 := filepath.Join(dir, "plan.md")
	if err := os.WriteFile(md1, []byte("# Notes\n\nHello Manty!\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(md2, []byte("# Plan\n\n- Step 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := New()
	posted := make(chan func(), 32)
	a.post = func(fn func()) { posted <- fn }
	drain := func(cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for !cond() && time.Now().Before(deadline) {
			select {
			case fn := <-posted:
				fn()
			case <-time.After(10 * time.Millisecond):
			}
		}
	}

	// Open first .md file directly from Home (a.current == "", s.wsID == "", a.client == nil).
	a.artOpenMarkdownTab(md1)
	s := a.artS()
	if !s.open || s.tab != artTabFiles || !s.explorerCollapsed {
		t.Fatalf("dock state = open:%v tab:%q collapsed:%v", s.open, s.tab, s.explorerCollapsed)
	}
	if !s.hasOpenDocTabs() || len(s.files.openTabs) != 1 {
		t.Fatalf("openTabs = %+v, want 1 tab", s.files.openTabs)
	}
	drain(func() bool { return !s.files.view.loading && s.files.view.content != nil })
	if s.files.view.content == nil || s.files.view.content.Content != "# Notes\n\nHello Manty!\n" {
		t.Fatalf("md1 content = %+v, err=%q", s.files.view.content, s.files.view.err)
	}
	if !a.c1ArtEditable(&s.files.view) {
		t.Fatal("expected local external .md file to be editable")
	}

	// Home artThreadSwitch must keep dock open while document tabs are open.
	a.artThreadSwitch()
	if !s.open {
		t.Fatal("artThreadSwitch closed dock while .md tab was open on Home")
	}

	// Open second .md file via w4OpenFileRefLive with no workspace.
	fellBack := false
	a.w4OpenFileRefLive(md2, func() { fellBack = true })
	if fellBack {
		t.Fatal("w4OpenFileRefLive fell back instead of opening .md directly in right-side tab")
	}
	if len(s.files.openTabs) != 2 {
		t.Fatalf("openTabs len = %d, want 2", len(s.files.openTabs))
	}
	drain(func() bool { return s.files.view.path == md2 && s.files.view.content != nil })
	if s.files.view.content == nil || s.files.view.content.Content != "# Plan\n\n- Step 1\n" {
		t.Fatalf("md2 content = %+v", s.files.view.content)
	}

	// Close second tab -> switches back to first tab and keeps dock open.
	a.artCloseOpenTab(s, md2)
	if !s.open || len(s.files.openTabs) != 1 || s.files.view.path != md1 {
		t.Fatalf("after closing md2: open=%v tabs=%d path=%q", s.open, len(s.files.openTabs), s.files.view.path)
	}

	// Edit & save local external .md file directly to disk.
	s.files.editing = true
	s.files.draft = "# Notes\n\nUpdated!\n"
	a.artSaveDraft(s)
	drain(func() bool { return !s.files.saving && !s.files.editing })
	saved, err := os.ReadFile(md1)
	if err != nil || string(saved) != "# Notes\n\nUpdated!\n" {
		t.Fatalf("saved file = %q, err=%v", string(saved), err)
	}

	// Open inline data: Markdown attachment.
	a.artOpenInlineMarkdownTab("summary.md", "# Summary\n\nInline OK")
	if len(s.files.openTabs) != 2 || !s.files.view.inline || s.files.view.content.Content != "# Summary\n\nInline OK" {
		t.Fatalf("inline tab state = tabs:%d inline:%v content:%+v", len(s.files.openTabs), s.files.view.inline, s.files.view.content)
	}

	// Closing remaining tabs closes the dock cleanly.
	a.artCloseOpenTab(s, "inline:summary.md")
	a.artCloseOpenTab(s, md1)
	if s.open || len(s.files.openTabs) != 0 {
		t.Fatalf("after closing all tabs: open=%v tabs=%d", s.open, len(s.files.openTabs))
	}
}
