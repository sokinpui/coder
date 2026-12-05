package compactor

import (
	"testing"

	"github.com/sokinpui/coder/internal/types"
)

func TestFindSplitPointPreservesLastTwoRoundsWithAttachments(t *testing.T) {
	msgs := []types.Message{
		{Type: types.InitMessage, Content: "welcome"},
		{Type: types.DirectoryMessage, Content: "dir"},
		{Type: types.UserMessage, Content: "round 1"},
		{Type: types.AIMessage, Content: "answer 1"},
		{Type: types.ImageMessage, Content: ".coder/images/pasted.png", Data: []byte("png")},
		{Type: types.UserMessage, Content: "round 2"},
		{Type: types.AIMessage, Content: "answer 2"},
		{GroupID: "cmd_1", Type: types.ContextCmdMessage, Content: "/file doc.pdf"},
		{GroupID: "cmd_1", Type: types.ContextCmdResultMessage, Content: "added"},
		{GroupID: "cmd_1", Type: types.PDFMessage, Content: `{"filename":"doc.pdf"}`},
		{Type: types.UserMessage, Content: "round 3"},
		{Type: types.AIMessage, Content: "answer 3"},
	}

	startIdx, splitIdx, err := FindSplitPoint(msgs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if startIdx != 2 {
		t.Fatalf("expected startIdx 2, got %d", startIdx)
	}
	if splitIdx != 1 {
		t.Fatalf("expected splitIdx 1, got %d", splitIdx)
	}

	tail := msgs[startIdx+splitIdx+1:]
	if len(tail) != 8 || tail[0].Type != types.ImageMessage {
		t.Fatalf("expected tail to preserve pasted image and PDF across last 2 rounds, got %#v", tail)
	}
}

func TestFindSplitPointRejectsTwoOrFewerRounds(t *testing.T) {
	msgs := []types.Message{
		{Type: types.InitMessage, Content: "welcome"},
		{Type: types.ImageMessage, Content: ".coder/images/pasted.png", Data: []byte("png")},
		{Type: types.UserMessage, Content: "round 1"},
		{Type: types.AIMessage, Content: "answer 1"},
		{Type: types.UserMessage, Content: "round 2"},
		{Type: types.AIMessage, Content: "answer 2"},
	}

	if _, _, err := FindSplitPoint(msgs); err == nil {
		t.Fatal("expected error when conversation has only 2 rounds")
	}
}

func TestFindSplitPointAgentReadAndToolGroups(t *testing.T) {
	msgs := []types.Message{
		{Type: types.InitMessage, Content: "welcome"},
		{Type: types.CompactedSummaryMessage, Content: "prior summary"},
		{Type: types.UserMessage, Content: "round 1"},
		{Type: types.AIMessage, Content: "answer 1"},
		{GroupID: "read_1", Type: types.UserMessage, Content: "@ img.png"},
		{GroupID: "read_1", Type: types.ToolCallMessage, ToolCalls: []types.ToolCall{{ID: "c1", Name: "read"}}},
		{GroupID: "read_1", Type: types.ToolResultMessage, ToolCallID: "c1", Content: "ok"},
		{GroupID: "read_1", Type: types.ImageMessage, Content: "img.png", Data: []byte("png")},
		{Type: types.UserMessage, Content: "round 2"},
		{Type: types.AIMessage, Content: "checking"},
		{GroupID: "tc_1", Type: types.ToolCallMessage, ToolCalls: []types.ToolCall{{ID: "c2", Name: "read"}}},
		{GroupID: "tc_1", Type: types.ToolResultMessage, ToolCallID: "c2", Content: "ok"},
		{GroupID: "tc_1", Type: types.ImageMessage, Content: "tool.png", Data: []byte("png")},
		{Type: types.AIMessage, Content: "answer 2"},
		{Type: types.UserMessage, Content: "round 3"},
		{Type: types.AIMessage, Content: "answer 3"},
	}

	startIdx, splitIdx, err := FindSplitPoint(msgs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	span := msgs[startIdx : startIdx+splitIdx+1]
	if len(span) != 3 || span[0].Type != types.CompactedSummaryMessage || span[2].Type != types.AIMessage {
		t.Fatalf("unexpected span: %#v", span)
	}

	tail := msgs[startIdx+splitIdx+1:]
	if len(tail) != 12 || tail[0].GroupID != "read_1" {
		t.Fatalf("expected tail to start at read_1 attachment group, got %#v", tail)
	}
}
