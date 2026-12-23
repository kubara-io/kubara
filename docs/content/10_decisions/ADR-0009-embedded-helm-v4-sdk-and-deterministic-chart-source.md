| status       | date       | decision-makers | consulted   | informed |
|:-------------|:-----------|:----------------|:------------|:---------|
| **proposed** | 2026-12-23 | kubara-Team     | kubara-Team | -        |

# Embedded Helm v4 SDK and Deterministic ChartSource

## Context and Problem Statement

kubara currently shells out to an external `helm` binary via `exec.CommandContext(ctx, "helm", ...)` in `src/internal/helm/template.go`, `dependency.go`, `repo.go`, and `kubara bootstrap`. This causes three operational problems:

1. **External binary drift:** Behavior depends on whichever `helm` version is installed on a developer machine or CI runner, complicating support and violating kubara's single-Go-binary goal.
2. **Working-tree mutation and implicit network access:** Running `helm dependency update` mutates `charts/*.tgz` inside the generated Git workspace and reaches out to upstream Helm repositories/OCI registries without an explicit offline boundary.
3. **Weak foundation for hydration and air-gap workflows:** Future manifest hydration ([ADR-0010](ADR-0010-platform-manifest-hydration-and-guardrails.md)) and air-gap bundling require in-memory chart rendering, deterministic chart digest tracking, and strict zero-network `--offline` execution—all awkward and slow when shelling out to temporary directories.

`helm.sh/helm/v4` is already a direct dependency in `upstream/src/go.mod`, making this refactor self-contained and immediately shippable ahead of hydration.

## Decision Drivers

* **Single self-contained Go binary:** Eliminate the external `helm` CLI prerequisite for `kubara bootstrap` and all future rendering commands.
* **Never mutate the user's Git workspace:** Dependency resolution must cache downloaded charts outside the repository working tree.
* **Offline-first readiness:** Support vendored charts and a local cache pinned to `Chart.lock` with a strict `--offline` flag that guarantees zero outbound network calls.
* **Full Helm feature parity:** Preserve `values.schema.json` validation, `.Files.Get`/`.Glob`, local `file://` subcharts (such as `template-library`), `KubeVersion`, `APIVersions`, CRDs, and hooks.

## Considered Options

* **Option 1: Continue shelling out to the external `helm` binary.** Keep `exec.Command("helm", ...)` and document a minimum required Helm version.
* **Option 2: Use low-level Helm template rendering (`pkg/engine.Render` + `chartutil.ToRenderValues`).** Avoid `pkg/action` and re-implement values merging, schema validation, and hook extraction manually.
* **Option 3: Embed Helm v4 `pkg/action` (`action.Install` with `DryRunClient`) behind a deterministic `ChartSource` interface.** Use Helm's own install/render pipeline in memory and isolate chart loading behind a vendored-first, cache-backed `ChartSource`.

## Decision Outcome

Chosen option: "**Option 3: Embed Helm v4 `pkg/action` (`action.Install` with `DryRunClient`) behind a deterministic `ChartSource` interface**", because it gives full Helm v4 parity inside the single binary, avoids re-implementing Helm internals, and establishes clean offline chart loading for both `kubara bootstrap` today and hydration tomorrow.

### Architectural Design

#### 1. `ChartSource` Interface (`src/internal/chartsource/`)

Introduce a pluggable `ChartSource` loader that resolves a chart directory into an in-memory `*chart.Chart` plus deterministic digest metadata (`ChartDigest`):

```go
type ResolveOptions struct {
    CacheDir string // defaults to user cache dir (e.g. ~/.cache/kubara/charts)
    Offline  bool   // forbid all network access
}

type ChartSource interface {
    Resolve(ctx context.Context, chartDir string, opts ResolveOptions) (chart.Charter, ChartDigest, error)
}
```

Resolution precedence:

1. **Vendored subcharts first:** If `charts/*.tgz` (or local `file://` dependencies like `../template-library`) already satisfy `Chart.lock` inside the chart/catalog artifact, load directly from disk with zero network calls.
2. **Local cache pinned to `Chart.lock`:** Otherwise check `--chart-cache` / default user cache directory by chart name, version, and digest. Never write downloaded `.tgz` files into the user's Git working directory.
3. **Upstream fetch (only when online):** If not cached and `--offline` is false, fetch from the declared Helm HTTP/OCI repository into the local cache and verify against `Chart.lock`. If `--offline` is true, fail immediately with a clear error naming the missing chart and version.
4. **Preserve local chart files:** Maintain chart-relative files required by `.Files.Get` and `.Files.Glob` (e.g., `argo-cd/script/restart-dex.tmpl`, `homer-dashboard/assets/**`).

