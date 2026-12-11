package ui

import "testing"

func TestCommandPaletteWithoutLeadingSlash(t *testing.T) {
	m := Model{
		AvailableCommands: []string{"btw", "help", "model"},
		CommandDescriptions: map[string]string{
			"btw":   "ask a side question",
			"help":  "show help",
			"model": "switch model",
		},
	}

	cp := NewCommandPalette()
	cp.updateSuggestions(m)

	if len(cp.Items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(cp.Items))
	}
	if cp.Items[0].Display != "btw" {
		t.Fatalf("expected command display without slash, got %q", cp.Items[0].Display)
	}

	cp.Input.SetValue("hel")
	cp.updateSuggestions(m)
	cp.applyTabCompletion(m)

	if got := cp.Input.Value(); got != "help " {
		t.Fatalf("expected tab completion %q, got %q", "help ", got)
	}

	if _, _, replacePrefix, ok := parsePaletteCommandArg("file ma"); !ok || replacePrefix != "file " {
		t.Fatalf("expected replacePrefix %q with ok=true, got %q (ok=%v)", "file ", replacePrefix, ok)
	}

	cp.Input.SetValue("help")
	cp.updateSuggestions(m)
	if got := cp.resolveSubmitCommand(m); got != "/help" {
		t.Fatalf("expected submit command %q, got %q", "/help", got)
	}

	cp.Input.SetValue("btw explain this")
	cp.updateSuggestions(m)
	if got := cp.resolveSubmitCommand(m); got != "/btw explain this" {
		t.Fatalf("expected submit command %q, got %q", "/btw explain this", got)
	}
}
