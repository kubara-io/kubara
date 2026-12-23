| status       | date       | decision-makers | consulted   | informed |
|:-------------|:-----------|:----------------|:------------|:---------|
| **proposed** | 2026-12-23 | kubara-Team     | kubara-Team | -        |

# Declarative Service Metadata and Component Graph

## Context and Problem Statement

[ADR-0002](ADR-0002-declarative-service-catalogs.md) introduced `ServiceDefinition` (`kubara.io/v1alpha1`) to decouple kubara's core CLI from a compile-time service registry, and [ADR-0006](ADR-0006-generic-gitops-engine.md) moved GitOps configuration to the top level of `PlatformSetup` to prepare for multiple GitOps engines.

In practice, platform wiring still breaks the Catalog Boundary in two places:

1. **Hardcoded service names in Go and bootstrap templates:** `src/internal/catalog/bootstrap.go` hardcodes bootstrap service names, conditional CRD services like `gateway-api-crds` require Go checks in `generator.go`, and `catalogs/bootstrap/` templates carry service-specific special cases such as hardcoded `longhorn` namespace handling and Argo-specific annotations (`velero`, `kube-prometheus-stack`).
2. **No controller-agnostic component model:** `ServiceDefinition.spec` currently only declares `chartPath`, `status`, `clusterTypes`, and `configSchema`. It cannot express target namespaces, service ordering dependencies, conditional activation, or non-Helm raw manifest services. As a result, every GitOps bootstrap catalog has to re-derive service lists, paths, and special cases inside Go templates.

We need a minimal, rendering-mode-agnostic extension to `ServiceDefinition` and a validated per-cluster **component graph** built in Go so catalog templates render engine-specific CRs from structured data without hardcoding service names.

## Decision Drivers

* **Preserve the Catalog Boundary:** Go code must operate on generic `ServiceDefinition` metadata, never on hardcoded service names (`longhorn`, `gateway-api-crds`, `bootstrap-crds`, etc.).
* **Keep `ServiceDefinition` lean and durable:** Add only mode-agnostic identity and deployment fields here; do not pollute the core service schema with hydration-specific or engine-specific workarounds.
* **Immediate value in DRY mode:** Existing Argo CD DRY workflows must benefit immediately with zero breaking changes for current `config.yaml` files or external catalogs.
* **Foundation for follow-up ADRs:** Provide the clean structural model consumed by CRD management ([ADR-0008](ADR-0008-pre-extracted-version-scoped-crd-management.md)), manifest hydration ([ADR-0010](ADR-0010-platform-manifest-hydration-and-guardrails.md)), and Flux v2 ([ADR-0011](ADR-0011-flux-v2-engine-and-multi-engine-bootstrap.md)).

## Considered Options

* **Option 1: Keep `ServiceDefinition` minimal and continue deriving wiring in catalog templates.** Leave service namespaces, ordering, and conditional activation to template conditionals and occasional Go helpers.
* **Option 2: Add Go-side engine adapters that emit GitOps CRs directly.** Compute service wiring in Go and render Argo CD / Flux CR structs directly from Go code.
* **Option 3: Extend `ServiceDefinition` with mode-agnostic deployment metadata and inject a validated Component Graph into catalog templates.** Keep engine CR syntax strictly in catalog templates while Go resolves enabled services, evaluates predicates, validates the DAG, and exposes a deterministic component graph.

## Decision Outcome

Chosen option: "**Option 3: Extend `ServiceDefinition` with mode-agnostic deployment metadata and inject a validated Component Graph into catalog templates**", because it upholds [ADR-0002](ADR-0002-declarative-service-catalogs.md) and [ADR-0006](ADR-0006-generic-gitops-engine.md) while eliminating hardcoded service names in Go and giving every engine catalog one validated, deterministic source of truth.

### Architectural Design

#### 1. Minimal `ServiceDefinition` Extensions

Extend `ServiceDefinition.spec` (`kubara.io/v1alpha1`) with five backward-compatible, mode-agnostic fields:

* `sourceType`: `helm` (default when omitted) or `manifests` (raw Kubernetes YAML directory under `platform-components/manifests/<path>`, eliminating dummy Helm wrappers for static manifest bundles such as `gateway-api-crds`).
* `path`: Source path relative to `platform-components/<sourceType>/`. Existing `chartPath` remains supported as an alias when `sourceType` is `helm`.
* `namespace`: Target namespace for the service (defaults to `metadata.name` when omitted, removing hardcoded namespace checks like `longhorn`).
* `role`: `app` (default) or `crds` (identifies standalone CRD-only services for lifecycle hints such as `ServerSideApply` and `prune: false`).
* `dependsOn`: Optional list of canonical service names that must precede this service in the component graph.
* `enableWhen`: Optional CEL expression evaluated against the cluster configuration context (for example, `cluster.networking.type == "gateway"`), replacing Go-level conditional service checks.

Example:

```yaml
apiVersion: kubara.io/v1alpha1
kind: ServiceDefinition
metadata:
  name: gateway-api-crds
  annotations:
    kubara.io/category: networking
spec:
  sourceType: manifests
  path: gateway-api-crds
  status: enabled
  clusterTypes: [hub, spoke]
  role: crds
  enableWhen: 'cluster.networking.type == "gateway"'
```

#### 2. Per-Cluster Component Graph (DAG)

