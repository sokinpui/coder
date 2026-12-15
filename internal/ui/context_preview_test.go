package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/project"
)

func setupPreviewWorkspace(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	project.ResetRoot()
	t.Cleanup(project.ResetRoot)

	if err := os.MkdirAll(filepath.Join(dir, "pkg"), 0755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	for _, rel := range []string{"main.go", "other.go", "pkg/a.go", "pkg/b.go"} {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte("package main\n"), 0644); err != nil {
			t.Fatalf("write %s failed: %v", rel, err)
		}
	}
}

func TestContextPreviewAddConfirmAndCancel(t *testing.T) {
	setupPreviewWorkspace(t)

	caps := engine.CapContextFiles | engine.CapBranch | engine.CapModelSwitch | engine.CapITF
	m, sess := newTestOverlayModel(t, engine.ModeCoder, caps)
	sess.SetContextFiles([]string{"main.go"})

	m = typeText(t, m, "/file pkg/")
	m = sendSpecialKey(t, m, tea.KeyEnter)

	if m.ActiveOverlay != overlayContextPreview {
		t.Fatalf("expected overlayContextPreview on /file, got %v", m.ActiveOverlay)
	}
	if len(sess.GetContextFiles()) != 1 {
		t.Fatalf("expected context files unchanged before confirmation, got %v", sess.GetContextFiles())
	}
	if !slices.Equal(m.ContextPreview.Preview.Files, []string{"pkg/a.go", "pkg/b.go"}) {
		t.Fatalf("unexpected preview files: %v", m.ContextPreview.Preview.Files)
	}

	view := NewManager(&m).View().Content
	if !strings.Contains(view, "pkg/a.go") || !strings.Contains(view, "pkg/b.go") {
		t.Fatalf("expected preview view to list pkg/a.go and pkg/b.go")
	}

	m = sendCtrlKey(t, m, 'c')
	if m.ActiveOverlay != overlayNone {
		t.Fatalf("expected Ctrl+C to cancel preview, got %v", m.ActiveOverlay)
	}
	if !slices.Equal(sess.GetContextFiles(), []string{"main.go"}) {
		t.Fatalf("expected context files unchanged after cancel, got %v", sess.GetContextFiles())
	}
	if m.Chat.TextArea.Value() != "/file pkg/" {
		t.Fatalf("expected typed command preserved on cancel, got %q", m.Chat.TextArea.Value())
	}

	m = sendSpecialKey(t, m, tea.KeyEnter)
	if m.ActiveOverlay != overlayContextPreview {
		t.Fatalf("expected overlayContextPreview reopened, got %v", m.ActiveOverlay)
	}

	m = sendSpecialKey(t, m, tea.KeyEnter)
	if m.ActiveOverlay != overlayNone {
		t.Fatalf("expected Enter to confirm and close preview, got %v", m.ActiveOverlay)
	}
	if !slices.Equal(sess.GetContextFiles(), []string{"main.go", "pkg/a.go", "pkg/b.go"}) {
		t.Fatalf("expected files added after confirm, got %v", sess.GetContextFiles())
	}
	if m.Chat.TextArea.Value() != "" {
		t.Fatalf("expected textarea cleared after confirm, got %q", m.Chat.TextArea.Value())
	}
}

func TestContextPreviewExcludeConfirmAndCancel(t *testing.T) {
	setupPreviewWorkspace(t)

	caps := engine.CapContextFiles | engine.CapBranch | engine.CapModelSwitch | engine.CapITF
	m, sess := newTestOverlayModel(t, engine.ModeCoder, caps)
	sess.SetContextFiles([]string{"main.go", "pkg/a.go", "pkg/b.go"})

	m = typeText(t, m, "/exclude pkg/")
	m = sendSpecialKey(t, m, tea.KeyEnter)

	if m.ActiveOverlay != overlayContextPreview {
		t.Fatalf("expected overlayContextPreview on /exclude, got %v", m.ActiveOverlay)
	}
	if len(sess.GetContextFiles()) != 3 {
		t.Fatalf("expected context files unchanged before confirmation, got %v", sess.GetContextFiles())
	}
	if !slices.Equal(m.ContextPreview.Preview.Files, []string{"pkg/a.go", "pkg/b.go"}) {
		t.Fatalf("unexpected exclude preview files: %v", m.ContextPreview.Preview.Files)
	}

	m = sendCtrlKey(t, m, 'c')
	if m.ActiveOverlay != overlayNone || len(sess.GetContextFiles()) != 3 {
		t.Fatalf("expected Ctrl+C cancel to keep all context files, got overlay=%v files=%v", m.ActiveOverlay, sess.GetContextFiles())
	}

	m = sendSpecialKey(t, m, tea.KeyEnter)
	m = sendSpecialKey(t, m, tea.KeyEnter)
	if m.ActiveOverlay != overlayNone {
		t.Fatalf("expected Enter to confirm exclude, got %v", m.ActiveOverlay)
	}
	if !slices.Equal(sess.GetContextFiles(), []string{"main.go"}) {
		t.Fatalf("expected pkg/ files excluded after confirm, got %v", sess.GetContextFiles())
	}
}

