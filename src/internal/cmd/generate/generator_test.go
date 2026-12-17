package generate

import (
	"path/filepath"
	"testing"

	"github.com/kubara-io/kubara/internal/catalog"
	"github.com/kubara-io/kubara/internal/config"
	"github.com/kubara-io/kubara/internal/render"
	"github.com/kubara-io/kubara/internal/service"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildEnabledServiceTemplatePathPredicate_SkipsDisabledConfigsService(t *testing.T) {
	predicate := buildServiceTemplateFilter(
		config.Cluster{
			Services: service.Services{
				"loki": {Status: service.StatusDisabled},
			},
		},
		catalog.Catalog{
			Services: map[string]catalog.ServiceDefinition{
				"loki": {
					Spec: catalog.ServiceSpec{
						ChartPath: "loki",
					},
				},
			},
		},
	)

	assert.False(t, predicate(filepath.Join(render.DefaultPlatformConfigsPath, render.Helm.String(), "loki", "values.generated.yaml.tplt")))
}

func TestBuildEnabledServiceTemplatePathPredicate_AlwaysIncludesBootstrapServiceTemplates(t *testing.T) {
	predicate := buildServiceTemplateFilter(
		config.Cluster{},
		catalog.Catalog{
			Services: map[string]catalog.ServiceDefinition{
				"argo-cd": {
					Spec: catalog.ServiceSpec{
						ChartPath: "argo-cd",
					},
				},
			},
		},
	)

	assert.True(t, predicate(filepath.Join(render.DefaultPlatformConfigsPath, render.Helm.String(), "argo-cd", "values.generated.yaml.tplt")))
}

func TestBuildTemplateContext_IncludesEmptyHelmRepoWhenUnconfigured(t *testing.T) {
	context, err := buildTemplateContext(config.Cluster{
		Type: config.Hub,
	}, buildContext{
		GitOps: &config.GitOps{
			Repo: config.RepoProto{
				Git: &config.RepoType{},
			},
		},
	})

	if !assert.NoError(t, err) {
		return
	}

	cluster := context["cluster"].(map[string]any)
	argocd := cluster["argocd"].(map[string]any)
	assert.Equal(t, map[string]any{"url": ""}, argocd["helmRepo"])
}

func TestBuildTemplateContext_SucceedsForSpokeWithoutArgoCD(t *testing.T) {
	context, err := buildTemplateContext(config.Cluster{
		Name: "spoke-1",
		Type: config.Spoke,
	}, buildContext{})

	require.NoError(t, err)
	cluster := context["cluster"].(map[string]any)
	assert.Nil(t, cluster["argocd"])
}

func TestBuildEnabledServiceTemplatePathPredicate_SkipsHubOnlyBootstrapServiceForSpoke(t *testing.T) {
	predicate := buildServiceTemplateFilter(
		config.Cluster{
			Type: config.Spoke,
		},
		catalog.Catalog{
			Services: map[string]catalog.ServiceDefinition{
				"argo-cd": {
					Spec: catalog.ServiceSpec{
						ChartPath:    "argo-cd",
						ClusterTypes: []string{"hub"},
					},
				},
				"cluster-credential-rotator": {
					Spec: catalog.ServiceSpec{
						ChartPath:    "cluster-credential-rotator",
						ClusterTypes: []string{"hub"},
					},
				},
			},
		},
	)

	assert.False(t, predicate(filepath.Join(render.DefaultPlatformConfigsPath, render.Helm.String(), "argo-cd", "values.generated.yaml.tplt")))
	assert.False(t, predicate(filepath.Join(render.DefaultPlatformConfigsPath, render.Helm.String(), "cluster-credential-rotator", "values.generated.yaml.tplt")))
}

func TestBuildTemplateContext_IncludesGitOpsNamespace(t *testing.T) {
	context, err := buildTemplateContext(config.Cluster{
		Name: "test-hub",
		Type: config.Hub,
	}, buildContext{
		GitOps: &config.GitOps{
			Engine:      config.GitOpsEngineArgoCD,
			SelfManaged: config.ArgoCDSelfManagedEnabled,
			Repo: config.RepoProto{
				Git: &config.RepoType{
					Configs: config.Repository{
						URL: "https://git.example.com/configs.git",
					},
				},
			},
		},
	})

	require.NoError(t, err)
	gitops, ok := context["gitops"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "argocd", gitops["engine"])
	assert.Equal(t, "enabled", gitops["selfManaged"])
}

func TestBuildTemplateContext_SynthesizesClusterArgoCDFromGitOps(t *testing.T) {
	context, err := buildTemplateContext(config.Cluster{
		Name: "test-hub",
		Type: config.Hub,
	}, buildContext{
		GitOps: &config.GitOps{
			Engine:      config.GitOpsEngineArgoCD,
			SelfManaged: config.ArgoCDSelfManagedEnabled,
			Repo: config.RepoProto{
				Git: &config.RepoType{
					Configs: config.Repository{
						URL: "https://git.example.com/configs.git",
					},
				},
			},
		},
	})

	require.NoError(t, err)
	cluster, ok := context["cluster"].(map[string]any)
	require.True(t, ok)
	argocd, ok := cluster["argocd"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "enabled", argocd["selfManaged"])
	repo, ok := argocd["repo"].(map[string]any)
	require.True(t, ok)
	git, ok := repo["git"].(map[string]any)
	require.True(t, ok)
	configs, ok := git["configs"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "https://git.example.com/configs.git", configs["url"])
	assert.Equal(t, config.Hub, cluster["type"])
}

func TestBuildTemplateContext_IncludesSpokesAndGitOpsOverrides(t *testing.T) {
	spoke := config.SpokeCluster{
		Cluster: config.Cluster{
			Name:    "spoke-staging",
			Type:    config.Spoke,
			Stage:   "staging",
			DNSName: "spoke-staging.example.com",
		},
		GitOpsOverrides: &config.GitOpsOverrides{
			TargetRevision: "stage-branch",
			Path:           "clusters/spoke-staging",
		},
	}

	hubCtx, err := buildTemplateContext(config.Cluster{
		Name: "test-hub",
		Type: config.Hub,
	}, buildContext{
		Spokes: []config.SpokeCluster{spoke},
		GitOps: &config.GitOps{
			Engine:      config.GitOpsEngineArgoCD,
			SelfManaged: config.GitOpsSelfManagedEnabled,
			Repo: config.RepoProto{
				Git: &config.RepoType{
					Configs: config.Repository{URL: "https://git.example.com/configs.git", TargetRevision: "main"},
				},
			},
		},
	})
	require.NoError(t, err)

	spokes, ok := hubCtx["spokes"].([]any)
	require.True(t, ok)
	require.Len(t, spokes, 1)
	spoke0, ok := spokes[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "spoke-staging", spoke0["name"])
	assert.Equal(t, config.Spoke, spoke0["type"])
	overrides, ok := spoke0["gitopsOverrides"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "stage-branch", overrides["targetRevision"])
	assert.Equal(t, "clusters/spoke-staging", overrides["path"])

	spokeCtx, err := buildTemplateContext(spoke.Cluster, buildContext{
		GitOpsOverrides: spoke.GitOpsOverrides,
	})
	require.NoError(t, err)
	spokeCluster := spokeCtx["cluster"].(map[string]any)
	assert.Equal(t, config.Spoke, spokeCluster["type"])
	spokeOverrides, ok := spokeCluster["gitopsOverrides"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "stage-branch", spokeOverrides["targetRevision"])
	assert.Equal(t, "clusters/spoke-staging", spokeOverrides["path"])
}

func TestBuildTemplateContext_ResolvesClusterImagePullSecrets(t *testing.T) {
	defaultEnabled := &config.DefaultImagePullSecrets{
		Enabled: true,
		Secrets: []config.ImagePullSecretReference{
			{Name: "corp-registry"},
		},
	}
	defaultDisabled := &config.DefaultImagePullSecrets{
		Enabled: false,
	}

	gitops := &config.GitOps{
		Engine:      config.GitOpsEngineArgoCD,
		SelfManaged: config.GitOpsSelfManagedEnabled,
		Repo: config.RepoProto{
			Git: &config.RepoType{
				Configs: config.Repository{URL: "https://git.example.com/configs.git"},
			},
		},
	}

	tests := []struct {
		name     string
		cluster  config.Cluster
		defaults *config.DefaultImagePullSecrets
		want     []any
	}{
		{
			name:     "omitted cluster and omitted defaults resolves to non-nil empty array",
			cluster:  config.Cluster{Name: "hub", Type: config.Hub},
			defaults: nil,
			want:     []any{},
		},
		{
			name: "inherit with disabled defaults resolves to non-nil empty array",
			cluster: config.Cluster{
				Name: "hub",
				Type: config.Hub,
				Config: &config.ClusterConfig{
					ImagePullSecrets: &config.ClusterImagePullSecrets{Mode: config.ImagePullSecretsModeInherit},
				},
			},
			defaults: defaultDisabled,
			want:     []any{},
		},
		{
			name: "inherit with enabled defaults resolves to default secrets",
			cluster: config.Cluster{
				Name: "hub",
				Type: config.Hub,
				Config: &config.ClusterConfig{
					ImagePullSecrets: &config.ClusterImagePullSecrets{Mode: config.ImagePullSecretsModeInherit},
				},
			},
			defaults: defaultEnabled,
			want:     []any{map[string]any{"name": "corp-registry"}},
		},
		{
			name: "disable with enabled defaults resolves to non-nil empty array",
			cluster: config.Cluster{
				Name: "spoke-public",
				Type: config.Spoke,
				Config: &config.ClusterConfig{
					ImagePullSecrets: &config.ClusterImagePullSecrets{Mode: config.ImagePullSecretsModeDisabled},
				},
			},
			defaults: defaultEnabled,
			want:     []any{},
		},
		{
			name: "override with multiple secrets resolves to cluster secrets",
			cluster: config.Cluster{
				Name: "spoke-private",
				Type: config.Spoke,
				Config: &config.ClusterConfig{
					ImagePullSecrets: &config.ClusterImagePullSecrets{
						Mode: config.ImagePullSecretsModeOverride,
						Secrets: []config.ImagePullSecretReference{
							{Name: "spoke-a"},
							{Name: "spoke-b"},
						},
					},
				},
			},
			defaults: defaultEnabled,
			want: []any{
				map[string]any{"name": "spoke-a"},
				map[string]any{"name": "spoke-b"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bctx := buildContext{
				DefaultImagePullSecrets: tt.defaults,
			}
			if tt.cluster.Type == config.Hub {
				bctx.GitOps = gitops
			}

			tmplCtx, err := buildTemplateContext(tt.cluster, bctx)
			require.NoError(t, err)
			assert.NotContains(t, tmplCtx, "defaultImagePullSecrets")
			assert.NotContains(t, tmplCtx, "config")

			clusterMap, ok := tmplCtx["cluster"].(map[string]any)
			require.True(t, ok)
			assert.NotContains(t, clusterMap, "imagePullSecrets")

			cfgMap, ok := clusterMap["config"].(map[string]any)
			require.True(t, ok, "cluster.config must always be present")
			rawSecrets, exists := cfgMap["imagePullSecrets"]
			require.True(t, exists, "cluster.config.imagePullSecrets must always be present")
			secrets, ok := rawSecrets.([]any)
			require.True(t, ok, "cluster.config.imagePullSecrets must be a resolved array, not raw config object")
			assert.NotNil(t, secrets, "cluster.config.imagePullSecrets must be non-nil")
			assert.Equal(t, tt.want, secrets)
		})
	}
}

func TestBuildTemplateContext_ResolvesSpokesImagePullSecrets(t *testing.T) {
	defaults := &config.DefaultImagePullSecrets{
		Enabled: true,
		Secrets: []config.ImagePullSecretReference{
			{Name: "corp-registry"},
		},
	}

	spokes := []config.SpokeCluster{
		{
			Cluster: config.Cluster{
				Name:    "spoke-inherit",
				Type:    config.Spoke,
				DNSName: "inherit.example.com",
			},
		},
		{
			Cluster: config.Cluster{
				Name:    "spoke-disable",
				Type:    config.Spoke,
				DNSName: "disable.example.com",
				Config: &config.ClusterConfig{
					ImagePullSecrets: &config.ClusterImagePullSecrets{Mode: config.ImagePullSecretsModeDisabled},
				},
			},
		},
		{
			Cluster: config.Cluster{
				Name:    "spoke-override",
				Type:    config.Spoke,
				DNSName: "override.example.com",
				Config: &config.ClusterConfig{
					ImagePullSecrets: &config.ClusterImagePullSecrets{
						Mode: config.ImagePullSecretsModeOverride,
						Secrets: []config.ImagePullSecretReference{
							{Name: "spoke-registry"},
							{Name: "mirror-registry"},
						},
					},
				},
			},
		},
	}

	hubCtx, err := buildTemplateContext(config.Cluster{
		Name: "hub",
		Type: config.Hub,
	}, buildContext{
		Spokes:                  spokes,
		DefaultImagePullSecrets: defaults,
		GitOps: &config.GitOps{
			Engine:      config.GitOpsEngineArgoCD,
			SelfManaged: config.GitOpsSelfManagedEnabled,
			Repo: config.RepoProto{
				Git: &config.RepoType{
					Configs: config.Repository{URL: "https://git.example.com/configs.git"},
				},
			},
		},
	})
	require.NoError(t, err)

	renderedSpokes, ok := hubCtx["spokes"].([]any)
	require.True(t, ok)
	require.Len(t, renderedSpokes, 3)

	wantBySpoke := [][]any{
		{map[string]any{"name": "corp-registry"}},
		{},
		{map[string]any{"name": "spoke-registry"}, map[string]any{"name": "mirror-registry"}},
	}

	for i, want := range wantBySpoke {
		spokeMap, ok := renderedSpokes[i].(map[string]any)
		require.True(t, ok)
		assert.NotContains(t, spokeMap, "imagePullSecrets")
		cfgMap, ok := spokeMap["config"].(map[string]any)
		require.True(t, ok, "spokes[%d].config must always be present", i)
		secrets, ok := cfgMap["imagePullSecrets"].([]any)
		require.True(t, ok, "spokes[%d].config.imagePullSecrets must be a resolved array", i)
		assert.NotNil(t, secrets, "spokes[%d].config.imagePullSecrets must be non-nil", i)
		assert.Equal(t, want, secrets)
	}
}
