package bootstrap

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/kubara-io/kubara/internal/config"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
)

func TestCreateGitRepositorySecret(t *testing.T) {
	sm := &SecretManager{}

	tests := []struct {
		name       string
		cluster    *config.Cluster
		gitops     *config.GitOps
		creds      *Credentials
		wantName   string
		wantURL    string
		wantData   map[string]string
		unwantKeys []string
	}{
		{
			name: "creates standard HTTPS repository secret from GITOPS credentials",
			cluster: &config.Cluster{
				Name:  "test",
				Stage: "dev",
			},
			gitops: &config.GitOps{
				Repo: config.RepoProto{
					Git: &config.RepoType{
						Configs: config.Repository{
							URL: "https://github.com/example/repo.git",
						},
					},
				},
			},
			creds: &Credentials{
				GitUsername: "machine-user",
				GitPassword: "token",
			},
			wantName: "https-init-repo-access",
			wantURL:  "https://github.com/example/repo.git",
			wantData: map[string]string{
				"username":           "machine-user",
				"password":           "token",
				"forceHttpBasicAuth": "true",
				"type":               "git",
				"project":            "test-dev",
			},
			unwantKeys: []string{"sshPrivateKey", "githubAppPrivateKey"},
		},
		{
			name: "creates SSH repository secret from GITOPS credentials",
			cluster: &config.Cluster{
				Name:  "test",
				Stage: "dev",
			},
			gitops: &config.GitOps{
				Repo: config.RepoProto{
					Git: &config.RepoType{
						Configs: config.Repository{
							URL: "ssh://git.example.com/example/repo.git",
						},
					},
				},
			},
			creds: &Credentials{
				GitSSHPrivateKey: "-----BEGIN OPENSSH PRIVATE KEY-----\nkey\n-----END OPENSSH PRIVATE KEY-----",
			},
			wantName: "ssh-init-repo-access",
			wantURL:  "ssh://git.example.com/example/repo.git",
			wantData: map[string]string{
				"sshPrivateKey": "-----BEGIN OPENSSH PRIVATE KEY-----\nkey\n-----END OPENSSH PRIVATE KEY-----",
				"type":          "git",
				"project":       "test-dev",
			},
			unwantKeys: []string{"username", "password", "forceHttpBasicAuth"},
		},
		{
			name: "creates GitHub App repository secret from GITOPS credentials",
			cluster: &config.Cluster{
				Name:  "test",
				Stage: "dev",
			},
			gitops: &config.GitOps{
				Repo: config.RepoProto{
					Git: &config.RepoType{
						Configs: config.Repository{
							URL: "https://github.com/example/repo.git",
						},
					},
				},
			},
			creds: &Credentials{
				GitGitHubAppID:                "123",
				GitGitHubAppInstallationID:    "456",
				GitGitHubAppPrivateKey:        "-----BEGIN RSA PRIVATE KEY-----\nkey\n-----END RSA PRIVATE KEY-----",
				GitGitHubAppEnterpriseBaseURL: "https://github.example.com/api/v3",
			},
			wantName: "github-app-init-repo-access",
			wantURL:  "https://github.com/example/repo.git",
			wantData: map[string]string{
				"githubAppID":                "123",
				"githubAppInstallationID":    "456",
				"githubAppPrivateKey":        "-----BEGIN RSA PRIVATE KEY-----\nkey\n-----END RSA PRIVATE KEY-----",
				"githubAppEnterpriseBaseUrl": "https://github.example.com/api/v3",
				"type":                       "git",
				"project":                    "test-dev",
			},
			unwantKeys: []string{"username", "password", "forceHttpBasicAuth", "sshPrivateKey"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			secret := sm.createGitRepositorySecret(tt.cluster, tt.gitops, tt.creds)
			require.NotNil(t, secret)
			assert.Equal(t, tt.wantName, secret.Name)
			assert.Equal(t, tt.wantURL, secret.StringData["url"])
			assert.Equal(t, tt.wantName, secret.StringData["name"])
			for k, v := range tt.wantData {
				assert.Equal(t, v, secret.StringData[k])
			}
			for _, k := range tt.unwantKeys {
				_, exists := secret.StringData[k]
				assert.False(t, exists, "key %s should not exist in StringData", k)
			}
		})
	}
}

