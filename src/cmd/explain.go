package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/kubara-io/kubara/internal/config"
	"github.com/kubara-io/kubara/internal/explain"
	"github.com/kubara-io/kubara/internal/utils"
	"github.com/urfave/cli/v3"
)

var (
	explainRegistryOnce sync.Once
	explainRegistry     *explain.Registry
	explainRegistryErr  error
)

func defaultExplainRegistry() (*explain.Registry, error) {
	explainRegistryOnce.Do(func() {
		explainRegistry, explainRegistryErr = explain.NewRegistry(config.PlatformSetupCRD())
	})
	return explainRegistry, explainRegistryErr
}

// ExplainOptions holds resolved runtime options for the explain command.
type ExplainOptions struct {
	fieldPath      string
	apiVersion     string
	configFilePath string
	out            io.Writer
	errOut         io.Writer
}

// ExplainFlags holds flag values bound to the explain CLI command.
type ExplainFlags struct {
	APIVersionFlag string
}

// NewExplainFlags returns default flag values for the explain command.
func NewExplainFlags() *ExplainFlags {
	return &ExplainFlags{}
}

// NewExplainCmd builds the kubara explain subcommand.
func NewExplainCmd() *cli.Command {
	flags := NewExplainFlags()
	cmd := &cli.Command{
		Name:        "explain",
		Usage:       "Explain fields of the PlatformSetup configuration",
		UsageText:   "kubara explain FIELD_PATH [--api-version VERSION]",
		Description: "Explains fields, types, constraints, and validation rules of the PlatformSetup configuration CRD, similar to kubectl explain.\n\nExamples:\n  kubara explain platformsetup\n  kubara explain spec.hub.terraform\n  kubara explain ps.spec.gitops.repo --api-version kubara.io/v1alpha7",
		Action: func(ctx context.Context, cmd *cli.Command) error {
			if cmd.Args().Len() == 0 || (cmd.Args().Len() == 1 && strings.TrimSpace(cmd.Args().First()) == "") {
				return cli.ShowCommandHelp(ctx, cmd.Root(), cmd.Name)
			}
			o, err := flags.ToOptions(cmd)
			if err != nil {
				return err
			}
			return o.Run()
		},
	}

	flags.AddFlags(cmd)

	return cmd
}

// AddFlags attaches explain-specific flags to the CLI command.
func (flags *ExplainFlags) AddFlags(cmd *cli.Command) {
	cmd.Flags = []cli.Flag{
		&cli.StringFlag{
			Name:        "api-version",
			Value:       flags.APIVersionFlag,
			Usage:       "API version to explain (e.g. kubara.io/v1alpha7 or v1alpha7)",
			Destination: &flags.APIVersionFlag,
			Config: cli.StringConfig{
				TrimSpace: true,
			},
		},
	}
}

// ToOptions resolves CLI flags and arguments into ExplainOptions.
func (flags *ExplainFlags) ToOptions(cmd *cli.Command) (*ExplainOptions, error) {
	if cmd.Args().Len() > 1 {
		return nil, fmt.Errorf("expected exactly one field path argument, got %d", cmd.Args().Len())
	}

	configFilePath, err := resolveExplainConfigPath(cmd)
	if err != nil {
		return nil, err
	}

	out := cmd.Writer
	if out == nil {
		out = os.Stdout
	}
	errOut := cmd.ErrWriter
	if errOut == nil {
		errOut = os.Stderr
	}

	return &ExplainOptions{
		fieldPath:      cmd.Args().First(),
		apiVersion:     flags.APIVersionFlag,
		configFilePath: configFilePath,
		out:            out,
		errOut:         errOut,
	}, nil
}

// Run executes the explain command.
func (o *ExplainOptions) Run() error {
	reg, err := defaultExplainRegistry()
	if err != nil {
		return fmt.Errorf("load embedded CRD schema: %w", err)
	}

	res, segments, err := reg.ParsePath(o.fieldPath)
	if err != nil {
		return err
	}

	verRes, err := res.ResolveVersion(o.apiVersion, o.configFilePath)
	if err != nil {
		return err
	}
	if verRes.Notice != "" {
		if _, err := io.WriteString(o.errOut, verRes.Notice); err != nil {
			return fmt.Errorf("write notice: %w", err)
		}
	}

	target, err := explain.Resolve(res, verRes.Version, segments)
	if err != nil {
		return err
	}

	if _, err := io.WriteString(o.out, explain.Format(target)); err != nil {
		return fmt.Errorf("write explanation: %w", err)
	}
	return nil
}

func resolveExplainConfigPath(cmd *cli.Command) (string, error) {
	workDir := cmd.String("work-dir")
	if workDir == "" {
		workDir = "."
	}
	cwd, err := filepath.Abs(workDir)
	if err != nil {
		return "", fmt.Errorf("get working directory: %w", err)
	}

	configFile := cmd.String("config-file")
	if configFile == "" {
		configFile = "config.yaml"
	}
	configFilePath, err := utils.GetFullPath(configFile, cwd)
	if err != nil {
		return "", fmt.Errorf("get config file path: %w", err)
	}
	return configFilePath, nil
}
