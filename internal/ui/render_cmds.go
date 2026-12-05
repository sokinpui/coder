package ui

import (
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	tea "charm.land/bubbletea/v2"
	"github.com/sokinpui/coder/internal/types"
	"github.com/sokinpui/coder/internal/ui/markdown"
)

func renderAIMessageCmd(sessID string, msgIdx int, content string, width int) tea.Cmd {
	return func() tea.Msg {
		if content == "" {
			return aiRenderedMsg{
				sessID:  sessID,
				msgIdx:  msgIdx,
				content: content,
				lines:   nil,
				width:   width,
			}
		}

		lines, err := markdown.RenderStreamMarkdown(content, width)
		if err != nil {
			lines = strings.Split(content, "\n")
		}
		return aiRenderedMsg{
			sessID:  sessID,
			msgIdx:  msgIdx,
			content: content,
			lines:   lines,
			width:   width,
		}
	}
}

func renderUncachedMessagesCmd(
	sessID string,
	messages []types.Message,
	startIdx int,
	endIdx int,
	cache map[int]markdown.CachedRender,
	pending map[int]mdPendingKey,
	width int,
	isStreaming bool,
) tea.Cmd {
	total := len(messages)
	startIdx = max(0, startIdx)
	endIdx = min(total, endIdx)
	if startIdx >= endIdx || width <= 0 {
		return nil
	}

	var items []markdown.RenderItem
	for i := startIdx; i < endIdx; i++ {
		msg := messages[i]
		if msg.Type != types.AIMessage || msg.Content == "" {
			continue
		}
		if isStreaming && i == total-1 {
			continue
		}
		if c, ok := cache[i]; ok && c.Content == msg.Content && c.Width == width {
			continue
		}
		if pending != nil {
			if p, ok := pending[i]; ok && p.Content == msg.Content && p.Width == width {
				continue
			}
			pending[i] = mdPendingKey{Content: msg.Content, Width: width}
		}
		items = append(items, markdown.RenderItem{Index: i, Content: msg.Content})
	}

	if len(items) == 0 {
		return nil
	}

	return func() tea.Msg {
		results := markdown.BatchRender(items, width)
		return markdownBatchRenderedMsg{
			sessID:  sessID,
			results: results,
			width:   width,
		}
	}
}

type toolWorkKind int

const (
	toolWorkCall toolWorkKind = iota
	toolWorkResult
)

type toolWorkItem struct {
	msgIdx   int
	key      ToolCacheKey
	kind     toolWorkKind
	call     types.ToolCall
	content  string
	callID   string
	toolName string
}

func renderUncachedToolsCmd(
	sessID string,
	messages []types.Message,
	startIdx int,
	endIdx int,
	cache map[ToolCacheKey]string,
	pending map[ToolCacheKey]struct{},
	currentMode ToolViewMode,
	width int,
	isStreaming bool,
) tea.Cmd {
	total := len(messages)
	startIdx = max(0, startIdx)
	endIdx = min(total, endIdx)
	if isStreaming && total > 0 {
		tailStart := total - 1
		if lastGroup := messages[tailStart].GroupID; lastGroup != "" {
			for tailStart > 0 && messages[tailStart-1].GroupID == lastGroup {
				tailStart--
			}
		}
		if endIdx > tailStart {
			endIdx = tailStart
		}
	}
	if startIdx >= endIdx || width <= 0 {
		return nil
	}

	var items []toolWorkItem
	var toolNames map[string]string

	for i := startIdx; i < endIdx; i++ {
		msg := messages[i]
		if msg.Type == types.AIMessage || msg.Type == types.ToolCallMessage {
			for _, tc := range msg.ToolCalls {
				id := ToolCallKeyID(tc)
				key := ToolCacheKey{ID: id, Mode: currentMode, Width: width}
				if _, ok := cache[key]; ok {
					continue
				}
				if pending != nil {
					if _, ok := pending[key]; ok {
						continue
					}
					pending[key] = struct{}{}
				}
				items = append(items, toolWorkItem{
					msgIdx: i,
					key:    key,
					kind:   toolWorkCall,
					call:   tc,
				})
			}
		}

		if msg.Type == types.ToolResultMessage {
			if toolNames == nil {
				toolNames = buildToolNameMap(messages[:endIdx])
			}
			toolName := toolNames[msg.ToolCallID]
			id := ToolResultKeyID(msg.ToolCallID, toolName, msg.Content)
			key := ToolCacheKey{ID: id, Mode: currentMode, Width: width}
			if _, ok := cache[key]; ok {
				continue
			}
			if pending != nil {
				if _, ok := pending[key]; ok {
					continue
				}
				pending[key] = struct{}{}
			}
			items = append(items, toolWorkItem{
				msgIdx:   i,
				key:      key,
				kind:     toolWorkResult,
				content:  msg.Content,
				callID:   msg.ToolCallID,
				toolName: toolName,
			})
		}
	}

	if len(items) == 0 {
		return nil
	}

	return func() tea.Msg {
		results := batchRenderTools(items, width)
		return toolsBatchRenderedMsg{
			sessID:  sessID,
			results: results,
			width:   width,
		}
	}
}

