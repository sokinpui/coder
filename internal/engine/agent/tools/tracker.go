package tools

import (
	"context"
	"path/filepath"
	"strings"
	"sync"

	"github.com/sokinpui/coder/internal/engine/source"
	"github.com/sokinpui/coder/internal/types"
)

type fileTrackerContextKey struct{}

type FileTracker struct {
	mu        sync.RWMutex
	readFiles map[string]struct{}
}

func NewFileTracker() *FileTracker {
	return &FileTracker{
		readFiles: make(map[string]struct{}),
	}
}

func WithFileTracker(ctx context.Context, tracker *FileTracker) context.Context {
	if tracker == nil {
		return ctx
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, fileTrackerContextKey{}, tracker)
}

func FileTrackerFromContext(ctx context.Context) *FileTracker {
	if ctx != nil {
		if tracker, ok := ctx.Value(fileTrackerContextKey{}).(*FileTracker); ok && tracker != nil {
			return tracker
		}
	}
	return DefaultTracker
}

func (t *FileTracker) MarkRead(path string) {
	norm := normalizePath(path)
	if norm == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.readFiles[norm] = struct{}{}
}

func (t *FileTracker) HasRead(path string) bool {
	norm := normalizePath(path)
	if norm == "" {
		return false
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	_, ok := t.readFiles[norm]
	return ok
}

func (t *FileTracker) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.readFiles = make(map[string]struct{})
}

func (t *FileTracker) Clone() *FileTracker {
	cloned := NewFileTracker()
	if t == nil {
		return cloned
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	for k := range t.readFiles {
		cloned.readFiles[k] = struct{}{}
	}
	return cloned
}

func (t *FileTracker) SeedFromMessages(messages []types.Message) {
	if t == nil || len(messages) == 0 {
		return
	}

	resultsByCallID := make(map[string]string)
	for _, msg := range messages {
		if msg.Type == types.ToolResultMessage && msg.ToolCallID != "" {
			resultsByCallID[msg.ToolCallID] = msg.Content
		}
	}

	for _, msg := range messages {
		if msg.Type != types.ToolCallMessage && msg.Type != types.AIMessage {
			continue
		}
		for _, tc := range msg.ToolCalls {
			if tc.Name != "read" && tc.Name != "write" {
				continue
			}
			if tc.ID != "" {
				res, hasRes := resultsByCallID[tc.ID]
				if !hasRes || isFailedFileToolResult(res) {
					continue
				}
			}
			path := extractJSONField(tc.Arguments, "path")
			if path == "" {
				continue
			}
			if tc.Name == "read" {
				path = source.ExpandHome(path)
			}
			t.MarkRead(path)
		}
	}
}

func isFailedFileToolResult(output string) bool {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return false
	}
	for _, prefix := range []string{"Error:", "Permission denied:", "Tool execution rejected", "Interrupted by user.", "cannot read"} {
		if strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}
	return false
}

func normalizePath(path string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	return filepath.Clean(abs)
}

var DefaultTracker = NewFileTracker()
