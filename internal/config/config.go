// Package config loads firstrun's optional TOML configuration. The tool runs
// fine with no config at all; the file only lets you persist preferences such
// as the default narration model or whether to use the live syscall tracer.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

// Config is the on-disk configuration.
type Config struct {
	AI      AISection      `toml:"ai"`
	Preview PreviewSection `toml:"preview"`
}

// AISection configures the plain-English narration model.
type AISection struct {
	Provider       string `toml:"provider"`         // anthropic | openai | ollama
	Model          string `toml:"model"`            // empty = provider default
	Enabled        bool   `toml:"enabled"`          // false = never call a model
	MaxSourceBytes int    `toml:"max_source_bytes"` // caps text sent to the model
}

// PreviewSection configures how previews behave.
type PreviewSection struct {
	Trace          bool `toml:"trace"`           // use the live syscall tracer when available
	TimeoutSeconds int  `toml:"timeout_seconds"` // tracer/run timeout
	RequireConfirm bool `toml:"require_confirm"` // always confirm before running for real
}

// Default returns the configuration used when no file is present.
func Default() Config {
	return Config{
		AI:      AISection{Provider: "", Model: "", Enabled: true, MaxSourceBytes: 8000},
		Preview: PreviewSection{Trace: true, TimeoutSeconds: 30, RequireConfirm: true},
	}
}

// Path returns the path to the config file, honoring XDG_CONFIG_HOME.
func Path() (string, error) {
	if v := os.Getenv("FIRSTRUN_CONFIG"); v != "" {
		return v, nil
	}
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "firstrun", "config.toml"), nil
}

// Load reads the config file, returning defaults if it does not exist. Unknown
// keys are tolerated so a newer file does not break an older binary.
func Load() (Config, error) {
	cfg := Default()
	path, err := Path()
	if err != nil {
		return cfg, err
	}
	data, err := os.ReadFile(path) //nolint:gosec // path is derived from the user's config dir
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if _, err := toml.Decode(string(data), &cfg); err != nil {
		return cfg, fmt.Errorf("parse %s: %w", path, err)
	}
	return cfg, nil
}

const starter = `# firstrun configuration — every field is optional.
# Docs: https://github.com/agenticraptor/firstrun

[ai]
# provider: anthropic | openai | ollama. Leave empty to auto-detect from your
# environment (ANTHROPIC_API_KEY -> anthropic, OPENAI_API_KEY -> openai,
# otherwise a local Ollama at http://localhost:11434).
provider = ""
# model: leave empty to use the provider's default.
model = ""
# enabled: set to false to never call a model (offline explanations only).
enabled = true
# max_source_bytes: caps how much command text is sent to the model.
max_source_bytes = 8000

[preview]
# trace: run the command under the live syscall tracer (linux/amd64) so the
# preview reflects exactly what it does. Falls back to static analysis elsewhere.
trace = true
# timeout_seconds: stop a traced or executed command after this long.
timeout_seconds = 30
# require_confirm: always ask before running for real (override per-run with -y).
require_confirm = true
`

// Init writes a documented starter config if one does not already exist and
// returns the path. It never overwrites an existing file.
func Init() (string, error) {
	path, err := Path()
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(path); err == nil {
		return path, errors.New("config already exists")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(starter), 0o644); err != nil {
		return "", err
	}
	return path, nil
}
