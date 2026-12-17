package cmd

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	cmdtestutil "github.com/kubara-io/kubara/cmd/testutil"
	"github.com/kubara-io/kubara/internal/config"
	internaltestutil "github.com/kubara-io/kubara/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
	"sigs.k8s.io/yaml"
)

func writeBootstrapTestConfig(t *testing.T, dir string, defaults *config.DefaultImagePullSecrets, hub config.Cluster, spokes ...config.SpokeCluster) string {
	t.Helper()

	bootstrapPath, generalPath, err := internaltestutil.CreateCatalogFixtures(filepath.Join(dir, "catalogs"))
	require.NoError(t, err)

	if len(hub.Catalogs) == 0 {
		hub.Catalogs = []string{generalPath}
	}
	for i := range spokes {
		if len(spokes[i].Catalogs) == 0 {
			spokes[i].Catalogs = []string{generalPath}
		}
	}

	var platformCfg *config.PlatformConfig
	if defaults != nil {
		platformCfg = &config.PlatformConfig{
			DefaultImagePullSecrets: defaults,
		}
	}

	doc := map[string]any{
		"apiVersion": config.PlatformSetupAPIVersion,
		"kind":       config.PlatformSetupKind,
		"metadata":   map[string]any{"name": "platform"},
		"spec": config.Config{
			BootstrapCatalog: &bootstrapPath,
			Config:           platformCfg,
			GitOps: &config.GitOps{
				Engine:      config.GitOpsEngineArgoCD,
				SelfManaged: config.GitOpsSelfManagedEnabled,
				Repo: config.RepoProto{
					AuthMode: config.GitAuthModeHTTPS,
					Git: &config.RepoType{
						Configs:    config.Repository{URL: "https://github.com/example/configs.git", TargetRevision: "main"},
						Components: config.Repository{URL: "https://github.com/example/components.git", TargetRevision: "main"},
					},
				},
			},
			Hub:    hub,
			Spokes: spokes,
		},
	}

	data, err := yaml.Marshal(doc)
	require.NoError(t, err)

	path := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(path, data, 0o600))
	return path
}

