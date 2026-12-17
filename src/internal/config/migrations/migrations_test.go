package migrations

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMigrateV1Alpha2FilesCleansUpEmptyLegacyCategoryDirs(t *testing.T) {
	tempDir := t.TempDir()

	helmSource := filepath.Join(tempDir, "customer-service-catalog", "helm", "test-cluster", "argo-cd")
	terraformSource := filepath.Join(tempDir, "customer-service-catalog", "terraform", "test-cluster")
	otherTerraformSource := filepath.Join(tempDir, "customer-service-catalog", "terraform", "other-cluster")

	require.NoError(t, os.MkdirAll(helmSource, 0o755))
	require.NoError(t, os.MkdirAll(terraformSource, 0o755))
	require.NoError(t, os.MkdirAll(otherTerraformSource, 0o755))

	require.NoError(t, os.WriteFile(filepath.Join(helmSource, "values.yaml"), []byte("kind: values"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(helmSource, "values.generated.yaml"), []byte("generated"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(helmSource, "additional-values.yaml"), []byte("additional"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(terraformSource, "main.tf"), []byte("resource {}"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(otherTerraformSource, "keep.tf"), []byte("keep"), 0o644))

	require.NoError(t, migrateV1Alpha2Files(tempDir, "test-cluster"))

	assert.NoFileExists(t, filepath.Join(tempDir, "customer-service-catalog", "test-cluster", "helm", "argo-cd", "values.yaml"))
	assert.FileExists(t, filepath.Join(tempDir, "customer-service-catalog", "test-cluster", "helm", "argo-cd", "values.generated.yaml"))
	assert.FileExists(t, filepath.Join(tempDir, "customer-service-catalog", "test-cluster", "helm", "argo-cd", "values-additional.yaml"))
	assert.FileExists(t, filepath.Join(tempDir, "customer-service-catalog", "test-cluster", "terraform", "main.tf"))
	assert.NoDirExists(t, filepath.Join(tempDir, "customer-service-catalog", "helm"))
	assert.NoDirExists(t, filepath.Join(tempDir, "customer-service-catalog", "terraform", "test-cluster"))
	assert.DirExists(t, filepath.Join(tempDir, "customer-service-catalog", "terraform"))
	assert.FileExists(t, filepath.Join(otherTerraformSource, "keep.tf"))
}

func TestMigrateV1Alpha5Config(t *testing.T) {
	config := map[string]any{
		"version": ConfigVersionV1Alpha5,
		"clusters": []any{
			map[string]any{
				"name":             "hub-cluster",
				"type":             "hub",
				"ingressClassName": "nginx",
				"argocd": map[string]any{
					"repo": map[string]any{
						"git": map[string]any{
							"configs":    map[string]any{"url": "https://github.com/example/configs.git"},
							"components": map[string]any{"url": "https://github.com/example/components.git"},
						},
					},
				},
			},
			map[string]any{
				"name": "spoke-cluster",
				"type": "spoke",
				"networking": map[string]any{
					"type":    "ingress",
					"ingress": map[string]any{"className": "traefik"},
				},
			},
		},
	}

	require.NoError(t, migrateV1Alpha5Config(config))

	assert.Equal(t, ConfigVersionV1Alpha6, config["version"])

	clusters := config["clusters"].([]any)
	hub := clusters[0].(map[string]any)
	assert.NotContains(t, hub, "ingressClassName")
	assert.Equal(t, map[string]any{
		"type":    "ingress",
		"ingress": map[string]any{"className": "nginx"},
	}, hub["networking"])
	assert.Contains(t, hub, "argocd")

	spoke := clusters[1].(map[string]any)
	assert.Equal(t, map[string]any{
		"type":    "ingress",
		"ingress": map[string]any{"className": "traefik"},
	}, spoke["networking"])
}

func TestMigrateV1Alpha4ConfigRenamesRepo(t *testing.T) {
	config := map[string]any{
		"version": ConfigVersionV1Alpha4,
		"clusters": []any{
			map[string]any{
				"name": "test-cluster",
				"argocd": map[string]any{
					"repo": map[string]any{
						"oci": map[string]any{
							"configs": map[string]any{"url": "ghcr.io/example/configs"},
						},
						"https": map[string]any{
							"configs":    map[string]any{"url": "https://github.com/example/configs.git"},
							"components": map[string]any{"url": "https://github.com/example/components.git"},
						},
					},
				},
			},
		},
	}

	require.NoError(t, migrateV1Alpha4Config(config))

	assert.Equal(t, ConfigVersionV1Alpha5, config["version"])

	cluster := config["clusters"].([]any)[0].(map[string]any)
	repo := cluster["argocd"].(map[string]any)["repo"].(map[string]any)
	assert.Contains(t, repo, "git")
	assert.NotContains(t, repo, "https")
	assert.Contains(t, repo["git"].(map[string]any), "configs")
	assert.Contains(t, repo, "oci")
}

func TestMigrateV1Alpha4ConfigRejectsConflictingKeys(t *testing.T) {
	config := map[string]any{
		"version": ConfigVersionV1Alpha4,
		"clusters": []any{
			map[string]any{
				"name": "test-cluster",
				"argocd": map[string]any{
					"repo": map[string]any{
						"https": map[string]any{"configs": map[string]any{}},
						"git":   map[string]any{"configs": map[string]any{}},
					},
				},
			},
		},
	}

	err := migrateV1Alpha4Config(config)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "both legacy https and git")
}

func TestMigrateV1Alpha2ConfigMigratesReposAndCatalogDirs(t *testing.T) {
	tempDir := t.TempDir()

	customerHelmSource := filepath.Join(tempDir, "customer-service-catalog", "helm", "test-cluster", "argo-cd")
	managedTerraformSource := filepath.Join(tempDir, "managed-service-catalog", "terraform", "stackit")
	require.NoError(t, os.MkdirAll(customerHelmSource, 0o755))
	require.NoError(t, os.MkdirAll(managedTerraformSource, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(customerHelmSource, "values.yaml"), []byte("kind: values"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(customerHelmSource, "values.generated.yaml"), []byte("generated"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(managedTerraformSource, "main.tf"), []byte("resource {}"), 0o644))

	config := map[string]any{
		"version": ConfigVersionV1Alpha2,
		"clusters": []any{
			map[string]any{
				"name": "test-cluster",
				"argocd": map[string]any{
					"repo": map[string]any{
						"https": map[string]any{
							"customer": map[string]any{"url": "https://github.com/example/configs.git", "path": "customer-service-catalog/helm"},
							"managed":  map[string]any{"url": "https://github.com/example/components.git"},
						},
						"oci": map[string]any{
							"customer": map[string]any{"url": "ghcr.io/example/configs", "path": "platform-configs/helm"},
							"managed":  map[string]any{"url": "ghcr.io/example/components"},
						},
					},
				},
			},
		},
	}

	require.NoError(t, migrateV1Alpha2Config(tempDir, config))

	assert.Equal(t, ConfigVersionV1Alpha3, config["version"])

	cluster := config["clusters"].([]any)[0].(map[string]any)
	repo := cluster["argocd"].(map[string]any)["repo"].(map[string]any)
	for _, protocol := range []string{"https", "oci"} {
		repoConfig := repo[protocol].(map[string]any)
		assert.Contains(t, repoConfig, "configs")
		assert.Contains(t, repoConfig, "components")
		assert.NotContains(t, repoConfig, "customer")
		assert.NotContains(t, repoConfig, "managed")
		assert.Equal(t, "platform-configs", repoConfig["configs"].(map[string]any)["path"])
	}

	assert.NoFileExists(t, filepath.Join(tempDir, "platform-configs", "test-cluster", "helm", "argo-cd", "values.yaml"))
	assert.FileExists(t, filepath.Join(tempDir, "platform-configs", "test-cluster", "helm", "argo-cd", "values.generated.yaml"))
	assert.FileExists(t, filepath.Join(tempDir, "platform-components", "terraform", "stackit", "main.tf"))
	assert.NoDirExists(t, filepath.Join(tempDir, "customer-service-catalog"))
	assert.NoDirExists(t, filepath.Join(tempDir, "managed-service-catalog"))
}

func TestMigrateLegacyValuesFilesScopesToKnownCatalogRoots(t *testing.T) {
	tempDir := t.TempDir()

	customerLegacyDir := filepath.Join(tempDir, "customer-service-catalog", "helm", "test-cluster", "argo-cd")
	customerCurrentDir := filepath.Join(tempDir, "platform-configs", "helm", "test-cluster", "argo-cd")
	managedLegacyDir := filepath.Join(tempDir, "managed-service-catalog", "helm", "argo-cd")
	managedCurrentDir := filepath.Join(tempDir, "platform-components", "helm", "argo-cd")
	unrelatedDir := filepath.Join(tempDir, "unrelated-project", "argo-cd")

	require.NoError(t, os.MkdirAll(customerLegacyDir, 0o755))
	require.NoError(t, os.MkdirAll(customerCurrentDir, 0o755))
	require.NoError(t, os.MkdirAll(managedLegacyDir, 0o755))
	require.NoError(t, os.MkdirAll(managedCurrentDir, 0o755))
	require.NoError(t, os.MkdirAll(unrelatedDir, 0o755))

	require.NoError(t, os.WriteFile(filepath.Join(customerLegacyDir, "values.yaml"), []byte("legacy customer"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(customerCurrentDir, "values.yaml"), []byte("current customer"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(managedLegacyDir, "values.yaml"), []byte("legacy managed"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(managedCurrentDir, "values.yaml"), []byte("current managed"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(unrelatedDir, "values.yaml"), []byte("outside scope"), 0o644))

	require.NoError(t, migrateLegacyValuesFiles(tempDir))

	assert.NoFileExists(t, filepath.Join(customerLegacyDir, "values.yaml"))
	assert.FileExists(t, filepath.Join(customerLegacyDir, "values.generated.yaml"))
	assert.FileExists(t, filepath.Join(customerCurrentDir, "values.yaml"))
	assert.NoFileExists(t, filepath.Join(customerCurrentDir, "values.generated.yaml"))
	assert.FileExists(t, filepath.Join(managedLegacyDir, "values.yaml"))
	assert.NoFileExists(t, filepath.Join(managedLegacyDir, "values.generated.yaml"))
	assert.FileExists(t, filepath.Join(managedCurrentDir, "values.yaml"))
	assert.NoFileExists(t, filepath.Join(managedCurrentDir, "values.generated.yaml"))
	assert.FileExists(t, filepath.Join(unrelatedDir, "values.yaml"))
	assert.NoFileExists(t, filepath.Join(unrelatedDir, "values.generated.yaml"))
}

func TestMigrateV1Alpha2ClusterRejectsNonObjectRepos(t *testing.T) {
	tests := []struct {
		name     string
		protocol string
		wantErr  string
	}{
		{
			name:     "https repo must be an object",
			protocol: "https",
			wantErr:  "cannot migrate HTTPS repo: repo must be an object",
		},
		{
			name:     "oci repo must be an object",
			protocol: "oci",
			wantErr:  "cannot migrate OCI repo: repo must be an object",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cluster := map[string]any{
				"name": "test-cluster",
				"argocd": map[string]any{
					"repo": map[string]any{
						tt.protocol: "not-an-object",
					},
				},
			}

			err := migrateV1Alpha2Cluster(cluster, 0)
			require.Error(t, err)
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestMigrateV1Alpha2ConfigRejectsInvalidClusterName(t *testing.T) {
	config := map[string]any{
		"version": ConfigVersionV1Alpha2,
		"clusters": []any{
			map[string]any{
				"name": 123,
			},
		},
	}

	err := migrateV1Alpha2Config(t.TempDir(), config)
	require.Error(t, err)
	assert.ErrorContains(t, err, `clusters[0].name must be a non-empty string`)
}

func TestMigrateV1Alpha2RepoKeepsCurrentKeys(t *testing.T) {
	repo := map[string]any{
		"configs":    map[string]any{"url": "https://github.com/example/configs.git"},
		"components": map[string]any{"url": "https://github.com/example/components.git"},
	}

	require.NoError(t, migrateV1Alpha2Repo(repo))

	assert.Equal(t, map[string]any{"url": "https://github.com/example/configs.git"}, repo["configs"])
	assert.Equal(t, map[string]any{"url": "https://github.com/example/components.git"}, repo["components"])
	assert.NotContains(t, repo, "customer")
	assert.NotContains(t, repo, "managed")
}

func TestMigrateV1Alpha3Config(t *testing.T) {
	config := map[string]any{
		"version": ConfigVersionV1Alpha3,
		"clusters": []any{
			map[string]any{
				"name": "test-cluster",
				"services": map[string]any{
					"argocd": map[string]any{
						"status": "disabled",
					},
				},
			},
		},
	}

	require.NoError(t, migrateV1Alpha3Config(config))
	assert.Equal(t, ConfigVersionV1Alpha4, config["version"])

	cluster := config["clusters"].([]any)[0].(map[string]any)
	require.Contains(t, cluster, "catalogs")
	catalogs, ok := cluster["catalogs"].([]any)
	require.True(t, ok)
	require.NotEmpty(t, catalogs)

	catalog0, ok := catalogs[0].(string)
	require.True(t, ok)
	assert.Contains(t, catalog0, "oci://ghcr.io/kubara-io/catalogs/general:")

	assert.Equal(t, "disabled", cluster["argocd"].(map[string]any)["selfManaged"])
	assert.NotContains(t, cluster["services"], "argocd")
}

func TestMigrateV1Alpha6Config(t *testing.T) {
	config := map[string]any{
		"version": ConfigVersionV1Alpha6,
		"clusters": []any{
			map[string]any{
				"name": "hub-cluster",
				"type": "hub",
				"argocd": map[string]any{
					"selfManaged": "enabled",
					"repo": map[string]any{
						"git": map[string]any{
							"configs": map[string]any{
								"url":            "https://github.com/example/configs.git",
								"targetRevision": "main",
							},
							"components": map[string]any{
								"url":            "https://github.com/example/components.git",
								"targetRevision": "main",
							},
						},
					},
					"helmRepo": map[string]any{
						"url": "https://charts.example.com",
					},
					"clusterSecrets": map[string]any{
						"provider": "auto-rotator",
					},
				},
			},
			map[string]any{
				"name": "spoke-cluster",
				"type": "spoke",
				"argocd": map[string]any{
					"selfManaged": "disabled",
				},
			},
		},
	}

	require.NoError(t, migrateV1Alpha6Config(config))
	assert.Equal(t, ConfigVersionV1Alpha7, config["version"])

	gitops, ok := config["gitops"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "argocd", gitops["engine"])
	assert.Equal(t, "enabled", gitops["selfManaged"])
	assert.NotNil(t, gitops["repo"])
	assert.NotNil(t, gitops["helmRepo"])
	assert.Equal(t, map[string]any{"provider": "auto-rotator"}, gitops["clusterSecrets"])

	assert.NotContains(t, config, "defaultImagePullSecrets")
	assert.Equal(t, map[string]any{
		"defaultImagePullSecrets": map[string]any{
			"enabled": true,
			"secrets": []any{
				map[string]any{"name": "image-pull-secret"},
			},
		},
	}, config["config"])

	assert.NotContains(t, config, "clusters")

	hub, ok := config["hub"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "hub-cluster", hub["name"])
	assert.NotContains(t, hub, "argocd")
	assert.NotContains(t, hub, "type")

	spokes, ok := config["spokes"].([]any)
	require.True(t, ok)
	require.Len(t, spokes, 1)
	spoke := spokes[0].(map[string]any)
	assert.Equal(t, "spoke-cluster", spoke["name"])
	assert.NotContains(t, spoke, "argocd")
	assert.NotContains(t, spoke, "type")
}

func TestMigrateV1Alpha6Config_DefaultImagePullSecrets(t *testing.T) {
	wantDefault := map[string]any{
		"enabled": true,
		"secrets": []any{
			map[string]any{"name": DefaultImagePullSecretName},
		},
	}

	tests := []struct {
		name       string
		cfg        map[string]any
		wantConfig map[string]any
	}{
		{
			name: "initializes config.defaultImagePullSecrets on hub-without-clusters path",
			cfg: map[string]any{
				"version": ConfigVersionV1Alpha6,
				"hub":     map[string]any{"name": "hub-cluster", "type": "hub"},
			},
			wantConfig: map[string]any{
				"defaultImagePullSecrets": wantDefault,
			},
		},
		{
			name: "initializes config.defaultImagePullSecrets when config key is explicitly nil",
			cfg: map[string]any{
				"version": ConfigVersionV1Alpha6,
				"config":  nil,
				"hub":     map[string]any{"name": "hub-cluster"},
			},
			wantConfig: map[string]any{
				"defaultImagePullSecrets": wantDefault,
			},
		},
		{
			name: "initializes config.defaultImagePullSecrets when defaultImagePullSecrets key is explicitly nil",
			cfg: map[string]any{
				"version": ConfigVersionV1Alpha6,
				"config": map[string]any{
					"defaultImagePullSecrets": nil,
				},
				"hub": map[string]any{"name": "hub-cluster"},
			},
			wantConfig: map[string]any{
				"defaultImagePullSecrets": wantDefault,
			},
		},
		{
			name: "preserves existing config.defaultImagePullSecrets and sibling keys if already configured",
			cfg: map[string]any{
				"version": ConfigVersionV1Alpha6,
				"config": map[string]any{
					"defaultImagePullSecrets": map[string]any{"enabled": false},
					"other":                   "value",
				},
				"hub": map[string]any{"name": "hub-cluster"},
			},
			wantConfig: map[string]any{
				"defaultImagePullSecrets": map[string]any{"enabled": false},
				"other":                   "value",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.NoError(t, migrateV1Alpha6Config(tt.cfg))
			assert.NotContains(t, tt.cfg, "defaultImagePullSecrets")
			assert.Equal(t, tt.wantConfig, tt.cfg["config"])
		})
	}
}

func TestMigrateV1Alpha6ConfigErrors(t *testing.T) {
	tests := []struct {
		name    string
		config  map[string]any
		wantErr string
	}{
		{
			name: "no clusters",
			config: map[string]any{
				"version": ConfigVersionV1Alpha6,
			},
			wantErr: "no clusters found",
		},
		{
			name: "no hub cluster",
			config: map[string]any{
				"version": ConfigVersionV1Alpha6,
				"clusters": []any{
					map[string]any{
						"name": "spoke-only",
						"type": "spoke",
					},
				},
			},
			wantErr: "no hub cluster found",
		},
		{
			name: "multiple hub clusters",
			config: map[string]any{
				"version": ConfigVersionV1Alpha6,
				"clusters": []any{
					map[string]any{"name": "hub-1", "type": "hub"},
					map[string]any{"name": "hub-2", "type": "hub"},
				},
			},
			wantErr: "multiple hub clusters found",
		},
		{
			name: "invalid cluster type",
			config: map[string]any{
				"version": ConfigVersionV1Alpha6,
				"clusters": []any{
					map[string]any{"name": "weird", "type": "edge"},
				},
			},
			wantErr: "invalid type",
		},
		{
			name: "hub without argocd",
			config: map[string]any{
				"version": ConfigVersionV1Alpha6,
				"clusters": []any{
					map[string]any{"name": "hub-1", "type": "hub"},
				},
			},
			wantErr: "no argocd configuration found on hub cluster",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := migrateV1Alpha6Config(tt.config)
			require.Error(t, err)
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
}
