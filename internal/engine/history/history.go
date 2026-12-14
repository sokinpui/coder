package history

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sokinpui/coder/internal/project"
	"github.com/sokinpui/coder/internal/types"
	_ "modernc.org/sqlite"
)

const historyDbName = ".coder/history.db"

type Metadata struct {
	Title             string
	Mode              string
	CreatedAt         time.Time
	ModifiedAt        time.Time
	ContextFiles      []string
	ContextDocuments  []string
	Exclusions        []string
	WorkingDir        string
	Instruction       string
	ModelCode         string
	ReasoningEffort   string
	HasAppliedChanges bool
	LastModifiedFiles []string
	QueuedPrompts     []string
	DraftInput        string
}

type ConversationInfo struct {
	ID         string    `json:"id"`
	Filename   string    `json:"filename"`
	Mode       string    `json:"mode,omitempty"`
	Title      string    `json:"title"`
	CreatedAt  time.Time `json:"createdAt"`
	ModifiedAt time.Time `json:"modifiedAt"`
}

type ConversationData struct {
	Filename          string
	Title             string
	Mode              string
	CreatedAt         time.Time
	Messages          []types.Message
	ContextFiles      []string
	ContextDocuments  []string
	Exclusions        []string
	WorkingDir        string
	Instruction       string
	ModelCode         string
	ReasoningEffort   string
	HasAppliedChanges bool
	LastModifiedFiles []string
	QueuedPrompts     []string
	DraftInput        string
}

type Manager struct {
	dbPath string
	db     *sql.DB
	mu     sync.Mutex
}

var (
	dbPoolMu sync.Mutex
	dbPool   = make(map[string]*sql.DB)
)

func getDB(dbPath string) (*sql.DB, error) {
	dbPoolMu.Lock()
	defer dbPoolMu.Unlock()

	if db, ok := dbPool[dbPath]; ok {
		return db, nil
	}

	if err := os.MkdirAll(filepath.Dir(dbPath), 0755); err != nil {
		return nil, fmt.Errorf("could not create database directory: %w", err)
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open sqlite database: %w", err)
	}

	db.SetMaxOpenConns(1)

	pragmas := []string{
		"PRAGMA journal_mode = WAL;",
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA foreign_keys = ON;",
		"PRAGMA synchronous = NORMAL;",
	}
	for _, pragma := range pragmas {
		if _, err := db.Exec(pragma); err != nil {
			db.Close()
			return nil, fmt.Errorf("failed to apply %s: %w", pragma, err)
		}
	}

	if err := initSchema(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to initialize database schema: %w", err)
	}

	dbPool[dbPath] = db
	return db, nil
}

