package helm

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsHTTPRepositoryURL(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want bool
	}{
		{name: "https URL", url: "https://fluxcd-community.github.io/helm-charts", want: true},
		{name: "http URL", url: "http://charts.local/repo", want: true},
		{name: "uppercase HTTPS URL with whitespace", url: "  HTTPS://charts.example.com  ", want: true},
		{name: "oci URL", url: "oci://ghcr.io/fluxcd-community/charts", want: false},
		{name: "file URL", url: "file://../local-chart", want: false},
		{name: "empty URL", url: "", want: false},
		{name: "non-scheme prefix", url: "httpfoo://example.com", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, IsHTTPRepositoryURL(tt.url))
		})
	}
}

func TestAddRepository_SkipsNonHTTPURLs(t *testing.T) {
	// Ensure helm cannot be executed; AddRepository must short-circuit without invoking helm.
	t.Setenv("PATH", t.TempDir())

	for _, url := range []string{
		"oci://ghcr.io/fluxcd-community/charts",
		"file://../local-chart",
		"",
	} {
		t.Run(url, func(t *testing.T) {
			err := AddRepository(context.Background(), RepoOptions{
				Name: "test-repo",
				URL:  url,
			})
			require.NoError(t, err)
		})
	}
}
