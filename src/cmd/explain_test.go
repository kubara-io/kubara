package cmd

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewExplainCmd(t *testing.T) {
	t.Parallel()

	command := NewExplainCmd()

	assert.Equal(t, "explain", command.Name)
	assert.Equal(t, "kubara explain FIELD_PATH [--api-version VERSION]", command.UsageText)

	require.Len(t, command.Flags, 1)
	assert.Equal(t, "api-version", command.Flags[0].Names()[0])
}

func TestExplainCmd(t *testing.T) {
	tests := []struct {
		name           string
		args           []string
		configContent  string
		wantOutParts   []string
		wantErrOutPart string
		wantErrPart    string
	}{
		{
			name: "no arguments prints command help text",
			args: nil,
			wantOutParts: []string{
				"USAGE:",
				"kubara explain FIELD_PATH [--api-version VERSION]",
				"--api-version",
			},
		},
		{
			name: "empty argument prints command help text",
			args: []string{" "},
			wantOutParts: []string{
				"USAGE:",
				"kubara explain FIELD_PATH [--api-version VERSION]",
			},
		},
		{
			name: "root resource via alias",
			args: []string{"platformsetup"},
			wantOutParts: []string{
				"GROUP:      kubara.io",
				"KIND:       PlatformSetup",
				"VERSION:    v1alpha7",
				"RESOURCE: PlatformSetup <Object>",
				"spec\t<Object> -required-",
			},
		},
		{
			name: "root resource via shortName",
			args: []string{"ps"},
			wantOutParts: []string{
				"RESOURCE: PlatformSetup <Object>",
				"spec\t<Object> -required-",
			},
		},
		{
			name: "nested object field with constraints and validations",
			args: []string{"spec.hub.terraform"},
			wantOutParts: []string{
				"FIELD: terraform <Object>",
				"VALIDATIONS:",
				"projectId, kubernetesVersion, and dns are required when terraform.provider is enabled",
				"provider\t<string> -required-",
				"Default: none",
				"Enum: none, stackit, t-cloud-public",
			},
		},
		{
			name: "resource shortName prefix and array traversal",
			args: []string{"ps.spec.spokes.gitopsOverrides.targetRevision"},
			wantOutParts: []string{
				"FIELD: targetRevision <string>",
				"CONSTRAINTS:",
				"MinLength: 1",
			},
		},
		{
			name: "schemaless services field",
			args: []string{"spec.hub.services"},
			wantOutParts: []string{
				"FIELD: services <any> -required-",
				"PreserveUnknownFields: true",
			},
		},
		{
			name: "explicit api-version shorthand",
			args: []string{"--api-version", "v1alpha7", "spec.gitops.repo"},
			wantOutParts: []string{
				"VERSION:    v1alpha7",
				"FIELD: repo <Object> -required-",
				"exactly one of git or oci must be configured",
			},
		},
		{
			name: "explicit api-version full form",
			args: []string{"--api-version", "kubara.io/v1alpha7", "metadata"},
			wantOutParts: []string{
				"FIELD: metadata <Object>",
				"<empty>",
			},
		},
		{
			name:        "unsupported explicit api-version",
			args:        []string{"--api-version", "kubara.io/v1alpha99", "spec"},
			wantErrPart: "unsupported apiVersion",
		},
		{
			name:        "unknown field lists available fields",
			args:        []string{"spec.hub.doesNotExist"},
			wantErrPart: "does not exist on spec.hub (available fields:",
		},
		{
			name:        "too many positional arguments",
			args:        []string{"spec.hub", "spec.spokes"},
			wantErrPart: "expected exactly one field path argument",
		},
		{
			name: "auto-detects supported version from config.yaml",
			args: []string{"spec.gitops.engine"},
			configContent: `apiVersion: kubara.io/v1alpha7
kind: PlatformSetup
metadata:
  name: platform
spec: {}
`,
			wantOutParts: []string{
				"FIELD: engine <string>",
				"Default: argocd",
				"Enum: argocd",
			},
		},
		{
			name: "unsupported apiVersion in config.yaml returns error",
			args: []string{"spec"},
			configContent: `apiVersion: kubara.io/v1alpha99
kind: PlatformSetup
metadata:
  name: platform
`,
			wantErrPart: "unsupported apiVersion",
		},
		{
			name: "explicit api-version overrides unsupported config.yaml",
			args: []string{"--api-version", "v1alpha7", "spec.gitops.engine"},
			configContent: `apiVersion: kubara.io/v1alpha99
kind: PlatformSetup
metadata:
  name: platform
`,
			wantOutParts: []string{
				"FIELD: engine <string>",
			},
		},
		{
			name: "legacy config emits notice to stderr and does not modify file",
			args: []string{"spec.hub"},
			configContent: `version: v1alpha6
clusters: []
`,
			wantOutParts: []string{
				"FIELD: hub <Object> -required-",
			},
			wantErrOutPart: "legacy config version",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tempDir := t.TempDir()
			cfgPath := filepath.Join(tempDir, "config.yaml")
			if tt.configContent != "" {
				require.NoError(t, os.WriteFile(cfgPath, []byte(tt.configContent), 0o600))
			}

			var stdout, stderr bytes.Buffer
			app := CreateTestApp(NewExplainCmd())
			app.Writer = &stdout
			app.ErrWriter = &stderr

			runArgs := append([]string{"kubara", "--work-dir", tempDir, "explain"}, tt.args...)
			err := app.Run(context.Background(), runArgs)

			if tt.wantErrPart != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErrPart)
				return
			}

			require.NoError(t, err)
			for _, part := range tt.wantOutParts {
				assert.Contains(t, stdout.String(), part)
			}
			if tt.wantErrOutPart != "" {
				assert.Contains(t, stderr.String(), tt.wantErrOutPart)
			} else {
				assert.Empty(t, stderr.String())
			}

			if tt.configContent != "" {
				after, readErr := os.ReadFile(cfgPath)
				require.NoError(t, readErr)
				assert.Equal(t, tt.configContent, string(after))
			}
		})
	}
}
