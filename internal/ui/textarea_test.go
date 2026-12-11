package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestChatTextAreaBasicEditing(t *testing.T) {
	ta := NewChatTextArea()
	ta.SetWidth(20)
	ta.SetHeight(4)
	ta.Focus()

	ta.InsertString("hello world")
	if got := ta.Value(); got != "hello world" {
		t.Fatalf("expected %q, got %q", "hello world", got)
	}

	ta, _ = ta.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	ta.InsertString("second line")
	if got := ta.Value(); got != "hello world\nsecond line" {
		t.Fatalf("expected multiline value, got %q", got)
	}
	if ta.Line() != 1 || ta.LineCount() != 2 {
		t.Fatalf("unexpected line info: line=%d count=%d", ta.Line(), ta.LineCount())
	}

	ta, _ = ta.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if got := ta.Value(); got != "hello world\nsecond lin" {
		t.Fatalf("expected backspace result, got %q", got)
	}
}

func TestChatTextAreaSoftWrapAndNavigation(t *testing.T) {
	ta := NewChatTextArea()
	ta.SetWidth(10)
	ta.SetHeight(3)
	ta.Focus()

	ta.SetValue("hello world foo bar")
	if got := ta.VisibleLineCount(10); got != 3 {
		t.Fatalf("expected 3 wrapped lines, got %d", got)
	}

	ta, _ = ta.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if ta.row != 0 || ta.col >= len("hello world foo bar") {
		t.Fatalf("expected cursor to move up within wrapped line, got col=%d", ta.col)
	}

	view := ta.View()
	lines := strings.Split(view, "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 rendered rows, got %d", len(lines))
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != 10 {
			t.Fatalf("row %d width = %d, want 10 (%q)", i, w, l)
		}
	}
}

func TestChatTextAreaExactWidthTrailingCursorRow(t *testing.T) {
	ta := NewChatTextArea()
	ta.SetWidth(5)
	ta.SetHeight(2)
	ta.Focus()

	ta.SetValue("12345")
	if got := ta.VisibleLineCount(5); got != 2 {
		t.Fatalf("expected trailing cursor row when exact width filled, got %d", got)
	}

	lines := strings.Split(ta.View(), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 view rows, got %d", len(lines))
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != 5 {
			t.Fatalf("row %d width = %d, want 5", i, w)
		}
	}
}

func TestChatTextAreaCJKWrapAndWidth(t *testing.T) {
	ta := NewChatTextArea()
	ta.SetWidth(5)
	ta.SetHeight(3)
	ta.Focus()

	ta.SetValue("ab你好c")
	lines := strings.Split(ta.View(), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(lines))
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != 5 {
			t.Fatalf("row %d width = %d, want 5 (%q)", i, w, l)
		}
	}
}

func TestChatTextAreaHasCommandPrefix(t *testing.T) {
	ta := NewChatTextArea()
	if ta.HasCommandPrefix() {
		t.Fatal("empty textarea should not have command prefix")
	}

	for _, prefix := range []string{"/help", "@main.go", "!ls"} {
		ta.SetValue(prefix)
		if !ta.HasCommandPrefix() {
			t.Fatalf("expected HasCommandPrefix() == true for %q", prefix)
		}
	}

	ta.SetValue("explain /help")
	if ta.HasCommandPrefix() {
		t.Fatal("expected HasCommandPrefix() == false for non-command text")
	}
}

func TestChatTextAreaVisibleLineCountBounded(t *testing.T) {
	ta := NewChatTextArea()
	ta.SetWidth(80)

	var sb strings.Builder
	for i := range 2000 {
		fmt.Fprintf(&sb, "line %d with some text\n", i)
	}
	ta.SetValue(sb.String())

	if got := ta.VisibleLineCount(10); got <= 10 {
		t.Fatalf("expected > 10 lines, got %d", got)
	}
}

func BenchmarkChatTextAreaLongMultiLineKeystroke(b *testing.B) {
	ta := NewChatTextArea()
	ta.SetWidth(80)
	ta.SetHeight(12)
	ta.Focus()

	var sb strings.Builder
	for i := range 2000 {
		fmt.Fprintf(&sb, "line %04d: the quick brown fox jumps over the lazy dog\n", i)
	}
	ta.SetValue(sb.String())

	key := tea.KeyPressMsg{Code: 'a', Text: "a"}
	b.ResetTimer()
	for i := range b.N {
		ta, _ = ta.Update(key)
		_ = ta.VisibleLineCount(13)
		_ = ta.View()
		if i%200 == 199 {
			ta, _ = ta.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
		}
	}
}

func BenchmarkChatTextAreaLongSingleLineKeystroke(b *testing.B) {
	ta := NewChatTextArea()
	ta.SetWidth(80)
	ta.SetHeight(12)
	ta.Focus()
	ta.SetValue(strings.Repeat("word ", 6000))

	key := tea.KeyPressMsg{Code: 'a', Text: "a"}
	b.ResetTimer()
	for i := range b.N {
		ta, _ = ta.Update(key)
		_ = ta.VisibleLineCount(13)
		_ = ta.View()
		if i%200 == 199 {
			ta, _ = ta.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
		}
	}
}
