package ui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	"github.com/sokinpui/coder/internal/config"
	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/pkg/pti"
)

func Start(sess engine.EngineSession, prompt string) error {
	mainModel, err := NewModel(sess, prompt)
	if err != nil {
		return fmt.Errorf("error creating model: %w", err)
	}

	fps := config.DefaultFPS
	if sess != nil && sess.GetConfig() != nil {
		fps = config.NormalizeFPS(sess.GetConfig().FPS)
	}

	manager := NewManager(&mainModel)
	manager.Overlays = []Overlay{
		&ConfirmOverlay{},
		&QuickViewOverlay{},
		&ContextPreviewOverlay{},
		&SelectorOverlay{},
		&BtwOverlay{},
		&CommandPaletteOverlay{},
		&PaletteOverlay{},
	}

	filter := newSGRSequenceFilter(fps)
	p := tea.NewProgram(
		manager,
		tea.WithFilter(filter.Filter),
		tea.WithFPS(fps),
	)
	filter.SetSender(p.Send)

	defer ClearKittyGraphics()
	defer pti.ClosePool()

	// Save conversation on exit
	finalModel, err := p.Run()
	if err != nil {
		return fmt.Errorf("error starting program: %w", err)
	}

	// Save conversation on exit
	if m, ok := finalModel.(*Manager); ok {
		if m.Main != nil {
			m.Main.syncSessionDraft()
			for _, s := range m.Main.ActiveSessions {
				if s != nil {
					_ = s.SaveConversation()
				}
			}
			if m.Main.Session != nil {
				_ = m.Main.Session.SaveConversation()
			}
		}
	}
	return nil
}
