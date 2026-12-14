package generate

import (
	"os"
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
		config.GitOpsEngineArgoCD,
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
				"flux": {
					Spec: catalog.ServiceSpec{
						ChartPath: "flux",
					},
				},
			},
		},
		config.GitOpsEngineArgoCD,
	)

	assert.True(t, predicate(filepath.Join(render.DefaultPlatformConfigsPath, render.Helm.String(), "argo-cd", "values.generated.yaml.tplt")))
	assert.False(t, predicate(filepath.Join(render.DefaultPlatformConfigsPath, render.Helm.String(), "flux", "values.generated.yaml.tplt")))
}

func TestBuildEnabledServiceTemplatePathPredicate_SelectsActiveGitOpsEngine(t *testing.T) {
	cat := catalog.Catalog{
		Services: map[string]catalog.ServiceDefinition{
			"argo-cd": {Spec: catalog.ServiceSpec{ChartPath: "argo-cd"}},
			"flux":    {Spec: catalog.ServiceSpec{ChartPath: "flux"}},
			"bootstrap-crds": {
				Spec: catalog.ServiceSpec{ChartPath: "bootstrap-crds"},
			},
		},
	}

	predicate := buildServiceTemplateFilter(config.Cluster{}, cat, config.GitOpsEngineFlux)

	assert.True(t, predicate(filepath.Join(render.DefaultPlatformConfigsPath, render.Helm.String(), "flux", "values.generated.yaml.tplt")))
	assert.False(t, predicate(filepath.Join(render.DefaultPlatformConfigsPath, render.Helm.String(), "argo-cd", "values.generated.yaml.tplt")))
	assert.True(t, predicate(filepath.Join(render.DefaultPlatformComponentsPath, render.Helm.String(), "bootstrap-crds", "Chart.yaml")))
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
		config.GitOpsEngineArgoCD,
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

func TestDiscoverExtraValuesFiles(t *testing.T) {
	tmpDir := t.TempDir()
	chartDir := filepath.Join(tmpDir, "hub-1", "helm", "cert-manager")
	require.NoError(t, os.MkdirAll(chartDir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(chartDir, "values.generated.yaml"), []byte("{}"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(chartDir, "additional-values.yaml"), []byte("{}"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(chartDir, "values-z.yaml"), []byte("{}"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(chartDir, "values-additional.yaml"), []byte("{}"), 0o600))

	got := discoverExtraValuesFiles(tmpDir, "hub-1")
	assert.Equal(t, map[string][]string{
		"cert-manager": {"additional-values.yaml", "values-additional.yaml", "values-z.yaml"},
	}, got)
	assert.Empty(t, discoverExtraValuesFiles(tmpDir, "missing-cluster"))
}
