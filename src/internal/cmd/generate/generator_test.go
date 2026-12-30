package generate

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/kubara-io/kubara/internal/catalog"
	"github.com/kubara-io/kubara/internal/config"
	"github.com/kubara-io/kubara/internal/render"
	"github.com/kubara-io/kubara/internal/service"
	"github.com/kubara-io/kubara/internal/testutil"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildEnabledServiceTemplatePathPredicate_SkipsDisabledConfigsService(t *testing.T) {
	predicate, err := buildServiceTemplateFilter(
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
	require.NoError(t, err)

	assert.False(t, predicate(filepath.Join(render.DefaultPlatformConfigsPath, render.Helm.String(), "loki", "values.generated.yaml.tplt")))
}

func TestBuildEnabledServiceTemplatePathPredicate_AlwaysIncludesBootstrapServiceTemplates(t *testing.T) {
	predicate, err := buildServiceTemplateFilter(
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
	require.NoError(t, err)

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

	predicate, err := buildServiceTemplateFilter(config.Cluster{}, cat, config.GitOpsEngineFlux)
	require.NoError(t, err)

	assert.True(t, predicate(filepath.Join(render.DefaultPlatformConfigsPath, render.Helm.String(), "flux", "values.generated.yaml.tplt")))
	assert.False(t, predicate(filepath.Join(render.DefaultPlatformConfigsPath, render.Helm.String(), "argo-cd", "values.generated.yaml.tplt")))
	assert.True(t, predicate(filepath.Join(render.DefaultPlatformComponentsPath, render.Helm.String(), "bootstrap-crds", "Chart.yaml")))
}

func TestBuildServiceTemplateFilter_ReturnsErrorForUnsupportedEngine(t *testing.T) {
	_, err := buildServiceTemplateFilter(config.Cluster{}, catalog.Catalog{}, config.GitOpsEngine("unknown"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unsupported GitOps engine "unknown"`)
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

func TestBuildTemplateContext_HubWithoutGitOpsReturnsHelpfulError(t *testing.T) {
	_, err := buildTemplateContext(config.Cluster{
		Name: "hub-1",
		Type: config.Hub,
	}, buildContext{})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "hub-1")
	assert.Contains(t, err.Error(), "spec.gitops")
	assert.Contains(t, err.Error(), "argocd")
	assert.Contains(t, err.Error(), "flux")
}

func TestBuildEnabledServiceTemplatePathPredicate_SkipsHubOnlyBootstrapServiceForSpoke(t *testing.T) {
	predicate, err := buildServiceTemplateFilter(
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
	require.NoError(t, err)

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
	// Include glob metacharacters in parent directory to verify ReadDir avoids filepath.Glob pitfalls.
	tmpDir := filepath.Join(t.TempDir(), "work[1]")
	chartDir := filepath.Join(tmpDir, "hub-1", "helm", "cert-manager")
	require.NoError(t, os.MkdirAll(chartDir, 0o750))
	require.NoError(t, os.MkdirAll(filepath.Join(chartDir, "values-dir.yaml"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(chartDir, "values.generated.yaml"), []byte("{}"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(chartDir, "additional-values.yaml"), []byte("{}"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(chartDir, "values-z.yaml"), []byte("{}"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(chartDir, "values-additional.yaml"), []byte("{}"), 0o600))

	got := discoverExtraValuesFiles(tmpDir, "hub-1")
	assert.Equal(t, map[string][]string{
		"cert-manager": {"values-additional.yaml", "values-z.yaml"},
	}, got)
	assert.Empty(t, discoverExtraValuesFiles(tmpDir, "missing-cluster"))
}

func TestRun_FailsWhenActiveGitOpsEngineMissingFromBootstrapCatalog(t *testing.T) {
	workDir := t.TempDir()
	bootstrapPath, generalPath, err := testutil.CreateCatalogFixtures(filepath.Join(workDir, "catalogs"))
	require.NoError(t, err)

	// Fixture bootstrap catalog contains argo-cd and bootstrap-crds, but no flux service.
	configPath := filepath.Join(workDir, "config.yaml")
	cfg := "apiVersion: kubara.io/v1alpha7\nkind: PlatformSetup\nmetadata:\n  name: platform\nspec:\n  bootstrapCatalog: " + bootstrapPath + "\n  gitops:\n    engine: flux\n    selfManaged: enabled\n    repo:\n      git:\n        configs:\n          url: https://git.example.com/configs.git\n          targetRevision: main\n        components:\n          url: https://git.example.com/components.git\n          targetRevision: main\n  hub:\n    name: hub-1\n    stage: dev\n    dnsName: hub.example.com\n    terraform:\n      provider: stackit\n      projectId: proj-1\n      kubernetesType: ske\n      kubernetesVersion: \"1.30\"\n      dns:\n        name: hub.example.com\n        email: admin@example.com\n    catalogs:\n      - " + generalPath + "\n    services:\n      cert-manager:\n        status: enabled\n"
	require.NoError(t, os.WriteFile(configPath, []byte(cfg), 0o600))

	helmOpts := &Options{
		TemplateType:       render.Helm,
		CWD:                workDir,
		ConfigFilePath:     configPath,
		PlatformComponents: filepath.Join(workDir, "platform-components"),
		PlatformConfigs:    filepath.Join(workDir, "platform-configs"),
	}
	err = helmOpts.Run()
	require.Error(t, err)
	assert.Contains(t, err.Error(), `bootstrap service "flux"`)
	assert.Contains(t, err.Error(), "spec.bootstrapCatalog")

	// Terraform-only generation must not require the Helm GitOps engine service.
	tfOpts := &Options{
		TemplateType:       render.Terraform,
		CWD:                workDir,
		ConfigFilePath:     configPath,
		PlatformComponents: filepath.Join(workDir, "platform-components"),
		PlatformConfigs:    filepath.Join(workDir, "platform-configs"),
	}
	require.NoError(t, tfOpts.Run())
}

func TestRemoveStaleTemplateFiles(t *testing.T) {
	tmpDir := t.TempDir()
	staleFile := filepath.Join(tmpDir, "stale.yaml")
	keptFile := filepath.Join(tmpDir, "kept.yaml")
	require.NoError(t, os.WriteFile(staleFile, []byte("old: true\n"), 0o600))
	require.NoError(t, os.WriteFile(keptFile, []byte("new: true\n"), 0o600))

	// Dry-run must not delete stale files.
	dryOpts := &Options{DryRun: true}
	require.NoError(t, dryOpts.removeStaleTemplateFiles([]string{staleFile}))
	assert.FileExists(t, staleFile)

	// Real run removes stale files and ignores already-missing paths.
	opts := &Options{DryRun: false}
	require.NoError(t, opts.removeStaleTemplateFiles([]string{staleFile, filepath.Join(tmpDir, "missing.yaml")}))
	assert.NoFileExists(t, staleFile)
	assert.FileExists(t, keptFile)
}

func TestRun_DeletesStaleFileWhenTemplateRendersEmpty(t *testing.T) {
	workDir := t.TempDir()
	bootstrapPath, generalPath, err := testutil.CreateCatalogFixtures(filepath.Join(workDir, "catalogs"))
	require.NoError(t, err)

	// Add a template that renders content only when gitops.helmRepo.url is configured.
	optionalTpl := filepath.Join(bootstrapPath, "platform-configs", "helm", "argo-cd", "optional.yaml.tplt")
	require.NoError(t, os.WriteFile(optionalTpl, []byte("{{- if .gitops.helmRepo.url }}url: {{ .gitops.helmRepo.url }}\n{{- end }}"), 0o600))

	configPath := filepath.Join(workDir, "config.yaml")
	writeConfig := func(helmRepoBlock string) {
		cfg := "apiVersion: kubara.io/v1alpha7\nkind: PlatformSetup\nmetadata:\n  name: platform\nspec:\n  bootstrapCatalog: " + bootstrapPath + "\n  gitops:\n    engine: argocd\n    selfManaged: enabled\n    repo:\n      git:\n        configs:\n          url: https://git.example.com/configs.git\n          targetRevision: main\n        components:\n          url: https://git.example.com/components.git\n          targetRevision: main\n" + helmRepoBlock + "  hub:\n    name: hub-1\n    stage: dev\n    dnsName: hub.example.com\n    catalogs:\n      - " + generalPath + "\n    services:\n      cert-manager:\n        status: enabled\n"
		require.NoError(t, os.WriteFile(configPath, []byte(cfg), 0o600))
	}

	opts := &Options{
		TemplateType:       render.Helm,
		CWD:                workDir,
		ConfigFilePath:     configPath,
		PlatformComponents: filepath.Join(workDir, "platform-components"),
		PlatformConfigs:    filepath.Join(workDir, "platform-configs"),
	}
	optionalOut := filepath.Join(workDir, "platform-configs", "hub-1", "helm", "argo-cd", "optional.yaml")

	writeConfig("    helmRepo:\n      url: https://charts.example.com\n")
	require.NoError(t, opts.Run())
	assert.FileExists(t, optionalOut)

	writeConfig("")
	require.NoError(t, opts.Run())
	assert.NoFileExists(t, optionalOut)
}
