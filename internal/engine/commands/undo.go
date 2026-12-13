package commands

import (
	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/types"
	"github.com/sokinpui/coder/pkg/itf"
	"strings"
)

func init() {
	registerCommand("undo", undoCmd, "undo last file changes", nil)
}

func ExecuteUndo() types.FileApplyResult {
	itfCfg := &itf.Config{Undo: true}
	app, err := itf.NewApp(itfCfg)
	if err != nil {
		msg := "Failed to initialize itf: " + err.Error()
		return types.FileApplyResult{Message: msg, Summary: msg, Success: false}
	}

	summary, err := app.Execute()
	if err != nil {
		msg := "Error undoing changes: " + err.Error()
		return types.FileApplyResult{Message: msg, Summary: msg, Success: false}
	}

	if summary.Message == "No undo" {
		return types.FileApplyResult{
			Message: summary.Message,
			Summary: "No changes to undo.",
			Success: true,
		}
	}

	var affectedFiles []string
	affectedFiles = append(affectedFiles, summary.Created...)
	affectedFiles = append(affectedFiles, summary.Modified...)
	for _, p := range summary.Renamed {
		parts := strings.Split(p, " -> ")
		if len(parts) == 2 {
			affectedFiles = append(affectedFiles, parts[1])
		}
	}

	return types.FileApplyResult{
		Created:       summary.Created,
		Modified:      summary.Modified,
		Renamed:       summary.Renamed,
		Deleted:       summary.Deleted,
		Failed:        summary.Failed,
		AffectedFiles: affectedFiles,
		Message:       summary.Message,
		Summary:       itf.FormatSummary(summary),
		Success:       true,
	}
}

func undoCmd(args string, s SessionController) (CommandOutput, bool) {
	return UndoChanges(s)
}

func UndoChanges(s SessionController) (CommandOutput, bool) {
	if !s.Capabilities().Has(engine.CapITF) {
		msg := "Unknown command: undo"
		return CommandOutput{
			Type:      types.MessagesUpdated,
			Payload:   msg,
			FileApply: &types.FileApplyResult{Message: msg, Summary: msg, Success: false},
		}, false
	}

	applier, ok := s.(engine.ChangeApplier)
	if !ok || !applier.HasAppliedChanges() {
		msg := "No changes have been applied in this session to undo."
		return CommandOutput{
			Type:      types.MessagesUpdated,
			Payload:   msg,
			FileApply: &types.FileApplyResult{Message: msg, Summary: msg, Success: false},
		}, false
	}

	res := ExecuteUndo()
	if !res.Success || res.Message == "No undo" {
		return CommandOutput{
			Type:            types.MessagesUpdated,
			Payload:         res.Summary,
			IsFileApplyUndo: true,
			FileApply:       &res,
		}, res.Success
	}

	ctxCtrl, hasCtx := s.(engine.ContextController)
	if !hasCtx {
		return CommandOutput{
			Type:            types.MessagesUpdated,
			Payload:         res.Summary,
			IsFileApplyUndo: true,
			FileApply:       &res,
		}, true
	}

	currentFiles := ctxCtrl.GetContextFiles()
	contextUpdated := false

	// If we undone a creation, the file is deleted
	if len(res.Deleted) > 0 {
		toRemove := make(map[string]struct{})
		for _, p := range res.Deleted {
			toRemove[p] = struct{}{}
		}
		currentFiles = filterPaths(currentFiles, toRemove)
		contextUpdated = true
	}

	// If we undone a deletion, the file is created (restored)
	if len(res.Created) > 0 {
		currentFiles = AppendUnique(currentFiles, res.Created)
		contextUpdated = true
	}

	// If we undone a rename
	if len(res.Renamed) > 0 {
		toRemove := make(map[string]struct{})
		var toAdd []string
		for _, entry := range res.Renamed {
			parts := strings.Split(entry, " -> ")
			if len(parts) == 2 {
				// In undo, "old -> new" means it was renamed from 'new' back to 'old'
				// But summary.Renamed is already relativized and formatted by itf as "orig -> back"
				toRemove[parts[0]] = struct{}{}
				toAdd = append(toAdd, parts[1])
			}
		}
		currentFiles = filterPaths(currentFiles, toRemove)
		currentFiles = AppendUnique(currentFiles, toAdd)
		contextUpdated = true
	}

	if contextUpdated {
		ctxCtrl.SetContextFiles(currentFiles)
		_ = ctxCtrl.LoadContext()
	}

	return CommandOutput{
		Type:            types.MessagesUpdated,
		Payload:         res.Summary,
		IsFileApplyUndo: true,
		FileApply:       &res,
	}, true
}
