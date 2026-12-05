package history

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/sokinpui/coder/internal/types"
)

func TestSaveAndLoadDraftInput(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "history.db")
	db, err := getDB(dbPath)
	if err != nil {
		t.Fatalf("getDB failed: %v", err)
	}
	t.Cleanup(func() {
		dbPoolMu.Lock()
		delete(dbPool, dbPath)
		dbPoolMu.Unlock()
		_ = db.Close()
	})

	mgr := &Manager{dbPath: dbPath, db: db}
	data := &ConversationData{
		Filename:   "sess-1",
		Title:      "Test Session",
		Mode:       "coder",
		CreatedAt:  time.Now(),
		DraftInput: "unfinished prompt\nline 2",
		Messages: []types.Message{
			{Type: types.UserMessage, Content: "hello"},
			{Type: types.AIMessage, Content: "hi"},
		},
	}

	if err := mgr.SaveConversation(data); err != nil {
		t.Fatalf("SaveConversation failed: %v", err)
	}

	meta, _, err := mgr.LoadConversation("sess-1")
	if err != nil {
		t.Fatalf("LoadConversation failed: %v", err)
	}
	if meta.DraftInput != data.DraftInput {
		t.Fatalf("expected DraftInput %q, got %q", data.DraftInput, meta.DraftInput)
	}
}
