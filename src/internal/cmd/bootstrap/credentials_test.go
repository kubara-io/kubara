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
			name: "invalid dockerconfig base64 is ignored by ValidateForGitOps",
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

func TestCredentials_ValidateImagePullSecrets(t *testing.T) {
	validB64 := "eyJhdXRocyI6e319" // {"auths":{}}
	invalidB64 := "not-valid-base64!@#$"

	tests := []struct {
		name     string
		creds    *Credentials
		resolved config.ResolvedImagePullSecrets
		wantErr  string
	}{
		{
			name:  "0 resolved secrets skips validation even with invalid DOCKERCONFIG_BASE64",
			creds: &Credentials{DockerconfigBase64: invalidB64},
			resolved: config.ResolvedImagePullSecrets{
				Secrets: []config.ImagePullSecretReference{},
				Source:  config.ImagePullSecretsSourceInheritedDisabled,
			},
		},
		{
			name:  "0 resolved secrets with unset DOCKERCONFIG_BASE64 succeeds",
			creds: &Credentials{},
			resolved: config.ResolvedImagePullSecrets{
				Secrets: []config.ImagePullSecretReference{},
				Source:  config.ImagePullSecretsSourceClusterDisabled,
			},
		},
		{
			name:  "1 resolved secret with valid DOCKERCONFIG_BASE64 succeeds",
			creds: &Credentials{DockerconfigBase64: validB64},
			resolved: config.ResolvedImagePullSecrets{
				Secrets: []config.ImagePullSecretReference{{Name: "corp-registry"}},
				Source:  config.ImagePullSecretsSourceInherited,
			},
		},
		{
			name:  "1 resolved secret with invalid DOCKERCONFIG_BASE64 returns error",
			creds: &Credentials{DockerconfigBase64: invalidB64},
			resolved: config.ResolvedImagePullSecrets{
				Secrets: []config.ImagePullSecretReference{{Name: "corp-registry"}},
				Source:  config.ImagePullSecretsSourceInherited,
			},
			wantErr: "invalid DOCKERCONFIG_BASE64",
		},
		{
			name:  "1 resolved secret with unset DOCKERCONFIG_BASE64 succeeds",
			creds: &Credentials{},
			resolved: config.ResolvedImagePullSecrets{
				Secrets: []config.ImagePullSecretReference{{Name: "corp-registry"}},
				Source:  config.ImagePullSecretsSourceClusterOverride,
			},
		},
		{
			name:  "multiple resolved secrets skips validation even with invalid DOCKERCONFIG_BASE64",
			creds: &Credentials{DockerconfigBase64: invalidB64},
			resolved: config.ResolvedImagePullSecrets{
				Secrets: []config.ImagePullSecretReference{{Name: "reg-a"}, {Name: "reg-b"}},
				Source:  config.ImagePullSecretsSourceClusterOverride,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.creds.ValidateImagePullSecrets(tt.resolved)
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
