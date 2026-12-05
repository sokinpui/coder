package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sokinpui/coder/internal/config"
	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/engine/history"
	"github.com/sokinpui/coder/internal/types"
)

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

func compactConversationCmd(ctx context.Context, sess engine.EngineSession, focus string) tea.Cmd {
	return func() tea.Msg {
		newSess, summary, err := sess.Compact(ctx, focus)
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

func generateTitleCmd(sess engine.EngineSession, userPrompt string) tea.Cmd {
	sessID := sess.GetID()
	return func() tea.Msg {
		title := sess.GenerateTitle(context.Background(), userPrompt)
		return titleGeneratedMsg{sessID: sessID, title: title}
	}
}