func TestCreateHelmRepositorySecret(t *testing.T) {
	sm := &SecretManager{}

	t.Run("returns nil when helm repo URL is missing", func(t *testing.T) {
		cluster := &config.Cluster{
			Name:  "test",
			Stage: "dev",
		}
		secret := sm.createHelmRepositorySecret(cluster, &config.GitOps{}, &Credentials{})
		assert.Nil(t, secret)
	})

	t.Run("creates secret for classic https helm repo", func(t *testing.T) {
		cluster := &config.Cluster{
			Name:  "test",
			Stage: "dev",
		}
		gitops := &config.GitOps{
			HelmRepo: &config.HelmRepository{
				URL: "https://charts.example.com",
			},
		}
		secret := sm.createHelmRepositorySecret(cluster, gitops, &Credentials{
			HelmRepoUsername: "user",
			HelmRepoPassword: "pass",
		})

		require.NotNil(t, secret)
		assert.Equal(t, "https://charts.example.com", secret.StringData["url"])
		assert.Equal(t, "user", secret.StringData["username"])
		assert.Equal(t, "pass", secret.StringData["password"])
		_, hasEnableOCI := secret.StringData["enableOCI"]
		assert.False(t, hasEnableOCI)
	})

	t.Run("creates secret for OCI helm registry and strips oci scheme", func(t *testing.T) {
		cluster := &config.Cluster{
			Name:  "test",
			Stage: "dev",
		}
		gitops := &config.GitOps{
			HelmRepo: &config.HelmRepository{
				URL: "oci://registry-1.docker.io/bitnamicharts",
			},
		}
		secret := sm.createHelmRepositorySecret(cluster, gitops, &Credentials{})

		require.NotNil(t, secret)
		assert.Equal(t, "registry-1.docker.io/bitnamicharts", secret.StringData["url"])
		assert.Equal(t, "true", secret.StringData["enableOCI"])
	})
}

func captureZerologOutput(t *testing.T, fn func()) string {
	t.Helper()
	var buf bytes.Buffer
	prev := log.Logger
	log.Logger = zerolog.New(&buf)
	defer func() {
		log.Logger = prev
	}()
	fn()
	return buf.String()
}

