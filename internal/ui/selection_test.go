package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestHighlightLineRangeUsesGreyInsteadOfReverse(t *testing.T) {
	prevTheme := ActiveTheme()
	ApplyTheme(DarkTheme)
	defer ApplyTheme(prevTheme)

	line := "hello \x1b[38;2;0;170;255;48;2;55;55;55mworld\x1b[0m!"
	got := highlightLineRange(line, 2, 11, ansi.StringWidth(line))

	if strings.Contains(got, "\x1b[7m") || strings.Contains(got, "\x1b[27m") {
		t.Fatalf("expected no reverse-video escapes in %q", got)
	}
	if !strings.Contains(got, "\x1b[48;2;88;88;88m") {
		t.Fatalf("expected grey selection background SGR in %q", got)
	}
	if strings.Contains(got, "48;2;55;55;55mwo") {
		t.Fatalf("expected inner background in selected range to be replaced, got %q", got)
	}
	if !strings.HasSuffix(got, "\x1b[49m!") && !strings.Contains(got, "\x1b[49m") {
		t.Fatalf("expected background reset at end of selection in %q", got)
	}
	if ansi.Strip(got) != "hello world!" {
		t.Fatalf("unexpected stripped text %q", ansi.Strip(got))
	}
}
