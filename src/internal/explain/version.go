package explain

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"sigs.k8s.io/yaml"
)

var legacyConfigVersions = []string{
	"v1alpha1",
	"v1alpha2",
	"v1alpha3",
	"v1alpha4",
	"v1alpha5",
	"v1alpha6",
	"v1alpha7",
}

// VersionResolution holds the resolved schema version and an optional user-facing notice.
type VersionResolution struct {
	Version *VersionSchema
	Notice  string
}

// ResolveVersion selects the schema version to explain without ever mutating files on disk.
// Precedence:
//  1. explicitAPIVersion (if non-empty; accepts full apiVersion or shorthand)
//  2. read-only inspection of configFilePath (if non-empty and exists; requires full apiVersion)
//  3. resource default (storage) version
func (res *Resource) ResolveVersion(explicitAPIVersion string, configFilePath string) (*VersionResolution, error) {
	if strings.TrimSpace(explicitAPIVersion) != "" {
		ver, err := res.Version(explicitAPIVersion)
		if err != nil {
			return nil, err
		}
		return &VersionResolution{Version: ver}, nil
	}

	if strings.TrimSpace(configFilePath) == "" {
		return &VersionResolution{Version: res.DefaultVersion()}, nil
	}

	data, err := os.ReadFile(configFilePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &VersionResolution{Version: res.DefaultVersion()}, nil
		}
		return nil, fmt.Errorf("read config file %q: %w", configFilePath, err)
	}

	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse config file %q: %w", configFilePath, err)
	}
	if len(raw) == 0 {
		return &VersionResolution{Version: res.DefaultVersion()}, nil
	}

	if apiVersion := stringField(raw, "apiVersion"); apiVersion != "" {
		if kind := stringField(raw, "kind"); kind != "" && !strings.EqualFold(kind, res.Kind) {
			return nil, fmt.Errorf(
				"config file %q has kind %q, expected %q; pass --api-version to override",
				configFilePath,
				kind,
				res.Kind,
			)
		}
		ver, err := res.VersionExact(apiVersion)
		if err != nil {
			return nil, fmt.Errorf("config file %q: %w; pass --api-version to override", configFilePath, err)
		}
		return &VersionResolution{Version: ver}, nil
	}

	defaultVer := res.DefaultVersion()
	if legacyVersion := stringField(raw, "version"); legacyVersion != "" {
		if !slices.Contains(legacyConfigVersions, legacyVersion) {
			return nil, fmt.Errorf(
				"config file %q uses unsupported legacy version %q (supported API versions: %s); pass --api-version to override",
				configFilePath,
				legacyVersion,
				strings.Join(res.SupportedAPIVersions(), ", "),
			)
		}
		return &VersionResolution{
			Version: defaultVer,
			Notice:  legacyMigrationNotice(configFilePath, fmt.Sprintf("legacy config version %q", legacyVersion), defaultVer.APIVersion),
		}, nil
	}

	return &VersionResolution{
		Version: defaultVer,
		Notice:  legacyMigrationNotice(configFilePath, "a legacy config format", defaultVer.APIVersion),
	}, nil
}

func stringField(m map[string]any, key string) string {
	val, ok := m[key].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(val)
}

func legacyMigrationNotice(configFilePath, formatDesc, targetAPIVersion string) string {
	return fmt.Sprintf(
		"Note: %s uses %s which is migrated to %s on load; explaining %s.\n",
		configFilePath,
		formatDesc,
		targetAPIVersion,
		targetAPIVersion,
	)
}
