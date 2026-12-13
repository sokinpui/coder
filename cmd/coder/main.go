package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sokinpui/coder/internal/config"
	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/engine/factory"
	"github.com/sokinpui/coder/internal/project"
	"github.com/sokinpui/coder/internal/rpc"
	"github.com/sokinpui/coder/internal/templates"
	"github.com/sokinpui/coder/internal/ui"
	"github.com/sokinpui/coder/pkg/version"

	"github.com/spf13/cobra"
)

var (
	initialPrompt     string
	customInstruction string
	runModel          string
	runProtocol       string
	agentMode         bool
	coderMode         bool
	configFlag        bool
	globalConfig      bool
	completionShell   string
	rpcMode           bool
	workDir           string
)

func main() {
	rootCmd := &cobra.Command{
		Use:     "coder [flags] [files... or prompt]",
		Short:   "Coder is a terminal AI coding agent and code editor",
		Long:    "Coder is a TUI-based AI code editor and autonomous terminal coding agent.",
		Version: version.Get(),
		Example: `  coder main.go
  coder -p "refactor this" main.go
  coder --agent "Fix the failing test in pkg/itf"
  coder -a -m gpt-4o
  coder --config -g`,
		Args: cobra.ArbitraryArgs,
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			return nil, cobra.ShellCompDirectiveDefault
		},
		Run: func(cmd *cobra.Command, args []string) {
			runCLI(cmd, args)
		},
	}

	rootCmd.Flags().StringVarP(&initialPrompt, "prompt", "p", "", "Prompt to start session with")
	rootCmd.Flags().StringVarP(&customInstruction, "instruction", "i", "", "Custom system instruction to replace the default one")
	rootCmd.Flags().StringVarP(&runModel, "model", "m", "", "Model to use for generation")
	rootCmd.Flags().StringVarP(&runProtocol, "protocol", "P", "chat", "Protocol to use: chat or responses")
	rootCmd.Flags().BoolVarP(&agentMode, "agent", "a", false, "Start Coder in agent mode (autonomous AI tool-calling agent)")
	rootCmd.Flags().BoolVar(&coderMode, "coder", false, "Start Coder in coder mode (default)")
	rootCmd.Flags().BoolVar(&configFlag, "config", false, "Edit configuration file")
	rootCmd.Flags().BoolVarP(&globalConfig, "global", "g", false, "Use with --config to edit global configuration")
	rootCmd.Flags().StringVar(&completionShell, "completion", "", "Generate autocompletion script (bash, zsh, fish, powershell)")
	rootCmd.Flags().BoolVar(&rpcMode, "rpc", false, "Start Coder in JSON-RPC 2.0 mode over stdio")
	rootCmd.Flags().StringVarP(&workDir, "dir", "C", "", "Working directory to run Coder in")

	_ = rootCmd.RegisterFlagCompletionFunc("completion", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return []string{"bash", "zsh", "fish", "powershell"}, cobra.ShellCompDirectiveNoFileComp
	})
	_ = rootCmd.RegisterFlagCompletionFunc("protocol", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return []string{"chat", "responses"}, cobra.ShellCompDirectiveNoFileComp
	})

	rootCmd.CompletionOptions.DisableDefaultCmd = true

	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func runCLI(cmd *cobra.Command, args []string) {
	if completionShell != "" {
		generateCompletion(cmd, completionShell)
		return
	}
	if workDir != "" {
		if err := os.Chdir(workDir); err != nil {
			fmt.Fprintf(os.Stderr, "Error changing directory to %s: %v\n", workDir, err)
			os.Exit(1)
		}
	}

	templates.EnsureBuiltinTemplates()

	if configFlag {
		editConfig()
		return
	}

	mode := engine.ModeCoder
	if agentMode {
		mode = engine.ModeAgent
	}

	if rpcMode {
		protocolOverride := ""
		if cmd.Flags().Changed("protocol") {
			protocolOverride = runProtocol
		}
		if err := rpc.ServeStdio(rpc.Options{
			DefaultMode:      mode,
			ModelOverride:    runModel,
			ProtocolOverride: protocolOverride,
			Instruction:      customInstruction,
		}); err != nil {
			fmt.Fprintf(os.Stderr, "Error running RPC server: %v\n", err)
			os.Exit(1)
		}
		return
	}

	prompt := initialPrompt
	if mode == engine.ModeAgent {
		if len(args) > 0 {
			posPrompt := strings.Join(args, " ")
			if prompt != "" {
				prompt = prompt + "\n" + posPrompt
			} else {
				prompt = posPrompt
			}
		}
	}

	var files []string
	if mode == engine.ModeCoder {
		files = collectFiles(args)
	}
	startApp(cmd, mode, prompt, files, customInstruction)
}

