package commands

import (
	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/types"
	"github.com/sokinpui/coder/pkg/itf"
	"strings"
)

func init() {
	registerCommand("itf", itfCmd, "apply code changes", nil)
}

type ItfResult struct {
	Created       []string
	Modified      []string
	Renamed       []string
	Deleted       []string
	Failed        []string
	Message       string
	Summary       string
	AffectedFiles []string
	Raw           map[string][]string
	Success       bool
}

func (r ItfResult) FileApplyResult() *types.FileApplyResult {
	return &types.FileApplyResult{
		Created:       append([]string(nil), r.Created...),
		Modified:      append([]string(nil), r.Modified...),
		Renamed:       append([]string(nil), r.Renamed...),
		Deleted:       append([]string(nil), r.Deleted...),
		Failed:        append([]string(nil), r.Failed...),
		AffectedFiles: append([]string(nil), r.AffectedFiles...),
		Message:       r.Message,
		Summary:       r.Summary,
		Success:       r.Success,
	}
}

// Use itf to apply file operations
func ExecuteItf(content string, args string) ItfResult {
	fields := SplitArgs(args)
	config := itf.Config{}

	for _, arg := range fields {
		if strings.HasPrefix(arg, ".") {
			config.Extensions = append(config.Extensions, arg)
			continue
		}
		config.Files = append(config.Files, arg)
	}

	results, err := itf.Apply(content, config)
	if err != nil {
		msg := "Error applying changes: " + err.Error()
		return ItfResult{Message: msg, Summary: msg, Success: false}
	}

	var affectedFiles []string
	affectedFiles = append(affectedFiles, results["Created"]...)
	affectedFiles = append(affectedFiles, results["Modified"]...)

	for _, p := range results["Renamed"] {
		parts := strings.Split(p, " -> ")
		if len(parts) == 2 {
			affectedFiles = append(affectedFiles, parts[1])
		}
	}

	summary := itf.FormatResult(results)
	if summary == "" {
		summary = "No changes applied."
	}

	var msg string
	if m := results["Message"]; len(m) > 0 {
		msg = m[0]
	}

	// Remove duplicates
	seen := make(map[string]struct{})
	uniqueFiles := []string{}
	for _, f := range affectedFiles {
		if _, ok := seen[f]; !ok {
			seen[f] = struct{}{}
			uniqueFiles = append(uniqueFiles, f)
		}
	}

	return ItfResult{
		Created:       results["Created"],
		Modified:      results["Modified"],
		Renamed:       results["Renamed"],
		Deleted:       results["Deleted"],
		Failed:        results["Failed"],
		Message:       msg,
		Summary:       summary,
		AffectedFiles: uniqueFiles,
		Raw:           results,
		Success:       true,
	}
}

func itfCmd(args string, s SessionController) (CommandOutput, bool) {
	if !s.Capabilities().Has(engine.CapITF) {
		return CommandOutput{Type: types.MessagesUpdated, Payload: "Unknown command: itf"}, false
	}

	messages := s.GetMessages()
	var lastAIResponse string
	found := false
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Type == types.AIMessage {
			lastAIResponse = messages[i].Content
			found = true
			break
		}
	}

	if !found {
		msg := "No AI response found to pipe to itf."
		return CommandOutput{
			Type:      types.MessagesUpdated,
			Payload:   msg,
			FileApply: &types.FileApplyResult{Message: msg, Summary: msg, Success: false},
		}, false
	}

	return ApplyItf(s, lastAIResponse, args)
}

func ApplyItf(s SessionController, content string, args string) (CommandOutput, bool) {
	res := ExecuteItf(content, args)
	if applier, ok := s.(engine.ChangeApplier); ok {
		applier.SetLastModifiedFiles(res.AffectedFiles)
		if len(res.Raw["Created"]) > 0 ||
			len(res.Raw["Modified"]) > 0 ||
			len(res.Raw["Renamed"]) > 0 ||
			len(res.Raw["Deleted"]) > 0 {
			applier.SetHasAppliedChanges(true)
		}
	}

	ctxCtrl, ok := s.(engine.ContextController)
	if !ok {
		return CommandOutput{
			Type:        types.MessagesUpdated,
			Payload:     res.Summary,
			IsFileApply: true,
			FileApply:   res.FileApplyResult(),
		}, res.Success
	}

	currentFiles := ctxCtrl.GetContextFiles()
	contextUpdated := false

	// Handle Created files
	if created := res.Raw["Created"]; len(created) > 0 {
		currentFiles = AppendUnique(currentFiles, created)
		contextUpdated = true
	}

	// Handle Deleted files
	if deleted := res.Raw["Deleted"]; len(deleted) > 0 {
		toRemove := make(map[string]struct{})
		for _, p := range deleted {
			toRemove[p] = struct{}{}
		}
		currentFiles = filterPaths(currentFiles, toRemove)
		contextUpdated = true
	}

	// Handle Renamed files
	if renamed := res.Raw["Renamed"]; len(renamed) > 0 {
		toRemove := make(map[string]struct{})
		var toAdd []string
		for _, entry := range renamed {
			parts := strings.Split(entry, " -> ")
			if len(parts) == 2 {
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
		Type:        types.MessagesUpdated,
		Payload:     res.Summary,
		IsFileApply: true,
		FileApply:   res.FileApplyResult(),
	}, res.Success
}
