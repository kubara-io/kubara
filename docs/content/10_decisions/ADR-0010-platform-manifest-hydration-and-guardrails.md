| status       | date       | decision-makers | consulted   | informed |
|:-------------|:-----------|:----------------|:------------|:---------|
| **proposed** | 2026-12-23 | kubara-Team     | kubara-Team | -        |

# Platform Manifest Hydration (WET Mode) and Render Guardrails

## Context and Problem Statement

In DRY mode, `kubara generate` emits umbrella Helm charts under `platform-components/helm/` and per-cluster values files under `platform-configs/<cluster>/helm/`, leaving Helm rendering to Argo CD's `repo-server` at reconcile time. At scale, controller-side Helm rendering hits severe resource limits (Argo CD `repo-server` OOM-kills around [125 applications](https://docs.kubara.io/latest-stable/2_concepts/scale_and_ha/)), hides real manifest diffs until sync time, and forces controllers to fetch upstream Helm charts at runtime.

Rendering charts during `kubara generate` into plain Kubernetes YAML (hydrated / **WET** mode) moves templating off the cluster and produces reviewable, deterministic Git diffs. However, an analysis of all 20 charts across kubara's bootstrap and general catalogs uncovered five real hazards that break a naive `helm template`:

1. **Helm hooks:** 47 hooks render across 7 charts, including 11 `test` hooks and 3 destructive `pre-delete` hooks (`longhorn-uninstall`, `kyverno-rm-webhooks`, `kyverno-scale-to-zero`). Dropping all hooks breaks required lifecycle jobs (`redis-secret-init`, `dex-restarter`, `velero` upgrades, `kyverno` migrations).
2. **Strict `.Capabilities.APIVersions` checks:** `loki` checks full GVK `monitoring.coreos.com/v1/ServiceMonitor` and silently omits its `ServiceMonitor` if only `monitoring.coreos.com/v1` is passed; `velero` checks `snapshot.storage.k8s.io/v1`.
3. **Secrets and non-determinism:** 18 `kind: Secret` objects render on defaults (5 config-as-Secret objects, 10 empty runtime-populated placeholders like `argocd-secret` and webhook certs). Optional values trigger `randAlphaNum` and `genSignedCert` across 7 upstream subcharts.
4. **Namespace handling:** Several namespaced objects omit `metadata.namespace`, while others intentionally target a different namespace (`kube-system`, `argocd`) than `.Release.Namespace`.
5. **Engine hook asymmetry:** Argo CD enforces `PreSync`/`PostSync` ordering *inside* a single `Application` (not across separate Applications), whereas Flux orders exclusively via `Kustomization.spec.dependsOn` across directories.

With service metadata ([ADR-0007](ADR-0007-declarative-service-metadata-and-component-graph.md)), pre-extracted CRDs ([ADR-0008](ADR-0008-pre-extracted-version-scoped-crd-management.md)), and the embedded Helm v4 SDK ([ADR-0009](ADR-0009-embedded-helm-v4-sdk-and-deterministic-chart-source.md)) in place, this ADR defines the WET hydration pipeline and its safety guardrails.

## Decision Drivers

* **Declarative DRY/WET coexistence:** Users choose `dry` (default) or `hydrated` declaratively in `config.yaml` with zero forced migration.
* **Deterministic, safe plain YAML:** Block leaked secrets, destructive uninstall hooks, non-deterministic renders, and cross-namespace corruption before manifests reach Git.
* **Keep `libkubara` lean:** Validate Custom Resources against pre-extracted CRDs and perform structural/duplicate checks in-process, without compiling multi-version core Kubernetes OpenAPI schema blobs into the binary.
* **Engine-compatible hook layout:** Support both Argo CD and Flux ([ADR-0011](ADR-0011-flux-v2-engine-and-multi-engine-bootstrap.md)) cleanly from one rendered directory structure.
* **Clean in-memory boundaries:** Keep rendering and manifest transformation modular in memory so future OCI sinks ([ADR-0012](ADR-0012-pluggable-output-sinks-and-render-lockfile.md)) and air-gap image rewriting plug in cleanly.

## Considered Options

* **Option 1: Emit Argo-only hydrated output with `argocd.argoproj.io/hook` annotations and external `kubeconform` checks.** Simpler short term, but locks hydrated YAML to Argo CD and keeps an external validator dependency.
* **Option 2: Declarative WET mode with embedded Helm v4, pre-extracted CRD capability synthesis, dual-compatible hook layout, safety guardrails, and `libkubara` validation.** Render pure plain YAML to `rendered/<cluster>/<service>/` using the components built in ADRs 0007–0009.

## Decision Outcome

Chosen option: "**Option 2: Declarative WET mode with embedded Helm v4, pre-extracted CRD capability synthesis, dual-compatible hook layout, safety guardrails, and `libkubara` validation**", because it eliminates controller-side Helm load while keeping hydrated output deterministic, safe, and engine-neutral.

### Architectural Design

#### 1. Configuration and Output Layout