func TestCreateImagePullSecret(t *testing.T) {
	sm := &SecretManager{}
	validDockerConfig := `{"auths":{"registry.example.com":{"auth":"dXNlcjpwYXNz"}}}`
	validB64 := base64.StdEncoding.EncodeToString([]byte(validDockerConfig))
	invalidB64 := "not-valid-base64!@#$"

	defaultsEnabled := &config.DefaultImagePullSecrets{
		Enabled: true,
		Secrets: []config.ImagePullSecretReference{{Name: "corp-registry"}},
	}
	defaultsMulti := &config.DefaultImagePullSecrets{
		Enabled: true,
		Secrets: []config.ImagePullSecretReference{{Name: "corp-a"}, {Name: "corp-b"}},
	}

	tests := []struct {
		name             string
		cluster          *config.Cluster
		defaults         *config.DefaultImagePullSecrets
		creds            *Credentials
		wantSecretName   string
		wantDockerConfig string
		wantErr          string
		wantInfoContains []string
		wantWarnContains []string
		unwantWarn       bool
	}{
		{
			name:     "0 secrets disabled without DOCKERCONFIG_BASE64 logs info and skips without warning",
			cluster:  &config.Cluster{Name: "hub"},
			defaults: &config.DefaultImagePullSecrets{Enabled: false},
			creds:    &Credentials{},
			wantInfoContains: []string{
				`"level":"info"`,
				string(config.ImagePullSecretsSourceInheritedDisabled),
			},
			unwantWarn: true,
		},
		{
			name: "0 secrets disabled on cluster with invalid DOCKERCONFIG_BASE64 warns and ignores without validation error",
			cluster: &config.Cluster{
				Name: "hub",
				Config: &config.ClusterConfig{
					ImagePullSecrets: &config.ClusterImagePullSecrets{Mode: config.ImagePullSecretsModeDisabled},
				},
			},
			defaults: defaultsEnabled,
			creds:    &Credentials{DockerconfigBase64: invalidB64},
			wantInfoContains: []string{
				`"level":"info"`,
				string(config.ImagePullSecretsSourceClusterDisabled),
			},
			wantWarnContains: []string{
				`"level":"warn"`,
				"DOCKERCONFIG_BASE64",
			},
		},
		{
			name:             "1 resolved inherited secret with valid DOCKERCONFIG_BASE64 creates secret with exact name",
			cluster:          &config.Cluster{Name: "hub"},
			defaults:         defaultsEnabled,
			creds:            &Credentials{DockerconfigBase64: validB64},
			wantSecretName:   "corp-registry",
			wantDockerConfig: validDockerConfig,
			wantInfoContains: []string{
				`"level":"info"`,
				"corp-registry",
				string(config.ImagePullSecretsSourceInherited),
			},
			unwantWarn: true,
		},
		{
			name: "1 resolved overridden secret with valid DOCKERCONFIG_BASE64 creates secret with overridden name",
			cluster: &config.Cluster{
				Name: "hub",
				Config: &config.ClusterConfig{
					ImagePullSecrets: &config.ClusterImagePullSecrets{
						Mode:    config.ImagePullSecretsModeOverride,
						Secrets: []config.ImagePullSecretReference{{Name: "hub-private-registry"}},
					},
				},
			},
			defaults:         defaultsEnabled,
			creds:            &Credentials{DockerconfigBase64: validB64},
			wantSecretName:   "hub-private-registry",
			wantDockerConfig: validDockerConfig,
			wantInfoContains: []string{
				`"level":"info"`,
				"hub-private-registry",
				string(config.ImagePullSecretsSourceClusterOverride),
			},
			unwantWarn: true,
		},
		{
			name:     "1 resolved secret with unset DOCKERCONFIG_BASE64 warns and skips secret creation",
			cluster:  &config.Cluster{Name: "hub"},
			defaults: defaultsEnabled,
			creds:    &Credentials{},
			wantInfoContains: []string{
				`"level":"info"`,
				"corp-registry",
				string(config.ImagePullSecretsSourceInherited),
			},
			wantWarnContains: []string{
				`"level":"warn"`,
				"DOCKERCONFIG_BASE64",
				"corp-registry",
			},
		},
		{
			name:     "1 resolved secret with invalid DOCKERCONFIG_BASE64 returns decode error",
			cluster:  &config.Cluster{Name: "hub"},
			defaults: defaultsEnabled,
			creds:    &Credentials{DockerconfigBase64: invalidB64},
			wantErr:  "decode DOCKERCONFIG_BASE64",
		},
		{
			name:     "multiple resolved secrets with invalid DOCKERCONFIG_BASE64 warns and skips without validation error",
			cluster:  &config.Cluster{Name: "hub"},
			defaults: defaultsMulti,
			creds:    &Credentials{DockerconfigBase64: invalidB64},
			wantInfoContains: []string{
				`"level":"info"`,
				"corp-a",
				"corp-b",
				string(config.ImagePullSecretsSourceInherited),
			},
			wantWarnContains: []string{
				`"level":"warn"`,
				"DOCKERCONFIG_BASE64",
				"single",
			},
		},
		{
			name: "multiple resolved overridden secrets with unset DOCKERCONFIG_BASE64 warns and skips",
			cluster: &config.Cluster{
				Name: "hub",
				Config: &config.ClusterConfig{
					ImagePullSecrets: &config.ClusterImagePullSecrets{
						Mode: config.ImagePullSecretsModeOverride,
						Secrets: []config.ImagePullSecretReference{
							{Name: "reg-one"},
							{Name: "reg-two"},
						},
					},
				},
			},
			defaults: nil,
			creds:    &Credentials{},
			wantInfoContains: []string{
				`"level":"info"`,
				"reg-one",
				"reg-two",
				string(config.ImagePullSecretsSourceClusterOverride),
			},
			wantWarnContains: []string{
				`"level":"warn"`,
				"DOCKERCONFIG_BASE64",
				"single",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var secret *corev1.Secret
			var err error
			logs := captureZerologOutput(t, func() {
				secret, err = sm.createImagePullSecret(tt.cluster, tt.defaults, tt.creds, argocdNamespace)
			})

			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				assert.Nil(t, secret)
				return
			}

			require.NoError(t, err)
			if tt.wantSecretName != "" {
				require.NotNil(t, secret)
				assert.Equal(t, tt.wantSecretName, secret.Name)
				assert.Equal(t, argocdNamespace, secret.Namespace)
				assert.Equal(t, corev1.SecretTypeDockerConfigJson, secret.Type)
				assert.Equal(t, tt.wantDockerConfig, secret.StringData[corev1.DockerConfigJsonKey])
			} else {
				assert.Nil(t, secret)
			}

			for _, substr := range tt.wantInfoContains {
				assert.Contains(t, logs, substr)
			}
			for _, substr := range tt.wantWarnContains {
				assert.Contains(t, logs, substr)
			}
			if tt.unwantWarn {
				assert.NotContains(t, logs, `"level":"warn"`)
			}
		})
	}
}

