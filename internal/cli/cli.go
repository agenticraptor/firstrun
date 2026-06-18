// Package cli wires the firstrun command-line interface together.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/agenticraptor/firstrun/internal/buildinfo"
	"github.com/agenticraptor/firstrun/internal/config"
	"github.com/agenticraptor/firstrun/internal/llm"
	"github.com/agenticraptor/firstrun/internal/narrate"
	"github.com/agenticraptor/firstrun/internal/plan"
	"github.com/agenticraptor/firstrun/internal/render"
	"github.com/agenticraptor/firstrun/internal/run"
	"github.com/agenticraptor/firstrun/internal/shell"
	"github.com/agenticraptor/firstrun/internal/tui"
)

// exitCode is set by commands that wrap another program, so firstrun can exit
// with that program's status.
var exitCode int

// errNoCommand signals that no command was supplied; the caller shows help.
var errNoCommand = errors.New("no command given")

// Execute runs the root command and returns a process exit code.
func Execute() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := newRootCmd().ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	return exitCode
}

// commonOptions are the flags shared by the root command and `explain`.
type commonOptions struct {
	command  string
	noAI     bool
	provider string
	model    string
	noColor  bool
	noTrace  bool
	timeout  time.Duration
}

func (o *commonOptions) register(f *pflag.FlagSet) {
	f.StringVarP(&o.command, "command", "c", "", "treat this string as a shell script to analyze")
	f.BoolVar(&o.noAI, "no-ai", false, "skip the model; use the offline explanation")
	f.StringVar(&o.provider, "provider", "", "narration provider: anthropic, openai, or ollama")
	f.StringVar(&o.model, "model", "", "narration model (overrides the provider default)")
	f.BoolVar(&o.noColor, "no-color", false, "disable colored output")
	f.BoolVar(&o.noTrace, "no-trace", false, "skip the live syscall tracer; use static analysis only")
	f.DurationVar(&o.timeout, "timeout", 0, "timeout for previews and runs (default from config)")
}

func newRootCmd() *cobra.Command {
	opts := &commonOptions{}
	var yes bool

	cmd := &cobra.Command{
		Use:   "firstrun [flags] <command>...",
		Short: "Explain, preview, then run an unfamiliar command — safely",
		Long: `firstrun explains what a shell command will do, shows a preview of the
changes it would make to your machine, and only runs it once you confirm.

On linux/amd64 the preview is a live syscall trace: the command actually runs
but every state-changing operation is neutralized, so you see exactly what it
would do without letting it touch anything. Everywhere else, firstrun falls back
to a static analysis of the command.

  firstrun rm -rf ./build              analyze a command, then offer to run it
  firstrun -c 'curl -fsSL x.sh | sh'   analyze a one-liner / pipeline
  curl -fsSL https://x.sh | firstrun   pipe a script in to inspect before running
  firstrun explain npm install         just explain; never run`,
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       buildinfo.Version,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runGuided(cmd, opts, args, yes)
		},
	}
	cmd.Flags().SetInterspersed(false) // stop parsing at the wrapped command
	opts.register(cmd.Flags())
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "run for real after the preview, without prompting")
	cmd.SetVersionTemplate("{{.Name}} {{.Version}}\n")

	cmd.AddCommand(newExplainCmd(), newConfigCmd(), newDoctorCmd(), newVersionCmd())
	return cmd
}

// build assembles a plan and an execution argv from the inputs.
func build(opts *commonOptions, args []string) (*plan.Plan, []string, error) {
	switch {
	case opts.command != "":
		sc, err := shell.Parse(opts.command)
		if err != nil {
			return nil, nil, fmt.Errorf("parse command: %w", err)
		}
		return plan.Build(sc), []string{"sh", "-c", opts.command}, nil
	case len(args) > 0:
		return plan.Build(shell.FromArgv(args)), args, nil
	default:
		// With no command and an interactive terminal, there's nothing to read
		// from stdin — don't hang waiting for input; signal the caller to show
		// help instead.
		if isatty.IsTerminal(os.Stdin.Fd()) {
			return nil, nil, errNoCommand
		}
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return nil, nil, err
		}
		src := strings.TrimSpace(string(data))
		if src == "" {
			return nil, nil, errNoCommand
		}
		sc, err := shell.Parse(src)
		if err != nil {
			return nil, nil, fmt.Errorf("parse script: %w", err)
		}
		return plan.Build(sc), []string{"sh", "-c", src}, nil
	}
}

