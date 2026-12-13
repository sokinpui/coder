package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"

	"github.com/sokinpui/coder/internal/config"
	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/engine/agent/skills"
	_ "github.com/sokinpui/coder/internal/engine/factory"
	"github.com/sokinpui/coder/internal/engine/generation"
	"github.com/sokinpui/coder/internal/engine/source"
	"github.com/sokinpui/coder/internal/project"
	"github.com/sokinpui/coder/internal/templates"
	"github.com/sokinpui/coder/pkg/pti"
	"github.com/sokinpui/coder/pkg/version"
)

type activeTurn struct {
	cancel context.CancelFunc
	done   chan struct{}
}

type Server struct {
	opts      Options
	transport *Transport

	mu          sync.RWMutex
	cfg         *config.Config
	initialized bool
	sessions    map[string]engine.EngineSession
	activeRuns  map[string]*activeTurn
	activeBtw   map[string]context.CancelFunc
}

func ServeStdio(opts Options) error {
	rpcOut := os.Stdout
	os.Stdout = os.Stderr

	templates.EnsureBuiltinTemplates()

	cfg, err := loadConfigWithOverrides(opts)
	if err != nil {
		return err
	}

	srv := NewServer(os.Stdin, rpcOut, cfg, opts)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)

	serveErr := srv.Serve(ctx)
	stop()
	srv.Shutdown()
	if errors.Is(serveErr, context.Canceled) {
		return nil
	}
	return serveErr
}

func NewServer(r io.Reader, w io.Writer, cfg *config.Config, opts Options) *Server {
	return &Server{
		opts:       opts,
		transport:  NewTransport(r, w),
		cfg:        cfg,
		sessions:   make(map[string]engine.EngineSession),
		activeRuns: make(map[string]*activeTurn),
		activeBtw:  make(map[string]context.CancelFunc),
	}
}

func (s *Server) Serve(ctx context.Context) error {
	return s.transport.Serve(ctx, s.handleRequest)
}

func (s *Server) Shutdown() {
	s.mu.Lock()
	turns := make([]*activeTurn, 0, len(s.activeRuns))
	for _, t := range s.activeRuns {
		turns = append(turns, t)
	}
	btwCancels := make([]context.CancelFunc, 0, len(s.activeBtw))
	for k, c := range s.activeBtw {
		btwCancels = append(btwCancels, c)
		delete(s.activeBtw, k)
	}
	sessions := make([]engine.EngineSession, 0, len(s.sessions))
	for _, sess := range s.sessions {
		sessions = append(sessions, sess)
	}
	s.mu.Unlock()

	for _, c := range btwCancels {
		c()
	}
	for _, t := range turns {
		t.cancel()
	}
	for _, sess := range sessions {
		if sess.IsStreaming() {
			sess.Cancel()
		}
	}
	for _, t := range turns {
		<-t.done
	}
	for _, sess := range sessions {
		_ = sess.SaveConversation()
	}
	_ = pti.ClosePool()
}

func loadConfigWithOverrides(opts Options) (*config.Config, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	applyConfigOverrides(cfg, opts)
	return cfg, nil
}

func applyConfigOverrides(cfg *config.Config, opts Options) {
	if cfg == nil {
		return
	}
	if opts.ProtocolOverride != "" {
		cfg.Server.Protocol = opts.ProtocolOverride
	}
	if opts.ModelOverride != "" {
		cfg.Coder.ModelCode = opts.ModelOverride
		cfg.Agent.ModelCode = opts.ModelOverride
	}
}

