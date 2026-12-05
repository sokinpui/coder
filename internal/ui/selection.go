package ui

import (
	"encoding/base64"
	"fmt"
	"os"
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/sokinpui/coder/internal/clipboard"
)

type SelectionPoint struct {
	Row int
	Col int
}

type TextSelection struct {
	Active   bool
	Dragging bool
	Start    SelectionPoint
	End      SelectionPoint
}

func (s TextSelection) IsEmpty() bool {
	return s.Start.Row == s.End.Row && s.Start.Col == s.End.Col
}

func (s TextSelection) Normalize() (SelectionPoint, SelectionPoint) {
	if s.Start.Row < s.End.Row {
		return s.Start, s.End
	}
	if s.Start.Row > s.End.Row {
		return s.End, s.Start
	}
	if s.Start.Col <= s.End.Col {
		return s.Start, s.End
	}
	return s.End, s.Start
}

func (m Model) handleWheelScroll(lines int) (tea.Model, tea.Cmd) {
	if lines == 0 {
		return m, nil
	}

	if m.ActiveOverlay == overlayBtw {
		if lines < 0 && m.Btw.Viewport.YOffset > 0 {
			m.Btw.AutoScroll = false
			m.Btw.Viewport.LineUp(-lines)
			return m, nil
		}
		if lines > 0 && !m.Btw.Viewport.AtBottom() {
			m.Btw.Viewport.LineDown(lines)
			if m.Btw.Viewport.AtBottom() {
				m.Btw.AutoScroll = true
			}
			return m, nil
		}
		return m, nil
	}

	if m.ActiveOverlay == overlayQuickView {
		if m.QuickView == nil {
			return m, nil
		}
		if lines < 0 && m.QuickView.Viewport.YOffset > 0 {
			m.QuickView.Viewport.LineUp(-lines)
			return m, nil
		}
		if lines > 0 && !m.QuickView.Viewport.AtBottom() {
			m.QuickView.Viewport.LineDown(lines)
			return m, nil
		}
		return m, nil
	}

	if m.ActiveOverlay != overlayNone {
		return m, nil
	}

	if lines < 0 {
		if m.Chat.Viewport.YOffset <= 0 {
			return m, nil
		}
		m.Chat.AutoScroll = false
		m.Chat.Viewport.LineUp(-lines)
		if m.Chat.Selection.Active {
			(&m).ensureVisibleSelectionMetas()
		}
		return m, m.renderUncachedVisibleCmd()
	}

	flushCmd := m.flushDirtyViewportIfNearBottom(lines)
	if m.Chat.Viewport.AtBottom() {
		m.Chat.AutoScroll = true
		return m, flushCmd
	}
	m.Chat.Viewport.LineDown(lines)
	if m.Chat.Viewport.AtBottom() {
		m.Chat.AutoScroll = true
	}
	if m.Chat.Selection.Active {
		(&m).ensureVisibleSelectionMetas()
	}
	return m, tea.Batch(flushCmd, m.renderUncachedVisibleCmd())
}

