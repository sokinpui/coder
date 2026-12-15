package commands

import (
	"fmt"
	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/engine/source"
	"github.com/sokinpui/coder/internal/types"
)

func init() {
	registerCommand("exclude", excludeCmd, "exclude path from context", excludeArgumentCompleter)
}

func excludeArgumentCompleter(s SessionController, prefix string) []string {
	if s == nil {
		return nil
	}
	ctxCtrl, ok := s.(engine.ContextController)
	if !ok {
		return nil
	}
	return source.ContextSuggestions(ctxCtrl.GetContextFiles())
}

func PreviewExclude(args string, s SessionController) (ContextPreview, bool) {
	if s == nil || !s.Capabilities().Has(engine.CapContextFiles) {
		return ContextPreview{}, false
	}

	ctxCtrl, ok := s.(engine.ContextController)
	if !ok {
		return ContextPreview{}, false
	}

	paths := SplitArgs(args)
	if len(paths) == 0 {
		return ContextPreview{}, false
	}

	currentFiles := ctxCtrl.GetContextFiles()
	newFiles, removedFiles := source.Exclude(currentFiles, paths)
	return ContextPreview{
		Action:       ContextActionExclude,
		Files:        removedFiles,
		CurrentCount: len(currentFiles),
		AfterCount:   len(newFiles),
	}, len(removedFiles) > 0
}

func excludeCmd(args string, s SessionController) (CommandOutput, bool) {
	if !s.Capabilities().Has(engine.CapContextFiles) {
		return CommandOutput{Type: types.MessagesUpdated, Payload: "Unknown command: exclude"}, false
	}

	paths := SplitArgs(args)

	if len(paths) == 0 {
		return CommandOutput{Type: types.MessagesUpdated, Payload: "Usage: /exclude <paths...>"}, false
	}

	ctxCtrl, ok := s.(engine.ContextController)
	if !ok {
		return CommandOutput{Type: types.MessagesUpdated, Payload: "Context management not supported in this session"}, false
	}

	newFiles, removedFiles := source.Exclude(ctxCtrl.GetContextFiles(), paths)
	removedCount := len(removedFiles)
	source.EvictCache(removedFiles)

	ctxCtrl.SetContextFiles(newFiles)

	if err := ctxCtrl.LoadContext(); err != nil {
		return CommandOutput{Type: types.MessagesUpdated, Payload: fmt.Sprintf("Project source updated, but failed to reload context: %v", err)}, false
	}

	fileWord := "files"
	if removedCount == 1 {
		fileWord = "file"
	}
	return CommandOutput{Type: types.MessagesUpdated, Payload: fmt.Sprintf("Successfully excluded %s, %d %s removed.", args, removedCount, fileWord), IsContext: true}, true
}