func (s *Server) handleRequest(ctx context.Context, req Request) (any, *RPCError) {
	switch req.Method {
	case "initialize":
		return s.handleInitialize(req.Params)
	case "models.list":
		return s.handleModelsList(ctx)
	case "config.get":
		return s.handleConfigGet()
	case "config.reload":
		return s.handleConfigReload()
	case "skills.list":
		return SkillsListResult{Skills: skills.Discover()}, nil
	case "templates.list":
		return TemplatesListResult{Templates: templates.Discover()}, nil
	case "files.scan":
		return s.handleFilesScan(req.Params)

	case "session.new":
		return s.handleSessionNew(req.Params)
	case "session.list":
		return s.handleSessionList(req.Params)
	case "session.load":
		return s.handleSessionLoad(req.Params)
	case "session.get":
		return s.handleSessionGet(req.Params)
	case "session.close":
		return s.handleSessionClose(req.Params)
	case "session.rename":
		return s.handleSessionRename(req.Params)
	case "session.setModel":
		return s.handleSessionSetModel(req.Params)
	case "session.setReasoning":
		return s.handleSessionSetReasoning(req.Params)
	case "session.deleteMessages":
		return s.handleSessionDeleteMessages(req.Params)
	case "session.editMessage":
		return s.handleSessionEditMessage(req.Params)
	case "session.branch":
		return s.handleSessionBranch(req.Params)
	case "session.compact":
		return s.handleSessionCompact(ctx, req.Params)
	case "session.submit":
		return s.handleSessionSubmit(ctx, req.Params)
	case "session.regenerate":
		return s.handleSessionRegenerate(ctx, req.Params)
	case "session.cancel":
		return s.handleSessionCancel(req.Params)

	case "context.list":
		return s.handleContextList(req.Params)
	case "context.add":
		return s.handleContextAdd(req.Params)
	case "context.exclude":
		return s.handleContextExclude(req.Params)
	case "context.clear":
		return s.handleContextClear(req.Params)

	case "itf.apply":
		return s.handleITFApply(req.Params)
	case "itf.undo":
		return s.handleITFUndo(req.Params)

	case "agent.readFiles":
		return s.handleAgentReadFiles(req.Params)

	case "btw.ask":
		return s.handleBtwAsk(ctx, req.Params)
	case "btw.cancel":
		return s.handleBtwCancel(req.Params)

	case "command.execute":
		return s.handleCommandExecute(req.Params)

	default:
		return nil, &RPCError{
			Code:    ErrMethodNotFound,
			Message: fmt.Sprintf("method not found: %s", req.Method),
		}
	}
}

func (s *Server) handleInitialize(raw json.RawMessage) (any, *RPCError) {
	var params InitializeParams
	if err := decodeOptionalParams(raw, &params); err != nil {
		return nil, err
	}

	s.mu.Lock()
	if strings.TrimSpace(params.Cwd) != "" && len(s.sessions) == 0 && !s.initialized {
		if err := os.Chdir(params.Cwd); err != nil {
			s.mu.Unlock()
			return nil, &RPCError{Code: ErrInvalidParams, Message: fmt.Sprintf("invalid cwd: %v", err)}
		}
		project.ResetRoot()
		if reloaded, err := loadConfigWithOverrides(s.opts); err == nil {
			s.cfg = reloaded
		}
	}
	if s.cfg == nil {
		if loaded, err := loadConfigWithOverrides(s.opts); err == nil {
			s.cfg = loaded
		}
	}
	s.initialized = true
	cfgCopy := s.cloneConfigLocked()
	s.mu.Unlock()

	cwd, _ := os.Getwd()
	repoRoot := project.Root()
	return InitializeResult{
		ServerVersion: version.Get(),
		Cwd:           cwd,
		RepoRoot:      repoRoot,
		IsGitRepo:     project.IsGitRepo(),
		Modes:         []string{engine.ModeCoder, engine.ModeAgent},
		Config:        sanitizeConfig(cfgCopy),
	}, nil
}

