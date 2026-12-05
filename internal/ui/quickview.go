package ui

import (
	"github.com/sokinpui/coder/internal/types"
	"github.com/sokinpui/coder/internal/ui/markdown"
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
)

type QuickViewModel struct {
	Viewport        viewport.Model
	GlamourRenderer *markdown.Renderer
	messages        []types.Message
	needsRender     bool
}

func NewQuickView() *QuickViewModel {
	vp := viewport.New(viewport.WithWidth(80), viewport.WithHeight(20)) // Initial size, will be updated
	return &QuickViewModel{
		Viewport:    vp,
		needsRender: false,
	}
}

func (m *QuickViewModel) SetMessages(messages []types.Message) {
	m.messages = messages
	m.needsRender = true
}

func (m *QuickViewModel) Init() tea.Cmd {
	return nil
}

func (m *QuickViewModel) Update(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	m.Viewport, cmd = m.Viewport.Update(msg)
	return cmd
}

func (m *QuickViewModel) renderContent() string {
	var parts []string
	for _, msg := range m.messages {
		rendered := RenderMessage(msg, m.Viewport.Width(), m.GlamourRenderer)
		if rendered != "" {
			parts = append(parts, rendered)
		}
	}
	return strings.Join(parts, "\n")
}

func (m *QuickViewModel) View() string {
	return PaletteContainerStyle.Render(m.Viewport.View())
}

type QuickViewOverlay struct{}

func (f *QuickViewOverlay) IsVisible(main *Model) bool {
	return main.ActiveOverlay == overlayQuickView
}

func (f *QuickViewOverlay) View(main *Model) string {
	quickViewWidth := main.Width * 3 / 4
	quickViewHeight := main.Height * 3 / 4

	main.QuickView.Viewport.SetWidth(quickViewWidth - PaletteContainerStyle.GetHorizontalFrameSize())
	main.QuickView.Viewport.SetHeight(quickViewHeight - PaletteContainerStyle.GetVerticalFrameSize())
	main.QuickView.GlamourRenderer = main.GlamourRenderer

	if main.QuickView.needsRender {
		main.QuickView.Viewport.SetContent(main.QuickView.renderContent())
		main.QuickView.Viewport.GotoTop()
		main.QuickView.needsRender = false
	}

	quickViewContent := main.QuickView.View()
	if quickViewContent == "" {
		return main.renderView()
	}

	return OverlayCenter(quickViewContent, main.renderView())
}