#### 2. Embedded Helm v4 Renderer (`src/internal/helm/`)

Replace `exec.Command("helm", ...)` in `src/internal/helm/` with an embedded Helm v4 SDK wrapper:

* Uses `action.NewInstall` configured with `DryRun: true`, `DryRunOption: "client"` (`DryRunClient`), `ClientOnly: true`, and `IncludeCRDs` configurable per caller.
* Reads rendered manifests and hooks via Helm v4's `release.NewAccessor` and `release.NewHookAccessor`.
* Accepts explicit `ReleaseName`, `Namespace`, `KubeVersion`, `APIVersions`, and ordered values files (`values.yaml` → `values.generated.yaml` → `additional-values.yaml` → sorted `values-*.yaml`).
* Exposes both raw YAML bytes (for existing `bootstrap` callers) and structured manifest/hook separation (for [ADR-0010](ADR-0010-platform-manifest-hydration-and-guardrails.md)).

#### 3. Refactor `kubara bootstrap` and CLI Flags

* Update `src/internal/cmd/bootstrap/` to render bootstrap charts through the embedded Helm v4 SDK and `ChartSource`.
* Add global/command flags `--offline` and `--chart-cache` where chart resolution occurs.
* Remove the runtime `helm` binary check from `kubara` prerequisites and docs.

### Non-Goals

Specifically out of scope for this ADR:

* Hydrated (WET) manifest generation, hook rewriting, or secret guards ([ADR-0010](ADR-0010-platform-manifest-hydration-and-guardrails.md)).
* Packaging air-gap mirror bundles or OCI chart bundles (future Air-Gap ADR will supply a vendored `ChartSource` implementation or pre-populated cache).
* Changing how Argo CD renders DRY charts in-cluster.

### Consequences

* **Good**, because `kubara` no longer depends on an external `helm` binary, eliminating version drift across laptops and CI.
* **Good**, because `kubara` never dirties the user's Git working tree with downloaded `charts/*.tgz` archives.
* **Good**, because `--offline` provides a hard guarantee of zero network access once charts are vendored or cached.
* **Good**, because this refactor is completely decoupled from `ServiceDefinition` and CRD changes and can ship independently.
* **Neutral**, because `upstream/src/go.mod` already imports `helm.sh/helm/v4`, so binary size growth is limited to linked `pkg/action` packages.
* **Bad**, because Helm v4 SDK upgrades now track `upstream/src/go.mod` maintenance rather than delegating to a host binary.

### Confirmation

* Unit and integration tests in `src/internal/chartsource/` and `src/internal/helm/` verifying:
  * Rendering every chart in `catalogs/` via the embedded Helm v4 SDK (including `.Files.Get`, local `file://` `template-library` dependencies, and `values.schema.json` validation).
  * Zero network calls when `--offline` is enabled against a populated cache or vendored `charts/*.tgz`, and clear error messages on cache miss.
  * Zero file writes inside the input chart directory during resolution.
* Verification that `exec.Command` / `exec.CommandContext` calls to `"helm"` no longer exist anywhere in `upstream/src/`.
* Existing `kubara bootstrap` integration tests pass without `helm` installed on `$PATH`.

---

## Pros and Cons of the Options

### Option 1: Continue shelling out to external `helm`

* **Good**, because no refactoring of `internal/helm/` is required.
* **Bad**, because external binary versions drift, temp-directory file juggling is slow and brittle, and strict `--offline` enforcement is hard to guarantee across Helm subcommands.

### Option 2: Low-level `pkg/engine.Render`

* **Good**, because it pulls in fewer Helm packages.
* **Bad**, because it skips `values.schema.json` validation, subchart value coalescing, hook parsing, and `KubeVersion`/`APIVersions` capabilities setup—forcing kubara to re-implement Helm semantics poorly.

### Option 3: Embedded Helm v4 `pkg/action` + `ChartSource`

* **Good**, because it uses Helm's own battle-tested rendering pipeline in memory with deterministic caching and `--offline` support.
* **Bad**, because Helm's Go SDK has a wider API surface to adapt when major Helm versions change.

## More Information

* Independent of [ADR-0007](ADR-0007-declarative-service-metadata-and-component-graph.md) and [ADR-0008](ADR-0008-pre-extracted-version-scoped-crd-management.md); can be implemented in parallel.
* Serves as the rendering engine for [ADR-0010](ADR-0010-platform-manifest-hydration-and-guardrails.md) and the offline chart loading seam for future air-gap bundling.