func (m Model) handleMouseMsg(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.ActiveOverlay == overlayQuickView {
		if m.QuickView == nil {
			return m, nil
		}
		if msg.Button == tea.MouseButtonWheelUp {
			return m.handleWheelScroll(-2)
		}
		if msg.Button == tea.MouseButtonWheelDown {
			return m.handleWheelScroll(2)
		}
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			quickViewWidth := m.Width * 3 / 4
			quickViewHeight := m.Height * 3 / 4
			xStart := (m.Width - quickViewWidth) / 2
			xEnd := xStart + quickViewWidth
			yStart := (m.Height - quickViewHeight) / 2
			yEnd := yStart + quickViewHeight
			if msg.X < xStart || msg.X >= xEnd || msg.Y < yStart || msg.Y >= yEnd {
				m.ActiveOverlay = overlayNone
				if m.State == stateIdle {
					m.Chat.TextArea.Focus()
					return m, textarea.Blink
				}
				return m, nil
			}
		}
		return m, nil
	}

	if m.ActiveOverlay != overlayNone {
		return m, nil
	}

	if msg.Button == tea.MouseButtonWheelUp {
		return m.handleWheelScroll(-2)
	}

	if msg.Button == tea.MouseButtonWheelDown {
		return m.handleWheelScroll(2)
	}

	if msg.Action == tea.MouseActionMotion && !m.Chat.Selection.Dragging {
		return m, nil
	}

	if len(m.Chat.RenderedLines) == 0 {
		(&m).syncViewport(0)
	}

	switch msg.Action {
	case tea.MouseActionPress:
		if msg.Button != tea.MouseButtonLeft {
			return m, nil
		}

		if msg.Y >= m.Chat.Viewport.Height {
			if !m.Chat.TextArea.Focused() && m.shouldFocusTextArea() {
				m.Chat.TextArea.Focus()
			}
			m.Chat.Selection.Active = false
			m.Chat.Selection.Dragging = false
			return m, textarea.Blink
		}

		m.Chat.AutoScroll = false
		flushCmd := (&m).flushDirtyViewportIfNearBottom(0)
		absRow := m.Chat.Viewport.YOffset + msg.Y
		col := max(0, msg.X)
		m.Chat.Selection = TextSelection{
			Active:   true,
			Dragging: true,
			Start:    SelectionPoint{Row: absRow, Col: col},
			End:      SelectionPoint{Row: absRow, Col: col},
		}
		(&m).ensureLineMetasForRange(absRow, absRow, false)
		return m, flushCmd

	case tea.MouseActionMotion:
		if !m.Chat.Selection.Dragging {
			return m, nil
		}

		var flushCmd tea.Cmd
		prevYOffset := m.Chat.Viewport.YOffset
		if msg.Y <= 0 {
			m.Chat.Viewport.LineUp(1)
		} else if msg.Y >= m.Chat.Viewport.Height-1 {
			flushCmd = (&m).flushDirtyViewportIfNearBottom(1)
			m.Chat.Viewport.LineDown(1)
		}

		clampedY := max(0, min(msg.Y, m.Chat.Viewport.Height-1))
		absRow := m.Chat.Viewport.YOffset + clampedY
		col := max(0, msg.X)

		if absRow == m.Chat.Selection.End.Row && col == m.Chat.Selection.End.Col && m.Chat.Viewport.YOffset == prevYOffset {
			return m, flushCmd
		}

		m.Chat.Selection.End = SelectionPoint{Row: absRow, Col: col}
		(&m).ensureVisibleSelectionMetas()
		if m.Chat.Viewport.YOffset != prevYOffset {
			return m, tea.Batch(flushCmd, m.renderUncachedVisibleCmd())
		}
		return m, flushCmd

	case tea.MouseActionRelease:
		if !m.Chat.Selection.Dragging {
			return m, nil
		}

		clampedY := max(0, min(msg.Y, m.Chat.Viewport.Height-1))
		absRow := m.Chat.Viewport.YOffset + clampedY
		col := max(0, msg.X)
		m.Chat.Selection.End = SelectionPoint{Row: absRow, Col: col}

		m.Chat.Selection.Dragging = false
		if m.Chat.Selection.IsEmpty() {
			m.Chat.Selection.Active = false
			return m, nil
		}

		startSel, endSel := m.Chat.Selection.Normalize()
		(&m).ensureLineMetasForRange(startSel.Row, endSel.Row, true)
		newModel, copyCmd := m.copySelectedText()
		return newModel, copyCmd
	}

	return m, nil
}

func (m Model) renderSelectionViewportView() string {
	vpHeight := m.Chat.Viewport.Height
	if vpHeight <= 0 {
		return ""
	}
	lines := m.Chat.RenderedLines
	total := len(lines)
	startRow := clamp(m.Chat.Viewport.YOffset, 0, total)
	endRow := min(total, startRow+vpHeight)

	startSel, endSel := m.Chat.Selection.Normalize()
	var b strings.Builder
	for i := range vpHeight {
		if i > 0 {
			b.WriteByte('\n')
		}
		r := startRow + i
		if r >= endRow {
			continue
		}
		line := strings.TrimRight(lines[r], "\r")
		if r >= startSel.Row && r <= endSel.Row {
			line = m.highlightVisibleRow(r, line, startSel, endSel)
		}
		b.WriteString(line)
	}
	return b.String()
}

func (m Model) highlightVisibleRow(r int, line string, start, end SelectionPoint) string {
	if line == "" {
		return line
	}
	meta, ok := m.getLineMetaForRow(r)
	if ok && meta.IsDecoration {
		return line
	}

	sc := meta.ContentColStart
	ec := meta.ContentColEnd
	if !ok || ec <= 0 {
		plain := ansi.Strip(line)
		ec = ansi.StringWidth(strings.TrimRight(plain, " \r\n"))
	}

	if r == start.Row {
		sc = max(sc, start.Col)
	}
	if r == end.Row {
		ec = min(ec, end.Col)
	}
	if sc >= ec {
		return line
	}

	lineWidth := ansi.StringWidth(line)
	if lineWidth == 0 {
		return line
	}
	return highlightLineRange(line, sc, ec, lineWidth)
}