func initSchema(db *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS sessions (
		id TEXT PRIMARY KEY,
		title TEXT NOT NULL,
		mode TEXT NOT NULL,
		created_at TIMESTAMP NOT NULL,
		modified_at TIMESTAMP NOT NULL,
		working_dir TEXT NOT NULL DEFAULT '',
		context_files TEXT NOT NULL DEFAULT '[]',
		context_documents TEXT NOT NULL DEFAULT '[]',
		exclusions TEXT NOT NULL DEFAULT '[]',
		instruction TEXT NOT NULL DEFAULT '',
		model_code TEXT NOT NULL DEFAULT '',
		reasoning_effort TEXT NOT NULL DEFAULT '',
		has_applied_changes INTEGER NOT NULL DEFAULT 0,
		last_modified_files TEXT NOT NULL DEFAULT '[]',
		queued_prompts TEXT NOT NULL DEFAULT '[]',
		draft_input TEXT NOT NULL DEFAULT ''
	);

	CREATE TABLE IF NOT EXISTS messages (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		msg_id TEXT NOT NULL DEFAULT '',
		session_id TEXT NOT NULL,
		seq INTEGER NOT NULL,
		group_id TEXT NOT NULL DEFAULT '',
		type INTEGER NOT NULL,
		content TEXT NOT NULL,
		tool_calls TEXT NOT NULL DEFAULT '[]',
		tool_call_id TEXT NOT NULL DEFAULT '',
		FOREIGN KEY (session_id) REFERENCES sessions(id) ON DELETE CASCADE
	);

	CREATE INDEX IF NOT EXISTS idx_messages_session_seq ON messages(session_id, seq);
	CREATE INDEX IF NOT EXISTS idx_sessions_created_at ON sessions(created_at DESC);
	CREATE INDEX IF NOT EXISTS idx_sessions_mode ON sessions(mode);
	`
	_, err := db.Exec(schema)
	if err == nil {
		migrations := []string{
			"ALTER TABLE messages ADD COLUMN msg_id TEXT NOT NULL DEFAULT ''",
			"ALTER TABLE messages ADD COLUMN group_id TEXT NOT NULL DEFAULT ''",
			"ALTER TABLE sessions ADD COLUMN instruction TEXT NOT NULL DEFAULT ''",
			"ALTER TABLE sessions ADD COLUMN model_code TEXT NOT NULL DEFAULT ''",
			"ALTER TABLE sessions ADD COLUMN reasoning_effort TEXT NOT NULL DEFAULT ''",
			"ALTER TABLE sessions ADD COLUMN has_applied_changes INTEGER NOT NULL DEFAULT 0",
			"ALTER TABLE sessions ADD COLUMN last_modified_files TEXT NOT NULL DEFAULT '[]'",
			"ALTER TABLE sessions ADD COLUMN queued_prompts TEXT NOT NULL DEFAULT '[]'",
			"ALTER TABLE sessions ADD COLUMN draft_input TEXT NOT NULL DEFAULT ''",
		}
		for _, stmt := range migrations {
			_, _ = db.Exec(stmt)
		}
	}
	return err
}

func NewManager() (*Manager, error) {
	repoRoot := project.Root()
	dbPath := filepath.Join(repoRoot, historyDbName)
	db, err := getDB(dbPath)
	if err != nil {
		return nil, err
	}

	return &Manager{
		dbPath: dbPath,
		db:     db,
	}, nil
}

func (m *Manager) SaveConversation(data *ConversationData) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("database not initialized")
	}
	if data == nil {
		return fmt.Errorf("conversation data cannot be nil")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	ctxFilesJSON, err := json.Marshal(data.ContextFiles)
	if err != nil {
		return err
	}
	ctxDocsJSON, err := json.Marshal(data.ContextDocuments)
	if err != nil {
		return err
	}
	exclusionsJSON, err := json.Marshal(data.Exclusions)
	if err != nil {
		return err
	}
	lastModified := data.LastModifiedFiles
	if lastModified == nil {
		lastModified = []string{}
	}
	lastModifiedJSON, err := json.Marshal(lastModified)
	if err != nil {
		return err
	}
	queuedPrompts := data.QueuedPrompts
	if queuedPrompts == nil {
		queuedPrompts = []string{}
	}
	queuedPromptsJSON, err := json.Marshal(queuedPrompts)
	if err != nil {
		return err
	}

	now := time.Now()
	tx, err := m.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	upsertSession := `
	INSERT INTO sessions (id, title, mode, created_at, modified_at, working_dir, context_files, context_documents, exclusions, instruction, model_code, reasoning_effort, has_applied_changes, last_modified_files, queued_prompts, draft_input)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET
		title = excluded.title,
		mode = excluded.mode,
		modified_at = excluded.modified_at,
		working_dir = excluded.working_dir,
		context_files = excluded.context_files,
		context_documents = excluded.context_documents,
		exclusions = excluded.exclusions,
		instruction = excluded.instruction,
		model_code = excluded.model_code,
		reasoning_effort = excluded.reasoning_effort,
		has_applied_changes = excluded.has_applied_changes,
		last_modified_files = excluded.last_modified_files,
		queued_prompts = excluded.queued_prompts,
		draft_input = excluded.draft_input;
	`
	hasApplied := 0
	if data.HasAppliedChanges {
		hasApplied = 1
	}
	_, err = tx.Exec(
		upsertSession,
		data.Filename,
		data.Title,
		data.Mode,
		data.CreatedAt,
		now,
		data.WorkingDir,
		string(ctxFilesJSON),
		string(ctxDocsJSON),
		string(exclusionsJSON),
		data.Instruction,
		data.ModelCode,
		data.ReasoningEffort,
		hasApplied,
		string(lastModifiedJSON),
		string(queuedPromptsJSON),
		data.DraftInput,
	)
	if err != nil {
		return err
	}

	if _, err := tx.Exec("DELETE FROM messages WHERE session_id = ?", data.Filename); err != nil {
		return err
	}

	insertMsgStmt, err := tx.Prepare(`
	INSERT INTO messages (msg_id, session_id, seq, group_id, type, content, tool_calls, tool_call_id)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return err
	}
	defer insertMsgStmt.Close()

	seq := 0
	for _, msg := range data.Messages {
		if !msg.Type.IsHistory() {
			continue
		}
		if msg.Type == types.InstructionMessage || msg.Type == types.SourceCodeMessage {
			continue
		}

		toolCallsJSON := "[]"
		if len(msg.ToolCalls) > 0 {
			b, err := json.Marshal(msg.ToolCalls)
			if err == nil {
				toolCallsJSON = string(b)
			}
		}

		msgID := msg.ID
		if msgID == "" {
			msgID = types.NewMessageID()
		}

		_, err = insertMsgStmt.Exec(
			msgID,
			data.Filename,
			seq,
			msg.GroupID,
			int(msg.Type),
			msg.Content,
			toolCallsJSON,
			msg.ToolCallID,
		)
		if err != nil {
			return err
		}
		seq++
	}

	return tx.Commit()
}

