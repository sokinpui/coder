package compactor

import (
	"fmt"

	"github.com/sokinpui/coder/internal/types"
)

const preservedRounds = 2

func FindSplitPoint(messages []types.Message) (int, int, error) {
	startIndex := findConversationalStart(messages)
	if startIndex < 0 || startIndex >= len(messages) {
		return -1, -1, fmt.Errorf("no conversational messages available to compact")
	}

	convMsgs := messages[startIndex:]
	if !hasCompactableContent(convMsgs) {
		return -1, -1, fmt.Errorf("no new conversational messages to compact")
	}

	roundStarts := findRoundStarts(convMsgs)
	if len(roundStarts) <= preservedRounds {
		return -1, -1, fmt.Errorf("not enough conversation rounds to compact (preserving last %d rounds; got %d)", preservedRounds, len(roundStarts))
	}

	targetRound := len(roundStarts) - preservedRounds
	for r := targetRound; r >= 1; r-- {
		cut := roundStarts[r] - 1
		if cut < 0 {
			continue
		}
		if splitsGroupBoundary(convMsgs, cut) {
			continue
		}
		if !hasCompactableContent(convMsgs[:cut+1]) {
			continue
		}
		if len(countUnansweredToolCalls(convMsgs[:cut+1])) == 0 {
			return startIndex, cut, nil
		}
	}

	return -1, -1, fmt.Errorf("unable to find a safe turn boundary for compaction")
}

func findConversationalStart(messages []types.Message) int {
	for i, msg := range messages {
		switch msg.Type {
		case types.InitMessage, types.DirectoryMessage, types.InstructionMessage, types.SourceCodeMessage:
			continue
		default:
			return i
		}
	}
	return -1
}

func hasCompactableContent(msgs []types.Message) bool {
	for _, msg := range msgs {
		if msg.Type != types.CompactedSummaryMessage {
			return true
		}
	}
	return false
}

func splitsGroupBoundary(convMsgs []types.Message, cut int) bool {
	if cut < 0 || cut >= len(convMsgs)-1 {
		return false
	}
	gid := convMsgs[cut].GroupID
	return gid != "" && gid == convMsgs[cut+1].GroupID
}

func findRoundStarts(convMsgs []types.Message) []int {
	readGroups, aiToolGroups := classifyToolGroups(convMsgs)

	var rounds []int
	pendingStart := -1
	currentRoundStart := -1
	inRound := false
	roundHasAI := false

	for i, msg := range convMsgs {
		if msg.Type == types.CompactedSummaryMessage && !inRound {
			pendingStart = -1
			continue
		}

		if isPromptUserMessage(msg, readGroups) {
			if !inRound {
				start := i
				if pendingStart != -1 {
					start = pendingStart
				}
				currentRoundStart = start
				pendingStart = -1
				inRound = true
				roundHasAI = false
				continue
			}
			if roundHasAI {
				rounds = append(rounds, currentRoundStart)
				start := i
				if pendingStart != -1 {
					start = pendingStart
				}
				currentRoundStart = start
				pendingStart = -1
				roundHasAI = false
			}
			continue
		}

		if isHumanPrepMessage(msg, readGroups, aiToolGroups) {
			if (!inRound || roundHasAI) && pendingStart == -1 {
				pendingStart = i
			}
			continue
		}

		if inRound && isAITurnActivity(msg, readGroups, aiToolGroups) {
			roundHasAI = true
		}
	}

	if inRound {
		rounds = append(rounds, currentRoundStart)
	}
	return rounds
}

func classifyToolGroups(convMsgs []types.Message) (map[string]struct{}, map[string]struct{}) {
	userStarted := make(map[string]struct{})
	readGroups := make(map[string]struct{})
	aiToolGroups := make(map[string]struct{})

	for _, msg := range convMsgs {
		if msg.GroupID == "" {
			continue
		}
		if msg.Type == types.UserMessage {
			userStarted[msg.GroupID] = struct{}{}
			continue
		}
		if msg.Type == types.ToolCallMessage {
			if _, isUser := userStarted[msg.GroupID]; isUser {
				readGroups[msg.GroupID] = struct{}{}
			} else {
				aiToolGroups[msg.GroupID] = struct{}{}
			}
		}
	}

	return readGroups, aiToolGroups
}

func isPromptUserMessage(msg types.Message, readGroups map[string]struct{}) bool {
	if msg.Type != types.UserMessage {
		return false
	}
	if msg.GroupID == "" {
		return true
	}
	_, isRead := readGroups[msg.GroupID]
	return !isRead
}

func isHumanPrepMessage(msg types.Message, readGroups, aiToolGroups map[string]struct{}) bool {
	if msg.GroupID != "" {
		if _, isAI := aiToolGroups[msg.GroupID]; isAI {
			return false
		}
		if _, isRead := readGroups[msg.GroupID]; isRead {
			return true
		}
	}

	switch msg.Type {
	case types.ImageMessage, types.PDFMessage, types.ContextCmdMessage, types.ShellCmdMessage:
		return true
	default:
		return false
	}
}

func isAITurnActivity(msg types.Message, readGroups, aiToolGroups map[string]struct{}) bool {
	switch msg.Type {
	case types.AIMessage, types.InterruptedMessage:
		return true
	case types.ToolCallMessage:
		if msg.GroupID == "" {
			return true
		}
		_, isRead := readGroups[msg.GroupID]
		return !isRead
	case types.CommandErrorResultMessage:
		return msg.GroupID == ""
	default:
		if msg.GroupID != "" {
			_, isAI := aiToolGroups[msg.GroupID]
			return isAI
		}
		return false
	}
}

func countUnansweredToolCalls(span []types.Message) map[string]struct{} {
	unanswered := make(map[string]struct{})
	for _, msg := range span {
		if msg.Type == types.ToolCallMessage {
			for _, tc := range msg.ToolCalls {
				if tc.ID != "" {
					unanswered[tc.ID] = struct{}{}
				}
			}
		}
		if msg.Type == types.ToolResultMessage && msg.ToolCallID != "" {
			delete(unanswered, msg.ToolCallID)
		}
	}
	return unanswered
}
