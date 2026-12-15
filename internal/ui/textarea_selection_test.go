package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sokinpui/coder/internal/engine"
)

func TestChatTextAreaMouseSelectionWrappedAndMultiline(t *testing.T) {
	ta := NewChatTextArea()
	ta.SetWidth(6)
	ta.SetHeight(4)
	ta.Focus()
	ta.SetValue("hello world\nsecond")

	ta.StartMouseSelection(0, 0)
	if !ta.IsSelectionDragging() {
		t.Fatalf("expected dragging after StartMouseSelection")
	}
	if ta.HasSelection() {
		t.Fatalf("expected non-empty selection to start false on initial click")
	}

	ta.UpdateMouseSelection(3, 1)
	if !ta.HasSelection() {
		t.Fatalf("expected active non-empty selection after drag")
	}
	if got := ta.SelectedText(); got != "hello wor" {
		t.Fatalf("expected wrapped line selection without fake newline, got %q", got)
	}

	ta.EndMouseSelection(3, 2)
	if ta.IsSelectionDragging() {
		t.Fatalf("expected dragging false after EndMouseSelection")
	}
	if got := ta.SelectedText(); got != "hello world\nsec" {
		t.Fatalf("expected multiline selection preserving explicit newline, got %q", got)
	}

	view := ta.View()
	if !strings.Contains(view, "\x1b[48;2;") || !strings.Contains(view, "\x1b[49m") {
		t.Fatalf("expected selection highlight escapes in View(), got %q", view)
	}
	if strings.Contains(view, "\x1b[7m") {
		t.Fatalf("expected reverse cursor hidden while selection is active, got %q", view)
	}
}

func TestChatTextAreaSelectionBackwardWideCharsAndTabs(t *testing.T) {
	ta := NewChatTextArea()
	ta.SetWidth(20)
	ta.SetHeight(2)
	ta.SetValue("\t你好abc")

	ta.StartMouseSelection(9, 0)
	ta.UpdateMouseSelection(4, 0)
	ta.EndMouseSelection(4, 0)

	if got := ta.SelectedText(); got != "你好a" {
		t.Fatalf("expected wide-char & tab selection %q, got %q", "你好a", got)
	}

	ta.StartMouseSelection(4, 0)
	ta.EndMouseSelection(0, 0)
	if got := ta.SelectedText(); got != "\t" {
		t.Fatalf("expected tab character preserved in selection, got %q", got)
	}
}

func TestChatTextAreaSelectionEditAndNavigation(t *testing.T) {
	ta := NewChatTextArea()
	ta.SetWidth(40)
	ta.SetHeight(2)
	ta.Focus()
	ta.SetValue("fix the old bug")

	ta.StartMouseSelection(8, 0)
	ta.EndMouseSelection(11, 0)
	if got := ta.SelectedText(); got != "old" {
		t.Fatalf("expected %q, got %q", "old", got)
	}

	ta, _ = ta.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	ta, _ = ta.Update(tea.KeyPressMsg{Code: 'e', Text: "e"})
	ta, _ = ta.Update(tea.KeyPressMsg{Code: 'w', Text: "w"})
	if ta.HasSelection() {
		t.Fatalf("expected selection cleared after typing")
	}
	if got := ta.Value(); got != "fix the new bug" {
		t.Fatalf("expected %q after replacing selection, got %q", "fix the new bug", got)
	}

	ta.StartMouseSelection(4, 0)
	ta.EndMouseSelection(8, 0)
	ta, _ = ta.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if got := ta.Value(); got != "fix new bug" {
		t.Fatalf("expected %q after backspace on selection, got %q", "fix new bug", got)
	}

	ta.StartMouseSelection(0, 0)
	ta.EndMouseSelection(3, 0)
	ta, _ = ta.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	if ta.HasSelection() {
		t.Fatalf("expected selection cleared on left arrow")
	}
	if ta.col != 0 {
		t.Fatalf("expected cursor at start of cleared selection, got col=%d", ta.col)
	}

	ta.SetValue("")
	ta.StartMouseSelection(0, 0)
	ta.EndMouseSelection(5, 0)
	if ta.HasSelection() || ta.IsSelectionDragging() {
		t.Fatalf("expected empty placeholder input not to start selection")
	}
}

