| status       | date       | decision-makers | consulted   | informed |
|:-------------|:-----------|:----------------|:------------|:---------|
| **proposed** | 2026-12-23 | kubara-Team     | kubara-Team | -        |

# Pre-Extracted, Version-Scoped CRD Management

## Context and Problem Statement

Kubernetes CustomResourceDefinitions (CRDs) are cluster-scoped, stateful API contracts that Helm intentionally refuses to upgrade after initial install. Today, kubara works around this in two brittle ways:

1. **`bootstrap-crds` umbrella chart bloat:** `bootstrap-crds` pulls full upstream subcharts just to install their CRDs. Rendering it produces 232 manifests when only 42 are CRDs (including unwanted workloads and non-deterministic secrets), and it only covers a fixed subset of services.
2. **Hardcoded CRD wrappers:** Conditional CRD bundles like `gateway-api-crds` had to be wrapped in dummy Helm charts (`templates/gateway-api-standard.yaml`) and wired through hardcoded Go checks in `bootstrap.go` and `generator.go`.

At the same time, [ADR-0003](ADR-0003-versioned-per-cluster-catalogs.md) allows hub and spoke clusters to pin different catalog versions in the same repository. A flat `platform-components/crds/<service>/` directory would collide whenever two clusters run different versions of the same service.

We need a unified, safe CRD lifecycle model that solves CRD upgrades for **DRY mode today**—without forcing `kubara generate` to download Helm charts or run Helm templates—and carries forward cleanly into WET mode ([ADR-0010](ADR-0010-platform-manifest-hydration-and-guardrails.md)).

## Decision Drivers

* **Keep DRY `kubara generate` fast and offline:** Extracting CRDs during `kubara generate` would force DRY users to fetch and render upstream Helm charts on every generate run.
* **Safe CRD upgrades without accidental deletion:** CRDs must be applied with Server-Side Apply and protected against GitOps pruning so deleting or refactoring an application never wipes cluster Custom Resources.
* **Multi-version fleet safety ([ADR-0003](ADR-0003-versioned-per-cluster-catalogs.md)):** Hub and spoke clusters pinned to different catalog versions must never overwrite each other's CRD manifests.
* **Early collision detection:** Conflicting CRD definitions for the same GVK across two enabled services on the same cluster must fail generation before reaching a cluster.
* **Retire `bootstrap-crds` and hardcoded CRD services:** Replace ad-hoc CRD charts with one uniform mechanism.

## Considered Options

* **Option 1: Keep `bootstrap-crds` and add more standalone CRD charts as needed.** Maintain manual umbrella CRD charts in the bootstrap catalog.
* **Option 2: Extract CRDs dynamically during `kubara generate`.** Have `kubara generate` fetch/render every enabled Helm chart in both DRY and WET modes to split CRDs out on the fly.
* **Option 3: Pre-extract version-scoped CRDs during catalog packaging and wire `<service>-crds` components via the Component Graph.** Extract CRDs once when building/releasing a catalog artifact into `platform-components/crds/<service>/<version>/`, validate collisions during `kubara generate`, and let GitOps controllers sync CRDs with Server-Side Apply and no prune.

## Decision Outcome

Chosen option: "**Option 3: Pre-extract version-scoped CRDs during catalog packaging and wire `<service>-crds` components via the Component Graph**", because it solves CRD upgrades for both DRY and WET modes while keeping `kubara generate` in DRY mode completely free of upstream chart downloads and Helm execution.

### Architectural Design

#### 1. Catalog Packaging: Pre-Extracted, Version-Scoped CRDs

During catalog build/packaging (in `catalogs/` CI/packaging scripts, later reusable via kubara tooling), CRDs for each service chart—both from chart `crds/` directories and from template-rendered CRDs—are extracted into plain YAML files inside the catalog artifact:

```text
platform-components/crds/<service>/<version>/
```

* `<version>` is the resolved chart/service version (or catalog-declared CRD bundle version for `sourceType: manifests` services).
* Every file contains canonical, single-object `CustomResourceDefinition` YAML (`<Kind>-<name>.yaml` or `<crd-name>.yaml`).
* Because CRDs are pre-extracted at catalog packaging time, `kubara generate` simply copies the immutable CRD directory for each enabled service—zero network calls, zero Helm execution in DRY mode.
* When hub and spoke clusters pin different catalog versions ([ADR-0003](ADR-0003-versioned-per-cluster-catalogs.md)), each cluster references its own `<version>` subdirectory with zero file collisions.

#### 2. Component Graph Integration (`<service>-crds`)

Building on [ADR-0007](ADR-0007-declarative-service-metadata-and-component-graph.md):

* Whenever an enabled service ships pre-extracted CRDs under `platform-components/crds/<service>/<version>/`, Go automatically adds a `<service>-crds` component to that cluster's Component Graph with:
  * `role: crds`
  * `path: platform-components/crds/<service>/<version>`
  * `syncHints: { serverSideApply: true, prune: false }`
  * An ordering edge `<service>` depends on `<service>-crds`.
* Standalone CRD services (such as `gateway-api-crds`) use `sourceType: manifests`, `role: crds`, and `enableWhen: 'cluster.networking.type == "gateway"'`—requiring no dummy Helm chart and no Go hardcoding.
* In DRY mode, engine templates configure `skipCrds: true` (Argo CD) or `crds: Skip` (Flux) on the app component. For upstream charts that render CRDs inside `templates/` instead of `crds/` (e.g., `cert-manager`, `kube-prometheus-stack`, `external-secrets`), the catalog's default `values.yaml` or `values.generated.yaml.tplt` disables template-rendered CRDs so the `<service>-crds` component is the single owner.

#### 3. Ordering Behavior Across GitOps Engines

