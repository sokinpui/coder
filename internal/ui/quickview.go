package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sokinpui/coder/internal/types"
	"github.com/sokinpui/coder/internal/ui/markdown"
)

type QuickViewModel struct {
	Tag             string
	Viewport        ChatViewport
	GlamourRenderer *markdown.Renderer
	Selection       TextSelection
	messages        []types.Message
	renderedLines   []string
	lineMetas       []LineMeta
	modalWidth      int
	lastWidth       int
	lastHeight      int
	needsRender     bool
}

func NewQuickView() *QuickViewModel {
	return &QuickViewModel{
		Viewport:    NewChatViewport(80, 20),
		needsRender: false,
	}
}

func (m *QuickViewModel) SetMessages(messages []types.Message) {
	m.messages = messages
	m.needsRender = true
}

func (m *QuickViewModel) EnsureRendered(modalW, vpW, vpH int) {
	m.modalWidth = modalW
	m.Viewport.Width = vpW
	m.Viewport.Height = vpH

	if !m.needsRender && m.lastWidth == vpW && m.lastHeight == vpH {
		return
	}

	widthChanged := m.lastWidth != vpW
	m.renderedLines, m.lineMetas = m.renderLinesAndMetas(vpW)
	m.Viewport.SetLines(m.renderedLines)
	if widthChanged {
		m.Selection = TextSelection{}
	}
	if m.needsRender {
		m.Viewport.GotoTop()
	} else {
		m.Viewport.SetYOffset(m.Viewport.YOffset)
	}
	m.lastWidth = vpW
	m.lastHeight = vpH
	m.needsRender = false
}

func (m *QuickViewModel) renderLinesAndMetas(vpWidth int) ([]string, []LineMeta) {
	var allLines []string
	var allMetas []LineMeta

	for i, msg := range m.messages {
		rendered := RenderMessage(msg, vpWidth, m.GlamourRenderer)
		if rendered == "" {
			continue
		}
		normalized := strings.ReplaceAll(rendered, "\r\n", "\n")
		rawLines := strings.Split(normalized, "\n")
		expanded := make([]string, len(rawLines))
		for j, l := range rawLines {
			l = strings.TrimRight(l, "\r")
			if strings.Contains(l, "\t") {
				l = markdown.ExpandTabs(l, 4)
			}
			if vpWidth > 0 && ansi.StringWidth(l) > vpWidth {
				l = ansi.Truncate(l, vpWidth, "")
			}
			expanded[j] = l
		}

		metas := buildLineMetasForMessage(msg, i, expanded, vpWidth, false, true)
		allLines = append(allLines, expanded...)
		allMetas = append(allMetas, metas...)
	}

	return allLines, allMetas
}

func (m *QuickViewModel) getLineMetaForRow(row int) (LineMeta, bool) {
	if row < 0 || row >= len(m.lineMetas) {
		return LineMeta{}, false
	}
	return m.lineMetas[row], true
}

func (m *QuickViewModel) Init() tea.Cmd {
	return nil
}

func (m *QuickViewModel) Update(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	m.Viewport, cmd = m.Viewport.Update(msg)
	return cmd
}

func (m *QuickViewModel) View() string {
	var vpView string
	if m.Selection.Active && !m.Selection.IsEmpty() {
		vpView = renderHighlightedViewport(
			m.renderedLines,
			m.Viewport.YOffset,
			m.Viewport.Height,
			m.Viewport.Width,
			m.Selection,
			m.getLineMetaForRow,
		)
	} else {
		vpView = m.Viewport.View()
	}
	return PaletteContainerStyle.Width(m.modalWidth).Render(vpView)
}

type QuickViewOverlay struct{}

func (f *QuickViewOverlay) IsVisible(main *Model) bool {
	return main.ActiveOverlay == overlayQuickView
}

func (f *QuickViewOverlay) View(main *Model) string {
	return renderQuickViewModal(main, main.QuickView, main.renderView())
}

func renderQuickViewModal(main *Model, qv *QuickViewModel, bg string) string {
	if qv == nil {
		return bg
	}
	rect := main.quickViewBounds()
	qv.GlamourRenderer = main.GlamourRenderer
	qv.EnsureRendered(rect.modalW, rect.vpW, rect.vpH)

	quickViewContent := qv.View()
	if quickViewContent == "" {
		return bg
	}

	return OverlayCenter(quickViewContent, bg)
}
