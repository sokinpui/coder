package ui

import (
	"fmt"
	"github.com/sokinpui/coder/internal/engine/source"
	"github.com/sokinpui/coder/pkg/sf"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
)

const statusBarMessageDuration = 1 * time.Second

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
