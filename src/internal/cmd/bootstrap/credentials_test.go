package bootstrap

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/kubara-io/kubara/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadCredentials_MissingEnvFile(t *testing.T) {
	tempDir := t.TempDir()

	t.Setenv("GITOPS_USERNAME", "direct-env-user")

	creds, err := LoadCredentials(tempDir)
	require.NoError(t, err)
	assert.Equal(t, "direct-env-user", creds.GitUsername)
	assert.Equal(t, "", creds.GitPassword)
}

func TestLoadCredentials_PlaceholdersIgnored(t *testing.T) {
	tempDir := t.TempDir()

	envContent := `
GITOPS_USERNAME=<...>
GITOPS_PASSWORD=valid-pass
`
	require.NoError(t, os.WriteFile(filepath.Join(tempDir, ".env"), []byte(envContent), 0600))

	creds, err := LoadCredentials(tempDir)
	require.NoError(t, err)
	assert.Equal(t, "", creds.GitUsername)
	assert.Equal(t, "valid-pass", creds.GitPassword)
}

func TestLoadCredentials_KeyPathResolution(t *testing.T) {
	tempDir := t.TempDir()

	keyPath := filepath.Join(tempDir, "id_rsa")
	require.NoError(t, os.WriteFile(keyPath, []byte("fake-ssh-private-key\n"), 0600))

	envContent := "GITOPS_SSH_PRIVATE_KEY_PATH=id_rsa\n"
	require.NoError(t, os.WriteFile(filepath.Join(tempDir, ".env"), []byte(envContent), 0600))

	creds, err := LoadCredentials(tempDir)
	require.NoError(t, err)
	assert.Equal(t, "fake-ssh-private-key", creds.GitSSHPrivateKey)
}