func generateCompletion(cmd *cobra.Command, shell string) {
	var err error
	switch shell {
	case "bash":
		err = cmd.Root().GenBashCompletion(os.Stdout)
	case "zsh":
		err = cmd.Root().GenZshCompletion(os.Stdout)
	case "fish":
		err = cmd.Root().GenFishCompletion(os.Stdout, true)
	case "powershell":
		err = cmd.Root().GenPowerShellCompletionWithDesc(os.Stdout)
	default:
		fmt.Fprintf(os.Stderr, "Unsupported shell: %s\n", shell)
		os.Exit(1)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "Error generating completion: %v\n", err)
		os.Exit(1)
	}
}

func editConfig() {
	configPath, err := getConfigPath()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	if err := ensureConfigFile(configPath); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	runEditor(configPath)
}

func getConfigPath() (string, error) {
	if globalConfig {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("could not determine home directory: %w", err)
		}
		return filepath.Join(home, ".config", "coder", "config.yaml"), nil
	}

	repoRoot, err := project.FindRepoRoot()
	if err != nil {
		return "", fmt.Errorf("local config can only be edited from within a git repository. Use --global to edit the global config")
	}
	return filepath.Join(repoRoot, ".coder", "config.yaml"), nil
}

func ensureConfigFile(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("failed to create config directory: %w", err)
	}

	_, err := os.Stat(path)
	if err == nil {
		return nil
	}

	if !os.IsNotExist(err) {
		return fmt.Errorf("failed to stat config file: %w", err)
	}

	content, err := config.DefaultTemplate()
	if err != nil {
		return fmt.Errorf("failed to generate template: %w", err)
	}

	return os.WriteFile(path, content, 0644)
}

func runEditor(path string) {
	editor := os.Getenv("EDITOR")
	if editor == "" {
		editor = "vim"
	}

	cmd := exec.Command(editor, path)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: Failed to run editor: %v\n", err)
		os.Exit(1)
	}
}

func startApp(cmd *cobra.Command, mode string, prompt string, contextFiles []string, instruction string) {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading configuration: %v\n", err)
		os.Exit(1)
	}
	if cmd.Flags().Changed("protocol") && runProtocol != "" {
		cfg.Server.Protocol = runProtocol
	}
	if runModel != "" {
		cfg.Coder.ModelCode = runModel
		cfg.Agent.ModelCode = runModel
	}

	sess, err := factory.NewSession(cfg, mode, instruction, contextFiles)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error creating session: %v\n", err)
		os.Exit(1)
	}
	_ = ui.Start(sess, prompt)
}

func collectFiles(args []string) []string {
	var files []string

	// Expand globs for positional arguments
	for _, arg := range args {
		if strings.EqualFold(filepath.Ext(arg), ".pdf") {
			fmt.Fprintf(os.Stderr, "Notice: %s is a PDF document. To add PDFs, use /file or @ inside the session.\n", arg)
			continue
		}
		matches, err := filepath.Glob(arg)
		if err != nil || len(matches) == 0 {
			// If not a glob or no matches, treat as a literal path
			files = append(files, arg)
			continue
		}
		files = append(files, matches...)
	}

	// Handle piped input if it looks like a file list
	if piped := readPipedInput(); piped != "" && isFileList(piped) {
		lines := strings.SplitSeq(strings.TrimSpace(piped), "\n")
		for line := range lines {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.EqualFold(filepath.Ext(trimmed), ".pdf") {
				continue
			}
			// Avoid duplicates if already added via positional args
			if slices.Contains(files, trimmed) {
				continue
			}
			files = append(files, trimmed)
		}
	}
	return files
}

func readPipedInput() string {
	stat, err := os.Stdin.Stat()
	if err != nil {
		return ""
	}

	if (stat.Mode() & os.ModeCharDevice) != 0 {
		return ""
	}

	bytes, err := io.ReadAll(os.Stdin)
	if err != nil {
		return ""
	}

	return string(bytes)
}

func isFileList(input string) bool {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return false
	}
	lines := strings.SplitSeq(trimmed, "\n")
	for line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if _, err := os.Stat(line); err != nil {
			return false
		}
	}
	return true
}
