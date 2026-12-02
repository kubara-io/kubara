package config

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/kubara-io/kubara/internal/catalog"

	"github.com/kubara-io/libkubara/crdvalidate"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPlatformSetupCRDCompilesWithSelectedKubernetesVersion(t *testing.T) {
	validator, err := crdvalidate.Compile(bytes.NewReader(PlatformSetupCRD()))
	require.NoError(t, err)
	require.NotNil(t, validator)

	definition, err := crdvalidate.DecodeCRDBytes(PlatformSetupCRD())
	require.NoError(t, err)
	validatorFromDef, err := definition.Compile()
	require.NoError(t, err)
	require.NotNil(t, validatorFromDef)
}

func TestConfigStoreLoadsNormalizedPlatformSetup(t *testing.T) {
	legacy := createLoadedConfigStore(t, newValidTestConfig())
	data, err := platformSetupDocument(legacy.GetConfig(), "platform")
	require.NoError(t, err)

	path := filepath.Join(t.TempDir(), "platform-setup.yaml")
	require.NoError(t, os.WriteFile(path, data, 0o600))
	store := NewConfigStore(filepath.Dir(path), path, catalog.LoadOptions{})
	require.NoError(t, store.Load())
	assert.Equal(t, legacy.GetConfig(), store.GetConfig())
}

