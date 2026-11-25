package commands

import (
	"strings"

	"github.com/sokinpui/coder/internal/types"
)

func init() {
	registerCommand("shell", shellCmd, "run interactive terminal command or open subshell", PathArgumentCompleter)
	registerCommand("!", bangCmd, "run terminal command (alias for /shell <cmd>)", PathArgumentCompleter)
}

func shellCmd(args string, s SessionController) (CommandOutput, bool) {
	trimmed := strings.TrimSpace(args)
	return CommandOutput{
		Type:    types.ShellExecutionStarted,
		Payload: trimmed,
		IsShell: true,
	}, true
}

func bangCmd(args string, s SessionController) (CommandOutput, bool) {
	trimmed := strings.TrimSpace(args)
	if trimmed == "" {
		return CommandOutput{
			Type:    types.MessagesUpdated,
			Payload: "Usage: !<command>",
		}, false
	}
	return shellCmd(trimmed, s)
}
