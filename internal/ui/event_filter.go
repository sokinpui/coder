package ui

import (
	"regexp"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

var (
	sgrFragmentRegex = regexp.MustCompile(`\[?<\d+;\d+;\d+[Mm]`)
	sgrPartialRegex  = regexp.MustCompile(`\[<\d*(?:;\d*)*$`)
	sgrMouseRegex    = regexp.MustCompile(`\[?<(\d+);(\d+);(\d+)([Mm])`)
)

func CleanSGRLeakedText(s string) string {
	if !sgrFragmentRegex.MatchString(s) {
		return s
	}
	return sgrFragmentRegex.ReplaceAllString(s, "")
}

const wheelThrottleInterval = 42 * time.Millisecond

type sgrSequenceFilter struct {
	mu            sync.Mutex
	pending       string
	sender        func(tea.Msg)
	accumDelta    int
	lastFlush     time.Time
	flushTimer    *time.Timer
	hasLastMotion bool
	lastMotionX   int
	lastMotionY   int
}

func newSGRSequenceFilter() *sgrSequenceFilter {
	return &sgrSequenceFilter{}
}

func (filter *sgrSequenceFilter) SetSender(sender func(tea.Msg)) {
	filter.mu.Lock()
	defer filter.mu.Unlock()
	filter.sender = sender
}

func (filter *sgrSequenceFilter) Filter(tm tea.Model, msg tea.Msg) tea.Msg {
	if wheelMsg, ok := msg.(MouseWheelScrollMsg); ok {
		return wheelMsg
	}

	if mouseMsg, ok := msg.(tea.MouseMsg); ok {
		return filter.handleMouse(tm, mouseMsg)
	}

	if pasteMsg, ok := msg.(tea.PasteMsg); ok {
		cleaned := CleanSGRLeakedText(pasteMsg.Content)
		if cleaned == "" {
			return nil
		}
		return tea.PasteMsg{Content: cleaned}
	}

	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return msg
	}

	if len(keyMsg.Text) == 0 {
		filter.pending = ""
		return keyMsg
	}

	raw := keyMsg.Text
	if keyMsg.Mod.Contains(tea.ModAlt) && raw == "[" {
		filter.pending = "["
		return nil
	}

	combined := filter.pending + raw
	filter.pending = ""

	var mouseEv tea.Msg
	var isMouse bool
	if sgrFragmentRegex.MatchString(combined) {
		mouseEv, isMouse = parseSGRMouseMsg(combined)
		combined = sgrFragmentRegex.ReplaceAllString(combined, "")
	}

	cleaned := combined
	combined = ""

	if loc := sgrPartialRegex.FindStringIndex(cleaned); loc != nil {
		filter.pending = cleaned[loc[0]:]
		cleaned = cleaned[:loc[0]]
	}

	if len(filter.pending) > 32 {
		filter.pending = ""
	}

	if isMouse && mouseEv != nil {
		if mm, ok := mouseEv.(tea.MouseMsg); ok {
			return filter.handleMouse(tm, mm)
		}
		return mouseEv
	}

	if cleaned == "" {
		return nil
	}

	if cleaned == raw && !keyMsg.Mod.Contains(tea.ModAlt) {
		return keyMsg
	}

	firstRune, _ := utf8.DecodeRuneInString(cleaned)
	return tea.KeyPressMsg{
		Code: firstRune,
		Text: cleaned,
	}
}

func (filter *sgrSequenceFilter) handleMouse(tm tea.Model, mouseMsg tea.MouseMsg) tea.Msg {
	mouse := mouseMsg.Mouse()
	if _, isMotion := mouseMsg.(tea.MouseMotionMsg); isMotion {
		main := extractMainModel(tm)
		if main == nil || !main.Chat.Selection.Dragging {
			filter.resetMotion()
			return nil
		}
		vpHeight := main.Chat.Viewport.Height
		atTopEdge := mouse.Y <= 0 && main.Chat.Viewport.YOffset > 0
		atBottomEdge := mouse.Y >= vpHeight-1 && !main.Chat.Viewport.AtBottom()
		if !atTopEdge && !atBottomEdge && filter.isDuplicateMotion(mouse.X, mouse.Y) {
			return nil
		}
		filter.recordMotion(mouse.X, mouse.Y)
		return mouseMsg
	}

	filter.resetMotion()

	wheelMsg, isWheel := mouseMsg.(tea.MouseWheelMsg)
	if !isWheel || (wheelMsg.Button != tea.MouseWheelUp && wheelMsg.Button != tea.MouseWheelDown) {
		filter.flushPending()
		return mouseMsg
	}

	if !canScrollMouse(tm, mouseMsg) {
		filter.flushPending()
		return nil
	}

	step := 2
	if wheelMsg.Button == tea.MouseWheelUp {
		step = -2
	}

	return filter.coalesceWheel(step, wheelMsg.X, wheelMsg.Y)
}

