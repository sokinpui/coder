package coder

import (
	"fmt"
	"github.com/sokinpui/coder/internal/engine/commands"
	"github.com/sokinpui/coder/internal/types"
	"strings"
	"time"
)

func (s *Session) HandleInput(input string) types.Event {
	return s.processInput(input, false)
}

func (s *Session) HandleShortcut(input string) types.Event {
	return s.processInput(input, true)
}

func (s *Session) processInput(input string, silent bool) types.Event {
	if strings.TrimSpace(input) == "" {
		return types.Event{Type: types.NoOp}
	}

	if !commands.IsCommand(input) {
		// Prompts are never silent
		// This is a new user prompt.
		s.messages = append(s.messages, types.Message{ID: types.NewMessageID(), Type: types.UserMessage, Content: input})
		return s.StartGeneration()
	}

	cmdOutput, _, cmdSuccess := commands.ProcessCommand(input, s)
	// ProcessCommand returns isCmd=true for any string with '/', so we don't need to check it.

	switch cmdOutput.Type {
	case types.NewSessionStarted, types.Quit:
		return types.Event{Type: cmdOutput.Type, Mode: cmdOutput.Mode}
	case types.ShellExecutionStarted:
		shellGroupID := fmt.Sprintf("shell_%d", time.Now().UnixNano())
		if !silent {
			s.messages = append(s.messages, types.Message{ID: types.NewMessageID(), GroupID: shellGroupID, Type: types.ShellCmdMessage, Content: input})
		}
		return types.Event{Type: types.ShellExecutionStarted, Data: cmdOutput.Payload}
	case types.NoOp:
		return types.Event{Type: types.NoOp}
	}

	s.Runtime.Config = s.config.Coder.ModelConfig()
	cmdGroupID := fmt.Sprintf("cmd_%d", time.Now().UnixNano())
	if !silent {
		msgType := types.CommandMessage
		if cmdOutput.IsFileApply {
			msgType = types.FileApplyCmdMessage
		} else if cmdOutput.IsFileApplyUndo {
			msgType = types.FileApplyUndoCmdMessage
		} else if cmdSuccess && cmdOutput.IsContext {
			msgType = types.ContextCmdMessage
		} else if cmdOutput.IsShell {
			msgType = types.ShellCmdMessage
		}
		s.messages = append(s.messages, types.Message{ID: types.NewMessageID(), GroupID: cmdGroupID, Type: msgType, Content: input})
	}

	if cmdSuccess {
		msgType := types.CommandResultMessage
		if cmdOutput.IsFileApply {
			msgType = types.FileApplyCmdResultMessage
		} else if cmdOutput.IsFileApplyUndo {
			msgType = types.FileApplyUndoCmdResultMessage
		} else if cmdOutput.IsShell {
			msgType = types.ShellCmdResultMessage
		} else if cmdOutput.IsContext {
			msgType = types.ContextCmdResultMessage
		}
		s.messages = append(s.messages, types.Message{ID: types.NewMessageID(), GroupID: cmdGroupID, Type: msgType, Content: cmdOutput.Payload})
	} else {
		msgType := types.CommandErrorResultMessage
		if cmdOutput.IsFileApply {
			msgType = types.FileApplyCmdErrorMessage
		} else if cmdOutput.IsFileApplyUndo {
			msgType = types.FileApplyUndoCmdErrorMessage
		}
		s.messages = append(s.messages, types.Message{ID: types.NewMessageID(), GroupID: cmdGroupID, Type: msgType, Content: cmdOutput.Payload})
	}
	if len(cmdOutput.Messages) > 0 {
		for _, extraMsg := range cmdOutput.Messages {
			extraMsg.GroupID = cmdGroupID
			types.EnsureMessageID(&extraMsg)
			s.messages = append(s.messages, extraMsg)
		}
	}
	return types.Event{Type: types.MessagesUpdated}
}