Add a `rendering` block to `PlatformSetup.spec.gitops`:

```yaml
gitops:
  engine: argocd
  selfManaged: enabled
  rendering:
    mode: hydrated # dry (default) | hydrated
```

* **Output path:** Hydrated manifests are written to `rendered/<cluster>/<service>/` with **one canonical YAML file per Kubernetes object** (e.g., `Deployment-argocd-server.yaml`, disambiguated by namespace on cross-namespace name collisions).
* **DRY artifact retention:** `platform-components/helm/` continues to be written alongside `rendered/` in hydrated mode so users can inspect chart inputs and toggle between DRY and WET cleanly.
* **CRD stripping:** Any `CustomResourceDefinition` rendered inside a chart is stripped from `rendered/<cluster>/<service>/` because CRDs are owned by `platform-components/crds/<service>/<version>/` ([ADR-0008](ADR-0008-pre-extracted-version-scoped-crd-management.md)).

#### 2. Cluster Capabilities Profile (No Two-Pass Helm Render)

* Promote `kubernetesVersion` to a cluster-level field on `hub` and `spokes[]` (falling back to `terraform.kubernetesVersion` when configured) and add optional `capabilities.apiVersions` overrides for cluster-preinstalled APIs (e.g., `snapshot.storage.k8s.io/v1`).
* **Automatic GVK synthesis:** Because CRDs are pre-extracted in the catalog ([ADR-0008](ADR-0008-pre-extracted-version-scoped-crd-management.md)), kubara reads all enabled `<service>-crds` directories into `libkubara/crdvalidate.Registry` and computes full `group/version` and `group/version/Kind` entries (e.g., `monitoring.coreos.com/v1/ServiceMonitor`) in one pass—no two-pass Helm rendering needed.
* **Optional brownfield helper:** Provide `kubara cluster profile capture` to query a live cluster's server version and discovery API resources and print/write the `capabilities` snippet.

#### 3. Hooks Policy and Dual-Engine Directory Layout

* **Always drop:** `test`, `pre-delete`, `post-delete`, `pre-rollback`, and `post-rollback` hooks are stripped unconditionally.
* **Install/upgrade hooks (`pre-install`, `pre-upgrade`, `post-install`, `post-upgrade`):**
  * Assign deterministic content-hashed names to immutable `Job` objects (e.g., `<name>-<sha256[:8]>`) so upgrades trigger cleanly on both Argo CD and Flux.
  * Place manifests into explicit subdirectories under the service's rendered directory:
    ```text
    rendered/<cluster>/<service>/
      pre-sync/   # present only if pre-install / pre-upgrade hooks exist
      app/        # standard workloads
      post-sync/  # present only if post-install / post-upgrade hooks exist
    ```
  * Keep normalized `helm.sh/hook*` annotations on hook objects (do not emit `argocd.argoproj.io/hook`):
    * **Argo CD** points a single `Application` (`directory.recurse: true`) at `rendered/<cluster>/<service>/` so Argo CD's `gitops-engine` natively orders `PreSync` → `Sync` → `PostSync` within one Application.
    * **Flux ([ADR-0011](ADR-0011-flux-v2-engine-and-multi-engine-bootstrap.md))** ignores `helm.sh/hook` and wires separate `Kustomization` CRs for `pre-sync/`, `app/`, and `post-sync/` chained via `spec.dependsOn` + `wait: true`.
* **Per-service override:** Add optional `ServiceDefinition.spec.hookPolicy` (`convert` default | `drop` | `as-workload`, or per-hook-name overrides) for charts whose hooks should run as normal workloads or be omitted.

> **Open verification item before implementation:** Run a small Kind prototype with Argo CD to confirm exact `helm.sh/hook` + `helm.sh/hook-delete-policy` + content-hashed `Job` behavior on no-op re-syncs vs. real upgrades, and refine the exact annotation normalization rules accordingly.

#### 4. Secrets Guard, Namespace Injection, and Basic Validation

* **Secrets guard:** Fail closed when any rendered `Secret` contains populated `data` or `stringData`, unless its name matches `ServiceDefinition.spec.secretAllowlist` (for non-secret config-as-Secret objects like `alertmanager-*` or `policy-reporter-*`). Preserve empty runtime-populated placeholder `Secret`s (e.g., `argocd-secret`, webhook certs) and pass diff-ignore hints to engine templates so controllers do not overwrite runtime keys.
* **Namespace injection:** Inject the service's target `metadata.namespace` **only** on namespaced resources whose `metadata.namespace` is empty, leaving explicit cross-namespace objects (`kube-system`, `argocd`) and cluster-scoped resources untouched. Scope lookup combines a compact built-in core Kubernetes GVK scope table with `crdvalidate.Registry.IsNamespaced(gvk)`.
* **In-process validation (`libkubara`):**
  * Extend `libkubara/manifest` with canonical sorting, one-file-per-object naming, mutation helpers, and duplicate `GVK + namespace + name` collision detection.
  * Validate rendered Custom Resources against the cluster's compiled `libkubara/crdvalidate.Registry` (OpenAPI v3 + CEL).
  * Validate core Kubernetes objects structurally (valid `apiVersion`, `kind`, `metadata.name`, scope/namespace consistency, no duplicate objects) via `libkubara`—explicitly **without** embedding multi-version core Kubernetes OpenAPI schema blobs in `libkubara`.