func batchRenderTools(items []toolWorkItem, width int) []toolRenderResult {
	if len(items) == 0 {
		return nil
	}

	workerCount := max(min(len(items), runtime.NumCPU()), 1)
	jobs := make(chan toolWorkItem, len(items))
	for _, it := range items {
		jobs <- it
	}
	close(jobs)

	results := make(chan toolRenderResult, len(items))
	var wg sync.WaitGroup
	for range workerCount {
		wg.Go(func() {
			for job := range jobs {
				var val string
				if job.kind == toolWorkCall {
					val = RenderToolCall(job.call, job.key.Mode, width)
				} else {
					val = RenderToolResult(job.content, job.callID, job.toolName, job.key.Mode, width)
				}
				results <- toolRenderResult{msgIdx: job.msgIdx, key: job.key, value: val}
			}
		})
	}

	go func() {
		wg.Wait()
		close(results)
	}()

	output := make([]toolRenderResult, 0, len(items))
	for res := range results {
		output = append(output, res)
	}
	return output
}

const mediaBackgroundBatchSize = 12

type mediaWorkItem struct {
	msgIndex int
	msg      types.Message
	pdfPath  string
}

func renderUncachedMediaCmd(sessID string, messages []types.Message, width int, offsets map[int]int, totalLines, yOffset, vpHeight int, autoScroll bool) tea.Cmd {
	return renderUncachedMediaWithScopeCmd(sessID, messages, width, offsets, totalLines, yOffset, vpHeight, autoScroll, false)
}

func renderUncachedMediaWithScopeCmd(sessID string, messages []types.Message, width int, offsets map[int]int, totalLines, yOffset, vpHeight int, autoScroll bool, visibleOnly bool) tea.Cmd {
	if len(messages) == 0 || width <= 0 {
		return nil
	}

	visStart := max(0, yOffset-20)
	visEnd := yOffset + vpHeight + 20
	if autoScroll && totalLines > 0 {
		visStart = max(0, totalLines-vpHeight-20)
		visEnd = totalLines
	}

	var priorityItems []mediaWorkItem
	var backgroundItems []mediaWorkItem
	seenKeys := make(map[string]struct{})

	for i, msg := range messages {
		if msg.Type != types.ImageMessage && msg.Type != types.PDFMessage {
			continue
		}
		key := mediaMessageCacheKey(msg)
		if key == "" || IsKittyImageCached(key) {
			continue
		}
		if _, seen := seenKeys[key]; seen {
			continue
		}
		seenKeys[key] = struct{}{}
		item := mediaWorkItem{msgIndex: i, msg: msg}
		if msg.Type == types.PDFMessage {
			item.pdfPath = key
		}

		isPriority := false
		if len(offsets) == 0 || totalLines == 0 {
			isPriority = i >= len(messages)-6
		} else if start, ok := offsets[i]; ok {
			end := totalLines
			for j := i + 1; j < len(messages); j++ {
				if nextStart, exists := offsets[j]; exists && nextStart > start {
					end = nextStart
					break
				}
			}
			isPriority = end > visStart && start < visEnd
		}

		if isPriority {
			priorityItems = append(priorityItems, item)
		} else {
			backgroundItems = append(backgroundItems, item)
		}
	}

	if len(priorityItems) > 0 {
		if len(priorityItems) > maxCachedImages {
			priorityItems = priorityItems[len(priorityItems)-maxCachedImages:]
		}
		hasBackground := !visibleOnly && len(backgroundItems) > 0
		return func() tea.Msg {
			indices, evicted := batchProcessMedia(priorityItems)
			return mediaBatchRenderedMsg{
				sessID:  sessID,
				indices: indices,
				hasMore: hasBackground && !evicted,
			}
		}
	}

	if visibleOnly || len(backgroundItems) == 0 {
		return nil
	}

	for left, right := 0, len(backgroundItems)-1; left < right; left, right = left+1, right-1 {
		backgroundItems[left], backgroundItems[right] = backgroundItems[right], backgroundItems[left]
	}
	remainingAfterBatch := len(backgroundItems) > mediaBackgroundBatchSize
	batch := backgroundItems
	if remainingAfterBatch {
		batch = backgroundItems[:mediaBackgroundBatchSize]
	}

	return func() tea.Msg {
		indices, evicted := batchProcessMedia(batch)
		return mediaBatchRenderedMsg{
			sessID:  sessID,
			indices: indices,
			hasMore: remainingAfterBatch && !evicted,
		}
	}
}

func batchProcessMedia(items []mediaWorkItem) ([]int, bool) {
	if len(items) == 0 {
		return nil, false
	}
	workerCount := max(min(len(items), runtime.NumCPU()), 1)
	jobs := make(chan mediaWorkItem, len(items))
	for _, it := range items {
		jobs <- it
	}
	close(jobs)

	var anyEvicted atomic.Bool
	var wg sync.WaitGroup
	for range workerCount {
		wg.Go(func() {
			for job := range jobs {
				var evicted bool
				if job.pdfPath != "" {
					_, evicted = ProcessKittyImageFile(job.pdfPath)
				} else {
					_, evicted = ProcessKittyImageMessage(job.msg)
				}
				if evicted {
					anyEvicted.Store(true)
				}
			}
		})
	}
	wg.Wait()

	indices := make([]int, len(items))
	for i, it := range items {
		indices[i] = it.msgIndex
	}
	return indices, anyEvicted.Load()
}