// narration returns a plain-English explanation, preferring a model when one is
// configured and reachable, and falling back to the offline summary otherwise.
func narration(ctx context.Context, p *plan.Plan, opts *commonOptions) string {
	cfg, _ := config.Load()
	if opts.noAI || !cfg.AI.Enabled {
		return narrate.Offline(p)
	}
	client, err := makeClient(cfg, opts)
	if err != nil {
		return narrate.Offline(p)
	}
	nctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	txt, err := narrate.Model(nctx, p, client, cfg.AI.MaxSourceBytes)
	if err != nil || strings.TrimSpace(txt) == "" {
		return narrate.Offline(p)
	}
	return txt
}

func makeClient(cfg config.Config, opts *commonOptions) (llm.Client, error) {
	provider := opts.provider
	if provider == "" {
		provider = cfg.AI.Provider
	}
	model := opts.model
	if model == "" {
		model = cfg.AI.Model
	}
	if provider != "" {
		return llm.New(provider, model, "")
	}
	return llm.Detect()
}

func timeoutFor(opts *commonOptions) time.Duration {
	if opts.timeout > 0 {
		return opts.timeout
	}
	cfg, _ := config.Load()
	if cfg.Preview.TimeoutSeconds > 0 {
		return time.Duration(cfg.Preview.TimeoutSeconds) * time.Second
	}
	return 30 * time.Second
}

func colorEnabled(noColor bool) bool {
	if noColor || os.Getenv("NO_COLOR") != "" {
		return false
	}
	return isatty.IsTerminal(os.Stdout.Fd())
}

// interactiveInput returns a terminal to read confirmation keys from. When
// stdin is a pipe (e.g. `curl … | firstrun`), it reopens the controlling
// terminal so the user can still answer.
func interactiveInput() *os.File {
	if isatty.IsTerminal(os.Stdin.Fd()) {
		return os.Stdin
	}
	if tty, err := os.Open("/dev/tty"); err == nil {
		return tty
	}
	return nil
}

// runGuided is the default flow: analyze, preview, confirm, then run.
func runGuided(cmd *cobra.Command, opts *commonOptions, args []string, yes bool) error {
	ctx := cmd.Context()
	p, argv, err := build(opts, args)
	if errors.Is(err, errNoCommand) {
		return cmd.Help()
	}
	if err != nil {
		return err
	}
	color := colorEnabled(opts.noColor)
	view := render.View{Plan: p, Narration: narration(ctx, p, opts), Color: color}
	if err := view.Write(os.Stdout, render.Term); err != nil {
		return err
	}

	if yes {
		code, err := run.Real(ctx, argv, run.Options{Timeout: timeoutFor(opts)})
		exitCode = code
		return err
	}

	in := interactiveInput()
	if in == nil {
		fmt.Fprintln(os.Stdout, dim("\nNot a terminal — re-run with --yes to execute, or `firstrun explain` to only analyze."))
		return nil
	}

	hasPreview := run.TraceAvailable() && !opts.noTrace
	previewed := false
	for {
		_, hasDryRun := run.NativeDryRun(argv)
		action, err := tui.Confirm(in, hasPreview && !previewed, hasDryRun, p.MaxSeverity())
		if err != nil {
			return err
		}
		switch action {
		case tui.RunReal:
			code, err := run.Real(ctx, argv, run.Options{Timeout: timeoutFor(opts)})
			exitCode = code
			return err
		case tui.LivePreview:
			res, err := run.Preview(ctx, argv, run.Options{Timeout: timeoutFor(opts)})
			if err != nil {
				fmt.Fprintln(os.Stderr, "preview unavailable:", err)
			} else {
				tv := render.View{Plan: p, Trace: res, Color: color}
				_ = tv.Write(os.Stdout, render.Term)
				previewed = true
			}
		case tui.DryRun:
			dr, _ := run.NativeDryRun(argv)
			fmt.Fprintln(os.Stdout, dim("\n$ "+strings.Join(dr, " ")))
			if _, err := run.Real(ctx, dr, run.Options{Timeout: timeoutFor(opts)}); err != nil {
				fmt.Fprintln(os.Stderr, "dry-run failed:", err)
			}
		default:
			fmt.Fprintln(os.Stdout, dim("\nNothing was run."))
			return nil
		}
	}
}

func dim(s string) string { return s }
