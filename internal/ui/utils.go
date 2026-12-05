package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/sokinpui/coder/internal/config"
	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/engine/history"
	"github.com/sokinpui/coder/internal/engine/source"
	"github.com/sokinpui/coder/internal/types"
	"github.com/sokinpui/coder/internal/ui/markdown"
	"github.com/sokinpui/coder/pkg/sf"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
)

const statusBarMessageDuration = 1 * time.Second
const foregroundIdleTimeout = 5 * time.Minute
const idleCheckInterval = 30 * time.Second

func listenForEvents(sessID string, sub <-chan types.SessionEvent) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-sub
		if !ok {
			return sessionFinishedMsg{sessID: sessID}
		}
		return sessionEventMsg{
			sessID: sessID,
			event:  ev,
			sub:    sub,
		}
	}
}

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

func fetchModelsCmd(cfg *config.Config) tea.Cmd {
	return func() tea.Msg {
		endpoint := strings.TrimSuffix(cfg.Server.URL, "/") + "/models"

		client := &http.Client{Timeout: 10 * time.Second}
		resp, err := client.Get(endpoint)
		if err != nil {
			return modelsFetchedMsg{err: fmt.Errorf("failed to reach %s: %w", endpoint, err)}
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			return modelsFetchedMsg{err: fmt.Errorf("server returned status %d", resp.StatusCode)}
		}

		type openAIModel struct {
			ID string `json:"id"`
		}
		type openAIModelList struct {
			Data []openAIModel `json:"data"`
		}

		var result openAIModelList
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			return modelsFetchedMsg{err: fmt.Errorf("error decoding models: %w", err)}
		}

		modelIDs := make([]string, len(result.Data))
		for i, m := range result.Data {
			modelIDs[i] = m.ID
		}

		return modelsFetchedMsg{models: modelIDs}
	}
}

func loadInitialContextCmd(sess engine.EngineSession) tea.Cmd {
	return func() tea.Msg {
		if ctxCtrl, ok := sess.(engine.ContextController); ok {
			err := ctxCtrl.LoadContext()
			return initialContextLoadedMsg{err: err}
		}
		return initialContextLoadedMsg{}
	}
}

func scanAddFilesCmd(customExclusions []string) tea.Cmd {
	return func() tea.Msg {
		allExclusions := append([]string{}, source.Exclusions...)
		allExclusions = append(allExclusions, customExclusions...)
		items := sf.Run([]string{"."}, "", allExclusions, false)
		for i, it := range items {
			p := filepath.ToSlash(it)
			if info, err := os.Stat(it); err == nil && info.IsDir() {
				p += "/"
			}
			items[i] = p
		}
		return addFilesListResultMsg{items: items}
	}
}

func compactConversationCmd(sess engine.EngineSession) tea.Cmd {
	return func() tea.Msg {
		newSess, summary, err := sess.Compact(context.Background())
		return conversationCompactedMsg{
			sessID:  sess.GetID(),
			newSess: newSess,
			summary: summary,
			err:     err,
		}
	}
}

func listHistoryCmd(histMgr *history.Manager, mode string) tea.Cmd {
	return func() tea.Msg {
		items, err := histMgr.ListConversationsByMode(mode)
		return historyListResultMsg{items: items, err: err}
	}
}

func loadConversationCmd(sess engine.EngineSession, filename string) tea.Cmd {
	return func() tea.Msg {
		newSess, err := sess.CreateNew("")
		if err != nil {
			return conversationLoadedMsg{err: err}
		}

		err = newSess.LoadConversation(filename)
		return conversationLoadedMsg{sess: newSess, err: err}
	}
}

func saveConversationCmd(sess engine.EngineSession) tea.Cmd {
	if sess == nil || (!sess.HasChatHistory() && sess.GetHistoryFilename() == "" && len(sess.GetQueuedPrompts()) == 0) {
		return nil
	}
	sessID := sess.GetID()
	return func() tea.Msg {
		err := sess.SaveConversation()
		return sessionSavedMsg{
			sessID: sessID,
			err:    err,
		}
	}
}

func idleCheckTickCmd() tea.Cmd {
	return tea.Tick(idleCheckInterval, func(t time.Time) tea.Msg {
		return idleCheckTickMsg{}
	})
}