func TestMainInputAreaMouseSelectionAndEscClear(t *testing.T) {
	prevTheme := ActiveTheme()
	ApplyTheme(DarkTheme)
	defer ApplyTheme(prevTheme)

	m, _ := newTestOverlayModel(t, engine.ModeCoder, engine.CapContextFiles|engine.CapBranch)
	m = typeText(t, m, "hello input text")
	content := m.inputContentRect()

	m = updateModel(t, m, tea.MouseClickMsg{
		X:      content.x,
		Y:      content.y,
		Button: tea.MouseLeft,
	})
	if !m.Chat.TextArea.IsSelectionDragging() || !m.isSelectionDragging() {
		t.Fatalf("expected input area dragging active")
	}

	m = updateModel(t, m, tea.MouseMotionMsg{
		X:      content.x + 5,
		Y:      content.y,
		Button: tea.MouseLeft,
	})
	if got := m.Chat.TextArea.SelectedText(); got != "hello" {
		t.Fatalf("expected live drag selection %q, got %q", "hello", got)
	}

	m = updateModel(t, m, tea.MouseReleaseMsg{
		X:      content.x + 11,
		Y:      content.y,
		Button: tea.MouseLeft,
	})
	if m.Chat.TextArea.IsSelectionDragging() {
		t.Fatalf("expected dragging stopped on release")
	}
	if got := m.Chat.TextArea.SelectedText(); got != "hello input" {
		t.Fatalf("expected final selection %q, got %q", "hello input", got)
	}
	if m.StatusBarMessage != "Selected text copied to clipboard" {
		t.Fatalf("expected clipboard status message, got %q", m.StatusBarMessage)
	}

	rendered := NewManager(&m).View().Content
	if !strings.Contains(rendered, "\x1b[48;2;88;88;88m") {
		t.Fatalf("expected selection highlight in rendered view")
	}
	if !strings.Contains(ansi.Strip(rendered), "hello input text") {
		t.Fatalf("expected input text preserved in rendered view")
	}

	m = sendSpecialKey(t, m, tea.KeyEsc)
	if m.ActiveOverlay != overlayNone {
		t.Fatalf("expected Esc to clear input selection instead of opening atomic overlay, got %v", m.ActiveOverlay)
	}
	if m.Chat.TextArea.HasSelection() {
		t.Fatalf("expected input selection cleared after Esc")
	}
}

func TestMainInputAreaDragScrollsWhenOverflowing(t *testing.T) {
	m, _ := newTestOverlayModel(t, engine.ModeCoder, engine.CapContextFiles)
	var lines []string
	for i := range 20 {
		lines = append(lines, "line-"+string(rune('a'+i)))
	}
	m.Chat.TextArea.SetValue(strings.Join(lines, "\n"))
	m = m.updateLayout()

	if !m.Chat.TextArea.CanScrollUp() {
		t.Fatalf("expected overflowing textarea to be scrolled to bottom and able to scroll up")
	}

	content := m.inputContentRect()
	m = updateModel(t, m, tea.MouseClickMsg{
		X:      content.x + 3,
		Y:      content.y + content.h - 1,
		Button: tea.MouseLeft,
	})
	prevTop := m.Chat.TextArea.topLine
	m = updateModel(t, m, tea.MouseMotionMsg{
		X:      content.x,
		Y:      content.y - 1,
		Button: tea.MouseLeft,
	})
	if m.Chat.TextArea.topLine >= prevTop {
		t.Fatalf("expected dragging above input content to scroll up (prevTop=%d, now=%d)", prevTop, m.Chat.TextArea.topLine)
	}
	m = updateModel(t, m, tea.MouseReleaseMsg{
		X:      content.x,
		Y:      content.y,
		Button: tea.MouseLeft,
	})
	if !strings.Contains(m.Chat.TextArea.SelectedText(), "\n") {
		t.Fatalf("expected scrolled multiline selection, got %q", m.Chat.TextArea.SelectedText())
	}
}

func TestBtwInputAreaMouseSelection(t *testing.T) {
	m, _ := newTestOverlayModel(t, engine.ModeAgent, engine.CapToolLoop)
	var ok bool
	m, _, ok = m.openBtwOverlay("")
	if !ok || m.ActiveOverlay != overlayBtw {
		t.Fatalf("expected btw overlay active")
	}

	m = typeText(t, m, "side question text")
	_, content := m.btwInputBounds()

	m = updateModel(t, m, tea.MouseClickMsg{
		X:      content.x + 5,
		Y:      content.y,
		Button: tea.MouseLeft,
	})
	m = updateModel(t, m, tea.MouseReleaseMsg{
		X:      content.x + 13,
		Y:      content.y,
		Button: tea.MouseLeft,
	})
	if got := m.Btw.Input.SelectedText(); got != "question" {
		t.Fatalf("expected btw input selection %q, got %q", "question", got)
	}

	m = sendSpecialKey(t, m, tea.KeyEsc)
	if m.ActiveOverlay != overlayBtw || m.Btw.Input.HasSelection() {
		t.Fatalf("expected Esc to clear btw selection while keeping btw overlay open")
	}
}
