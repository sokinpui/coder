package commands

import (
	"github.com/sokinpui/coder/internal/engine"
)

type CommandOutput = engine.CommandOutput

type SessionController interface {
	engine.EngineSession
}

type commandFunc func(args string, s SessionController) (CommandOutput, bool)

type argumentCompleter func(s SessionController, prefix string) []string

const (
	ContextActionAdd     = "add"
	ContextActionExclude = "exclude"
)

type ContextPreview struct {
	Action           string
	Files            []string
	PDFs             []string
	Images           []string
	AlreadyInContext int
	InvalidPaths     []string
	CurrentCount     int
	AfterCount       int
}

func (p ContextPreview) HasChanges() bool {
	return len(p.Files) > 0 || len(p.PDFs) > 0 || len(p.Images) > 0
}
