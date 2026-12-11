package config

import (
	"strings"
	"testing"
)

func TestNormalizeFPS(t *testing.T) {
	tests := []struct {
		input    int
		expected int
	}{
		{-10, DefaultFPS},
		{0, DefaultFPS},
		{1, 1},
		{30, 30},
		{60, 60},
		{120, 120},
		{240, MaxFPS},
	}

	for _, tt := range tests {
		if got := NormalizeFPS(tt.input); got != tt.expected {
			t.Errorf("NormalizeFPS(%d) = %d, want %d", tt.input, got, tt.expected)
		}
	}
}

func TestDefaultTemplateIncludesFPS(t *testing.T) {
	tpl, err := DefaultTemplate()
	if err != nil {
		t.Fatalf("DefaultTemplate failed: %v", err)
	}
	if !strings.Contains(string(tpl), "# fps: 60") {
		t.Fatalf("expected DefaultTemplate to contain commented fps option, got:\n%s", string(tpl))
	}
}