#### 5. CI Drift and Determinism Gate (`kubara generate --check`)

* Add `kubara generate --check`, which renders twice in memory to catch non-determinism (`randAlphaNum`, `genSignedCert`, timestamps) and diffs against on-disk `rendered/` and `platform-components/crds/`, exiting non-zero on drift or non-determinism.
* Update `kubara bootstrap` so WET mode applies bootstrap manifests directly from hydrated output rather than re-rendering separately.

#### 6. Clean Internal Pipeline Seam

Structure `src/internal/hydrate/` so `Engine.RenderCluster(ctx, input)` executes purely in memory, supports ordered post-render `ManifestTransformer` functions (`func([]*manifest.Object) ([]*manifest.Object, error)`), and returns structured `libkubara/manifest.Object` components before writing to disk. This keeps future OCI sinks ([ADR-0012](ADR-0012-pluggable-output-sinks-and-render-lockfile.md)) and air-gap image discovery/rewriting cleanly decoupled.

### Non-Goals

Specifically out of scope for this ADR:

* Embedded core Kubernetes OpenAPI v3 schema blobs inside `libkubara` (basic structural + CRD OpenAPI/CEL validation is sufficient).
* Embedded `sigs.k8s.io/kustomize/api` as a catalog source renderer.
* OCI artifact delivery sinks and `.kubara-render.lock.yaml` ([ADR-0012](ADR-0012-pluggable-output-sinks-and-render-lockfile.md)).
* Flux v2 bootstrap catalog templates and readiness adapters ([ADR-0011](ADR-0011-flux-v2-engine-and-multi-engine-bootstrap.md)).
* Hydrating user workload onboarding directories (`platform-configs/<cluster>/apps/`).

### Consequences

* **Good**, because Argo CD `repo-server` stops rendering Helm charts at reconcile time, removing the ~125-application memory wall.
* **Good**, because Git diffs show the exact Kubernetes manifests about to be applied.
* **Good**, because `libkubara` remains lightweight and decoupled from the Kubernetes minor release cycle.
* **Good**, because pre-extracted CRDs ([ADR-0008](ADR-0008-pre-extracted-version-scoped-crd-management.md)) eliminate the need for a two-pass Helm render.
* **Neutral**, because `ServiceDefinition` gains two hydration-specific optional fields (`hookPolicy`, `secretAllowlist`).
* **Bad**, because catalogs must now be tested in both DRY and WET modes (automated via `kubara generate --check`).

### Confirmation

* Fixture test suite across all 20 charts in `catalogs/` verifying:
  * Double-render produces byte-identical output.
  * All 11 `test` hooks and 3 `pre-delete` hooks (`longhorn-uninstall`, `kyverno-rm-webhooks`, `kyverno-scale-to-zero`) are absent from `rendered/`.
  * `loki` renders its `ServiceMonitor` automatically when `kube-prometheus-stack` is enabled, and `velero` renders `VolumeSnapshotClass` when `snapshot.storage.k8s.io/v1` is configured.
  * Un-namespaced namespaced objects receive injected namespaces while `kube-system` / `argocd` cross-namespace objects remain untouched.
  * Un-allowlisted populated `Secret`s fail hydration while allowlisted config secrets and empty placeholders pass.
  * `kubara generate --check` catches manual edits and injected `randAlphaNum` non-determinism.
* Kind integration test confirming Argo CD WET full convergence and upgrade idempotency on content-hashed hook Jobs.

---

## Pros and Cons of the Options

### Option 1: Argo-only hydrated output + external `kubeconform`

* **Good**, because hook translation can target Argo CD annotations directly.
* **Bad**, because rendered output cannot be consumed cleanly by Flux v2 and retains an external `kubeconform` binary dependency.

### Option 2: Engine-neutral WET pipeline with `libkubara` validation and dual-compatible hook layout

* **Good**, because one hydrated directory layout serves both Argo CD and Flux while enforcing determinism, secret safety, and CR validation in-process.
* **Bad**, because hook behavior on Argo CD with `helm.sh/hook` + content-hashed Jobs requires careful Kind verification before locking final annotation rules.

## More Information

* Builds on [ADR-0007](ADR-0007-declarative-service-metadata-and-component-graph.md), [ADR-0008](ADR-0008-pre-extracted-version-scoped-crd-management.md), and [ADR-0009](ADR-0009-embedded-helm-v4-sdk-and-deterministic-chart-source.md).
* Extended by [ADR-0011](ADR-0011-flux-v2-engine-and-multi-engine-bootstrap.md) (Flux v2) and [ADR-0012](ADR-0012-pluggable-output-sinks-and-render-lockfile.md) (OCI sinks & render lockfile).
