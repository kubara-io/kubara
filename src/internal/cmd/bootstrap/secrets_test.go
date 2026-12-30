package bootstrap

import (
	"testing"

	"github.com/kubara-io/kubara/internal/config"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

func TestCreateFluxGitRepositorySecret(t *testing.T) {
	sm := &SecretManager{}

	tests := []struct {
		name     string
		gitops   *config.GitOps
		creds    *Credentials
		wantData map[string]string
	}{
		{
			name: "creates HTTPS secret in flux-system",
			gitops: &config.GitOps{
				Engine: config.GitOpsEngineFlux,
				Repo: config.RepoProto{
					Git: &config.RepoType{
						Configs: config.Repository{URL: "https://github.com/example/repo.git"},
					},
				},
			},
			creds: &Credentials{
				GitUsername: "user",
				GitPassword: "pat",
			},
			wantData: map[string]string{
				"username": "user",
				"password": "pat",
			},
		},
		{
			name: "creates SSH secret with identity and known_hosts keys in flux-system",
			gitops: &config.GitOps{
				Engine: config.GitOpsEngineFlux,
				Repo: config.RepoProto{
					Git: &config.RepoType{
						Configs: config.Repository{URL: "ssh://git.example.com/org/repo.git"},
					},
				},
			},
			creds: &Credentials{
				GitSSHPrivateKey: "ssh-key-data",
				GitSSHKnownHosts: "git.example.com ssh-ed25519 AAAA",
			},
			wantData: map[string]string{
				"identity":    "ssh-key-data",
				"known_hosts": "git.example.com ssh-ed25519 AAAA",
			},
		},
		{
			name: "creates GitHub App secret in flux-system",
			gitops: &config.GitOps{
				Engine: config.GitOpsEngineFlux,
				Repo: config.RepoProto{
					Git: &config.RepoType{
						Configs: config.Repository{URL: "https://github.example.com/org/repo.git"},
					},
				},
			},
			creds: &Credentials{
				GitGitHubAppID:                "123",
				GitGitHubAppInstallationID:    "456",
				GitGitHubAppPrivateKey:        "pem-key",
				GitGitHubAppEnterpriseBaseURL: "https://github.example.com/api/v3",
			},
			wantData: map[string]string{
				"githubAppID":             "123",
				"githubAppInstallationID": "456",
				"githubAppPrivateKey":     "pem-key",
				"githubAppBaseURL":        "https://github.example.com/api/v3",
			},
		},
		{
			name: "creates empty secret for public HTTPS repo",
			gitops: &config.GitOps{
				Engine: config.GitOpsEngineFlux,
				Repo: config.RepoProto{
					Git: &config.RepoType{
						Configs: config.Repository{URL: "https://github.com/example/public.git"},
					},
				},
			},
			creds:    &Credentials{},
			wantData: map[string]string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			secret := sm.createFluxGitRepositorySecret(tt.gitops, tt.creds)
			require.NotNil(t, secret)
			assert.Equal(t, "git-repo-auth", secret.Name)
			assert.Equal(t, fluxNamespace, secret.Namespace)
			assert.Equal(t, tt.wantData, secret.StringData)
		})
	}
}

func TestCreateFluxHelmRepositorySecret(t *testing.T) {
	sm := &SecretManager{}

	t.Run("returns nil when helm repo URL is missing", func(t *testing.T) {
		assert.Nil(t, sm.createFluxHelmRepositorySecret(&config.GitOps{Engine: config.GitOpsEngineFlux}, &Credentials{}))
	})

	t.Run("creates empty secret for public helm repo", func(t *testing.T) {
		gitops := &config.GitOps{
			Engine:   config.GitOpsEngineFlux,
			HelmRepo: &config.HelmRepository{URL: "https://charts.example.com"},
		}
		secret := sm.createFluxHelmRepositorySecret(gitops, &Credentials{})
		require.NotNil(t, secret)
		assert.Equal(t, "helm-charts-repository", secret.Name)
		assert.Equal(t, fluxNamespace, secret.Namespace)
		assert.Equal(t, map[string]string{}, secret.StringData)
	})

	t.Run("creates authenticated secret for private helm repo", func(t *testing.T) {
		gitops := &config.GitOps{
			Engine:   config.GitOpsEngineFlux,
			HelmRepo: &config.HelmRepository{URL: "oci://ghcr.io/example/charts"},
		}
		secret := sm.createFluxHelmRepositorySecret(gitops, &Credentials{
			HelmRepoUsername: "bot",
			HelmRepoPassword: "secret",
		})
		require.NotNil(t, secret)
		assert.Equal(t, "helm-charts-repository", secret.Name)
		assert.Equal(t, fluxNamespace, secret.Namespace)
		assert.Equal(t, map[string]string{"username": "bot", "password": "secret"}, secret.StringData)
	})
}
