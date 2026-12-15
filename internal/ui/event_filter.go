package ui

import (
	"regexp"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/sokinpui/coder/internal/config"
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

const defaultWheelThrottleInterval = time.Second / config.DefaultFPS

type scrollCoalescer struct {
	mu         sync.Mutex
	interval   time.Duration
	accumDelta int
	lastX      int
	lastY      int
	lastFlush  time.Time
	flushTimer *time.Timer
}

type sgrSequenceFilter struct {
	mu            sync.Mutex
	pending       string
	sender        func(tea.Msg)
	wheel         scrollCoalescer
	keyScroll     scrollCoalescer
	hasLastMotion bool
	lastMotionX   int
	lastMotionY   int
}

func scrollIntervalForFPS(fps int) time.Duration {
	normalized := config.NormalizeFPS(fps)
	interval := time.Second / time.Duration(normalized)
	if interval < time.Millisecond {
		return time.Millisecond
	}
	return interval
}

func newSGRSequenceFilter(fps int) *sgrSequenceFilter {
	interval := scrollIntervalForFPS(fps)
	return &sgrSequenceFilter{
		wheel:     scrollCoalescer{interval: interval},
		keyScroll: scrollCoalescer{interval: interval},
	}
}

func (filter *sgrSequenceFilter) SetSender(sender func(tea.Msg)) {
	filter.mu.Lock()
	defer filter.mu.Unlock()
	filter.sender = sender
}

func (filter *sgrSequenceFilter) getSender() func(tea.Msg) {
	filter.mu.Lock()
	defer filter.mu.Unlock()
	return filter.sender
}

func (filter *sgrSequenceFilter) Filter(tm tea.Model, msg tea.Msg) tea.Msg {
	if wheelMsg, ok := msg.(MouseWheelScrollMsg); ok {
		return wheelMsg
	}

	if keyScrollMsg, ok := msg.(KeyScrollMsg); ok {
		return keyScrollMsg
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
		return filter.handleKeyScroll(tm, keyMsg)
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

	finalKey := keyMsg
	if cleaned != raw || keyMsg.Mod.Contains(tea.ModAlt) {
		firstRune, _ := utf8.DecodeRuneInString(cleaned)
		finalKey = tea.KeyPressMsg{
			Code: firstRune,
			Text: cleaned,
		}
	}
	return filter.handleKeyScroll(tm, finalKey)
}

func (filter *sgrSequenceFilter) handleMouse(tm tea.Model, mouseMsg tea.MouseMsg) tea.Msg {
	mouse := mouseMsg.Mouse()
	if _, isMotion := mouseMsg.(tea.MouseMotionMsg); isMotion {
		main := extractMainModel(tm)
		if main == nil || !main.isSelectionDragging() {
			filter.resetMotion()
			return nil
		}
		atTopEdge, atBottomEdge := main.isSelectionAtScrollEdge(mouse.Y)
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
		filter.wheel.reset()
		return nil
	}

	step := 1
	if wheelMsg.Button == tea.MouseWheelUp {
		step = -1
	}

	return filter.wheel.coalesce(step, wheelMsg.X, wheelMsg.Y, filter.getSender(), func(lines, x, y int) tea.Msg {
		return MouseWheelScrollMsg{Lines: lines, X: x, Y: y}
	})
}

func (filter *sgrSequenceFilter) handleKeyScroll(tm tea.Model, keyMsg tea.KeyPressMsg) tea.Msg {
	main := extractMainModel(tm)
	if main == nil || main.ActiveOverlay != overlayNone {
		filter.keyScroll.reset()
		return keyMsg
	}

	km := main.Keymap()
	keyStr := keyMsg.String()
	if keyStr == "" || keyStr == km.Palette || (keyStr != km.ScrollUp && keyStr != km.ScrollDown) {
		filter.keyScroll.reset()
		return keyMsg
	}

	down := keyStr == km.ScrollDown
	if !canScrollMainDirection(main, down) {
		filter.keyScroll.reset()
		return nil
	}

	step := max(1, main.Chat.Viewport.Height/3)
	if !down {
		step = -step
	} else {
		step = max(1, main.Chat.Viewport.Height/2)
	}

	return filter.keyScroll.coalesce(step, 0, 0, filter.getSender(), func(lines, _, _ int) tea.Msg {
		return KeyScrollMsg{Lines: lines}
	})
}

func (c *scrollCoalescer) coalesce(step, x, y int, sender func(tea.Msg), buildMsg func(lines, x, y int) tea.Msg) tea.Msg {
	c.mu.Lock()
	defer c.mu.Unlock()

	interval := c.interval
	if interval <= 0 {
		interval = defaultWheelThrottleInterval
	}

	now := time.Now()
	if c.accumDelta != 0 && (c.accumDelta > 0) != (step > 0) {
		c.clearTimerLocked()
		c.accumDelta = 0
	}

	c.lastX = x
	c.lastY = y

	if now.Sub(c.lastFlush) >= interval {
		c.clearTimerLocked()
		total := c.accumDelta + step
		c.accumDelta = 0
		c.lastFlush = now
		return buildMsg(total, x, y)
	}

	c.accumDelta += step
	if c.flushTimer == nil && sender != nil {
		remaining := max(time.Millisecond, interval-now.Sub(c.lastFlush))
		c.flushTimer = time.AfterFunc(remaining, func() {
			c.mu.Lock()
			if c.accumDelta == 0 {
				c.flushTimer = nil
				c.mu.Unlock()
				return
			}
			lines := c.accumDelta
			lx, ly := c.lastX, c.lastY
			c.accumDelta = 0
			c.lastFlush = time.Now()
			c.flushTimer = nil
			c.mu.Unlock()

			sender(buildMsg(lines, lx, ly))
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
		return canScrollMainDirection(main, mouse.Button == tea.MouseWheelDown)

	case overlayQuickView:
		if main.QuickView == nil {
			return false
		}
		if main.QuickView.needsRender {
			return true
		}
		if mouse.Button == tea.MouseWheelUp {
			return main.QuickView.Viewport.YOffset > 0
		}
		return !main.QuickView.Viewport.AtBottom()

	case overlayContextPreview:
		if main.ContextPreview.needsRender {
			return true
		}
		if mouse.Button == tea.MouseWheelUp {
			return main.ContextPreview.Viewport.YOffset > 0
		}
		return !main.ContextPreview.Viewport.AtBottom()

	case overlayBtw:
		if mouse.Button == tea.MouseWheelUp {
			return main.Btw.Viewport.YOffset() > 0
		}
		return !main.Btw.Viewport.AtBottom()

	default:
		return false
	}
}

func canScrollMainDirection(main *Model, down bool) bool {
	if main == nil || main.ActiveOverlay != overlayNone {
		return false
	}
	if !down {
		return main.Chat.Viewport.YOffset > 0
	}
	return main.Chat.ViewportDirty || !main.Chat.Viewport.AtBottom()
}

func (filter *sgrSequenceFilter) flushPending() {
	filter.wheel.reset()
	filter.keyScroll.reset()
}

func (c *scrollCoalescer) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.clearTimerLocked()
	c.accumDelta = 0
}

func (c *scrollCoalescer) clearTimerLocked() {
	if c.flushTimer != nil {
		c.flushTimer.Stop()
		c.flushTimer = nil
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