func (filter *sgrSequenceFilter) coalesceWheel(step, x, y int) tea.Msg {
	filter.mu.Lock()
	defer filter.mu.Unlock()

	now := time.Now()
	if filter.accumDelta != 0 && (filter.accumDelta > 0) != (step > 0) {
		filter.clearTimerLocked()
		filter.accumDelta = 0
	}

	if now.Sub(filter.lastFlush) >= wheelThrottleInterval {
		filter.clearTimerLocked()
		total := filter.accumDelta + step
		filter.accumDelta = 0
		filter.lastFlush = now
		return MouseWheelScrollMsg{Lines: total, X: x, Y: y}
	}

	filter.accumDelta += step
	if filter.flushTimer == nil && filter.sender != nil {
		remaining := max(time.Millisecond, wheelThrottleInterval-now.Sub(filter.lastFlush))
		filter.flushTimer = time.AfterFunc(remaining, func() {
			filter.mu.Lock()
			if filter.accumDelta == 0 {
				filter.flushTimer = nil
				filter.mu.Unlock()
				return
			}
			lines := filter.accumDelta
			filter.accumDelta = 0
			filter.lastFlush = time.Now()
			filter.flushTimer = nil
			send := filter.sender
			filter.mu.Unlock()

			if send != nil {
				send(MouseWheelScrollMsg{Lines: lines, X: x, Y: y})
			}
		})
	}
	return nil
}

func parseSGRMouseMsg(s string) (tea.Msg, bool) {
	match := sgrMouseRegex.FindStringSubmatch(s)
	if len(match) < 5 {
		return nil, false
	}

	btn, _ := strconv.Atoi(match[1])
	x, _ := strconv.Atoi(match[2])
	y, _ := strconv.Atoi(match[3])

	if x > 0 {
		x--
	}
	if y > 0 {
		y--
	}

	switch btn {
	case 64:
		return tea.MouseWheelMsg{
			X:      x,
			Y:      y,
			Button: tea.MouseWheelUp,
		}, true
	case 65:
		return tea.MouseWheelMsg{
			X:      x,
			Y:      y,
			Button: tea.MouseWheelDown,
		}, true
	default:
		return nil, true
	}
}

func canScrollMouse(tm tea.Model, msg tea.MouseMsg) bool {
	mouse := msg.Mouse()
	if mouse.Button != tea.MouseWheelUp && mouse.Button != tea.MouseWheelDown {
		return true
	}

	main := extractMainModel(tm)
	if main == nil {
		return true
	}

	switch main.ActiveOverlay {
	case overlayNone:
		if mouse.Button == tea.MouseWheelUp {
			return main.Chat.Viewport.YOffset > 0
		}
		return main.Chat.ViewportDirty || !main.Chat.Viewport.AtBottom()

	case overlayQuickView:
		if main.QuickView == nil {
			return false
		}
		if main.QuickView.needsRender {
			return true
		}
		if mouse.Button == tea.MouseWheelUp {
			return main.QuickView.Viewport.YOffset() > 0
		}
		return !main.QuickView.Viewport.AtBottom()

	case overlayBtw:
		if mouse.Button == tea.MouseWheelUp {
			return main.Btw.Viewport.YOffset() > 0
		}
		return !main.Btw.Viewport.AtBottom()

	default:
		return false
	}
}

func (filter *sgrSequenceFilter) flushPending() {
	filter.mu.Lock()
	defer filter.mu.Unlock()
	filter.clearTimerLocked()
	filter.accumDelta = 0
}

func (filter *sgrSequenceFilter) clearTimerLocked() {
	if filter.flushTimer != nil {
		filter.flushTimer.Stop()
		filter.flushTimer = nil
	}
}

func (filter *sgrSequenceFilter) isDuplicateMotion(x, y int) bool {
	filter.mu.Lock()
	defer filter.mu.Unlock()
	return filter.hasLastMotion && filter.lastMotionX == x && filter.lastMotionY == y
}

func (filter *sgrSequenceFilter) recordMotion(x, y int) {
	filter.mu.Lock()
	defer filter.mu.Unlock()
	filter.hasLastMotion = true
	filter.lastMotionX = x
	filter.lastMotionY = y
}

func (filter *sgrSequenceFilter) resetMotion() {
	filter.mu.Lock()
	defer filter.mu.Unlock()
	filter.hasLastMotion = false
}

func extractMainModel(tm tea.Model) *Model {
	switch m := tm.(type) {
	case *Manager:
		if m != nil {
			return m.Main
		}
	case *Model:
		return m
	case Model:
		return &m
	}
	return nil
}