During `kubara generate`, Go resolves enabled services for the hub and each spoke cluster into a deterministic **Component Graph**:

* Evaluates `clusterTypes`, cluster `services.<name>.status`, and `enableWhen` CEL expressions.
* Validates `dependsOn` references: fails generation on missing/disabled required dependencies or cycles (DAG check).
* Produces an ordered list of per-cluster components containing:
  * `name`, `service`, `role` (`app` | `crds`), `sourceType` (`helm` | `manifests`)
  * `path` (source path), `namespace`, `dependsOn`
  * Engine-neutral `syncHints` (`serverSideApply`, `prune`)
  * Per-spoke `gitopsOverrides` (`targetRevision`, `path`)
* Injects the resolved graph into `libtemplate.NewData()` under `.componentGraph` alongside existing template keys for backward compatibility.

#### 3. Catalog Boundary Cleanup

* Remove hardcoded service-specific checks from `src/internal/cmd/generate/generator.go` and eliminate service-name hardcodes in `src/internal/catalog/bootstrap.go` where declarative metadata suffices.
* Update `catalogs/general/services/*.yaml` with explicit `namespace` and `dependsOn` where needed.
* Gate existing engine-specific annotations in general catalog templates (such as Argo CD sync-wave annotations on `velero`) behind engine checks or move ordering to `dependsOn`.
* Update the Argo CD bootstrap catalog to consume `.componentGraph` in DRY mode.

### Non-Goals

Specifically out of scope for this ADR:

* CRD extraction from Helm charts or retiring `bootstrap-crds` ([ADR-0008](ADR-0008-pre-extracted-version-scoped-crd-management.md)).
* Replacing the external `helm` binary ([ADR-0009](ADR-0009-embedded-helm-v4-sdk-and-deterministic-chart-source.md)).
* Hydrated (WET) rendering mode, hook policies, or secret allowlists ([ADR-0010](ADR-0010-platform-manifest-hydration-and-guardrails.md)).
* Embedded Kustomize (`sigs.k8s.io/kustomize/api`) as a catalog service source type (no catalog service currently uses Kustomize; adding a source type later is purely additive).
* Flux v2 catalog templates ([ADR-0011](ADR-0011-flux-v2-engine-and-multi-engine-bootstrap.md)).

### Consequences

* **Good**, because Go code stops hardcoding platform app names and conditional CRD wiring.
* **Good**, because `ServiceDefinition` stays small and backward-compatible with existing catalogs (`sourceType: helm`, `role: app`, `namespace: <name>` are all defaults).
* **Good**, because `dependsOn` cycle detection and `enableWhen` CEL errors fail fast at generation time.
* **Good**, because raw `manifests` services no longer need dummy Helm chart wrappers.
* **Neutral**, because `kubara` evaluates CEL expressions in `ServiceDefinition.spec.enableWhen` (reusing `cel-go` already present in `go.mod`).
* **Bad**, because bootstrap catalog templates must migrate to `.componentGraph` to take advantage of the new metadata (mitigated by keeping existing template keys intact during migration).

### Confirmation

* Unit tests in `src/internal/catalog/` and `src/internal/componentgraph/` verifying:
  * Backward-compatible loading of existing `ServiceDefinition` files using only `chartPath`.
  * `enableWhen` CEL predicate evaluation and compile-time error reporting on invalid expressions.
  * DAG cycle detection, missing-dependency errors, and deterministic topological sorting.
  * `sourceType: manifests` asset copying into `platform-components/manifests/`.
* Architecture check: zero hardcoded general-catalog service names (`longhorn`, `gateway-api-crds`, `velero`, `loki`) in `src/internal/cmd/generate/`.
* Existing Argo CD DRY integration tests pass without regression.

---

## Pros and Cons of the Options

### Option 1: Keep `ServiceDefinition` minimal and derive wiring in templates

* **Good**, because no Go schema changes are required.
* **Bad**, because every new GitOps engine catalog duplicates service workarounds, namespace rules, and conditional checks.
* **Bad**, because conditional services like `gateway-api-crds` keep leaking back into Go code.

### Option 2: Go-side engine adapters emitting GitOps CRs directly

* **Good**, because engine CR structure is strongly typed in Go.
* **Bad**, because it violates [ADR-0002](ADR-0002-declarative-service-catalogs.md) and [ADR-0006](ADR-0006-generic-gitops-engine.md): customizing an `ApplicationSet` or Flux `Kustomization` would require a new CLI release instead of a catalog update.

### Option 3: Mode-agnostic `ServiceDefinition` metadata + validated Component Graph

* **Good**, because Go owns validation and graph resolution while catalogs own engine CR syntax.
* **Good**, because DRY mode improves immediately without waiting for hydration or Flux.
* **Bad**, because the `.componentGraph` template contract becomes an API surface that catalogs depend on and must evolve compatibly.

## More Information

* Builds on [ADR-0002](ADR-0002-declarative-service-catalogs.md) and [ADR-0006](ADR-0006-generic-gitops-engine.md).
* Consumed directly by [ADR-0008](ADR-0008-pre-extracted-version-scoped-crd-management.md), [ADR-0010](ADR-0010-platform-manifest-hydration-and-guardrails.md), and [ADR-0011](ADR-0011-flux-v2-engine-and-multi-engine-bootstrap.md).