func TestContextPreviewAtSigilAndAddFileSelector(t *testing.T) {
	setupPreviewWorkspace(t)

	caps := engine.CapContextFiles | engine.CapBranch | engine.CapModelSwitch | engine.CapITF
	m, sess := newTestOverlayModel(t, engine.ModeCoder, caps)
	sess.SetContextFiles(nil)

	m = typeText(t, m, "@main.go")
	m = sendSpecialKey(t, m, tea.KeyEnter)
	if m.ActiveOverlay != overlayContextPreview {
		t.Fatalf("expected overlayContextPreview for @main.go, got %v", m.ActiveOverlay)
	}
	m = sendSpecialKey(t, m, tea.KeyEnter)
	if !slices.Equal(sess.GetContextFiles(), []string{"main.go"}) {
		t.Fatalf("expected main.go added via @ preview confirm, got %v", sess.GetContextFiles())
	}

	m = sendCtrlKey(t, m, 't')
	m = updateModel(t, m, addFilesListResultMsg{items: []string{"pkg/", "other.go"}})
	if m.ActiveOverlay != overlaySelector || m.Selector.Tag != "addfile" {
		t.Fatalf("expected addfile selector, got %v %q", m.ActiveOverlay, m.Selector.Tag)
	}
	m = sendSpecialKey(t, m, tea.KeyEnter)
	if m.ActiveOverlay != overlayContextPreview {
		t.Fatalf("expected addfile selector confirm to open preview overlay, got %v", m.ActiveOverlay)
	}
	if !slices.Equal(m.ContextPreview.Preview.Files, []string{"pkg/a.go", "pkg/b.go"}) {
		t.Fatalf("expected pkg/ expanded in preview, got %v", m.ContextPreview.Preview.Files)
	}
	m = sendSpecialKey(t, m, tea.KeyEnter)
	if !slices.Equal(sess.GetContextFiles(), []string{"main.go", "pkg/a.go", "pkg/b.go"}) {
		t.Fatalf("expected selector selection applied after preview confirm, got %v", sess.GetContextFiles())
	}
}

func TestContextPreviewScrollAndAgentBypass(t *testing.T) {
	setupPreviewWorkspace(t)

	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd failed: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "many"), 0755); err != nil {
		t.Fatalf("mkdir many failed: %v", err)
	}
	for i := range 40 {
		name := filepath.Join(dir, "many", "file_"+string(rune('a'+i/26))+string(rune('a'+i%26))+".go")
		if err := os.WriteFile(name, []byte("package many\n"), 0644); err != nil {
			t.Fatalf("write %s failed: %v", name, err)
		}
	}

	coderModel, _ := newTestOverlayModel(t, engine.ModeCoder, engine.CapContextFiles)
	coderModel = typeText(t, coderModel, "/file many/")
	coderModel = sendSpecialKey(t, coderModel, tea.KeyEnter)
	if coderModel.ActiveOverlay != overlayContextPreview {
		t.Fatalf("expected overlayContextPreview, got %v", coderModel.ActiveOverlay)
	}
	if coderModel.ContextPreview.Viewport.YOffset != 0 {
		t.Fatalf("expected initial scroll offset 0, got %d", coderModel.ContextPreview.Viewport.YOffset)
	}
	coderModel = updateModel(t, coderModel, tea.KeyPressMsg{Code: 'j', Text: "j"})
	if coderModel.ContextPreview.Viewport.YOffset != 1 {
		t.Fatalf("expected scroll offset 1 after j, got %d", coderModel.ContextPreview.Viewport.YOffset)
	}
	coderModel = updateModel(t, coderModel, tea.KeyPressMsg{Code: 'G', Text: "G"})
	if !coderModel.ContextPreview.Viewport.AtBottom() {
		t.Fatalf("expected viewport at bottom after G")
	}

	agentModel, _ := newTestOverlayModel(t, engine.ModeAgent, engine.CapToolLoop)
	agentModel = typeText(t, agentModel, "/file main.go")
	agentModel = sendSpecialKey(t, agentModel, tea.KeyEnter)
	if agentModel.ActiveOverlay == overlayContextPreview {
		t.Fatalf("expected agent mode /file to bypass context preview")
	}
}
