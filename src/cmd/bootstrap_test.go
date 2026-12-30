package cmd

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	cmdtestutil "github.com/kubara-io/kubara/cmd/testutil"
	internaltestutil "github.com/kubara-io/kubara/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
)

func TestBootstrapFlagsToOptions_SpokeDoesNotRequireGitCredentials(t *testing.T) {
	t.Setenv("GITOPS_SSH_PRIVATE_KEY", "")
	t.Setenv("GITOPS_SSH_PRIVATE_KEY_PATH", "")
	t.Setenv("GITOPS_SSH_KNOWN_HOSTS", "")
	t.Setenv("GITOPS_SSH_KNOWN_HOSTS_PATH", "")
	t.Setenv("ARGOCD_GIT_SSH_PRIVATE_KEY", "")

	workDir := t.TempDir()
	bootstrapPath, generalPath, err := internaltestutil.CreateCatalogFixtures(filepath.Join(workDir, "catalogs"))
	require.NoError(t, err)

	initialKubeconfig := filepath.Join(workDir, "spoke.kubeconfig")
	require.NoError(t, os.WriteFile(initialKubeconfig, []byte("apiVersion: v1\nkind: Config\n"), 0o600))

	configPath := filepath.Join(workDir, "config.yaml")
	cfg := `apiVersion: kubara.io/v1alpha7
kind: PlatformSetup
metadata:
  name: platform
spec:
  bootstrapCatalog: ` + bootstrapPath + `
  gitops:
    engine: flux
    selfManaged: enabled
    repo:
      authMode: ssh
      git:
        configs:
          url: ssh://git.example.com/org/configs.git
          targetRevision: main
        components:
          url: ssh://git.example.com/org/components.git
          targetRevision: main
  hub:
    name: hub-1
    stage: dev
    dnsName: hub.example.com
    catalogs:
      - ` + generalPath + `
    services:
      cert-manager:
        status: enabled
  spokes:
    - name: spoke-1
      stage: dev
      dnsName: spoke.example.com
      catalogs:
        - ` + generalPath + `
      services:
        cert-manager:
          status: enabled
`
	require.NoError(t, os.WriteFile(configPath, []byte(cfg), 0o600))

	runToOptions := func(args []string) error {
		flags := NewBootstrapFlags()
		bootstrapCmd := &cli.Command{
			Name: "bootstrap",
			Arguments: []cli.Argument{
				&cli.StringArg{Name: "cluster-name"},
			},
			Action: func(_ context.Context, cmd *cli.Command) error {
				_, err := flags.ToOptions(cmd)
				return err
			},
		}
		flags.AddFlags(bootstrapCmd)
		app := cmdtestutil.CreateTestAppWithFlags(NewGlobalFlags().CLIFlags(), bootstrapCmd)
		return app.Run(context.Background(), args)
	}

	t.Run("spoke onboarding succeeds without hub SSH credentials", func(t *testing.T) {
		err := runToOptions([]string{
			"kubara",
			"--work-dir", workDir,
			"--config-file", configPath,
			"bootstrap",
			"--initial-kubeconfig", initialKubeconfig,
			"spoke-1",
		})
		require.NoError(t, err)
	})

	t.Run("hub bootstrap still requires SSH credentials", func(t *testing.T) {
		err := runToOptions([]string{
			"kubara",
			"--work-dir", workDir,
			"--config-file", configPath,
			"bootstrap",
			"hub-1",
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "GITOPS_SSH_PRIVATE_KEY")
	})
}
