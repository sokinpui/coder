package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/sokinpui/coder/internal/clipboard"
	"github.com/sokinpui/coder/internal/config"
	"github.com/sokinpui/coder/internal/engine/source"
)

type PasteResultMsg struct {
	IsImage bool
	Content string
	Data    []byte
	Err     error
}

func HandlePasteCmd(cfg *config.Config, kittyImage bool, viewportWidth int) tea.Cmd {
	return func() tea.Msg {
		if cfg != nil && cfg.Clipboard.PasteCmd != "" {
			data, contentType, err := clipboard.PasteCustom(cfg.Clipboard.PasteCmd)
			if err != nil {
				return PasteResultMsg{Err: err}
			}

			if !strings.HasPrefix(contentType, "image/") {
				return PasteResultMsg{IsImage: false, Content: string(data)}
			}

			ext := ".png"
			switch contentType {
			case "image/jpeg":
				ext = ".jpg"
			case "image/webp":
				ext = ".webp"
			}

			relPath, err := source.SaveImageToRepo(data, ext)
			if err != nil {
				return PasteResultMsg{Err: err}
			}
			if kittyImage {
				PreprocessKittyImage(data, relPath, viewportWidth)
			}
			return PasteResultMsg{IsImage: true, Content: relPath, Data: data}
		}

		if data, _, err := clipboard.GetImageFromClipboard(); err == nil {
			if relPath, err := source.SaveImageToRepo(data, ".png"); err == nil {
				if kittyImage {
					PreprocessKittyImage(data, relPath, viewportWidth)
				}
				return PasteResultMsg{IsImage: true, Content: relPath, Data: data}
			}
		}

		content, err := clipboard.PasteText()
		if err != nil {
			return PasteResultMsg{Err: fmt.Errorf("failed to read clipboard: %w", err)}
		}
		return PasteResultMsg{IsImage: false, Content: content}
	}
}
