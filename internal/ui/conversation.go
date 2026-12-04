package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/sokinpui/coder/internal/types"
	"github.com/sokinpui/coder/internal/ui/markdown"
)

func (m Model) getAIMessageLines(msg types.Message, idx, total, viewportWidth int, allowToolCache bool) []string {
	var lines []string
	if len(msg.ToolCalls) > 0 {
		tcPart := m.renderToolCalls(msg.ToolCalls, viewportWidth, allowToolCache)
		if tcPart != "" {
			lines = append(lines, strings.Split(tcPart, "\n")...)
		}
	}

	if msg.Content == "" {
		return lines
	}

	cache, isCached := m.Chat.RenderCache[idx]
	if isCached && cache.Width == viewportWidth {
		return append(lines, cache.Lines...)
	}

	return append(lines, strings.Split(msg.Content, "\n")...)
}

func (m Model) getMessageLines(msg types.Message, idx, total, viewportWidth int, allowToolCache bool) []string {
	if msg.Type == types.AIMessage {
		return m.getAIMessageLines(msg, idx, total, viewportWidth, allowToolCache)
	}

	if msg.Type == types.ToolCallMessage {
		if len(msg.ToolCalls) > 0 {
			rendered := m.renderToolCalls(msg.ToolCalls, viewportWidth, allowToolCache)
			if rendered == "" {
				return nil
			}
			normalized := strings.ReplaceAll(rendered, "\r\n", "\n")
			return strings.Split(normalized, "\n")
		}
		if msg.Content == "" {
			return nil
		}
		normalized := strings.ReplaceAll(ToolCallStyle.Render("⚡ "+msg.Content), "\r\n", "\n")
		return strings.Split(normalized, "\n")
	}

	if msg.Type == types.ToolResultMessage {
		rendered := m.getOrRenderToolResult(msg, viewportWidth, allowToolCache)
		if rendered == "" {
			return nil
		}
		normalized := strings.ReplaceAll(rendered, "\r\n", "\n")
		return strings.Split(normalized, "\n")
	}

	if msg.Type == types.CompactedSummaryMessage {
		rendered := RenderCompactedSummaryMessage(msg, viewportWidth)
		normalized := strings.ReplaceAll(rendered, "\r\n", "\n")
		return strings.Split(normalized, "\n")
	}

	if m.KittyImage && (msg.Type == types.ImageMessage || msg.Type == types.PDFMessage) {
		key := mediaMessageCacheKey(msg)
		if key != "" && !IsKittyImageCached(key) {
			rendered := RenderMessage(msg, viewportWidth, nil, false)
			if rendered == "" {
				return nil
			}
			return strings.Split(strings.ReplaceAll(rendered, "\r\n", "\n"), "\n")
		}
	}

	if cache, ok := m.Chat.RenderCache[idx]; ok && cache.Content == msg.Content && cache.Width == viewportWidth {
		return cache.Lines
	}

	rendered := m.renderMessage(msg, viewportWidth, allowToolCache)
	if rendered == "" {
		return nil
	}
	normalized := strings.ReplaceAll(rendered, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	m.Chat.RenderCache[idx] = markdown.CachedRender{
		Lines:   lines,
		Content: msg.Content,
		Width:   viewportWidth,
	}
	return lines
}

func isBoxTopBorder(plain string) bool {
	trimmed := strings.TrimSpace(plain)
	if len(trimmed) < 2 {
		return false
	}
	isCorner := (strings.HasPrefix(trimmed, "╭") && strings.HasSuffix(trimmed, "╮")) ||
		(strings.HasPrefix(trimmed, "┌") && strings.HasSuffix(trimmed, "┐")) ||
		(strings.HasPrefix(trimmed, "┏") && strings.HasSuffix(trimmed, "┓")) ||
		(strings.HasPrefix(trimmed, "╔") && strings.HasSuffix(trimmed, "╗"))
	return isCorner && strings.ContainsAny(trimmed, "─━═")
}

func isBoxBottomBorder(plain string) bool {
	trimmed := strings.TrimSpace(plain)
	if len(trimmed) < 2 {
		return false
	}
	isCorner := (strings.HasPrefix(trimmed, "╰") && strings.HasSuffix(trimmed, "╯")) ||
		(strings.HasPrefix(trimmed, "└") && strings.HasSuffix(trimmed, "┘")) ||
		(strings.HasPrefix(trimmed, "┗") && strings.HasSuffix(trimmed, "┛")) ||
		(strings.HasPrefix(trimmed, "╚") && strings.HasSuffix(trimmed, "╝"))
	return isCorner && strings.ContainsAny(trimmed, "─━═")
}

func isVerticalBorderRune(r rune) bool {
	return r == '│' || r == '┃' || r == '║'
}

func parseBoxMiddleLine(plain string) (int, int, bool) {
	trimmedRight := strings.TrimRight(plain, " \r\n")
	trimmedLeft := strings.TrimLeft(plain, " ")
	if len(trimmedLeft) == 0 || len(trimmedRight) == 0 {
		return 0, 0, false
	}
	runesLeft := []rune(trimmedLeft)
	runesRight := []rune(trimmedRight)
	if !isVerticalBorderRune(runesLeft[0]) || !isVerticalBorderRune(runesRight[len(runesRight)-1]) {
		return 0, 0, false
	}
	leadingCols := ansi.StringWidth(plain[:len(plain)-len(trimmedLeft)])
	colStart := leadingCols + ansi.StringWidth(string(runesLeft[0]))
	if len(runesLeft) > 1 && runesLeft[1] == ' ' {
		colStart++
	}
	colEnd := max(colStart, ansi.StringWidth(strings.TrimRight(string(runesRight[:len(runesRight)-1]), " ")))
	return colStart, colEnd, true
}

type boxRunItem struct {
	index int
	sc    int
	ec    int
	plain string
}

func processBoxMiddleLines(items []boxRunItem, metas []LineMeta, msgIdx int) {
	if len(items) == 0 {
		return
	}
	minIndent := -1
	for _, it := range items {
		content := ansi.Cut(it.plain, it.sc, it.ec)
		trimmed := strings.TrimRight(content, " ")
		if len(trimmed) == 0 {
			continue
		}
		leading := len(trimmed) - len(strings.TrimLeft(trimmed, " "))
		if minIndent == -1 || leading < minIndent {
			minIndent = leading
		}
	}
	if minIndent < 0 {
		minIndent = 0
	}
	for _, it := range items {
		sc := it.sc + minIndent
		rawText := ansi.Cut(it.plain, sc, it.ec)
		metas[it.index] = LineMeta{
			MsgIndex:        msgIdx,
			ContentColStart: sc,
			ContentColEnd:   it.ec,
			Text:            rawText,
			IsContinuation:  false,
		}
	}
}

func buildLineMetasForMessage(msg types.Message, msgIdx int, renderedLines []string, viewportWidth int, isMarkdownRendered bool) []LineMeta {
	if len(renderedLines) == 0 {
		return nil
	}

	metas := make([]LineMeta, len(renderedLines))

	switch msg.Type {
	case types.UserMessage, types.ImageMessage, types.PDFMessage, types.CommandMessage, types.ShellCmdMessage,
		types.ContextCmdMessage, types.FileApplyCmdMessage, types.FileApplyUndoCmdMessage,
		types.CommandErrorResultMessage, types.FileApplyCmdErrorMessage, types.FileApplyUndoCmdErrorMessage,
		types.CompactedSummaryMessage:
		colStart := 2
		var boxRun []boxRunItem
		for i, line := range renderedLines {
			plain := ansi.Strip(line)
			if i == 0 || i == len(renderedLines)-1 || isBoxTopBorder(plain) || isBoxBottomBorder(plain) {
				processBoxMiddleLines(boxRun, metas, msgIdx)
				boxRun = nil
				metas[i] = LineMeta{
					MsgIndex:     msgIdx,
					IsDecoration: true,
				}
				continue
			}
			if sc, ec, ok := parseBoxMiddleLine(plain); ok {
				boxRun = append(boxRun, boxRunItem{index: i, sc: sc, ec: ec, plain: plain})
				continue
			}
			processBoxMiddleLines(boxRun, metas, msgIdx)
			boxRun = nil
			contentTrimmed := strings.TrimRight(strings.TrimSuffix(plain, "│"), " ")
			contentEnd := max(colStart, ansi.StringWidth(contentTrimmed))
			rawText := ansi.Cut(plain, colStart, contentEnd)

			metas[i] = LineMeta{
				MsgIndex:        msgIdx,
				ContentColStart: colStart,
				ContentColEnd:   contentEnd,
				Text:            rawText,
				IsContinuation:  false,
			}
		}
		processBoxMiddleLines(boxRun, metas, msgIdx)

		switch msg.Type {
		case types.ImageMessage, types.PDFMessage:
		case types.ShellCmdMessage:
			annotateWrappedLinesFromSource(metas, "Shell: "+msg.Content)
		case types.CompactedSummaryMessage:
			cardWidth := max(30, viewportWidth-4)
			contentWidth := max(20, cardWidth-PreviewBoxStyle.GetHorizontalFrameSize())
			annotateMarkdownWrappedLines(metas, renderedLines, msg.Content, contentWidth, true)
		default:
			annotateWrappedLinesFromSource(metas, msg.Content)
		}

	case types.CommandResultMessage, types.ShellCmdResultMessage, types.ContextCmdResultMessage,
		types.FileApplyCmdResultMessage, types.FileApplyUndoCmdResultMessage, types.InterruptedMessage:
		colStart := 2
		for i, line := range renderedLines {
			plain := ansi.Strip(line)
			contentTrimmed := strings.TrimRight(plain, " ")
			contentEnd := max(colStart, ansi.StringWidth(contentTrimmed))
			rawText := ansi.Cut(plain, colStart, contentEnd)
			metas[i] = LineMeta{
				MsgIndex:        msgIdx,
				ContentColStart: colStart,
				ContentColEnd:   contentEnd,
				Text:            rawText,
				IsContinuation:  false,
			}
		}
		annotateWrappedLinesFromSource(metas, msg.Content)

	default:
		var boxRun []boxRunItem
		for i, line := range renderedLines {
			plain := ansi.Strip(line)
			if isBoxTopBorder(plain) || isBoxBottomBorder(plain) {
				processBoxMiddleLines(boxRun, metas, msgIdx)
				boxRun = nil
				metas[i] = LineMeta{
					MsgIndex:     msgIdx,
					IsDecoration: true,
				}
				continue
			}
			if sc, ec, ok := parseBoxMiddleLine(plain); ok {
				boxRun = append(boxRun, boxRunItem{index: i, sc: sc, ec: ec, plain: plain})
				continue
			}
			processBoxMiddleLines(boxRun, metas, msgIdx)
			boxRun = nil
			contentTrimmed := strings.TrimRight(plain, " \r\n")
			if len(contentTrimmed) == 0 {
				metas[i] = LineMeta{
					MsgIndex:        msgIdx,
					ContentColStart: 0,
					ContentColEnd:   0,
					Text:            "",
					IsContinuation:  false,
				}
				continue
			}

			leadingSpaces := len(plain) - len(strings.TrimLeft(plain, " "))
			colStart := min(leadingSpaces, 4)

			contentEnd := ansi.StringWidth(contentTrimmed)
			rawText := ansi.Cut(plain, colStart, contentEnd)
			metas[i] = LineMeta{
				MsgIndex:        msgIdx,
				ContentColStart: colStart,
				ContentColEnd:   contentEnd,
				Text:            rawText,
				IsContinuation:  false,
			}
		}
		processBoxMiddleLines(boxRun, metas, msgIdx)

		switch msg.Type {
		case types.InitMessage, types.DirectoryMessage:
			annotateWrappedLinesFromSource(metas, msg.Content)
		case types.AIMessage:
			if isMarkdownRendered {
				annotateMarkdownWrappedLines(metas, renderedLines, msg.Content, viewportWidth, false)
			}
		}
	}

	return metas
}

func annotateWrappedLinesFromSource(metas []LineMeta, src string) {
	if len(metas) == 0 || src == "" {
		return
	}
	src = strings.ReplaceAll(src, "\r\n", "\n")
	pos := 0
	seenContent := false

	for i := range metas {
		if metas[i].IsDecoration {
			continue
		}
		trimmed := strings.TrimSpace(metas[i].Text)

		if !seenContent {
			seenContent = true
			if trimmed != "" {
				if idx := strings.Index(src[pos:], trimmed); idx != -1 {
					pos += idx + len(trimmed)
				}
			}
			continue
		}

		sawNewline := false
		sawSpace := false
		scanPos := pos
		for scanPos < len(src) {
			b := src[scanPos]
			if b == '\n' {
				sawNewline = true
				scanPos++
				if trimmed == "" {
					break
				}
				continue
			}
			if b == ' ' || b == '\t' {
				sawSpace = true
				scanPos++
				continue
			}
			break
		}

		if trimmed == "" {
			if sawNewline {
				pos = scanPos
			}
			metas[i].IsContinuation = false
			continue
		}

		if idx := strings.Index(src[scanPos:], trimmed); idx != -1 {
			if !sawNewline {
				metas[i].IsContinuation = true
				metas[i].WrapJoinSpace = sawSpace || idx > 0
			}
			pos = scanPos + idx + len(trimmed)
		}
	}
}

func annotateMarkdownWrappedLines(metas []LineMeta, renderedLines []string, rawContent string, wrapWidth int, boxed bool) {
	if len(metas) <= 1 || wrapWidth <= 0 {
		return
	}

	maxInnerWidth := max(10, wrapWidth-4)
	docMargin := 2
	minCodeIndent := 4
	if boxed {
		docMargin = 0
		minCodeIndent = 2
	}
	codePairs := extractCodeBlockLinePairs(rawContent)

	for i := 1; i < len(metas); i++ {
		prev := metas[i-1]
		curr := metas[i]
		if prev.IsDecoration || curr.IsDecoration {
			continue
		}

		prevTrimmed := strings.TrimSpace(prev.Text)
		currTrimmed := strings.TrimSpace(curr.Text)
		if prevTrimmed == "" || currTrimmed == "" {
			continue
		}

		if isMarkdownCodeBlockPair(renderedLines, prev, curr, prevTrimmed, currTrimmed, i, minCodeIndent, codePairs) {
			continue
		}
		if hasLineContinuationBeforeNewline(rawContent, prevTrimmed) {
			continue
		}
		if isMarkdownBlockStart(currTrimmed) || isMarkdownHorizontalRule(prevTrimmed) || isMarkdownHeadingLine(prevTrimmed) {
			continue
		}

		firstWord := currTrimmed
		if sp := strings.IndexAny(currTrimmed, " \t"); sp != -1 {
			firstWord = currTrimmed[:sp]
		}
		firstWordWidth := ansi.StringWidth(firstWord)

		usedWidth := prev.ContentColEnd - docMargin
		if boxed {
			usedWidth = prev.ContentColEnd - prev.ContentColStart
		}
		if usedWidth+1+firstWordWidth < maxInnerWidth-2 {
			continue
		}

		metas[i].IsContinuation = true
		metas[i].WrapJoinSpace = shouldJoinWithSpace(prevTrimmed, firstWord, rawContent)
	}
}

func isMarkdownCodeBlockPair(
	renderedLines []string,
	prevMeta LineMeta,
	currMeta LineMeta,
	prevTrimmed string,
	currTrimmed string,
	idx int,
	minCodeIndent int,
	codePairs map[[2]string]struct{},
) bool {
	if idx <= 0 || idx >= len(renderedLines) {
		return false
	}
	if len(codePairs) > 0 && prevMeta.ContentColStart >= minCodeIndent && currMeta.ContentColStart >= minCodeIndent {
		if _, ok := codePairs[[2]string{prevTrimmed, currTrimmed}]; ok {
			return true
		}
	}
	prevRaw := renderedLines[idx-1]
	currRaw := renderedLines[idx]
	return hasIndentedBackgroundSGR(prevRaw, minCodeIndent) && hasIndentedBackgroundSGR(currRaw, minCodeIndent)
}

func hasLineContinuationBeforeNewline(rawContent, prevTrimmed string) bool {
	if !strings.HasSuffix(prevTrimmed, `\`) || rawContent == "" {
		return false
	}
	normalized := strings.ReplaceAll(rawContent, "\r\n", "\n")
	for line := range strings.SplitSeq(normalized, "\n") {
		if strings.TrimSpace(line) == prevTrimmed {
			return true
		}
	}
	return false
}

func extractCodeBlockLinePairs(rawContent string) map[[2]string]struct{} {
	if !strings.Contains(rawContent, "```") && !strings.Contains(rawContent, "~~~") {
		return nil
	}

	var pairs map[[2]string]struct{}
	var inFence bool
	var fenceChar byte
	var fenceCount int
	var quoteDepth int
	var prevTrimmed string
	hasPrev := false

	normalized := strings.ReplaceAll(rawContent, "\r\n", "\n")
	for line := range strings.SplitSeq(normalized, "\n") {
		if !inFence {
			stripped, depth := stripQuotePrefix(line, -1)
			if ch, cnt, ok := parseMarkdownFenceOpen(stripped); ok {
				inFence = true
				fenceChar = ch
				fenceCount = cnt
				quoteDepth = depth
				prevTrimmed = ""
				hasPrev = false
			}
			continue
		}

		stripped, _ := stripQuotePrefix(line, quoteDepth)
		if isMarkdownFenceClose(stripped, fenceChar, fenceCount) {
			inFence = false
			fenceChar = 0
			fenceCount = 0
			quoteDepth = 0
			prevTrimmed = ""
			hasPrev = false
			continue
		}

		currTrimmed := strings.TrimSpace(stripped)
		if currTrimmed == "" {
			prevTrimmed = ""
			hasPrev = false
			continue
		}

		if hasPrev {
			if pairs == nil {
				pairs = make(map[[2]string]struct{})
			}
			pairs[[2]string{prevTrimmed, currTrimmed}] = struct{}{}
		}
		prevTrimmed = currTrimmed
		hasPrev = true
	}

	return pairs
}

func stripQuotePrefix(line string, maxQuotes int) (string, int) {
	i := 0
	quotes := 0
	for i < len(line) {
		if line[i] == ' ' || line[i] == '\t' {
			i++
			continue
		}
		if line[i] == '>' && (maxQuotes < 0 || quotes < maxQuotes) {
			quotes++
			i++
			continue
		}
		break
	}
	return line[i:], quotes
}

func parseMarkdownFenceOpen(line string) (byte, int, bool) {
	if len(line) < 3 {
		return 0, 0, false
	}
	ch := line[0]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	count := 0
	for count < len(line) && line[count] == ch {
		count++
	}
	if count < 3 {
		return 0, 0, false
	}
	if ch == '`' && strings.ContainsRune(line[count:], '`') {
		return 0, 0, false
	}
	return ch, count, true
}

func isMarkdownFenceClose(line string, ch byte, minCount int) bool {
	if minCount < 3 || ch == 0 || len(line) < minCount || line[0] != ch {
		return false
	}
	count := 0
	for count < len(line) && line[count] == ch {
		count++
	}
	if count < minCount {
		return false
	}
	return strings.TrimSpace(line[count:]) == ""
}

func hasIndentedBackgroundSGR(rawLine string, minIndent int) bool {
	leadingSpaces := 0
	seenNonSpace := false
	hasBg := false

	i := 0
	for i < len(rawLine) {
		if rawLine[i] == '\x1b' {
			if i+1 < len(rawLine) && rawLine[i+1] == '[' {
				end := i + 2
				for end < len(rawLine) && !(rawLine[end] >= 0x40 && rawLine[end] <= 0x7E) {
					end++
				}
				if end < len(rawLine) {
					if rawLine[end] == 'm' {
						hasBg = applySGRBackgroundState(rawLine[i+2:end], hasBg)
					}
					i = end + 1
					continue
				}
			}
			break
		}

		if rawLine[i] == ' ' {
			if !seenNonSpace {
				leadingSpaces++
			}
			i++
			continue
		}

		seenNonSpace = true
		break
	}

	return seenNonSpace && leadingSpaces >= minIndent && hasBg
}

func applySGRBackgroundState(seq string, current bool) bool {
	if seq == "" {
		return false
	}
	parts := strings.Split(seq, ";")
	state := current
	for i := 0; i < len(parts); i++ {
		code := parts[i]
		switch code {
		case "", "0", "49":
			state = false
		case "38":
			if i+1 < len(parts) {
				switch parts[i+1] {
				case "5":
					i += 2
				case "2":
					i += 4
				}
			}
		case "48":
			state = true
			if i+1 < len(parts) {
				switch parts[i+1] {
				case "5":
					i += 2
				case "2":
					i += 4
				}
			}
		default:
			if len(code) == 2 && code[0] == '4' && code[1] >= '0' && code[1] <= '7' {
				state = true
			} else if len(code) == 3 && strings.HasPrefix(code, "10") && code[2] >= '0' && code[2] <= '7' {
				state = true
			}
		}
	}
	return state
}

func isMarkdownBlockStart(trimmed string) bool {
	if trimmed == "" {
		return false
	}
	for _, prefix := range []string{
		"• ", "- ", "* ", "+ ", "[ ] ", "[✓] ", "[x] ", "[X] ",
		"# ", "## ", "### ", "#### ", "##### ", "###### ",
		"│", "┌", "├", "└", "╭", "╰", "┃", "║", "╔", "╚", "┏", "┗",
		"🠶 ", "⚡ ", "↳ ",
	} {
		if strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}
	if isMarkdownHorizontalRule(trimmed) {
		return true
	}
	i := 0
	for i < len(trimmed) && trimmed[i] >= '0' && trimmed[i] <= '9' {
		i++
	}
	return i > 0 && i+1 < len(trimmed) && trimmed[i] == '.' && trimmed[i+1] == ' '
}

func isMarkdownHorizontalRule(trimmed string) bool {
	count := 0
	for _, r := range trimmed {
		if r != '-' && r != '─' && r != '━' {
			return false
		}
		count++
	}
	return count >= 3
}

func isMarkdownHeadingLine(trimmed string) bool {
	for _, prefix := range []string{"# ", "## ", "### ", "#### ", "##### ", "###### "} {
		if strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}
	return false
}

func shouldJoinWithSpace(prevTrimmed, firstWord, rawContent string) bool {
	if prevTrimmed == "" || firstWord == "" {
		return true
	}
	lastWord := prevTrimmed
	if sp := strings.LastIndexAny(prevTrimmed, " \t"); sp != -1 {
		lastWord = prevTrimmed[sp+1:]
	}
	if lastWord == "" || rawContent == "" {
		return true
	}
	if !strings.Contains(rawContent, lastWord+" "+firstWord) &&
		!strings.Contains(rawContent, lastWord+"\n"+firstWord) &&
		strings.Contains(rawContent, lastWord+firstWord) {
		return false
	}
	return true
}

func (m Model) renderConversationWithOffsets(buildMetas bool) (string, map[int]int, []string, []LineMeta, int) {
	messages := m.Session.GetMessages()
	viewportWidth := m.Chat.Viewport.Width

	messageLineOffsets := make(map[int]int, len(messages))
	currentLine := 0
	var allLines []string
	var allMetas []LineMeta

	total := len(messages)
	streamingTailStart := total
	if m.Chat.IsStreaming && total > 0 {
		lastGroup := messages[total-1].GroupID
		streamingTailStart = total - 1
		if lastGroup != "" {
			for streamingTailStart > 0 && messages[streamingTailStart-1].GroupID == lastGroup {
				streamingTailStart--
			}
		}
	}

	for i, msg := range messages {
		messageLineOffsets[i] = currentLine
		lines := m.getMessageLines(msg, i, total, viewportWidth, i < streamingTailStart)
		if len(lines) == 0 {
			continue
		}

		for j, l := range lines {
			if strings.Contains(l, "\t") {
				lines[j] = markdown.ExpandTabs(l, 4)
			}
		}

		if buildMetas {
			isAIRendered := false
			if msg.Type == types.AIMessage && msg.Content != "" {
				if cache, ok := m.Chat.RenderCache[i]; ok && cache.Width == viewportWidth {
					isAIRendered = true
				}
			}
			metas := buildLineMetasForMessage(msg, i, lines, viewportWidth, isAIRendered)
			allMetas = append(allMetas, metas...)
		}

		allLines = append(allLines, lines...)
		currentLine += len(lines)
	}
	thinkingLineCount := 0
	if m.State == stateAsking || m.State == stateThinking {
		thinkingLine := m.renderThinkingLine()
		tLines := strings.Split(thinkingLine, "\n")
		thinkingLineCount = len(tLines)
		allLines = append(allLines, tLines...)
		if buildMetas {
			for _, tl := range tLines {
				allMetas = append(allMetas, LineMeta{
					MsgIndex:        -1,
					ContentColStart: 0,
					ContentColEnd:   lipgloss.Width(tl),
					Text:            ansi.Strip(tl),
					IsDecoration:    true,
				})
			}
		}
	}

	if buildMetas && len(allMetas) < len(allLines) {
		startIdx := len(allMetas)
		var boxRun []boxRunItem
		for i := len(allMetas); i < len(allLines); i++ {
			plain := ansi.Strip(allLines[i])
			if isBoxTopBorder(plain) || isBoxBottomBorder(plain) {
				processBoxMiddleLines(boxRun, allMetas, -1)
				boxRun = nil
				allMetas = append(allMetas, LineMeta{
					MsgIndex:     -1,
					IsDecoration: true,
				})
				continue
			}
			if sc, ec, ok := parseBoxMiddleLine(plain); ok {
				allMetas = append(allMetas, LineMeta{})
				boxRun = append(boxRun, boxRunItem{index: i, sc: sc, ec: ec, plain: plain})
				continue
			}
			processBoxMiddleLines(boxRun, allMetas, -1)
			boxRun = nil
			contentTrimmed := strings.TrimRight(plain, " \r\n")
			colStart := 0
			if len(contentTrimmed) > 0 {
				leading := len(plain) - len(strings.TrimLeft(plain, " "))
				colStart = min(leading, 4)
			}
			contentEnd := ansi.StringWidth(contentTrimmed)
			allMetas = append(allMetas, LineMeta{
				MsgIndex:        -1,
				ContentColStart: colStart,
				ContentColEnd:   contentEnd,
				Text:            ansi.Cut(plain, colStart, contentEnd),
			})
		}
		processBoxMiddleLines(boxRun, allMetas, -1)
		_ = startIdx
	}
	return strings.Join(allLines, "\n"), messageLineOffsets, allLines, allMetas, thinkingLineCount
}

func (m Model) renderThinkingLine() string {
	text := "Thinking "
	switch m.State {
	case stateAsking:
		text = "Asking "
	case stateThinking:
		if m.StatusText != "" {
			text = m.StatusText + " "
		}
	}
	return RenderThinkingSpinner(text, m.Chat.Spinner.View())
}

func (m Model) renderMessage(msg types.Message, viewportWidth int, allowToolCache bool) string {
	if msg.Type == types.ToolCallMessage {
		return m.renderToolCalls(msg.ToolCalls, viewportWidth, allowToolCache)
	}
	if msg.Type == types.ToolResultMessage {
		return m.getOrRenderToolResult(msg, viewportWidth, allowToolCache)
	}
	if m.KittyImage && msg.Type == types.ImageMessage {
		if rendered, ok := RenderKittyImageMessageCached(msg, viewportWidth); ok {
			return rendered
		}
		return RenderMessage(msg, viewportWidth, nil, false)
	}
	if m.KittyImage && msg.Type == types.PDFMessage {
		if rendered, ok := RenderKittyPDFCached(msg, viewportWidth); ok {
			return rendered
		}
		return RenderMessage(msg, viewportWidth, nil, false)
	}
	return RenderMessage(msg, viewportWidth, nil, m.KittyImage)
}

func (m Model) renderToolCalls(toolCalls []types.ToolCall, width int, allowCache bool) string {
	if len(toolCalls) == 0 {
		return ""
	}
	lines := make([]string, 0, len(toolCalls))
	for _, tc := range toolCalls {
		lines = append(lines, m.getOrRenderToolCall(tc, width, allowCache))
	}
	return strings.Join(lines, "\n")
}

const maxToolRenderCacheEntries = 2000

func (m Model) getOrRenderToolCall(tc types.ToolCall, width int, allowCache bool) string {
	if !allowCache {
		return RenderToolCall(tc, m.ToolMode, width)
	}
	key := ToolCacheKey{
		ID:    ToolCallKeyID(tc),
		Mode:  m.ToolMode,
		Width: width,
	}
	if cached, ok := m.Chat.ToolRenderCache[key]; ok {
		return cached
	}
	rendered := RenderToolCall(tc, m.ToolMode, width)
	if len(m.Chat.ToolRenderCache) >= maxToolRenderCacheEntries {
		clear(m.Chat.ToolRenderCache)
	}
	m.Chat.ToolRenderCache[key] = rendered
	return rendered
}

func (m Model) getOrRenderToolResult(msg types.Message, width int, allowCache bool) string {
	toolName := m.getToolNameForCallID(msg.ToolCallID)
	if !allowCache {
		return RenderToolResult(msg.Content, msg.ToolCallID, toolName, m.ToolMode, width)
	}
	key := ToolCacheKey{
		ID:    ToolResultKeyID(msg.ToolCallID, toolName, msg.Content),
		Mode:  m.ToolMode,
		Width: width,
	}
	if cached, ok := m.Chat.ToolRenderCache[key]; ok {
		return cached
	}
	rendered := RenderToolResult(msg.Content, msg.ToolCallID, toolName, m.ToolMode, width)
	if len(m.Chat.ToolRenderCache) >= maxToolRenderCacheEntries {
		clear(m.Chat.ToolRenderCache)
	}
	m.Chat.ToolRenderCache[key] = rendered
	return rendered
}

func (m Model) getToolNameForCallID(callID string) string {
	return GetToolNameForCallID(m.Session.GetMessages(), callID)
}

func GetToolNameForCallID(messages []types.Message, callID string) string {
	if callID == "" {
		return ""
	}
	for _, msg := range messages {
		for _, tc := range msg.ToolCalls {
			if tc.ID == callID {
				return tc.Name
			}
		}
	}
	return ""
}

func (m *Model) renderConversation() string {
	buildMetas := m.Chat.Selection.Active
	content, offsets, lines, metas, thinkingCount := m.renderConversationWithOffsets(buildMetas)
	m.Chat.MessageLineOffsets = offsets
	m.Chat.RenderedLines = lines
	m.Chat.LineMetas = metas
	m.Chat.ThinkingLineCount = thinkingCount
	if m.Chat.Selection.Active && !m.Chat.Selection.IsEmpty() {
		return m.applySelectionToLines(lines)
	}
	return content
}

func (m *Model) ensureLineMetas() {
	if len(m.Chat.LineMetas) == len(m.Chat.RenderedLines) && len(m.Chat.RenderedLines) > 0 {
		return
	}
	_, offsets, lines, metas, thinkingCount := m.renderConversationWithOffsets(true)
	m.Chat.MessageLineOffsets = offsets
	m.Chat.RenderedLines = lines
	m.Chat.LineMetas = metas
	m.Chat.ThinkingLineCount = thinkingCount
}

func (m *Model) updateThinkingSpinnerLine() bool {
	if m.Chat.Selection.Active || m.Chat.ThinkingLineCount <= 0 || len(m.Chat.RenderedLines) < m.Chat.ThinkingLineCount {
		return false
	}
	tLines := strings.Split(m.renderThinkingLine(), "\n")
	if len(tLines) != m.Chat.ThinkingLineCount {
		return false
	}
	baseLen := len(m.Chat.RenderedLines) - m.Chat.ThinkingLineCount
	copy(m.Chat.RenderedLines[baseLen:], tLines)
	m.Chat.Viewport.SetContent(strings.Join(m.Chat.RenderedLines, "\n"))
	return true
}

func mediaMessageCacheKey(msg types.Message) string {
	switch msg.Type {
	case types.ImageMessage:
		return ImageMessageCacheKey(msg)
	case types.PDFMessage:
		return PDFMessageCacheKey(msg)
	default:
		return ""
	}
}

func (m Model) ensureVisibleKittyImages() {
	if !m.KittyImage || m.Session == nil || len(m.Chat.RenderedLines) == 0 {
		return
	}

	messages := m.Session.GetMessages()
	totalLines := len(m.Chat.RenderedLines)
	visStart := max(0, m.Chat.Viewport.YOffset-10)
	visEnd := min(totalLines, m.Chat.Viewport.YOffset+m.Chat.Viewport.Height+10)

	for i, msg := range messages {
		if msg.Type != types.ImageMessage && msg.Type != types.PDFMessage {
			continue
		}
		start, ok := m.Chat.MessageLineOffsets[i]
		if !ok {
			continue
		}
		end := totalLines
		for j := i + 1; j < len(messages); j++ {
			if nextStart, exists := m.Chat.MessageLineOffsets[j]; exists && nextStart > start {
				end = nextStart
				break
			}
		}
		if end <= visStart || start >= visEnd {
			continue
		}
		EnsureKittyImageUploaded(mediaMessageCacheKey(msg), m.Chat.Viewport.Width)
	}
}
