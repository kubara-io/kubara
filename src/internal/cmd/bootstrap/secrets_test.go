package bootstrap

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/kubara-io/kubara/internal/config"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCreateGitRepositorySecret(t *testing.T) {
	sm := &SecretManager{}

	tests := []struct {
		name       string
		cluster    *config.Cluster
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
				ArgoCD: &config.ArgoCD{
					Repo: config.RepoProto{
						Git: &config.RepoType{
							Configs: config.Repository{
								URL: "https://github.com/example/repo.git",
							},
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
				ArgoCD: &config.ArgoCD{
					Repo: config.RepoProto{
						Git: &config.RepoType{
							Configs: config.Repository{
								URL: "ssh://git.example.com/example/repo.git",
							},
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
				ArgoCD: &config.ArgoCD{
					Repo: config.RepoProto{
						Git: &config.RepoType{
							Configs: config.Repository{
								URL: "https://github.com/example/repo.git",
							},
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
			secret := sm.createGitRepositorySecret(tt.cluster, tt.creds)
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
		secret := sm.createHelmRepositorySecret(cluster, &Credentials{})
		assert.Nil(t, secret)
	})

	t.Run("creates secret for classic https helm repo", func(t *testing.T) {
		cluster := &config.Cluster{
			Name:  "test",
			Stage: "dev",
			ArgoCD: &config.ArgoCD{
				HelmRepo: &config.HelmRepository{
					URL: "https://charts.example.com",
				},
			},
		}
		secret := sm.createHelmRepositorySecret(cluster, &Credentials{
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
			ArgoCD: &config.ArgoCD{
				HelmRepo: &config.HelmRepository{
					URL: "oci://registry-1.docker.io/bitnamicharts",
				},
			},
		}
		secret := sm.createHelmRepositorySecret(cluster, &Credentials{})

		require.NotNil(t, secret)
		assert.Equal(t, "registry-1.docker.io/bitnamicharts", secret.StringData["url"])
		assert.Equal(t, "true", secret.StringData["enableOCI"])
	})
}

func TestCreateImagePullSecret(t *testing.T) {
	singleDefault := &config.DefaultImagePullSecrets{
		Enabled: true,
		Secrets: []config.ImagePullSecretReference{{Name: "corp-registry"}},
	}
	multiDefault := &config.DefaultImagePullSecrets{
		Enabled: true,
		Secrets: []config.ImagePullSecretReference{
			{Name: "corp-registry"},
			{Name: "partner-registry"},
		},
	}

	for _, tt := range []struct {
		name           string
		cluster        *config.Cluster
		defaults       *config.DefaultImagePullSecrets
		credentials    string
		wantSecretName string
		wantError      bool
		wantLogParts   []string
		wantNoLogParts []string
	}{
		{
			name:        "disabled by default without credentials",
			cluster:     &config.Cluster{Name: "hub"},
			defaults:    &config.DefaultImagePullSecrets{Enabled: false},
			credentials: "",
			wantLogParts: []string{
				`"level":"info"`,
				"inherited from platform default",
			},
			wantNoLogParts: []string{`"level":"warn"`},
		},
		{
			name:        "disabled by default ignores even invalid credentials with warning",
			cluster:     &config.Cluster{Name: "hub"},
			defaults:    nil,
			credentials: "invalid",
			wantLogParts: []string{
				`"level":"info"`,
				`"level":"warn"`,
				"DOCKERCONFIG_BASE64",
			},
		},
		{
			name: "cluster disable ignores enabled default and credentials with warning",
			cluster: &config.Cluster{
				Name:             "hub",
				ImagePullSecrets: &config.ClusterImagePullSecrets{Mode: config.ImagePullSecretsModeDisable},
			},
			defaults:    singleDefault,
			credentials: "eyJhdXRocyI6e319",
			wantLogParts: []string{
				`"level":"info"`,
				"disabled on cluster",
				`"level":"warn"`,
				"DOCKERCONFIG_BASE64",
			},
		},
		{
			name:        "inherited single secret missing credentials warns and skips",
			cluster:     &config.Cluster{Name: "hub"},
			defaults:    singleDefault,
			credentials: "",
			wantLogParts: []string{
				`"level":"info"`,
				"inherited from platform default",
				`"level":"warn"`,
				"DOCKERCONFIG_BASE64 is not set",
			},
		},
		{
			name:           "inherited single secret creates secret",
			cluster:        &config.Cluster{Name: "hub"},
			defaults:       singleDefault,
			credentials:    "eyJhdXRocyI6e319",
			wantSecretName: "corp-registry",
			wantLogParts: []string{
				`"level":"info"`,
				"inherited from platform default",
				"corp-registry",
			},
			wantNoLogParts: []string{`"level":"warn"`},
		},
		{
			name: "cluster override single secret creates overridden secret",
			cluster: &config.Cluster{
				Name: "hub",
				ImagePullSecrets: &config.ClusterImagePullSecrets{
					Mode:    config.ImagePullSecretsModeOverride,
					Secrets: []config.ImagePullSecretReference{{Name: "registry-auth"}},
				},
			},
			defaults:       singleDefault,
			credentials:    "eyJhdXRocyI6e319",
			wantSecretName: "registry-auth",
			wantLogParts: []string{
				`"level":"info"`,
				"overridden on cluster",
				"registry-auth",
			},
			wantNoLogParts: []string{`"level":"warn"`},
		},
		{
			name: "cluster override single secret with invalid credentials returns error",
			cluster: &config.Cluster{
				Name: "hub",
				ImagePullSecrets: &config.ClusterImagePullSecrets{
					Mode:    config.ImagePullSecretsModeOverride,
					Secrets: []config.ImagePullSecretReference{{Name: "registry-auth"}},
				},
			},
			credentials: "invalid",
			wantError:   true,
		},
		{
			name:        "multiple resolved secrets warns and skips even when credentials provided",
			cluster:     &config.Cluster{Name: "hub"},
			defaults:    multiDefault,
			credentials: "invalid",
			wantLogParts: []string{
				`"level":"info"`,
				"corp-registry",
				"partner-registry",
				`"level":"warn"`,
				"Multiple image pull secrets",
				"DOCKERCONFIG_BASE64",
			},
		},
		{
			name:        "multiple resolved secrets without credentials warns and skips",
			cluster:     &config.Cluster{Name: "hub"},
			defaults:    multiDefault,
			credentials: "",
			wantLogParts: []string{
				`"level":"info"`,
				"corp-registry",
				"partner-registry",
				`"level":"warn"`,
				"Multiple image pull secrets",
				"DOCKERCONFIG_BASE64",
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var logBuf bytes.Buffer
			prevLogger := log.Logger
			log.Logger = zerolog.New(&logBuf)
			defer func() { log.Logger = prevLogger }()

			secret, err := (&SecretManager{}).createImagePullSecret(
				tt.cluster,
				tt.defaults,
				&Credentials{DockerconfigBase64: tt.credentials},
				"argocd",
			)
			for _, part := range tt.wantLogParts {
				assert.Contains(t, logBuf.String(), part)
			}
			for _, part := range tt.wantNoLogParts {
				assert.NotContains(t, logBuf.String(), part)
			}
			if tt.wantError {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			if tt.wantSecretName == "" {
				require.Nil(t, secret)
				return
			}
			require.NotNil(t, secret)
			assert.Equal(t, tt.wantSecretName, secret.Name)
			assert.Equal(t, "argocd", secret.Namespace)
			assert.Equal(t, `{"auths":{}}`, secret.StringData[".dockerconfigjson"])
		})
	}
}

func TestLoadAndValidateClusterSecretStore_ResolvesImagePullSecrets(t *testing.T) {
	cssPath := filepath.Join(t.TempDir(), "cluster-secret-store.yaml")
	manifest := `apiVersion: external-secrets.io/v1
kind: ClusterSecretStore
metadata:
  name: platform-store
  annotations:
    resolved-secret: "{{ (index .cluster.imagePullSecrets 0).name }}"
spec: {}
`
	require.NoError(t, os.WriteFile(cssPath, []byte(manifest), 0o600))

	css, err := loadAndValidateClusterSecretStore(
		cssPath,
		&config.Cluster{Name: "hub"},
		&config.DefaultImagePullSecrets{
			Enabled: true,
			Secrets: []config.ImagePullSecretReference{{Name: "corp-registry"}},
		},
	)
	require.NoError(t, err)
	assert.Equal(t, "corp-registry", css.Annotations["resolved-secret"])
}