func TestLoadAndValidateClusterSecretStore_ResolvesImagePullSecrets(t *testing.T) {
	cssTemplate := `apiVersion: external-secrets.io/v1
kind: ClusterSecretStore
metadata:
  name: "{{ .cluster.name }}-{{ .cluster.stage }}"
  annotations:
    pull-secrets: '{{ toJson .cluster.config.imagePullSecrets }}'
spec:
  provider:
    vault:
      server: http://openbao.openbao.svc:8200
      path: kv
      version: v2
`

	defaults := &config.DefaultImagePullSecrets{
		Enabled: true,
		Secrets: []config.ImagePullSecretReference{{Name: "corp-registry"}},
	}

	tests := []struct {
		name           string
		cluster        *config.Cluster
		defaults       *config.DefaultImagePullSecrets
		wantAnnotation string
	}{
		{
			name:           "disabled resolves to empty non-nil JSON array",
			cluster:        &config.Cluster{Name: "hub", Stage: "dev"},
			defaults:       nil,
			wantAnnotation: `[]`,
		},
		{
			name: "inherited resolves to platform default secrets",
			cluster: &config.Cluster{
				Name:  "hub",
				Stage: "dev",
				Config: &config.ClusterConfig{
					ImagePullSecrets: &config.ClusterImagePullSecrets{Mode: config.ImagePullSecretsModeInherit},
				},
			},
			defaults:       defaults,
			wantAnnotation: `[{"name":"corp-registry"}]`,
		},
		{
			name: "override resolves to cluster secrets without exposing mode",
			cluster: &config.Cluster{
				Name:  "spoke-1",
				Stage: "prod",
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
			defaults:       defaults,
			wantAnnotation: `[{"name":"spoke-a"},{"name":"spoke-b"}]`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cssPath := filepath.Join(t.TempDir(), "clustersecretstore.yaml")
			require.NoError(t, os.WriteFile(cssPath, []byte(cssTemplate), 0o600))

			css, err := loadAndValidateClusterSecretStore(cssPath, tt.cluster, tt.defaults)
			require.NoError(t, err)
			require.NotNil(t, css)
			assert.Equal(t, tt.wantAnnotation, css.Annotations["pull-secrets"])
		})
	}
}