func highlightLineRange(line string, sc, ec, lineWidth int) string {
	line = strings.TrimRight(line, "\r")
	left := ansi.Cut(line, 0, sc)
	mid := ansi.Cut(line, sc, ec)
	right := ansi.Cut(line, ec, lineWidth)

	if mid == "" {
		return line
	}

	styledMid := strings.ReplaceAll(mid, "\x1b[0m", "\x1b[0m\x1b[7m")
	styledMid = strings.ReplaceAll(styledMid, "\x1b[m", "\x1b[m\x1b[7m")

	return left + "\x1b[7m" + styledMid + "\x1b[27m" + right
}

func (m Model) extractSelectedText() string {
	if !m.Chat.Selection.Active || m.Chat.Selection.IsEmpty() || len(m.Chat.RenderedLines) == 0 {
		return ""
	}

	start, end := m.Chat.Selection.Normalize()
	if start.Row >= len(m.Chat.RenderedLines) {
		return ""
	}

	firstRow := max(0, start.Row)
	lastRow := min(len(m.Chat.RenderedLines)-1, end.Row)

	var sb strings.Builder
	hasOutput := false
	lastOutputRow := -1
	pendingBlankLines := 0

	for r := firstRow; r <= lastRow; r++ {
		line := m.Chat.RenderedLines[r]
		plain := ansi.Strip(line)
		trimmed := strings.TrimRight(plain, " \r\n")
		if len(trimmed) == 0 {
			if hasOutput && r < lastRow {
				pendingBlankLines++
			}
			continue
		}

		meta, ok := m.getLineMetaForRow(r)
		if ok && meta.IsDecoration {
			continue
		}

		sc := meta.ContentColStart
		ec := meta.ContentColEnd
		if ec <= 0 {
			ec = ansi.StringWidth(trimmed)
		}
		if r == start.Row {
			sc = max(sc, start.Col)
		}
		if r == end.Row {
			ec = min(ec, end.Col)
		}
		if sc >= ec {
			continue
		}

		selectedPart := ansi.Cut(plain, sc, ec)
		selectedPart = strings.TrimRight(selectedPart, "\r\n")

		if !hasOutput {
			sb.WriteString(selectedPart)
			hasOutput = true
			lastOutputRow = r
			pendingBlankLines = 0
			continue
		}

		if pendingBlankLines == 0 && lastOutputRow == r-1 && meta.IsContinuation && sc == meta.ContentColStart {
			trimmedPart := strings.TrimLeft(selectedPart, " ")
			if meta.WrapJoinSpace && !strings.HasSuffix(sb.String(), " ") && trimmedPart != "" {
				sb.WriteByte(' ')
			}
			sb.WriteString(trimmedPart)
			lastOutputRow = r
			continue
		}

		for range pendingBlankLines + 1 {
			sb.WriteByte('\n')
		}
		pendingBlankLines = 0
		sb.WriteString(selectedPart)
		lastOutputRow = r
	}

	return cleanPlaceholders(sb.String())
}

func cleanPlaceholders(text string) string {
	return strings.Map(func(r rune) rune {
		if r == '\U0010EEEE' || (r >= 0x0300 && r <= 0x036F) {
			return -1
		}
		return r
	}, text)
}

func (m Model) copySelectedText() (Model, tea.Cmd) {
	text := m.extractSelectedText()
	if strings.TrimSpace(text) == "" {
		m.Chat.Selection.Active = false
		return m, nil
	}

	m.StatusBarMessage = "Selected text copied to clipboard"
	cfg := m.Session.GetConfig()
	var copyCmdStr string
	if cfg != nil {
		copyCmdStr = cfg.Clipboard.CopyCmd
	}

	return m, tea.Batch(
		copyToClipboardCmd(text, copyCmdStr),
		clearStatusBarCmd(),
	)
}

func copyToClipboardCmd(text, customCmd string) tea.Cmd {
	return func() tea.Msg {
		_ = clipboard.Copy(text, customCmd)
		emitOSC52(text)
		return nil
	}
}

func emitOSC52(text string) {
	b64 := base64.StdEncoding.EncodeToString([]byte(text))
	osc := fmt.Sprintf("\x1b]52;c;%s\x07", b64)
	if os.Getenv("TMUX") != "" {
		osc = fmt.Sprintf("\x1bPtmux;\x1b\x1b]52;c;%s\x07\x1b\\", b64)
	}
	writeTerminalSequence(osc)
}