func TestBootstrapFlags_ToOptions_ImagePullSecretsValidation(t *testing.T) {
	validB64 := "eyJhdXRocyI6e319"
	invalidB64 := "not-valid-base64!@#$"

	tests := []struct {
		name           string
		defaults       *config.DefaultImagePullSecrets
		hubPullSecrets *config.ClusterImagePullSecrets
		spoke          *config.SpokeCluster
		targetCluster  string
		dockerconfig   string
		wantErr        string
	}{
		{
			name:          "hub with omitted spec.config skips invalid DOCKERCONFIG_BASE64 validation",
			defaults:      nil,
			targetCluster: "hub-cluster",
			dockerconfig:  invalidB64,
		},
		{
			name:          "hub with 0 resolved secrets skips invalid DOCKERCONFIG_BASE64 validation",
			defaults:      &config.DefaultImagePullSecrets{Enabled: false},
			targetCluster: "hub-cluster",
			dockerconfig:  invalidB64,
		},
		{
			name: "hub with 1 resolved secret rejects invalid DOCKERCONFIG_BASE64",
			defaults: &config.DefaultImagePullSecrets{
				Enabled: true,
				Secrets: []config.ImagePullSecretReference{{Name: "corp-registry"}},
			},
			targetCluster: "hub-cluster",
			dockerconfig:  invalidB64,
			wantErr:       "invalid DOCKERCONFIG_BASE64",
		},
		{
			name: "hub with 1 resolved secret accepts valid DOCKERCONFIG_BASE64",
			defaults: &config.DefaultImagePullSecrets{
				Enabled: true,
				Secrets: []config.ImagePullSecretReference{{Name: "corp-registry"}},
			},
			targetCluster: "hub-cluster",
			dockerconfig:  validB64,
		},
		{
			name: "hub with cluster disabled mode skips invalid DOCKERCONFIG_BASE64 even when platform default is enabled",
			defaults: &config.DefaultImagePullSecrets{
				Enabled: true,
				Secrets: []config.ImagePullSecretReference{{Name: "corp-registry"}},
			},
			hubPullSecrets: &config.ClusterImagePullSecrets{
				Mode: config.ImagePullSecretsModeDisabled,
			},
			targetCluster: "hub-cluster",
			dockerconfig:  invalidB64,
		},
		{
			name:     "hub with cluster override single secret rejects invalid DOCKERCONFIG_BASE64",
			defaults: &config.DefaultImagePullSecrets{Enabled: false},
			hubPullSecrets: &config.ClusterImagePullSecrets{
				Mode:    config.ImagePullSecretsModeOverride,
				Secrets: []config.ImagePullSecretReference{{Name: "hub-override"}},
			},
			targetCluster: "hub-cluster",
			dockerconfig:  invalidB64,
			wantErr:       "invalid DOCKERCONFIG_BASE64",
		},
		{
			name: "hub with >1 default secrets is rejected by CRD maxItems validation",
			defaults: &config.DefaultImagePullSecrets{
				Enabled: true,
				Secrets: []config.ImagePullSecretReference{
					{Name: "corp-a"},
					{Name: "corp-b"},
				},
			},
			targetCluster: "hub-cluster",
			wantErr:       "must have at most 1 item",
		},
		{
			name: "spoke with 1 resolved secret skips invalid DOCKERCONFIG_BASE64 validation because pull secrets are hub-only",
			defaults: &config.DefaultImagePullSecrets{
				Enabled: true,
				Secrets: []config.ImagePullSecretReference{{Name: "corp-registry"}},
			},
			spoke: &config.SpokeCluster{
				Cluster: config.Cluster{
					Name:     "spoke-cluster",
					Stage:    "dev",
					DNSName:  "spoke.example.com",
					Services: cmdtestutil.CreateTestServices(),
				},
			},
			targetCluster: "spoke-cluster",
			dockerconfig:  invalidB64,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			workDir := t.TempDir()
			hub := config.Cluster{
				Name:     "hub-cluster",
				Stage:    "dev",
				DNSName:  "hub.example.com",
				Services: cmdtestutil.CreateTestServices(),
			}
			if tt.hubPullSecrets != nil {
				hub.Config = &config.ClusterConfig{
					ImagePullSecrets: tt.hubPullSecrets,
				}
			}
			var spokes []config.SpokeCluster
			if tt.spoke != nil {
				spokes = append(spokes, *tt.spoke)
			}
			configPath := writeBootstrapTestConfig(t, workDir, tt.defaults, hub, spokes...)

			if tt.dockerconfig != "" {
				cmdtestutil.CreateTestEnv(t, workDir, map[string]string{
					"DOCKERCONFIG_BASE64": tt.dockerconfig,
				})
			}

			flags := NewBootstrapFlags()
			var gotErr error
			var gotDefaults *config.DefaultImagePullSecrets

			testCmd := &cli.Command{
				Name: "bootstrap",
				Arguments: []cli.Argument{
					&cli.StringArg{Name: "cluster-name"},
				},
				Action: func(ctx context.Context, cmd *cli.Command) error {
					opts, err := flags.ToOptions(cmd)
					gotErr = err
					if opts != nil {
						gotDefaults = opts.DefaultImagePullSecrets
					}
					return nil
				},
			}
			flags.AddFlags(testCmd)

			args := []string{
				"kubara",
				"--work-dir", workDir,
				"--config-file", configPath,
				"bootstrap",
			}
			if tt.spoke != nil && tt.targetCluster == tt.spoke.Name {
				initialKubeconfig := filepath.Join(workDir, "spoke.kubeconfig")
				require.NoError(t, os.WriteFile(initialKubeconfig, []byte("apiVersion: v1\nkind: Config\n"), 0o600))
				args = append(args, "--initial-kubeconfig", initialKubeconfig)
			}
			args = append(args, tt.targetCluster)

			app := CreateTestApp(testCmd)
			require.NoError(t, app.Run(context.Background(), args))

			if tt.wantErr != "" {
				require.Error(t, gotErr)
				assert.Contains(t, gotErr.Error(), tt.wantErr)
				return
			}
			require.NoError(t, gotErr)
			assert.Equal(t, tt.defaults, gotDefaults)
		})
	}
}