func TestLoadCredentials_KeyPathAndInlineConflict(t *testing.T) {
	tempDir := t.TempDir()

	keyPath := filepath.Join(tempDir, "id_rsa")
	require.NoError(t, os.WriteFile(keyPath, []byte("fake-key"), 0600))

	envContent := "GITOPS_SSH_PRIVATE_KEY=inline-key\nGITOPS_SSH_PRIVATE_KEY_PATH=id_rsa\n"
	require.NoError(t, os.WriteFile(filepath.Join(tempDir, ".env"), []byte(envContent), 0600))

	_, err := LoadCredentials(tempDir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cannot configure both")
}

func TestLoadCredentials_SSHKnownHostsPathResolution(t *testing.T) {
	t.Setenv("GITOPS_SSH_KNOWN_HOSTS", "")
	t.Setenv("GITOPS_SSH_KNOWN_HOSTS_PATH", "")
	tempDir := t.TempDir()

	knownHostsPath := filepath.Join(tempDir, "known_hosts")
	require.NoError(t, os.WriteFile(knownHostsPath, []byte("github.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAA\n"), 0600))

	envContent := "GITOPS_SSH_KNOWN_HOSTS_PATH=known_hosts\n"
	require.NoError(t, os.WriteFile(filepath.Join(tempDir, ".env"), []byte(envContent), 0600))

	creds, err := LoadCredentials(tempDir)
	require.NoError(t, err)
	assert.Equal(t, "github.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAA", creds.GitSSHKnownHosts)
}

func TestLoadCredentials_SSHKnownHostsInlineAndPathConflict(t *testing.T) {
	t.Setenv("GITOPS_SSH_KNOWN_HOSTS", "")
	t.Setenv("GITOPS_SSH_KNOWN_HOSTS_PATH", "")
	tempDir := t.TempDir()

	knownHostsPath := filepath.Join(tempDir, "known_hosts")
	require.NoError(t, os.WriteFile(knownHostsPath, []byte("github.com ssh-ed25519 AAAA\n"), 0600))

	envContent := "GITOPS_SSH_KNOWN_HOSTS=github.com ssh-ed25519 AAAA\nGITOPS_SSH_KNOWN_HOSTS_PATH=known_hosts\n"
	require.NoError(t, os.WriteFile(filepath.Join(tempDir, ".env"), []byte(envContent), 0600))

	_, err := LoadCredentials(tempDir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cannot configure both")
}

func TestLoadCredentials_ArgoCDPasswordDefault(t *testing.T) {
	tempDir := t.TempDir()

	creds, err := LoadCredentials(tempDir)
	require.NoError(t, err)

	assert.Equal(t, "", creds.ArgoCDPassword)
}

func TestLoadCredentials_ArgoCDPasswordCustom(t *testing.T) {
	tempDir := t.TempDir()

	envContent := `
ARGOCD_PASSWORD=custom-secret
`
	require.NoError(t, os.WriteFile(filepath.Join(tempDir, ".env"), []byte(envContent), 0600))

	creds, err := LoadCredentials(tempDir)
	require.NoError(t, err)

	assert.Equal(t, "custom-secret", creds.ArgoCDPassword)
}

func TestCredentials_ValidateForGitOps(t *testing.T) {
	tests := []struct {
		name    string
		gitops  *config.GitOps
		creds   *Credentials
		wantErr string
	}{
		{
			name: "public https repository",
			gitops: &config.GitOps{
				Repo: config.RepoProto{
					Git: &config.RepoType{
						Configs: config.Repository{
							URL: "https://github.com/org/repo.git",
						},
					},
				},
			},
			creds:   &Credentials{},
			wantErr: "",
		},
		{
			name: "private https repository with valid credentials",
			gitops: &config.GitOps{
				Repo: config.RepoProto{
					Git: &config.RepoType{
						Configs: config.Repository{
							URL: "https://github.com/org/repo.git",
						},
					},
				},
			},
			creds: &Credentials{
				GitUsername: "bot",
				GitPassword: "secret-token",
			},
			wantErr: "",
		},
		{
			name: "private https repository missing password",
			gitops: &config.GitOps{
				Repo: config.RepoProto{
					Git: &config.RepoType{
						Configs: config.Repository{
							URL: "https://github.com/org/repo.git",
						},
					},
				},
			},
			creds: &Credentials{
				GitUsername: "bot",
			},
			wantErr: "must either both be set",
		},
		{
			name: "invalid dockerconfig base64",
			gitops: &config.GitOps{
				Repo: config.RepoProto{
					Git: &config.RepoType{
						Configs: config.Repository{
							URL: "https://github.com/org/repo.git",
						},
					},
				},
			},
			creds: &Credentials{
				DockerconfigBase64: "not-valid-base64!@#$",
			},
			wantErr: "invalid DOCKERCONFIG_BASE64",
		},
		{
			name: "flux ssh repository missing known_hosts fails",
			gitops: &config.GitOps{
				Engine: config.GitOpsEngineFlux,
				Repo: config.RepoProto{
					Git: &config.RepoType{
						Configs: config.Repository{
							URL: "ssh://git@github.com/org/repo.git",
						},
					},
				},
			},
			creds: &Credentials{
				GitSSHPrivateKey: "ssh-key-data",
			},
			wantErr: "GITOPS_SSH_KNOWN_HOSTS",
		},
		{
			name: "flux ssh repository with known_hosts succeeds",
			gitops: &config.GitOps{
				Engine: config.GitOpsEngineFlux,
				Repo: config.RepoProto{
					Git: &config.RepoType{
						Configs: config.Repository{
							URL: "ssh://git@github.com/org/repo.git",
						},
					},
				},
			},
			creds: &Credentials{
				GitSSHPrivateKey: "ssh-key-data",
				GitSSHKnownHosts: "github.com ssh-ed25519 AAAA",
			},
			wantErr: "",
		},
		{
			name: "argocd ssh repository without known_hosts still succeeds",
			gitops: &config.GitOps{
				Engine: config.GitOpsEngineArgoCD,
				Repo: config.RepoProto{
					Git: &config.RepoType{
						Configs: config.Repository{
							URL: "ssh://git@github.com/org/repo.git",
						},
					},
				},
			},
			creds: &Credentials{
				GitSSHPrivateKey: "ssh-key-data",
			},
			wantErr: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.creds.ValidateForGitOps(tt.gitops)
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