func (m *Manager) LoadConversation(id string) (*Metadata, []types.Message, error) {
	if m == nil || m.db == nil {
		return nil, nil, fmt.Errorf("database not initialized")
	}
	if strings.TrimSpace(id) == "" {
		return nil, nil, fmt.Errorf("session ID is required")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	cleanID := strings.TrimSuffix(id, ".md")

	row := m.db.QueryRow(`
	SELECT id, title, mode, created_at, modified_at, working_dir, context_files, context_documents, exclusions,
		instruction, model_code, reasoning_effort, has_applied_changes, last_modified_files, queued_prompts, draft_input
	FROM sessions
	WHERE id = ? OR id = ? OR id = ?
	LIMIT 1
	`, id, cleanID, cleanID+".md")

	var (
		sessID, title, mode, workingDir, ctxFilesStr, ctxDocsStr, exclusionsStr string
		instruction, modelCode, reasoningEffort, lastModifiedStr, queuedStr     string
		draftInput                                                              string
		hasAppliedChangesInt                                                    int
		createdAt, modifiedAt                                                   time.Time
	)

	err := row.Scan(
		&sessID, &title, &mode, &createdAt, &modifiedAt, &workingDir, &ctxFilesStr, &ctxDocsStr, &exclusionsStr,
		&instruction, &modelCode, &reasoningEffort, &hasAppliedChangesInt, &lastModifiedStr, &queuedStr, &draftInput,
	)
	if err != nil {
		return nil, nil, fmt.Errorf("could not find session %s: %w", id, err)
	}

	var ctxFiles, ctxDocs, exclusions, lastModified, queuedPrompts []string
	_ = json.Unmarshal([]byte(ctxFilesStr), &ctxFiles)
	_ = json.Unmarshal([]byte(ctxDocsStr), &ctxDocs)
	_ = json.Unmarshal([]byte(exclusionsStr), &exclusions)
	_ = json.Unmarshal([]byte(lastModifiedStr), &lastModified)
	_ = json.Unmarshal([]byte(queuedStr), &queuedPrompts)

	metadata := &Metadata{
		Title:             title,
		Mode:              mode,
		CreatedAt:         createdAt,
		ModifiedAt:        modifiedAt,
		ContextFiles:      ctxFiles,
		ContextDocuments:  ctxDocs,
		Exclusions:        exclusions,
		WorkingDir:        workingDir,
		Instruction:       instruction,
		ModelCode:         modelCode,
		ReasoningEffort:   reasoningEffort,
		HasAppliedChanges: hasAppliedChangesInt != 0,
		LastModifiedFiles: lastModified,
		QueuedPrompts:     queuedPrompts,
		DraftInput:        draftInput,
	}

	rows, err := m.db.Query(`
	SELECT msg_id, seq, group_id, type, content, tool_calls, tool_call_id
	FROM messages
	WHERE session_id = ?
	ORDER BY seq ASC
	`, sessID)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to query messages for session %s: %w", sessID, err)
	}
	defer rows.Close()

	var messages []types.Message
	for rows.Next() {
		var (
			msgID         string
			seq           int
			groupID       string
			msgType       int
			content       string
			toolCallsJSON string
			toolCallID    string
		)
		if err := rows.Scan(&msgID, &seq, &groupID, &msgType, &content, &toolCallsJSON, &toolCallID); err != nil {
			return nil, nil, err
		}
		if msgID == "" {
			msgID = fmt.Sprintf("legacy_%s_%d", sessID, seq)
		}

		var toolCalls []types.ToolCall
		if toolCallsJSON != "" && toolCallsJSON != "[]" {
			_ = json.Unmarshal([]byte(toolCallsJSON), &toolCalls)
		}

		messages = append(messages, types.Message{
			ID:         msgID,
			GroupID:    groupID,
			Type:       types.MessageType(msgType),
			Content:    content,
			ToolCalls:  toolCalls,
			ToolCallID: toolCallID,
		})
	}

	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	return metadata, messages, nil
}