func (s *Server) handleModelsList(ctx context.Context) (any, *RPCError) {
	s.mu.RLock()
	cfg := s.cloneConfigLocked()
	s.mu.RUnlock()

	gen, err := generation.New(cfg)
	if err != nil {
		return nil, &RPCError{Code: ErrInternal, Message: err.Error()}
	}
	models, err := gen.ListModels(ctx)
	if err != nil {
		return nil, &RPCError{Code: ErrInternal, Message: err.Error()}
	}

	s.mu.Lock()
	if s.cfg != nil {
		s.cfg.AvailableModels = append([]string(nil), models...)
	}
	for _, sess := range s.sessions {
		if sessCfg := sess.GetConfig(); sessCfg != nil {
			sessCfg.AvailableModels = append([]string(nil), models...)
		}
	}
	s.mu.Unlock()

	return ModelsListResult{Models: models}, nil
}

func (s *Server) handleConfigGet() (any, *RPCError) {
	s.mu.RLock()
	cfg := s.cloneConfigLocked()
	s.mu.RUnlock()
	return sanitizeConfig(cfg), nil
}

func (s *Server) handleConfigReload() (any, *RPCError) {
	reloaded, err := loadConfigWithOverrides(s.opts)
	if err != nil {
		return nil, &RPCError{Code: ErrInternal, Message: err.Error()}
	}

	s.mu.Lock()
	if s.cfg != nil && len(s.cfg.AvailableModels) > 0 {
		reloaded.AvailableModels = append([]string(nil), s.cfg.AvailableModels...)
	}
	s.cfg = reloaded
	sessions := make([]engine.EngineSession, 0, len(s.sessions))
	for _, sess := range s.sessions {
		sessions = append(sessions, sess)
	}
	s.mu.Unlock()

	for _, sess := range sessions {
		_ = sess.ReloadConfig()
		if s.opts.ProtocolOverride != "" {
			if sessCfg := sess.GetConfig(); sessCfg != nil {
				sessCfg.Server.Protocol = s.opts.ProtocolOverride
			}
		}
	}

	return sanitizeConfig(reloaded), nil
}

func (s *Server) handleFilesScan(raw json.RawMessage) (any, *RPCError) {
	var params FilesScanParams
	if err := decodeOptionalParams(raw, &params); err != nil {
		return nil, err
	}

	exclusions := params.Exclusions
	if exclusions == nil {
		s.mu.RLock()
		if s.cfg != nil {
			exclusions = append([]string(nil), s.cfg.Coder.Context.Exclusions...)
		}
		s.mu.RUnlock()
	}

	return FilesScanResult{Paths: source.ScanProjectFiles(exclusions)}, nil
}

func (s *Server) cloneConfigLocked() *config.Config {
	if s.cfg == nil {
		return nil
	}
	cp := *s.cfg
	cp.Coder.Context.Files = append([]string(nil), s.cfg.Coder.Context.Files...)
	cp.Coder.Context.Dirs = append([]string(nil), s.cfg.Coder.Context.Dirs...)
	cp.Coder.Context.Exclusions = append([]string(nil), s.cfg.Coder.Context.Exclusions...)
	cp.AvailableModels = append([]string(nil), s.cfg.AvailableModels...)
	return &cp
}

func (s *Server) getSession(id string) (engine.EngineSession, *RPCError) {
	if strings.TrimSpace(id) == "" {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "sessionId is required"}
	}
	s.mu.RLock()
	sess, ok := s.sessions[id]
	s.mu.RUnlock()
	if !ok {
		return nil, &RPCError{Code: ErrInvalidParams, Message: fmt.Sprintf("session not found: %s", id)}
	}
	return sess, nil
}

func decodeParams(raw json.RawMessage, dst any) *RPCError {
	if len(raw) == 0 {
		return &RPCError{Code: ErrInvalidParams, Message: "params are required"}
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return &RPCError{Code: ErrInvalidParams, Message: fmt.Sprintf("invalid params: %v", err)}
	}
	return nil
}

func decodeOptionalParams(raw json.RawMessage, dst any) *RPCError {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return &RPCError{Code: ErrInvalidParams, Message: fmt.Sprintf("invalid params: %v", err)}
	}
	return nil
}
