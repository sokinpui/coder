package ui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/pkg/pti"
)

func Start(sess engine.EngineSession, prompt string) error {
	mainModel, err := NewModel(sess, prompt)
	if err != nil {
		return fmt.Errorf("error creating model: %w", err)
	}

	manager := NewManager(&mainModel)
	manager.Overlays = []Overlay{
		&ConfirmOverlay{},
		&QuickViewOverlay{},
		&SelectorOverlay{},
		&BtwOverlay{},
		&CommandPaletteOverlay{},
		&PaletteOverlay{},
	}

	filter := newSGRSequenceFilter()
	p := tea.NewProgram(
		manager,
		tea.WithAltScreen(),
		tea.WithMouseCellMotion(),
		tea.WithFilter(filter.Filter),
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
