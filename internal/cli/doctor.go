package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/spf13/cobra"

	"github.com/agenticraptor/firstrun/internal/buildinfo"
	"github.com/agenticraptor/firstrun/internal/config"
	"github.com/agenticraptor/firstrun/internal/run"
	"github.com/agenticraptor/firstrun/internal/trace"
)

func newDoctorCmd() *cobra.Command {
	return &cobra.Command{
		Use:           "doctor",
		Short:         "Check platform support, the tracer, and narration",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runDoctor(cmd)
		},
	}
}

func runDoctor(cmd *cobra.Command) error {
	fmt.Println(buildinfo.String())
	fmt.Printf("platform: %s/%s\n", runtime.GOOS, runtime.GOARCH)

	cap := trace.Capabilities()
	fmt.Println()
	if cap.Live {
		fmt.Println("live syscall tracer: ✓ available")
	} else {
		fmt.Printf("live syscall tracer: ✗ unavailable — %s\n", cap.Reason)
		fmt.Println("  firstrun will use its static preview on this platform.")
	}

	if cap.Live {
		if err := selfTest(cmd); err != nil {
			fmt.Printf("  ✗ tracer self-test failed: %v\n", err)
		}
	}

	fmt.Println()
	cfg, _ := config.Load()
	switch {
	case !cfg.AI.Enabled:
		fmt.Println("narration: offline (disabled in config)")
	case os.Getenv("ANTHROPIC_API_KEY") != "":
		fmt.Println("narration: Anthropic (ANTHROPIC_API_KEY detected)")
	case os.Getenv("OPENAI_API_KEY") != "":
		fmt.Println("narration: OpenAI (OPENAI_API_KEY detected)")
	default:
		fmt.Println("narration: will try a local Ollama, else fall back to the offline summary")
	}

	fmt.Println()
	fmt.Println("All set. Try:  firstrun rm -rf ./build")
	return nil
}

// selfTest proves the tracer neutralizes a mutation: it asks a shell to create
// a probe file under Block mode and confirms the file is never written.
func selfTest(cmd *cobra.Command) error {
	probe := filepath.Join(os.TempDir(), fmt.Sprintf("firstrun-doctor-%d", os.Getpid()))
	_ = os.Remove(probe)
	script := fmt.Sprintf(": > %q", probe)

	quiet, _ := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if quiet != nil {
		defer func() { _ = quiet.Close() }()
	}
	res, err := run.Preview(cmd.Context(), []string{"sh", "-c", script}, run.Options{Stdout: quiet, Stderr: quiet})
	if err != nil {
		return err
	}
	if _, err := os.Stat(probe); err == nil {
		_ = os.Remove(probe)
		return fmt.Errorf("probe file was created despite Block mode")
	}
	fmt.Printf("  ✓ self-test passed: neutralized %d state-changing syscall(s); nothing was written\n", len(res.Blocked()))
	return nil
}