func TestPlatformSetupImagePullSecretsValidation(t *testing.T) {
	longValidName := "a"
	for len(longValidName) < 253 {
		longValidName += "a"
	}
	tooLongName := longValidName + "a"

	tests := []struct {
		name    string
		mutate  func(cfg *Config)
		wantErr string
	}{
		{
			name:   "both default and cluster omitted is valid",
			mutate: func(cfg *Config) {},
		},
		{
			name: "default disabled without secrets and cluster inherit is valid",
			mutate: func(cfg *Config) {
				cfg.DefaultImagePullSecrets = &DefaultImagePullSecrets{Enabled: false}
				cfg.Clusters[0].ImagePullSecrets = &ClusterImagePullSecrets{Mode: ImagePullSecretsModeInherit}
			},
		},
		{
			name: "default enabled with multiple DNS-1123 subdomain secrets is valid",
			mutate: func(cfg *Config) {
				cfg.DefaultImagePullSecrets = &DefaultImagePullSecrets{
					Enabled: true,
					Secrets: []ImagePullSecretReference{
						{Name: "corp-registry"},
						{Name: "registry.example.com"},
						{Name: longValidName},
					},
				}
			},
		},
		{
			name: "cluster override with multiple secrets is valid",
			mutate: func(cfg *Config) {
				cfg.Clusters[0].ImagePullSecrets = &ClusterImagePullSecrets{
					Mode: ImagePullSecretsModeOverride,
					Secrets: []ImagePullSecretReference{
						{Name: "hub-reg-a"},
						{Name: "hub-reg-b"},
					},
				}
			},
		},
		{
			name: "cluster disable is valid",
			mutate: func(cfg *Config) {
				cfg.DefaultImagePullSecrets = &DefaultImagePullSecrets{
					Enabled: true,
					Secrets: []ImagePullSecretReference{{Name: "corp-registry"}},
				}
				cfg.Clusters[0].ImagePullSecrets = &ClusterImagePullSecrets{Mode: ImagePullSecretsModeDisable}
			},
		},
		{
			name: "default enabled without secrets is rejected",
			mutate: func(cfg *Config) {
				cfg.DefaultImagePullSecrets = &DefaultImagePullSecrets{Enabled: true}
			},
			wantErr: "defaultImagePullSecrets.secrets must contain at least one secret when enabled is true",
		},
		{
			name: "default disabled with secrets is rejected",
			mutate: func(cfg *Config) {
				cfg.DefaultImagePullSecrets = &DefaultImagePullSecrets{
					Enabled: false,
					Secrets: []ImagePullSecretReference{{Name: "corp-registry"}},
				}
			},
			wantErr: "defaultImagePullSecrets.secrets must be omitted when enabled is false",
		},
		{
			name: "cluster override without secrets is rejected",
			mutate: func(cfg *Config) {
				cfg.Clusters[0].ImagePullSecrets = &ClusterImagePullSecrets{
					Mode: ImagePullSecretsModeOverride,
				}
			},
			wantErr: "imagePullSecrets.secrets must contain at least one secret when mode is override",
		},
		{
			name: "cluster inherit with secrets is rejected",
			mutate: func(cfg *Config) {
				cfg.Clusters[0].ImagePullSecrets = &ClusterImagePullSecrets{
					Mode:    ImagePullSecretsModeInherit,
					Secrets: []ImagePullSecretReference{{Name: "corp-registry"}},
				}
			},
			wantErr: "imagePullSecrets.secrets must only be set when mode is override",
		},
		{
			name: "cluster disable with secrets is rejected",
			mutate: func(cfg *Config) {
				cfg.Clusters[0].ImagePullSecrets = &ClusterImagePullSecrets{
					Mode:    ImagePullSecretsModeDisable,
					Secrets: []ImagePullSecretReference{{Name: "corp-registry"}},
				}
			},
			wantErr: "imagePullSecrets.secrets must only be set when mode is override",
		},
		{
			name: "invalid cluster mode is rejected",
			mutate: func(cfg *Config) {
				cfg.Clusters[0].ImagePullSecrets = &ClusterImagePullSecrets{
					Mode: ImagePullSecretsMode("custom"),
				}
			},
			wantErr: "mode",
		},
		{
			name: "duplicate secret names in default list are rejected",
			mutate: func(cfg *Config) {
				cfg.DefaultImagePullSecrets = &DefaultImagePullSecrets{
					Enabled: true,
					Secrets: []ImagePullSecretReference{
						{Name: "corp-registry"},
						{Name: "corp-registry"},
					},
				}
			},
			wantErr: "Duplicate value",
		},
		{
			name: "duplicate secret names in cluster override list are rejected",
			mutate: func(cfg *Config) {
				cfg.Clusters[0].ImagePullSecrets = &ClusterImagePullSecrets{
					Mode: ImagePullSecretsModeOverride,
					Secrets: []ImagePullSecretReference{
						{Name: "hub-registry"},
						{Name: "hub-registry"},
					},
				}
			},
			wantErr: "Duplicate value",
		},
		{
			name: "empty secret name is rejected",
			mutate: func(cfg *Config) {
				cfg.DefaultImagePullSecrets = &DefaultImagePullSecrets{
					Enabled: true,
					Secrets: []ImagePullSecretReference{{Name: ""}},
				}
			},
			wantErr: "name",
		},
		{
			name: "uppercase secret name is rejected",
			mutate: func(cfg *Config) {
				cfg.DefaultImagePullSecrets = &DefaultImagePullSecrets{
					Enabled: true,
					Secrets: []ImagePullSecretReference{{Name: "CorpRegistry"}},
				}
			},
			wantErr: "name",
		},
		{
			name: "backslash in secret name is rejected",
			mutate: func(cfg *Config) {
				cfg.DefaultImagePullSecrets = &DefaultImagePullSecrets{
					Enabled: true,
					Secrets: []ImagePullSecretReference{{Name: `my\secret`}},
				}
			},
			wantErr: "name",
		},
		{
			name: "secret name exceeding 253 characters is rejected",
			mutate: func(cfg *Config) {
				cfg.DefaultImagePullSecrets = &DefaultImagePullSecrets{
					Enabled: true,
					Secrets: []ImagePullSecretReference{{Name: tooLongName}},
				}
			},
			wantErr: "name",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := newValidTestConfig()
			tt.mutate(cfg)

			data, err := platformSetupDocument(cfg, "platform")
			require.NoError(t, err)

			_, err = decodePlatformSetup(data)
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestPlatformSetupImagePullSecretsCRDDefaults(t *testing.T) {
	raw := []byte(`apiVersion: kubara.io/v1alpha7
kind: PlatformSetup
metadata:
  name: platform
spec:
  defaultImagePullSecrets: {}
  clusters:
    - name: hub
      type: hub
      stage: dev
      dnsName: hub.example.com
      imagePullSecrets: {}
      argocd:
        repo:
          git:
            configs:
              url: https://github.com/example/configs.git
            components:
              url: https://github.com/example/components.git
      services: {}
`)
	cfg, err := decodePlatformSetup(raw)
	require.NoError(t, err)
	require.NotNil(t, cfg.DefaultImagePullSecrets)
	assert.False(t, cfg.DefaultImagePullSecrets.Enabled)
	require.Len(t, cfg.Clusters, 1)
	require.NotNil(t, cfg.Clusters[0].ImagePullSecrets)
	assert.Equal(t, ImagePullSecretsModeInherit, cfg.Clusters[0].ImagePullSecrets.Mode)
}

func TestPlatformSetupImagePullSecretsRejectsEmptySecretsWhenForbidden(t *testing.T) {
	tests := []struct {
		name    string
		yaml    string
		wantErr string
	}{
		{
			name: "default disabled with empty secrets slice",
			yaml: `apiVersion: kubara.io/v1alpha7
kind: PlatformSetup
metadata:
  name: platform
spec:
  defaultImagePullSecrets:
    enabled: false
    secrets: []
  clusters:
    - name: hub
      type: hub
      stage: dev
      dnsName: hub.example.com
      argocd:
        repo:
          git:
            configs:
              url: https://github.com/example/configs.git
            components:
              url: https://github.com/example/components.git
      services: {}
`,
			wantErr: "defaultImagePullSecrets.secrets must be omitted when enabled is false",
		},
		{
			name: "cluster disable with empty secrets slice",
			yaml: `apiVersion: kubara.io/v1alpha7
kind: PlatformSetup
metadata:
  name: platform
spec:
  clusters:
    - name: hub
      type: hub
      stage: dev
      dnsName: hub.example.com
      imagePullSecrets:
        mode: disable
        secrets: []
      argocd:
        repo:
          git:
            configs:
              url: https://github.com/example/configs.git
            components:
              url: https://github.com/example/components.git
      services: {}
`,
			wantErr: "imagePullSecrets.secrets must only be set when mode is override",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := decodePlatformSetup([]byte(tt.yaml))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}