* **Argo CD:** Argo CD's App-of-Apps sync-waves do not block on child `Application` health. For CRDs, waiting on normal reconciliation retry convergence is accepted and deliberate: `<service>-crds` gets a lower sync-wave and `ServerSideApply=true`, `Prune=false`, `Replace=false`, while `<service>` converges as soon as CRDs establish.
* **Flux ([ADR-0011](ADR-0011-flux-v2-engine-and-multi-engine-bootstrap.md)):** Flux natively enforces ordering via `Kustomization.spec.dependsOn` referencing `<service>-crds` with `prune: false` and `wait: true`.
* **Day-0 Bootstrap:** `kubara bootstrap` pre-applies bootstrap-critical CRDs (from `platform-components/crds/`) before installing the GitOps controller so initial engine CRs apply cleanly.

#### 4. Cross-Service CRD Collision Detection (`libkubara`)

Extend `libkubara/crdvalidate` with a multi-CRD `Registry`:

* Loads all `CustomResourceDefinition` objects across a cluster's enabled `<service>-crds` components during `kubara generate`.
* Fails generation immediately if two different services on the same cluster define conflicting schemas for the same CRD `group/version/kind`.
* Exposes `APIVersions() []string` (returning both `group/version` and full `group/version/Kind`) and `IsNamespaced(gvk)` so [ADR-0010](ADR-0010-platform-manifest-hydration-and-guardrails.md) can synthesize cluster capabilities directly from pre-extracted CRDs without a two-pass Helm render.

#### 5. Retiring `bootstrap-crds`

Once per-service pre-extracted CRD components cover the services previously bundled in `bootstrap-crds`, `bootstrap-crds` is removed from `catalogs/bootstrap/` and from `src/internal/catalog/bootstrap.go`.

### Non-Goals

Specifically out of scope for this ADR:

* Hydrating application workloads into plain YAML ([ADR-0010](ADR-0010-platform-manifest-hydration-and-guardrails.md)).
* Replacing the external `helm` binary ([ADR-0009](ADR-0009-embedded-helm-v4-sdk-and-deterministic-chart-source.md)).
* Ordering Helm install/upgrade hooks (`pre-sync` / `post-sync`), which cannot rely on retry convergence and are addressed in [ADR-0010](ADR-0010-platform-manifest-hydration-and-guardrails.md).

### Consequences

* **Good**, because Helm's missing CRD upgrade gap is closed uniformly for both DRY and WET modes.
* **Good**, because DRY `kubara generate` remains fast and completely offline—no runtime chart downloading or templating to find CRDs.
* **Good**, because WET hydration ([ADR-0010](ADR-0010-platform-manifest-hydration-and-guardrails.md)) inherits pre-extracted CRDs for instant `APIVersions` synthesis and CR validation without a slow Pass-1 Helm render.
* **Good**, because `platform-components/crds/<service>/<version>/` works safely with per-cluster catalog versions ([ADR-0003](ADR-0003-versioned-per-cluster-catalogs.md)).
* **Good**, because `bootstrap-crds` bloat and hardcoded `gateway-api-crds` Go code are eliminated.
* **Neutral**, because catalog release pipelines must run a CRD extraction step (and check that extracted CRDs match chart versions in CI).
* **Bad**, because charts that template CRDs conditionally based on user values (rare, e.g. optional feature CRDs) must either include the full CRD superset in their pre-extracted bundle or document the exception.

### Confirmation

* Unit tests in `libkubara/crdvalidate` covering `Registry.CompileAll`, cross-service GVK collision failures, full `group/version/Kind` `APIVersions()`, and `IsNamespaced()`.
* Unit tests in `upstream/src/` verifying that enabling a service with pre-extracted CRDs emits `<service>-crds` into `.componentGraph` with versioned paths and `ServerSideApply=true`, `prune: false`.
* Catalog CI check verifying that every chart's pre-extracted `platform-components/crds/<service>/<version>/` matches the packaged chart version and contains only `CustomResourceDefinition` objects.
* Kind integration test confirming Argo CD DRY installs and upgrades CRDs via `<service>-crds`, activates `gateway-api-crds` via `enableWhen`, and converges cleanly without `bootstrap-crds`.

---

## Pros and Cons of the Options

### Option 1: Keep `bootstrap-crds` and add standalone CRD charts

* **Good**, because no catalog packaging changes are needed.
* **Bad**, because `bootstrap-crds` ships unrelated workloads, scales poorly as services are added, and forces manual maintenance every time an upstream chart updates CRDs.

### Option 2: Extract CRDs dynamically during `kubara generate`

* **Good**, because CRDs could theoretically reflect per-cluster Helm values.
* **Bad**, because DRY `kubara generate` loses its offline, fast, template-only property and must fetch and execute Helm charts.
* **Bad**, because it introduces a fragile `crdDisableValues` field on `ServiceDefinition` and adds a full extra render pass to hydration.

### Option 3: Pre-extract version-scoped CRDs during catalog packaging

* **Good**, because CRD extraction happens once per catalog release, not on every developer laptop or CI `kubara generate` run.
* **Good**, because CRDs are static, reviewable artifacts in the catalog OCI bundle, immediately usable by both DRY and WET modes.
* **Bad**, because external catalog authors must follow the `platform-components/crds/<service>/<version>/` convention if they want automatic `<service>-crds` component wiring (plain chart `crds/` remains a fallback if they omit it).

## More Information

* Builds on [ADR-0003](ADR-0003-versioned-per-cluster-catalogs.md) and [ADR-0007](ADR-0007-declarative-service-metadata-and-component-graph.md).
* Directly simplifies [ADR-0010](ADR-0010-platform-manifest-hydration-and-guardrails.md) by supplying pre-extracted CRDs for `APIVersions` synthesis and CR validation.
