package ui

import (
	tea "charm.land/bubbletea/v2"
)

type Overlay interface {
	IsVisible(main *Model) bool
	View(main *Model) string
}

type Manager struct {
	Main     *Model
	Overlays []Overlay
}

func NewManager(main *Model) *Manager {
	return &Manager{Main: main}
}

func (m *Manager) Init() tea.Cmd {
	return m.Main.Init()
}

func (m *Manager) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	newMain, cmd := m.Main.Update(msg)
	mainModel, ok := newMain.(Model)
	if ok {
		m.Main = &mainModel
	}
	return m, cmd
}

func (m *Manager) View() tea.View {
	var content string
	for _, o := range m.Overlays {
		if o.IsVisible(m.Main) {
			content = o.View(m.Main)
			break
		}
	}
	if content == "" {
		content = m.Main.renderView()
	}
	if m.Main != nil {
		content = applyCanvasTheme(content, m.Main.Width, m.Main.Height, ActiveTheme())
	}
	v := tea.NewView(content)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}
