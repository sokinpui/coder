package commands

import (
	"fmt"
	"strings"

	"github.com/sokinpui/coder/internal/config"
	"github.com/sokinpui/coder/internal/types"
)

var availableThemes = []string{config.ThemeAuto, config.ThemeDark, config.ThemeDarkClassic, config.ThemeLight, config.ThemeAlabaster}

func init() {
	registerCommand("theme", themeCmd, "switch color theme (auto, dark, dark-classic, light, alabaster)", themeArgumentCompleter)
}

func themeArgumentCompleter(s SessionController, prefix string) []string {
	return availableThemes
}

func themeCmd(args string, s SessionController) (CommandOutput, bool) {
	cfg := s.GetConfig()
	trimmed := strings.ToLower(strings.TrimSpace(args))
	if trimmed == "" {
		current := config.ThemeAuto
		if cfg != nil && cfg.Theme != "" {
			current = cfg.Theme
		}
		return CommandOutput{
			Type:    types.MessagesUpdated,
			Payload: fmt.Sprintf("Current theme: %s\nAvailable themes: %s", current, strings.Join(availableThemes, ", ")),
		}, true
	}

	switch trimmed {
	case config.ThemeAuto, config.ThemeDark, config.ThemeDarkClassic, config.ThemeLight, config.ThemeAlabaster:
		if cfg != nil {
			cfg.Theme = trimmed
		}
		return CommandOutput{
			Type:    types.MessagesUpdated,
			Payload: fmt.Sprintf("Switched theme to: %s", trimmed),
		}, true
	default:
		return CommandOutput{
			Type:    types.MessagesUpdated,
			Payload: fmt.Sprintf("Unknown theme '%s'. Valid themes: %s", strings.TrimSpace(args), strings.Join(availableThemes, ", ")),
		}, false
	}
}