func releaseOSMemoryCmd() tea.Cmd {
	return func() tea.Msg {
		runtime.GC()
		debug.FreeOSMemory()
		return osMemoryReleasedMsg{}
	}
}

func animateTitleTick() tea.Cmd {
	return tea.Tick(50*time.Millisecond, func(t time.Time) tea.Msg {
		return animateTitleTickMsg{}
	})
}

func ctrlCTimeout() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg {
		return ctrlCTimeoutMsg{}
	})
}

func clearStatusBarCmd() tea.Cmd {
	return tea.Tick(statusBarMessageDuration, func(t time.Time) tea.Msg {
		return clearStatusBarMsg{}
	})
}

func generateTitleCmd(sess engine.EngineSession, userPrompt string) tea.Cmd {
	sessID := sess.GetID()
	return func() tea.Msg {
		// This runs in a goroutine managed by Bubble Tea.
		title := sess.GenerateTitle(context.Background(), userPrompt)
		return titleGeneratedMsg{sessID: sessID, title: title}
	}
}

func getEditor() string {
	editor := os.Getenv("EDITOR")
	if editor == "" {
		editor = "vim"
	}
	return editor
}

func editInEditorCmd(content string) tea.Cmd {
	editor := getEditor()
	tmpfile, err := os.CreateTemp("", "coder-*.md")
	if err != nil {
		return func() tea.Msg { return errorMsg{error: err} }
	}

	if _, err := tmpfile.WriteString(content); err != nil {
		tmpfile.Close()
		os.Remove(tmpfile.Name())
		return func() tea.Msg { return errorMsg{error: err} }
	}

	if err := tmpfile.Close(); err != nil {
		os.Remove(tmpfile.Name())
		return func() tea.Msg { return errorMsg{error: err} }
	}

	cmd := exec.Command(editor, tmpfile.Name())

	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		defer os.Remove(tmpfile.Name())
		if err != nil {
			return editorFinishedMsg{err: err, originalContent: content}
		}

		newContent, readErr := os.ReadFile(tmpfile.Name())
		if readErr != nil {
			return editorFinishedMsg{err: readErr, originalContent: content}
		}

		return editorFinishedMsg{content: string(newContent), originalContent: content}
	})
}

func openFilesInEditorCmd(filePaths []string) tea.Cmd {
	if len(filePaths) == 0 {
		return nil
	}
	if openCmd := os.Getenv("CODER_OPEN_CMD"); openCmd != "" {
		return func() tea.Msg {
			args := append([]string{"-c", openCmd, "_"}, filePaths...)
			cmd := exec.Command("sh", args...)
			err := cmd.Run()
			return fileEditorFinishedMsg{err: err}
		}
	}
	editor := getEditor()
	cmd := exec.Command(editor, filePaths...)
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		return fileEditorFinishedMsg{err: err}
	})
}

func getUserShell() string {
	shell := os.Getenv("SHELL")
	if shell == "" {
		return "/bin/sh"
	}
	return shell
}

func execShellCmd(cmdStr string) tea.Cmd {
	shell := getUserShell()
	trimmed := strings.TrimSpace(cmdStr)
	if trimmed == "" {
		c := exec.Command(shell)
		return tea.Exec(wrapInteractiveShellCmd(c), func(err error) tea.Msg {
			return shellFinishedMsg{cmdStr: "", err: err}
		})
	}

	tmpFile, err := os.CreateTemp("", "coder-shell-*.log")
	if err != nil {
		c := exec.Command(shell, "-c", trimmed)
		return tea.ExecProcess(c, func(err error) tea.Msg {
			return shellFinishedMsg{cmdStr: trimmed, err: err}
		})
	}
	tmpPath := tmpFile.Name()
	tmpFile.Close()

	wrapped := fmt.Sprintf("(%s) 2>&1 | tee %s", trimmed, tmpPath)
	c := exec.Command(shell, "-c", wrapped)
	return tea.ExecProcess(c, func(runErr error) tea.Msg {
		defer os.Remove(tmpPath)
		data, _ := os.ReadFile(tmpPath)
		output := strings.TrimSpace(string(data))
		return shellFinishedMsg{cmdStr: trimmed, output: output, err: runErr}
	})
}

func getVisibleLines(ta textarea.Model, width int, maxLines int) int {
	return CalculateVisibleLines(ta, width, maxLines)
}