func (m *Manager) ListConversations() ([]ConversationInfo, error) {
	return m.ListConversationsByMode("")
}

func (m *Manager) ListConversationsByMode(modeFilter string) ([]ConversationInfo, error) {
	if m == nil || m.db == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	normFilter := ""
	if modeFilter != "" {
		normFilter = normalizeMode(modeFilter)
	}

	rows, err := m.db.Query(`
	SELECT id, title, mode, created_at, modified_at
	FROM sessions
	ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("failed to query sessions: %w", err)
	}
	defer rows.Close()

	var conversations []ConversationInfo
	for rows.Next() {
		var (
			id, title, mode    string
			rawCreated, rawMod any
		)
		if err := rows.Scan(&id, &title, &mode, &rawCreated, &rawMod); err != nil {
			continue
		}

		normMode := normalizeMode(mode)
		if normFilter != "" && normMode != normFilter {
			continue
		}

		conversations = append(conversations, ConversationInfo{
			ID:         id,
			Filename:   id,
			Mode:       normMode,
			Title:      title,
			CreatedAt:  parseDBTimestamp(rawCreated),
			ModifiedAt: parseDBTimestamp(rawMod),
		})
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return conversations, nil
}

func parseDBTimestamp(v any) time.Time {
	switch val := v.(type) {
	case time.Time:
		return val
	case string:
		for _, layout := range []string{
			time.RFC3339Nano,
			time.RFC3339,
			"2006-01-02 15:04:05.999999999-07:00",
			"2006-01-02 15:04:05-07:00",
			"2006-01-02 15:04:05",
			"2006-01-02T15:04:05",
		} {
			if t, err := time.Parse(layout, val); err == nil {
				return t
			}
		}
	case int64:
		if val > 1000000000000 {
			return time.UnixMilli(val)
		}
		return time.Unix(val, 0)
	}
	return time.Time{}
}

func normalizeMode(mode string) string {
	if strings.ToLower(strings.TrimSpace(mode)) == "agent" {
		return "agent"
	}
	return "coder"
}
