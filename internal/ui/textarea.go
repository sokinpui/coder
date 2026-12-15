package ui

import (
	"sort"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const textAreaBlinkInterval = 530 * time.Millisecond

var nextTextAreaID atomic.Int64

type textAreaBlinkMsg struct {
	id  int64
	tag int
}

type wrapRow struct {
	startCol int
	endCol   int
	width    int
}

type textLine struct {
	runes     []rune
	wrapWidth int
	wrapped   []wrapRow
	wrapDirty bool
}

type textAreaPoint struct {
	Row int
	Col int
}

type textAreaSelection struct {
	Active   bool
	Dragging bool
	Start    textAreaPoint
	End      textAreaPoint
}

type ChatTextArea struct {
	id            int64
	Placeholder   string
	lines         []textLine
	row           int
	col           int
	desiredCol    int
	topLine       int
	topSubRow     int
	width         int
	height        int
	focused       bool
	cursorVisible bool
	blinkTag      int
	selection     textAreaSelection
}

func (s textAreaSelection) IsEmpty() bool {
	return s.Start == s.End
}

func (s textAreaSelection) Normalize() (textAreaPoint, textAreaPoint) {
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

func NewChatTextArea() ChatTextArea {
	return ChatTextArea{
		id:            nextTextAreaID.Add(1),
		lines:         []textLine{{wrapDirty: true}},
		desiredCol:    -1,
		width:         80,
		height:        1,
		cursorVisible: true,
	}
}

func (t ChatTextArea) HasSelection() bool {
	return t.selection.Active && !t.selection.IsEmpty()
}

func (t ChatTextArea) IsSelectionDragging() bool {
	return t.selection.Dragging
}

func (t *ChatTextArea) ClearSelection() {
	t.selection = textAreaSelection{}
}

func (t *ChatTextArea) CanScrollUp() bool {
	return t.topLine > 0 || t.topSubRow > 0
}

func (t *ChatTextArea) CanScrollDown() bool {
	if len(t.lines) == 0 {
		return false
	}
	topLine := clamp(t.topLine, 0, len(t.lines)-1)
	topRows := t.getWrapped(topLine)
	topSub := clamp(t.topSubRow, 0, len(topRows)-1)
	avail := len(topRows) - topSub
	for r := topLine + 1; r < len(t.lines); r++ {
		avail += len(t.getWrapped(r))
		if avail > t.height {
			return true
		}
	}
	return avail > t.height
}

func (t *ChatTextArea) ScrollUp(n int) bool {
	if n <= 0 || !t.CanScrollUp() {
		return false
	}
	prevLine, prevSub := t.topLine, t.topSubRow
	for range n {
		if t.topSubRow > 0 {
			t.topSubRow--
			continue
		}
		if t.topLine == 0 {
			break
		}
		t.topLine--
		t.topSubRow = len(t.getWrapped(t.topLine)) - 1
	}
	return t.topLine != prevLine || t.topSubRow != prevSub
}

func (t *ChatTextArea) ScrollDown(n int) bool {
	if n <= 0 || !t.CanScrollDown() {
		return false
	}
	prevLine, prevSub := t.topLine, t.topSubRow
	for range n {
		if !t.CanScrollDown() {
			break
		}
		rows := t.getWrapped(t.topLine)
		if t.topSubRow+1 < len(rows) {
			t.topSubRow++
			continue
		}
		if t.topLine+1 < len(t.lines) {
			t.topLine++
			t.topSubRow = 0
		}
	}
	t.clampScrollBottom()
	return t.topLine != prevLine || t.topSubRow != prevSub
}

func (t *ChatTextArea) StartMouseSelection(relX, relY int) {
	if t.Value() == "" {
		t.ClearSelection()
		return
	}
	selPt, cursorPt := t.pointAtVisualPos(relX, relY)
	t.row = cursorPt.Row
	t.col = cursorPt.Col
	t.desiredCol = -1
	t.cursorVisible = true
	t.blinkTag++
	t.selection = textAreaSelection{
		Active:   true,
		Dragging: true,
		Start:    selPt,
		End:      selPt,
	}
}

func (t *ChatTextArea) UpdateMouseSelection(relX, relY int) bool {
	if !t.selection.Dragging {
		return false
	}
	selPt, _ := t.pointAtVisualPos(relX, relY)
	if selPt == t.selection.End {
		return false
	}
	t.selection.End = selPt
	return true
}

func (t *ChatTextArea) EndMouseSelection(relX, relY int) {
	if !t.selection.Dragging {
		return
	}
	selPt, _ := t.pointAtVisualPos(relX, relY)
	t.selection.End = selPt
	t.selection.Dragging = false
	if t.selection.IsEmpty() {
		t.selection.Active = false
	}
}

func (t ChatTextArea) SelectedText() string {
	if !t.HasSelection() || len(t.lines) == 0 {
		return ""
	}
	start, end := t.selection.Normalize()
	start.Row = clamp(start.Row, 0, len(t.lines)-1)
	end.Row = clamp(end.Row, 0, len(t.lines)-1)
	start.Col = clamp(start.Col, 0, len(t.lines[start.Row].runes))
	end.Col = clamp(end.Col, 0, len(t.lines[end.Row].runes))
	if start == end {
		return ""
	}

	if start.Row == end.Row {
		return string(t.lines[start.Row].runes[start.Col:end.Col])
	}

	var sb strings.Builder
	sb.WriteString(string(t.lines[start.Row].runes[start.Col:]))
	for r := start.Row + 1; r < end.Row; r++ {
		sb.WriteByte('\n')
		sb.WriteString(string(t.lines[r].runes))
	}
	sb.WriteByte('\n')
	sb.WriteString(string(t.lines[end.Row].runes[:end.Col]))
	return sb.String()
}

func (t *ChatTextArea) pointAtVisualPos(relX, relY int) (textAreaPoint, textAreaPoint) {
	if len(t.lines) == 0 {
		return textAreaPoint{}, textAreaPoint{}
	}
	if relY < 0 && !t.CanScrollUp() {
		return textAreaPoint{Row: 0, Col: 0}, textAreaPoint{Row: 0, Col: 0}
	}
	lastRow := len(t.lines) - 1
	if relY >= t.height && !t.CanScrollDown() {
		endPt := textAreaPoint{Row: lastRow, Col: len(t.lines[lastRow].runes)}
		return endPt, endPt
	}

	targetRow := max(0, relY)
	r := clamp(t.topLine, 0, lastRow)
	rows := t.getWrapped(r)
	sr := clamp(t.topSubRow, 0, len(rows)-1)

	step := 0
	for r < len(t.lines) {
		rows = t.getWrapped(r)
		for sr < len(rows) {
			if step == targetRow {
				wr := rows[sr]
				isLastSubRow := sr == len(rows)-1
				runes := t.lines[r].runes
				col := wr.endCol
				if relX <= 0 {
					col = wr.startCol
				} else {
					w := 0
					for c := wr.startCol; c < wr.endCol; c++ {
						rw := runeDisplayWidth(runes[c])
						if w+rw > relX {
							col = c
							break
						}
						w += rw
					}
				}
				cursorCol := col
				if !isLastSubRow && cursorCol == wr.endCol && wr.endCol > wr.startCol {
					cursorCol = wr.endCol - 1
				}
				return textAreaPoint{Row: r, Col: col}, textAreaPoint{Row: r, Col: cursorCol}
			}
			step++
			sr++
		}
		r++
		sr = 0
	}

	endPt := textAreaPoint{Row: lastRow, Col: len(t.lines[lastRow].runes)}
	return endPt, endPt
}

func (t *ChatTextArea) Focus() tea.Cmd {
	t.focused = true
	t.cursorVisible = true
	t.blinkTag++
	return t.scheduleBlink()
}

func (t *ChatTextArea) Blur() {
	t.focused = false
	t.cursorVisible = false
	t.blinkTag++
}

func (t ChatTextArea) Focused() bool {
	return t.focused
}

func (t *ChatTextArea) scheduleBlink() tea.Cmd {
	if !t.focused {
		return nil
	}
	id := t.id
	tag := t.blinkTag
	return tea.Tick(textAreaBlinkInterval, func(time.Time) tea.Msg {
		return textAreaBlinkMsg{id: id, tag: tag}
	})
}

func (t ChatTextArea) Width() int {
	return t.width
}

func (t *ChatTextArea) SetWidth(w int) {
	if w < 1 {
		w = 1
	}
	if t.width == w {
		return
	}
	t.width = w
	t.ensureCursorVisible()
}

func (t ChatTextArea) Height() int {
	return t.height
}

func (t *ChatTextArea) SetHeight(h int) {
	if h < 1 {
		h = 1
	}
	if t.height == h {
		return
	}
	t.height = h
	t.ensureCursorVisible()
}

func (t ChatTextArea) Line() int {
	return t.row
}

func (t ChatTextArea) LineCount() int {
	return len(t.lines)
}

func (t ChatTextArea) HasCommandPrefix() bool {
	if len(t.lines) == 0 || len(t.lines[0].runes) == 0 {
		return false
	}
	first := t.lines[0].runes[0]
	return first == '/' || first == '@' || first == '!'
}

func (t ChatTextArea) Value() string {
	if len(t.lines) == 0 {
		return ""
	}
	if len(t.lines) == 1 && len(t.lines[0].runes) == 0 {
		return ""
	}

	var total int
	for i := range t.lines {
		total += len(t.lines[i].runes) + 1
	}
	var sb strings.Builder
	sb.Grow(total)
	for i := range t.lines {
		if i > 0 {
			sb.WriteByte('\n')
		}
		for _, r := range t.lines[i].runes {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func (t *ChatTextArea) Reset() {
	t.SetValue("")
}

func (t *ChatTextArea) SetValue(s string) {
	t.ClearSelection()
	if strings.ContainsRune(s, '\r') {
		s = strings.ReplaceAll(s, "\r\n", "\n")
		s = strings.ReplaceAll(s, "\r", "\n")
	}

	if s == "" {
		t.lines = []textLine{{wrapDirty: true}}
		t.row = 0
		t.col = 0
		t.topLine = 0
		t.topSubRow = 0
		t.desiredCol = -1
		return
	}

	rawLines := strings.Split(s, "\n")
	lines := make([]textLine, len(rawLines))
	for i, raw := range rawLines {
		if raw != "" {
			lines[i].runes = []rune(raw)
		}
		lines[i].wrapDirty = true
	}

	t.lines = lines
	t.row = len(t.lines) - 1
	t.col = len(t.lines[t.row].runes)
	t.topLine = 0
	t.topSubRow = 0
	t.desiredCol = -1
	t.ensureCursorVisible()
}

func (t *ChatTextArea) CursorEnd() {
	if len(t.lines) == 0 {
		t.lines = []textLine{{wrapDirty: true}}
	}
	t.row = clamp(t.row, 0, len(t.lines)-1)
	t.col = len(t.lines[t.row].runes)
	t.desiredCol = -1
	t.ensureCursorVisible()
}

func (t *ChatTextArea) MoveToBegin() {
	t.ClearSelection()
	t.row = 0
	t.col = 0
	t.desiredCol = -1
	t.ensureCursorVisible()
}

func (t *ChatTextArea) MoveToEnd() {
	t.ClearSelection()
	if len(t.lines) == 0 {
		t.lines = []textLine{{wrapDirty: true}}
	}
	t.row = len(t.lines) - 1
	t.col = len(t.lines[t.row].runes)
	t.desiredCol = -1
	t.ensureCursorVisible()
}

func (t *ChatTextArea) InsertString(s string) {
	t.deleteSelection()
	if s == "" {
		return
	}
	if strings.ContainsRune(s, '\r') {
		s = strings.ReplaceAll(s, "\r\n", "\n")
		s = strings.ReplaceAll(s, "\r", "\n")
	}

	if !strings.ContainsRune(s, '\n') {
		ins := []rune(s)
		if len(ins) == 0 {
			return
		}
		line := t.lines[t.row].runes
		newLen := len(line) + len(ins)
		if cap(line) >= newLen {
			line = line[:newLen]
		} else {
			grown := make([]rune, newLen, max(newLen, len(line)*2))
			copy(grown, line[:t.col])
			copy(grown[t.col+len(ins):], line[t.col:])
			copy(grown[t.col:], ins)
			t.lines[t.row].runes = grown
			t.lines[t.row].wrapDirty = true
			t.col += len(ins)
			t.desiredCol = -1
			t.ensureCursorVisible()
			return
		}
		copy(line[t.col+len(ins):], line[t.col:newLen-len(ins)])
		copy(line[t.col:], ins)
		t.lines[t.row].runes = line
		t.lines[t.row].wrapDirty = true
		t.col += len(ins)
		t.desiredCol = -1
		t.ensureCursorVisible()
		return
	}

	parts := strings.Split(s, "\n")
	cur := t.lines[t.row].runes
	head := cur[:t.col:t.col]
	tail := append([]rune(nil), cur[t.col:]...)

	firstRunes := []rune(parts[0])
	t.lines[t.row].runes = append(append([]rune(nil), head...), firstRunes...)
	t.lines[t.row].wrapDirty = true

	insertedCount := len(parts) - 1
	inserted := make([]textLine, insertedCount)
	for i := 1; i < len(parts)-1; i++ {
		if parts[i] != "" {
			inserted[i-1].runes = []rune(parts[i])
		}
		inserted[i-1].wrapDirty = true
	}

	lastPart := []rune(parts[len(parts)-1])
	lastCombined := make([]rune, 0, len(lastPart)+len(tail))
	lastCombined = append(lastCombined, lastPart...)
	lastCombined = append(lastCombined, tail...)
	inserted[insertedCount-1] = textLine{
		runes:     lastCombined,
		wrapDirty: true,
	}

	oldLen := len(t.lines)
	newLines := make([]textLine, oldLen+insertedCount)
	copy(newLines, t.lines[:t.row+1])
	copy(newLines[t.row+1:], inserted)
	copy(newLines[t.row+1+insertedCount:], t.lines[t.row+1:])
	t.lines = newLines

	t.row += insertedCount
	t.col = len(lastPart)
	t.desiredCol = -1
	t.ensureCursorVisible()
}

func (t *ChatTextArea) InsertRune(r rune) {
	t.deleteSelection()
	if r == '\n' || r == '\r' {
		t.splitLine()
		return
	}

	line := t.lines[t.row].runes
	if t.col == len(line) {
		t.lines[t.row].runes = append(line, r)
	} else {
		line = append(line, 0)
		copy(line[t.col+1:], line[t.col:])
		line[t.col] = r
		t.lines[t.row].runes = line
	}

	t.col++
	t.lines[t.row].wrapDirty = true
	t.desiredCol = -1
	t.ensureCursorVisible()
}

func (t *ChatTextArea) VisibleLineCount(maxLines int) int {
	return t.VisibleLineCountAt(t.width, maxLines)
}

func (t *ChatTextArea) VisibleLineCountAt(width int, maxLines int) int {
	if width <= 0 {
		return max(1, len(t.lines))
	}
	if maxLines > 0 && len(t.lines) > maxLines {
		return len(t.lines)
	}

	count := 0
	for i := range t.lines {
		count += len(t.getWrappedAt(i, width))
		if maxLines > 0 && count > maxLines {
			return count
		}
	}
	return max(1, count)
}

func (t ChatTextArea) Update(msg tea.Msg) (ChatTextArea, tea.Cmd) {
	switch msg := msg.(type) {
	case textAreaBlinkMsg:
		if !t.focused || msg.id != t.id || msg.tag != t.blinkTag {
			return t, nil
		}
		t.cursorVisible = !t.cursorVisible
		return t, t.scheduleBlink()

	case tea.PasteMsg:
		if !t.focused {
			return t, nil
		}
		t.InsertString(msg.Content)
		t.cursorVisible = true
		t.blinkTag++
		return t, t.scheduleBlink()

	case tea.KeyPressMsg:
		if !t.focused {
			return t, nil
		}
		if !t.handleKey(msg) {
			return t, nil
		}
		t.cursorVisible = true
		t.blinkTag++
		return t, t.scheduleBlink()
	}

	return t, nil
}

func (t *ChatTextArea) handleKey(msg tea.KeyPressMsg) bool {
	switch msg.String() {
	case "enter", "alt+enter":
		t.splitLine()
		return true
	case "backspace", "shift+backspace", "ctrl+h":
		t.backspace()
		return true
	case "delete", "ctrl+d":
		t.deleteChar()
		return true
	case "left", "ctrl+b":
		t.moveLeft()
		return true
	case "right", "ctrl+f":
		t.moveRight()
		return true
	case "up", "ctrl+p":
		t.moveUp()
		return true
	case "down", "ctrl+n":
		t.moveDown()
		return true
	case "home", "ctrl+a":
		t.lineStart()
		return true
	case "end", "ctrl+e":
		t.lineEnd()
		return true
	case "alt+left", "alt+b":
		t.wordLeft()
		return true
	case "alt+right", "alt+f":
		t.wordRight()
		return true
	case "alt+backspace", "ctrl+w":
		t.deleteWordBackward()
		return true
	case "alt+d", "alt+delete":
		t.deleteWordForward()
		return true
	case "ctrl+k":
		t.deleteToLineEnd()
		return true
	case "ctrl+u":
		t.deleteToLineStart()
		return true
	case "pgup":
		t.pageMove(false)
		return true
	case "pgdown":
		t.pageMove(true)
		return true
	case "ctrl+home", "alt+<":
		t.MoveToBegin()
		return true
	case "ctrl+end", "alt+>":
		t.MoveToEnd()
		return true
	}

	if msg.Mod.Contains(tea.ModCtrl) || msg.Mod.Contains(tea.ModAlt) {
		return false
	}

	if msg.Code == tea.KeySpace {
		t.InsertRune(' ')
		return true
	}

	if len(msg.Text) == 0 {
		return false
	}

	r, size := utf8.DecodeRuneInString(msg.Text)
	if size == len(msg.Text) && r != utf8.RuneError && r != '\n' && r != '\r' {
		t.InsertRune(r)
		return true
	}

	t.InsertString(msg.Text)
	return true
}

func (t *ChatTextArea) deleteSelection() bool {
	if !t.HasSelection() || len(t.lines) == 0 {
		t.ClearSelection()
		return false
	}

	start, end := t.selection.Normalize()
	start.Row = clamp(start.Row, 0, len(t.lines)-1)
	end.Row = clamp(end.Row, 0, len(t.lines)-1)
	start.Col = clamp(start.Col, 0, len(t.lines[start.Row].runes))
	end.Col = clamp(end.Col, 0, len(t.lines[end.Row].runes))

	if start == end {
		t.ClearSelection()
		return false
	}

	if start.Row == end.Row {
		runes := t.lines[start.Row].runes
		next := make([]rune, 0, len(runes)-(end.Col-start.Col))
		next = append(next, runes[:start.Col]...)
		next = append(next, runes[end.Col:]...)
		t.lines[start.Row].runes = next
		t.lines[start.Row].wrapDirty = true
	} else {
		head := t.lines[start.Row].runes[:start.Col]
		tail := t.lines[end.Row].runes[end.Col:]
		merged := make([]rune, 0, len(head)+len(tail))
		merged = append(merged, head...)
		merged = append(merged, tail...)
		t.lines[start.Row].runes = merged
		t.lines[start.Row].wrapDirty = true

		removed := end.Row - start.Row
		copy(t.lines[start.Row+1:], t.lines[end.Row+1:])
		for i := len(t.lines) - removed; i < len(t.lines); i++ {
			t.lines[i] = textLine{}
		}
		t.lines = t.lines[:len(t.lines)-removed]
	}

	t.row = start.Row
	t.col = start.Col
	t.desiredCol = -1
	t.ClearSelection()
	t.ensureCursorVisible()
	return true
}

func (t *ChatTextArea) splitLine() {
	t.deleteSelection()
	line := t.lines[t.row].runes
	head := line[:t.col:t.col]
	tail := append([]rune(nil), line[t.col:]...)
	t.lines[t.row].runes = head
	t.lines[t.row].wrapDirty = true

	t.lines = append(t.lines, textLine{})
	copy(t.lines[t.row+2:], t.lines[t.row+1:])
	t.lines[t.row+1] = textLine{runes: tail, wrapDirty: true}
	t.row++
	t.col = 0
	t.desiredCol = -1
	t.ensureCursorVisible()
}

func (t *ChatTextArea) backspace() {
	if t.deleteSelection() {
		return
	}
	if t.col > 0 {
		line := t.lines[t.row].runes
		copy(line[t.col-1:], line[t.col:])
		t.lines[t.row].runes = line[:len(line)-1]
		t.lines[t.row].wrapDirty = true
		t.col--
		t.desiredCol = -1
		t.ensureCursorVisible()
		return
	}

	if t.row == 0 {
		return
	}

	prevLen := len(t.lines[t.row-1].runes)
	t.lines[t.row-1].runes = append(t.lines[t.row-1].runes, t.lines[t.row].runes...)
	t.lines[t.row-1].wrapDirty = true
	copy(t.lines[t.row:], t.lines[t.row+1:])
	t.lines[len(t.lines)-1] = textLine{}
	t.lines = t.lines[:len(t.lines)-1]
	t.row--
	t.col = prevLen
	t.desiredCol = -1
	t.ensureCursorVisible()
}

func (t *ChatTextArea) deleteChar() {
	if t.deleteSelection() {
		return
	}
	line := t.lines[t.row].runes
	if t.col < len(line) {
		copy(line[t.col:], line[t.col+1:])
		t.lines[t.row].runes = line[:len(line)-1]
		t.lines[t.row].wrapDirty = true
		t.desiredCol = -1
		t.ensureCursorVisible()
		return
	}

	if t.row+1 >= len(t.lines) {
		return
	}

	t.lines[t.row].runes = append(line, t.lines[t.row+1].runes...)
	t.lines[t.row].wrapDirty = true
	copy(t.lines[t.row+1:], t.lines[t.row+2:])
	t.lines[len(t.lines)-1] = textLine{}
	t.lines = t.lines[:len(t.lines)-1]
	t.desiredCol = -1
	t.ensureCursorVisible()
}

func (t *ChatTextArea) deleteToLineEnd() {
	t.ClearSelection()
	line := t.lines[t.row].runes
	if t.col < len(line) {
		t.lines[t.row].runes = line[:t.col:t.col]
		t.lines[t.row].wrapDirty = true
		t.desiredCol = -1
		t.ensureCursorVisible()
		return
	}
	if t.row+1 < len(t.lines) {
		t.deleteChar()
	}
}

func (t *ChatTextArea) deleteToLineStart() {
	t.ClearSelection()
	if t.col == 0 {
		return
	}
	line := t.lines[t.row].runes
	remaining := append([]rune(nil), line[t.col:]...)
	t.lines[t.row].runes = remaining
	t.lines[t.row].wrapDirty = true
	t.col = 0
	t.desiredCol = -1
	t.ensureCursorVisible()
}

func (t *ChatTextArea) moveLeft() {
	if t.HasSelection() {
		start, _ := t.selection.Normalize()
		t.row, t.col = start.Row, start.Col
		t.desiredCol = -1
		t.ClearSelection()
		t.ensureCursorVisible()
		return
	}
	if t.col > 0 {
		t.col--
	} else if t.row > 0 {
		t.row--
		t.col = len(t.lines[t.row].runes)
	}
	t.desiredCol = -1
	t.ensureCursorVisible()
}

func (t *ChatTextArea) moveRight() {
	if t.HasSelection() {
		_, end := t.selection.Normalize()
		t.row, t.col = end.Row, end.Col
		t.desiredCol = -1
		t.ClearSelection()
		t.ensureCursorVisible()
		return
	}
	if t.col < len(t.lines[t.row].runes) {
		t.col++
	} else if t.row+1 < len(t.lines) {
		t.row++
		t.col = 0
	}
	t.desiredCol = -1
	t.ensureCursorVisible()
}

func (t *ChatTextArea) moveUp() {
	t.ClearSelection()
	subRow, visCol := t.cursorVisualPos()
	if t.desiredCol < 0 {
		t.desiredCol = visCol
	}

	if subRow > 0 {
		rows := t.getWrapped(t.row)
		t.col = t.colForVisualOffset(t.row, rows[subRow-1], subRow-1 == len(rows)-1, t.desiredCol)
		t.ensureCursorVisible()
		return
	}

	if t.row == 0 {
		t.col = 0
		t.desiredCol = -1
		t.ensureCursorVisible()
		return
	}

	t.row--
	prevRows := t.getWrapped(t.row)
	lastSub := len(prevRows) - 1
	t.col = t.colForVisualOffset(t.row, prevRows[lastSub], true, t.desiredCol)
	t.ensureCursorVisible()
}

func (t *ChatTextArea) moveDown() {
	t.ClearSelection()
	subRow, visCol := t.cursorVisualPos()
	if t.desiredCol < 0 {
		t.desiredCol = visCol
	}

	rows := t.getWrapped(t.row)
	if subRow+1 < len(rows) {
		nextSub := subRow + 1
		t.col = t.colForVisualOffset(t.row, rows[nextSub], nextSub == len(rows)-1, t.desiredCol)
		t.ensureCursorVisible()
		return
	}

	if t.row+1 >= len(t.lines) {
		t.col = len(t.lines[t.row].runes)
		t.desiredCol = -1
		t.ensureCursorVisible()
		return
	}

	t.row++
	nextRows := t.getWrapped(t.row)
	t.col = t.colForVisualOffset(t.row, nextRows[0], len(nextRows) == 1, t.desiredCol)
	t.ensureCursorVisible()
}

func (t *ChatTextArea) pageMove(down bool) {
	t.ClearSelection()
	steps := max(1, t.height)
	for range steps {
		if down {
			t.moveDown()
		} else {
			t.moveUp()
		}
	}
}

func (t *ChatTextArea) lineStart() {
	t.ClearSelection()
	subRow, _ := t.cursorVisualPos()
	rows := t.getWrapped(t.row)
	rowStart := rows[subRow].startCol
	if t.col == rowStart {
		t.col = 0
	} else {
		t.col = rowStart
	}
	t.desiredCol = -1
	t.ensureCursorVisible()
}

func (t *ChatTextArea) lineEnd() {
	t.ClearSelection()
	subRow, _ := t.cursorVisualPos()
	rows := t.getWrapped(t.row)
	wr := rows[subRow]
	target := wr.endCol
	if subRow < len(rows)-1 && target > wr.startCol {
		target--
	}
	if t.col == target {
		t.col = len(t.lines[t.row].runes)
	} else {
		t.col = target
	}
	t.desiredCol = -1
	t.ensureCursorVisible()
}

func (t *ChatTextArea) wordLeft() {
	t.ClearSelection()
	if t.col == 0 {
		if t.row > 0 {
			t.row--
			t.col = len(t.lines[t.row].runes)
		}
		t.desiredCol = -1
		t.ensureCursorVisible()
		return
	}

	runes := t.lines[t.row].runes
	pos := t.col
	for pos > 0 && unicode.IsSpace(runes[pos-1]) {
		pos--
	}
	for pos > 0 && !unicode.IsSpace(runes[pos-1]) {
		pos--
	}
	t.col = pos
	t.desiredCol = -1
	t.ensureCursorVisible()
}

func (t *ChatTextArea) wordRight() {
	t.ClearSelection()
	runes := t.lines[t.row].runes
	if t.col >= len(runes) {
		if t.row+1 < len(t.lines) {
			t.row++
			t.col = 0
		}
		t.desiredCol = -1
		t.ensureCursorVisible()
		return
	}

	pos := t.col
	for pos < len(runes) && unicode.IsSpace(runes[pos]) {
		pos++
	}
	for pos < len(runes) && !unicode.IsSpace(runes[pos]) {
		pos++
	}
	t.col = pos
	t.desiredCol = -1
	t.ensureCursorVisible()
}

func (t *ChatTextArea) deleteWordBackward() {
	if t.deleteSelection() {
		return
	}
	if t.col == 0 {
		t.backspace()
		return
	}

	runes := t.lines[t.row].runes
	start := t.col
	for start > 0 && unicode.IsSpace(runes[start-1]) {
		start--
	}
	for start > 0 && !unicode.IsSpace(runes[start-1]) {
		start--
	}

	copy(runes[start:], runes[t.col:])
	t.lines[t.row].runes = runes[:len(runes)-(t.col-start)]
	t.lines[t.row].wrapDirty = true
	t.col = start
	t.desiredCol = -1
	t.ensureCursorVisible()
}

func (t *ChatTextArea) deleteWordForward() {
	if t.deleteSelection() {
		return
	}
	runes := t.lines[t.row].runes
	if t.col >= len(runes) {
		t.deleteChar()
		return
	}

	end := t.col
	for end < len(runes) && unicode.IsSpace(runes[end]) {
		end++
	}
	for end < len(runes) && !unicode.IsSpace(runes[end]) {
		end++
	}

	copy(runes[t.col:], runes[end:])
	t.lines[t.row].runes = runes[:len(runes)-(end-t.col)]
	t.lines[t.row].wrapDirty = true
	t.desiredCol = -1
	t.ensureCursorVisible()
}

func (t *ChatTextArea) getWrapped(lineIdx int) []wrapRow {
	return t.getWrappedAt(lineIdx, max(1, t.width))
}

func (t *ChatTextArea) getWrappedAt(lineIdx int, width int) []wrapRow {
	if width < 1 {
		width = 1
	}
	line := &t.lines[lineIdx]
	if !line.wrapDirty && line.wrapWidth == width && len(line.wrapped) > 0 {
		return line.wrapped
	}
	line.wrapped = wrapRunes(line.runes, width)
	line.wrapWidth = width
	line.wrapDirty = false
	return line.wrapped
}

func (t *ChatTextArea) cursorVisualPos() (int, int) {
	rows := t.getWrapped(t.row)
	sr := sort.Search(len(rows), func(i int) bool {
		return rows[i].startCol > t.col
	}) - 1
	if sr < 0 {
		sr = 0
	}
	if sr >= len(rows) {
		sr = len(rows) - 1
	}
	wr := rows[sr]
	runes := t.lines[t.row].runes
	visCol := runesDisplayWidth(runes[wr.startCol:min(t.col, len(runes))])
	return sr, visCol
}

func (t *ChatTextArea) colForVisualOffset(lineIdx int, wr wrapRow, isLastSubRow bool, targetVisCol int) int {
	if targetVisCol <= 0 {
		return wr.startCol
	}

	runes := t.lines[lineIdx].runes
	maxCol := wr.endCol
	if !isLastSubRow && maxCol > wr.startCol {
		maxCol--
	}

	w := 0
	for c := wr.startCol; c < maxCol; c++ {
		rw := runeDisplayWidth(runes[c])
		if w+rw > targetVisCol {
			return c
		}
		w += rw
	}
	return maxCol
}

func (t *ChatTextArea) ensureCursorVisible() {
	if len(t.lines) == 0 {
		t.lines = []textLine{{wrapDirty: true}}
	}
	t.row = clamp(t.row, 0, len(t.lines)-1)
	t.col = clamp(t.col, 0, len(t.lines[t.row].runes))
	if t.height < 1 {
		t.height = 1
	}

	t.topLine = clamp(t.topLine, 0, len(t.lines)-1)
	topRows := t.getWrapped(t.topLine)
	t.topSubRow = clamp(t.topSubRow, 0, len(topRows)-1)

	cursorSubRow, _ := t.cursorVisualPos()

	if t.row < t.topLine || (t.row == t.topLine && cursorSubRow < t.topSubRow) {
		t.topLine = t.row
		t.topSubRow = cursorSubRow
		t.clampScrollBottom()
		return
	}

	if t.row-t.topLine >= t.height {
		t.scrollBottomTo(t.row, cursorSubRow)
		return
	}

	dist := 0
	if t.topLine == t.row {
		dist = cursorSubRow - t.topSubRow
	} else {
		dist = len(topRows) - t.topSubRow
		for r := t.topLine + 1; r < t.row; r++ {
			dist += len(t.getWrapped(r))
			if dist >= t.height {
				t.scrollBottomTo(t.row, cursorSubRow)
				return
			}
		}
		dist += cursorSubRow
	}

	if dist >= t.height {
		t.scrollBottomTo(t.row, cursorSubRow)
		return
	}

	t.clampScrollBottom()
}

func (t *ChatTextArea) scrollBottomTo(targetRow, targetSubRow int) {
	rem := t.height - 1
	if targetSubRow >= rem {
		t.topLine = targetRow
		t.topSubRow = targetSubRow - rem
		return
	}

	rem -= targetSubRow
	for r := targetRow - 1; r >= 0; r-- {
		rows := t.getWrapped(r)
		if len(rows) >= rem {
			t.topLine = r
			t.topSubRow = len(rows) - rem
			return
		}
		rem -= len(rows)
	}

	t.topLine = 0
	t.topSubRow = 0
}

func (t *ChatTextArea) clampScrollBottom() {
	if t.topLine == 0 && t.topSubRow == 0 {
		return
	}

	avail := len(t.getWrapped(t.topLine)) - t.topSubRow
	for r := t.topLine + 1; r < len(t.lines) && avail < t.height; r++ {
		avail += len(t.getWrapped(r))
	}

	if avail >= t.height {
		return
	}

	need := t.height - avail
	if t.topSubRow >= need {
		t.topSubRow -= need
		return
	}

	need -= t.topSubRow
	t.topSubRow = 0
	for t.topLine > 0 {
		t.topLine--
		rows := t.getWrapped(t.topLine)
		if len(rows) >= need {
			t.topSubRow = len(rows) - need
			return
		}
		need -= len(rows)
	}
	t.topLine = 0
	t.topSubRow = 0
}

func (t ChatTextArea) View() string {
	width := max(1, t.width)
	height := max(1, t.height)

	if len(t.lines) == 1 && len(t.lines[0].runes) == 0 {
		return t.renderPlaceholderView(width, height)
	}

	viewCopy := t
	cursorSubRow, _ := viewCopy.cursorVisualPos()

	hasSel := viewCopy.HasSelection()
	drawCursor := viewCopy.focused && viewCopy.cursorVisible && !hasSel
	selBgSGR := ""
	if hasSel {
		selBgSGR = "\x1b[" + selectionBgParam() + "m"
	}

	var sb strings.Builder
	sb.Grow(height * (width + 8))

	renderedRows := 0
	r := viewCopy.topLine
	sr := viewCopy.topSubRow

	for r < len(viewCopy.lines) && renderedRows < height {
		rows := viewCopy.getWrapped(r)
		lineSelStart, lineSelEnd, hasLineSel := viewCopy.lineSelectionRange(r)
		for sr < len(rows) && renderedRows < height {
			if renderedRows > 0 {
				sb.WriteByte('\n')
			}
			isCursorRow := r == viewCopy.row && sr == cursorSubRow
			renderWrappedRow(&sb, viewCopy.lines[r].runes, rows[sr], width, isCursorRow, viewCopy.col, drawCursor, lineSelStart, lineSelEnd, hasLineSel, selBgSGR)
			renderedRows++
			sr++
		}
		r++
		sr = 0
	}

	if renderedRows < height {
		blank := strings.Repeat(" ", width)
		for renderedRows < height {
			if renderedRows > 0 {
				sb.WriteByte('\n')
			}
			sb.WriteString(blank)
			renderedRows++
		}
	}

	return sb.String()
}

func (t ChatTextArea) lineSelectionRange(lineIdx int) (int, int, bool) {
	if !t.HasSelection() || lineIdx < 0 || lineIdx >= len(t.lines) {
		return 0, 0, false
	}
	start, end := t.selection.Normalize()
	if lineIdx < start.Row || lineIdx > end.Row {
		return 0, 0, false
	}
	sc := 0
	if lineIdx == start.Row {
		sc = start.Col
	}
	ec := len(t.lines[lineIdx].runes)
	if lineIdx == end.Row {
		ec = end.Col
	}
	if sc >= ec {
		return 0, 0, false
	}
	return sc, ec, true
}

func (t ChatTextArea) renderPlaceholderView(width, height int) string {
	var sb strings.Builder
	sb.Grow(height * (width + 16))

	showCursor := t.focused && t.cursorVisible
	ph := ansi.Truncate(t.Placeholder, width, "")
	phWidth := ansi.StringWidth(ph)

	if ph == "" {
		if showCursor {
			sb.WriteString("\x1b[7m \x1b[27m")
			if width > 1 {
				sb.WriteString(strings.Repeat(" ", width-1))
			}
		} else {
			sb.WriteString(strings.Repeat(" ", width))
		}
	} else if showCursor {
		first, size := utf8.DecodeRuneInString(ph)
		sb.WriteString("\x1b[7m")
		sb.WriteRune(first)
		sb.WriteString("\x1b[27m")
		if rest := ph[size:]; rest != "" {
			sb.WriteString(SearchPlaceholderStyle.Render(rest))
		}
		if width > phWidth {
			sb.WriteString(strings.Repeat(" ", width-phWidth))
		}
	} else {
		sb.WriteString(SearchPlaceholderStyle.Render(ph))
		if width > phWidth {
			sb.WriteString(strings.Repeat(" ", width-phWidth))
		}
	}

	if height > 1 {
		blank := strings.Repeat(" ", width)
		for i := 1; i < height; i++ {
			sb.WriteByte('\n')
			sb.WriteString(blank)
		}
	}

	return sb.String()
}

func renderWrappedRow(sb *strings.Builder, runes []rune, wr wrapRow, width int, isCursorRow bool, cursorCol int, drawCursor bool, lineSelStart, lineSelEnd int, hasLineSel bool, selBgSGR string) {
	seg := runes[wr.startCol:wr.endCol]
	if hasLineSel {
		selS := clamp(lineSelStart-wr.startCol, 0, len(seg))
		selE := clamp(lineSelEnd-wr.startCol, 0, len(seg))
		if selS < selE {
			writeRunesExpanded(sb, seg[:selS])
			sb.WriteString(selBgSGR)
			writeRunesExpanded(sb, seg[selS:selE])
			sb.WriteString("\x1b[49m")
			writeRunesExpanded(sb, seg[selE:])
			if pad := width - wr.width; pad > 0 {
				sb.WriteString(strings.Repeat(" ", pad))
			}
			return
		}
	}

	if !isCursorRow || !drawCursor {
		writeRunesExpanded(sb, seg)
		if pad := width - wr.width; pad > 0 {
			sb.WriteString(strings.Repeat(" ", pad))
		}
		return
	}

	relCol := clamp(cursorCol-wr.startCol, 0, len(seg))
	writeRunesExpanded(sb, seg[:relCol])

	if relCol < len(seg) {
		ch := seg[relCol]
		if ch == '\t' {
			sb.WriteString("\x1b[7m \x1b[27m   ")
		} else {
			sb.WriteString("\x1b[7m")
			sb.WriteRune(ch)
			sb.WriteString("\x1b[27m")
		}
		writeRunesExpanded(sb, seg[relCol+1:])
		if pad := width - wr.width; pad > 0 {
			sb.WriteString(strings.Repeat(" ", pad))
		}
		return
	}

	sb.WriteString("\x1b[7m \x1b[27m")
	if pad := width - wr.width - 1; pad > 0 {
		sb.WriteString(strings.Repeat(" ", pad))
	}
}

func writeRunesExpanded(sb *strings.Builder, runes []rune) {
	for _, r := range runes {
		if r == '\t' {
			sb.WriteString("    ")
			continue
		}
		sb.WriteRune(r)
	}
}

func wrapRunes(runes []rune, width int) []wrapRow {
	if width < 1 {
		width = 1
	}
	if len(runes) == 0 {
		return []wrapRow{{startCol: 0, endCol: 0, width: 0}}
	}

	rows := make([]wrapRow, 0, len(runes)/width+1)
	rowStart := 0
	rowWidth := 0
	lastSpace := -1
	widthAtSpaceEnd := 0

	for i := 0; i < len(runes); i++ {
		r := runes[i]
		rw := runeDisplayWidth(r)

		if rowWidth+rw > width {
			if r == ' ' {
				rows = append(rows, wrapRow{startCol: rowStart, endCol: i, width: rowWidth})
				rowStart = i
				rowWidth = rw
				lastSpace = i
				widthAtSpaceEnd = rw
				continue
			}

			if lastSpace >= rowStart {
				rows = append(rows, wrapRow{startCol: rowStart, endCol: lastSpace + 1, width: widthAtSpaceEnd})
				rowStart = lastSpace + 1
				i = lastSpace
				rowWidth = 0
				lastSpace = -1
				widthAtSpaceEnd = 0
				continue
			}

			if i == rowStart {
				rows = append(rows, wrapRow{startCol: rowStart, endCol: i + 1, width: rw})
				rowStart = i + 1
				rowWidth = 0
				lastSpace = -1
				widthAtSpaceEnd = 0
				continue
			}

			rows = append(rows, wrapRow{startCol: rowStart, endCol: i, width: rowWidth})
			rowStart = i
			rowWidth = rw
			lastSpace = -1
			widthAtSpaceEnd = 0
			continue
		}

		rowWidth += rw
		if r == ' ' {
			lastSpace = i
			widthAtSpaceEnd = rowWidth
		}
	}

	if rowStart < len(runes) {
		rows = append(rows, wrapRow{startCol: rowStart, endCol: len(runes), width: rowWidth})
	}
	if len(rows) > 0 && rows[len(rows)-1].width >= width {
		rows = append(rows, wrapRow{startCol: len(runes), endCol: len(runes), width: 0})
	}
	return rows
}

func runeDisplayWidth(r rune) int {
	if r >= 0x20 && r < 0x7f {
		return 1
	}
	if r == '\t' {
		return 4
	}
	if r < 0x20 {
		return 0
	}
	return ansi.StringWidth(string(r))
}

func runesDisplayWidth(runes []rune) int {
	w := 0
	for _, r := range runes {
		w += runeDisplayWidth(r)
	}
	return w
}
