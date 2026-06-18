package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/agenticraptor/firstrun/internal/render"
	"github.com/agenticraptor/firstrun/internal/run"
)

func newExplainCmd() *cobra.Command {
	opts := &commonOptions{}
	var format, output string
	var withTrace bool

	cmd := &cobra.Command{
		Use:   "explain [flags] <command>...",
		Short: "Explain what a command would do — without running it",
		Long: `explain analyzes a command and prints what it would do, the files it would
touch, and the risks worth a second look. It never runs the command.

Add --trace to additionally run it under the safe block-mode tracer (linux/amd64),
which neutralizes every change so you see what it *would* do without any effect.`,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runExplain(cmd, opts, args, format, output, withTrace)
		},
	}
	cmd.Flags().SetInterspersed(false)
	opts.register(cmd.Flags())
	cmd.Flags().StringVarP(&format, "format", "f", "term", "output format: term, plain, markdown, json")
	cmd.Flags().StringVarP(&output, "output", "o", "", "write to a file instead of stdout")
	cmd.Flags().BoolVar(&withTrace, "trace", false, "also run the safe block-mode tracer and include what it observed")
	return cmd
}

func runExplain(cmd *cobra.Command, opts *commonOptions, args []string, format, output string, withTrace bool) error {
	p, argv, err := build(opts, args)
	if errors.Is(err, errNoCommand) {
		return cmd.Help()
	}
	if err != nil {
		return err
	}
	f, err := render.ParseFormat(format)
	if err != nil {
		return err
	}

	view := render.View{
		Plan:      p,
		Narration: narration(cmd.Context(), p, opts),
		Color:     f == render.Term && output == "" && colorEnabled(opts.noColor),
	}

	if withTrace {
		if !run.TraceAvailable() || opts.noTrace {
			p.Warnings = append(p.Warnings, "live trace unavailable; showing static analysis only")
		} else {
			res, terr := run.Preview(cmd.Context(), argv, run.Options{Timeout: timeoutFor(opts)})
			if terr != nil {
				fmt.Fprintln(os.Stderr, "trace unavailable:", terr)
			} else {
				view.Trace = res
			}
		}
	}

	w := os.Stdout
	if output != "" {
		file, err := os.Create(output) //nolint:gosec // user-provided output path
		if err != nil {
			return err
		}
		defer func() { _ = file.Close() }()
		w = file
	}
	return view.Write(w, f)
}
