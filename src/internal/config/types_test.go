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

func TestConfigDefaultImagePullSecrets(t *testing.T) {
	want := &DefaultImagePullSecrets{
		Enabled: true,
		Secrets: []ImagePullSecretReference{{Name: "corp-registry"}},
	}

	tests := []struct {
		name string
		cfg  *Config
		want *DefaultImagePullSecrets
	}{
		{
			name: "nil config receiver returns nil",
			cfg:  nil,
			want: nil,
		},
		{
			name: "nil spec.config returns nil",
			cfg:  &Config{},
			want: nil,
		},
		{
			name: "empty spec.config returns nil",
			cfg:  &Config{Config: &PlatformConfig{}},
			want: nil,
		},
		{
			name: "populated spec.config.defaultImagePullSecrets returns configured value",
			cfg: &Config{
				Config: &PlatformConfig{
					DefaultImagePullSecrets: want,
				},
			},
			want: want,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.cfg.DefaultImagePullSecrets())
		})
	}
}
