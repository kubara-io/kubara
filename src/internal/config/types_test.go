package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTerraformProviderIsSupported(t *testing.T) {
	for _, provider := range SupportedTerraformProviders() {
		assert.True(t, provider.IsSupported(), "listed provider %q must be supported", provider)
	}

	assert.False(t, TerraformProviderNone.IsSupported())
	assert.False(t, TerraformProvider("unknown").IsSupported())
}

func TestResolveImagePullSecrets(t *testing.T) {
	defaultSecrets := []ImagePullSecretReference{
		{Name: "corp-registry"},
		{Name: "partner-registry"},
	}
	overrideSecrets := []ImagePullSecretReference{
		{Name: "spoke-registry"},
	}

	tests := []struct {
		name        string
		defaults    *DefaultImagePullSecrets
		cluster     Cluster
		wantSecrets []ImagePullSecretReference
		wantSource  ImagePullSecretsSource
		wantSingle  string
		wantHasOne  bool
	}{
		{
			name:        "both omitted resolves to disabled via platform default",
			defaults:    nil,
			cluster:     Cluster{Name: "hub"},
			wantSecrets: []ImagePullSecretReference{},
			wantSource:  ImagePullSecretsSourceDefaultDisabled,
		},
		{
			name:        "explicit disabled default and omitted cluster resolves to disabled via platform default",
			defaults:    &DefaultImagePullSecrets{Enabled: false},
			cluster:     Cluster{Name: "hub"},
			wantSecrets: []ImagePullSecretReference{},
			wantSource:  ImagePullSecretsSourceDefaultDisabled,
		},
		{
			name:     "explicit disabled default and explicit inherit resolves to disabled via platform default",
			defaults: &DefaultImagePullSecrets{Enabled: false},
			cluster: Cluster{
				Name:             "hub",
				ImagePullSecrets: &ClusterImagePullSecrets{Mode: ImagePullSecretsModeInherit},
			},
			wantSecrets: []ImagePullSecretReference{},
			wantSource:  ImagePullSecretsSourceDefaultDisabled,
		},
		{
			name:     "enabled default and omitted cluster inherits platform default",
			defaults: &DefaultImagePullSecrets{Enabled: true, Secrets: defaultSecrets},
			cluster:  Cluster{Name: "hub"},
			wantSecrets: []ImagePullSecretReference{
				{Name: "corp-registry"},
				{Name: "partner-registry"},
			},
			wantSource: ImagePullSecretsSourceDefault,
		},
		{
			name:     "enabled default and explicit inherit inherits platform default",
			defaults: &DefaultImagePullSecrets{Enabled: true, Secrets: defaultSecrets},
			cluster: Cluster{
				Name:             "hub",
				ImagePullSecrets: &ClusterImagePullSecrets{Mode: ImagePullSecretsModeInherit},
			},
			wantSecrets: []ImagePullSecretReference{
				{Name: "corp-registry"},
				{Name: "partner-registry"},
			},
			wantSource: ImagePullSecretsSourceDefault,
		},
		{
			name:     "cluster disable opts out of enabled platform default",
			defaults: &DefaultImagePullSecrets{Enabled: true, Secrets: defaultSecrets},
			cluster: Cluster{
				Name:             "spoke-public",
				ImagePullSecrets: &ClusterImagePullSecrets{Mode: ImagePullSecretsModeDisable},
			},
			wantSecrets: []ImagePullSecretReference{},
			wantSource:  ImagePullSecretsSourceClusterDisabled,
		},
		{
			name:     "cluster override replaces enabled platform default",
			defaults: &DefaultImagePullSecrets{Enabled: true, Secrets: defaultSecrets},
			cluster: Cluster{
				Name: "spoke-private",
				ImagePullSecrets: &ClusterImagePullSecrets{
					Mode:    ImagePullSecretsModeOverride,
					Secrets: overrideSecrets,
				},
			},
			wantSecrets: []ImagePullSecretReference{{Name: "spoke-registry"}},
			wantSource:  ImagePullSecretsSourceClusterOverride,
			wantSingle:  "spoke-registry",
			wantHasOne:  true,
		},
		{
			name:     "cluster override works when platform default is omitted",
			defaults: nil,
			cluster: Cluster{
				Name: "spoke-private",
				ImagePullSecrets: &ClusterImagePullSecrets{
					Mode:    ImagePullSecretsModeOverride,
					Secrets: overrideSecrets,
				},
			},
			wantSecrets: []ImagePullSecretReference{{Name: "spoke-registry"}},
			wantSource:  ImagePullSecretsSourceClusterOverride,
			wantSingle:  "spoke-registry",
			wantHasOne:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ResolveImagePullSecrets(tt.defaults, tt.cluster)
			assert.Equal(t, tt.wantSecrets, got.Secrets)
			assert.NotNil(t, got.Secrets)
			assert.Equal(t, tt.wantSource, got.Source)
			singleName, hasOne := got.SingleSecretName()
			assert.Equal(t, tt.wantSingle, singleName)
			assert.Equal(t, tt.wantHasOne, hasOne)

			// Verify returned slice is decoupled from input slices.
			if len(got.Secrets) > 0 {
				got.Secrets[0].Name = "mutated"
				if tt.defaults != nil && len(tt.defaults.Secrets) > 0 {
					assert.NotEqual(t, "mutated", tt.defaults.Secrets[0].Name)
				}
				if tt.cluster.ImagePullSecrets != nil && len(tt.cluster.ImagePullSecrets.Secrets) > 0 {
					assert.NotEqual(t, "mutated", tt.cluster.ImagePullSecrets.Secrets[0].Name)
				}
			}
		})
	}
}

func TestResolvedImagePullSecretsTemplateValue(t *testing.T) {
	empty := ResolveImagePullSecrets(nil, Cluster{Name: "hub"})
	assert.Equal(t, []map[string]any{}, empty.TemplateValue())
	assert.Empty(t, empty.Names())

	populated := ResolveImagePullSecrets(
		&DefaultImagePullSecrets{
			Enabled: true,
			Secrets: []ImagePullSecretReference{
				{Name: "corp-registry"},
				{Name: "backup-registry"},
			},
		},
		Cluster{Name: "hub"},
	)
	assert.Equal(t, []map[string]any{
		{"name": "corp-registry"},
		{"name": "backup-registry"},
	}, populated.TemplateValue())
	assert.Equal(t, []string{"corp-registry", "backup-registry"}, populated.Names())
}
