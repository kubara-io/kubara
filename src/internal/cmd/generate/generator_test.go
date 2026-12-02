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
		ArgoCD: &config.ArgoCD{
			Repo: config.RepoProto{
				Git: &config.RepoType{},
			},
		},
	}, buildContext{})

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

func TestBuildTemplateContext_ResolvesImagePullSecretsForClusterAndSpokes(t *testing.T) {
	defaults := &config.DefaultImagePullSecrets{
		Enabled: true,
		Secrets: []config.ImagePullSecretReference{
			{Name: "corp-registry"},
		},
	}

	hub := config.Cluster{
		Name: "hub",
		Type: config.Hub,
	}
	spokeInherit := config.Cluster{
		Name:             "spoke-inherit",
		Type:             config.Spoke,
		ImagePullSecrets: &config.ClusterImagePullSecrets{Mode: config.ImagePullSecretsModeInherit},
	}
	spokeDisable := config.Cluster{
		Name:             "spoke-disable",
		Type:             config.Spoke,
		ImagePullSecrets: &config.ClusterImagePullSecrets{Mode: config.ImagePullSecretsModeDisable},
	}
	spokeOverride := config.Cluster{
		Name: "spoke-override",
		Type: config.Spoke,
		ImagePullSecrets: &config.ClusterImagePullSecrets{
			Mode: config.ImagePullSecretsModeOverride,
			Secrets: []config.ImagePullSecretReference{
				{Name: "spoke-reg-a"},
				{Name: "spoke-reg-b"},
			},
		},
	}

	t.Run("hub inherits defaults and exposes resolved lists on spokes", func(t *testing.T) {
		ctx, err := buildTemplateContext(hub, buildContext{
			Clusters:                []config.Cluster{hub, spokeInherit, spokeDisable, spokeOverride},
			DefaultImagePullSecrets: defaults,
		})
		require.NoError(t, err)

		clusterMap := ctx["cluster"].(map[string]any)
		assert.Equal(t, []any{map[string]any{"name": "corp-registry"}}, clusterMap["imagePullSecrets"])

		spokes := ctx["spokes"].([]any)
		require.Len(t, spokes, 3)
		assert.Equal(t, []any{map[string]any{"name": "corp-registry"}}, spokes[0].(map[string]any)["imagePullSecrets"])
		assert.Equal(t, []any{}, spokes[1].(map[string]any)["imagePullSecrets"])
		assert.Equal(t, []any{map[string]any{"name": "spoke-reg-a"}, map[string]any{"name": "spoke-reg-b"}}, spokes[2].(map[string]any)["imagePullSecrets"])
	})

	t.Run("disabled default exposes empty slice rather than nil", func(t *testing.T) {
		ctx, err := buildTemplateContext(spokeInherit, buildContext{
			DefaultImagePullSecrets: &config.DefaultImagePullSecrets{Enabled: false},
		})
		require.NoError(t, err)

		clusterMap := ctx["cluster"].(map[string]any)
		secrets, ok := clusterMap["imagePullSecrets"].([]any)
		require.True(t, ok, "expected []any for imagePullSecrets")
		assert.NotNil(t, secrets)
		assert.Empty(t, secrets)
	})
}
