package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/sokinpui/coder/internal/types"
)

func (s *Session) sealOpenToolCallsLocked(reason string) {
	s.Messages = sealOpenToolCalls(s.Messages, reason)
}

func sealOpenToolCalls(msgs []types.Message, reason string) []types.Message {
	if len(msgs) == 0 {
		return nil
	}

	out := make([]types.Message, len(msgs))
	copy(out, msgs)
	for i := range out {
		if len(out[i].ToolCalls) > 0 {
			tcCopy := make([]types.ToolCall, len(out[i].ToolCalls))
			copy(tcCopy, out[i].ToolCalls)
			out[i].ToolCalls = tcCopy
		}
	}

	answered := make(map[string]struct{})
	for _, msg := range out {
		if msg.Type == types.ToolResultMessage && msg.ToolCallID != "" {
			answered[msg.ToolCallID] = struct{}{}
		}
	}

	for i := len(out) - 1; i >= 0; i-- {
		if i >= len(out) {
			continue
		}
		msg := out[i]
		if msg.Type == types.UserMessage || msg.Type == types.InterruptedMessage {
			break
		}
		if msg.Type != types.ToolCallMessage {
			continue
		}

		var unansweredIndices []int
		hasAnyResult := false
		hasIncompleteCall := false
		for idx, tc := range msg.ToolCalls {
			if tc.ID != "" {
				if _, ok := answered[tc.ID]; ok {
					hasAnyResult = true
					continue
				}
			}
			unansweredIndices = append(unansweredIndices, idx)
			if strings.TrimSpace(tc.Name) == "" || strings.TrimSpace(tc.ID) == "" || !json.Valid([]byte(tc.Arguments)) {
				hasIncompleteCall = true
			}
		}

		if len(unansweredIndices) == 0 {
			continue
		}

		if !hasAnyResult && hasIncompleteCall {
			groupID := msg.GroupID
			var filtered []types.Message
			for j, m := range out {
				if j == i || (groupID != "" && m.GroupID == groupID && m.Type == types.ToolCallMessage) {
					continue
				}
				filtered = append(filtered, m)
			}
			out = filtered
			continue
		}

		groupID := msg.GroupID
		for _, idx := range unansweredIndices {
			tc := &out[i].ToolCalls[idx]
			if strings.TrimSpace(tc.ID) == "" {
				tc.ID = fmt.Sprintf("call_interrupted_%d_%d", time.Now().UnixNano(), idx)
			}
			if !json.Valid([]byte(tc.Arguments)) {
				tc.Arguments = "{}"
			}
			out = appendToolResultInGroup(out, groupID, types.Message{
				ID:         types.NewMessageID(),
				GroupID:    groupID,
				Type:       types.ToolResultMessage,
				Content:    reason,
				ToolCallID: tc.ID,
			})
			answered[tc.ID] = struct{}{}
		}
	}

	return out
}

func appendToolResultInGroup(msgs []types.Message, groupID string, resMsg types.Message) []types.Message {
	if groupID == "" {
		return append(msgs, resMsg)
	}
	insertAt := len(msgs)
	for insertAt > 0 {
		prev := msgs[insertAt-1]
		if prev.GroupID != groupID {
			break
		}
		if prev.Type != types.ImageMessage && prev.Type != types.PDFMessage {
			break
		}
		insertAt--
	}
	if insertAt == len(msgs) {
		return append(msgs, resMsg)
	}
	msgs = append(msgs, types.Message{})
	copy(msgs[insertAt+1:], msgs[insertAt:])
	msgs[insertAt] = resMsg
	return msgs
}
