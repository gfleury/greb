package action

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/bazelbuild/remote-apis-sdks/go/pkg/command"
	"github.com/google/uuid"

	"github.com/gfleury/greb/pkg/config"
)

// Builder creates uniquely-salted command.Command objects for benchmark actions.
type Builder struct {
	cfg        *config.Config
	execRoot   string
	inputPaths []string
}

// NewBuilder initializes a Builder. If cfg.InputDir is set, it scans the
// directory to enumerate all input file relative paths.
func NewBuilder(cfg *config.Config) (*Builder, error) {
	b := &Builder{cfg: cfg}

	if cfg.InputDir != "" {
		absDir, err := filepath.Abs(cfg.InputDir)
		if err != nil {
			return nil, fmt.Errorf("resolving input dir: %w", err)
		}
		b.execRoot = absDir
		err = filepath.WalkDir(absDir, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			rel, _ := filepath.Rel(absDir, path)
			b.inputPaths = append(b.inputPaths, rel)
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("scanning input dir: %w", err)
		}
	} else {
		// Create a minimal temp exec root.
		tmpDir, err := os.MkdirTemp("", "greb-execroot-")
		if err != nil {
			return nil, fmt.Errorf("creating temp exec root: %w", err)
		}
		b.execRoot = tmpDir
	}

	return b, nil
}

// ExecRoot returns the resolved exec root path.
func (b *Builder) ExecRoot() string {
	return b.execRoot
}

// Build creates a uniquely-salted command.Command for the given action index.
// Each call produces a unique Action digest due to the salt.
func (b *Builder) Build(actionIndex int) *command.Command {
	salt := uuid.New().String()

	envVars := make(map[string]string)
	if b.cfg.SaltMode == config.SaltModeEnv || b.cfg.SaltMode == config.SaltModeBoth {
		envVars["GREB_SALT"] = salt
		envVars["GREB_ACTION_INDEX"] = fmt.Sprintf("%d", actionIndex)
	}

	var virtualInputs []*command.VirtualInput
	if b.cfg.SaltMode == config.SaltModeFile || b.cfg.SaltMode == config.SaltModeBoth {
		virtualInputs = append(virtualInputs, &command.VirtualInput{
			Path:     ".greb-salt",
			Contents: []byte(salt),
		})
	}

	platform := make(map[string]string)
	for k, v := range b.cfg.Platform {
		platform[k] = v
	}

	cmd := &command.Command{
		Identifiers: &command.Identifiers{
			ToolName:     "greb",
			ToolVersion:  "0.1.0",
			InvocationID: uuid.New().String(),
			CommandID:    fmt.Sprintf("greb-action-%d", actionIndex),
		},
		Args:     b.cfg.Command,
		ExecRoot: b.execRoot,
		InputSpec: &command.InputSpec{
			Inputs:               b.inputPaths,
			VirtualInputs:        virtualInputs,
			EnvironmentVariables: envVars,
		},
		Platform: platform,
		Timeout:  b.cfg.Timeout,
	}

	if len(b.cfg.OutputFiles) > 0 {
		cmd.OutputFiles = b.cfg.OutputFiles
	}
	if len(b.cfg.OutputDirs) > 0 {
		cmd.OutputDirs = b.cfg.OutputDirs
	}

	return cmd
}
