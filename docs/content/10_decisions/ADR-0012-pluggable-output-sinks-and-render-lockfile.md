| status       | date       | decision-makers | consulted   | informed |
|:-------------|:-----------|:----------------|:------------|:---------|
| **proposed** | 2026-12-23 | kubara-Team     | kubara-Team | -        |

# Pluggable Output Sinks (OCI Artifacts) and Render Lockfile

## Context and Problem Statement

[ADR-0010](ADR-0010-platform-manifest-hydration-and-guardrails.md) writes hydrated manifests to a local directory (`rendered/<cluster>/<service>/`) inside the GitOps repository (or a separate Git checkout/worktree). While Git works well for most teams, larger fleets and restricted environments encounter two additional needs:

1. **OCI artifact delivery:** Argo CD 3.1+ (native OCI sources) and Flux (`OCIRepository`) can reconcile plain Kubernetes manifests directly from an OCI registry without committing thousands of hydrated YAML files to Git or exposing Git credentials to every cluster. Today, `PlatformSetup.spec.gitops.repo` enforces strict mutual exclusion (`has(self.git) != has(self.oci)`), which prevents keeping `configs`/`components` in Git while pushing hydrated output to an OCI registry.
2. **Reproducible provenance for CI and Air-Gap bundling:** Automated promotion pipelines and future air-gap bundling need a machine-readable record of *exactly* what inputs produced a hydrated output (kubara version, catalog digests, chart versions and SHA256s, effective `kubernetesVersion`/`apiVersions`, values hashes, and output digest).

Decoupling delivery targets and lockfile provenance into this ADR keeps core hydration ([ADR-0010](ADR-0010-platform-manifest-hydration-and-guardrails.md)) focused and avoids locking OCI/air-gap schemas before hydration itself is battle-tested.

## Decision Drivers

* **Support mixed Git source + OCI rendered output:** Teams commonly author `config.yaml` and values in Git while distributing hydrated manifests via an OCI registry.
* **Reuse existing OCI plumbing:** `upstream/src/go.mod` already depends on `oras.land/oras-go/v2` and `github.com/opencontainers/image-spec` for OCI catalog distribution.
* **Deterministic artifact digests:** Identical hydration inputs must produce byte-identical `tar+gzip` OCI layers (normalized timestamps, uid/gid, sorted entries) so unchanged runs do not trigger unnecessary rollouts.
* **Clean bridge to Air-Gap & Source Bundling:** Provide a deterministic lockfile format that an Air-Gap ADR can verify and bundle without changing hydration internals.

## Considered Options

* **Option 1: Git/local-directory output only.** Require users who want OCI delivery to wrap `kubara generate` with external `oras push` or `flux push artifact` scripts.
* **Option 2: Pluggable `Sink` interface (`DirSink` + `OCISink`), mixed `git`/`oci` rendered target in `PlatformSetup`, and deterministic `.kubara-render.lock.yaml`.** Make delivery targets first-class in `PlatformSetup` so engine bootstrap catalogs automatically emit matching Git or OCI source CRs.

## Decision Outcome

Chosen option: "**Option 2: Pluggable `Sink` interface (`DirSink` + `OCISink`), mixed `git`/`oci` rendered target in `PlatformSetup`, and deterministic `.kubara-render.lock.yaml`**", because it keeps repository wiring declarative in `config.yaml` and ensures Argo CD / Flux source CRs stay in sync with where hydrated output is actually published.

### Architectural Design

#### 1. `PlatformSetup` Repo Schema Extension

Extend `spec.gitops.repo` to allow an optional `rendered` target under either `git` or `oci`, relaxing the `RepoProto` CEL rule so `git.configs`/`git.components` may pair with `oci.rendered`:

```yaml
gitops:
  engine: argocd # or flux
  selfManaged: enabled
  rendering:
    mode: hydrated
  repo:
    git:
      configs:
        url: https://github.com/my-org/platform-configs.git
        targetRevision: main
      components:
        url: https://github.com/my-org/platform-components.git
        targetRevision: main
      # Optional: separate Git repo for hydrated manifests.
      # When omitted, defaults to configs repo at path "rendered".
      rendered:
        url: https://github.com/my-org/platform-rendered.git
        path: rendered
        targetRevision: main
    # Alternative: keep configs/components in Git and push hydrated manifests to OCI.
    oci:
      rendered:
        url: oci://registry.example.com/platform/rendered
        targetRevision: main
```

Validation rules (via Kubebuilder CEL):

* At most one `rendered` target may be configured across `git.rendered` and `oci.rendered`.
* `git.configs`/`git.components` vs. `oci.configs`/`oci.components` remain mutually exclusive for source repositories.

#### 2. `Sink` Interface (`src/internal/hydrate/sink.go`)

```go
type Sink interface {
    Write(ctx context.Context, result *RenderResult) (OutputDigest, error)
}
```

* **`DirSink` (default):** Writes canonical one-file-per-object YAML to the target directory (`rendered/` by default, or separate checkout path) and cleans stale files deterministically.
* **`OCISink`:** Packages the rendered tree into a deterministic `tar+gzip` layer (zeroed mtimes, sorted paths, fixed uid/gid) and pushes it to `gitops.repo.oci.rendered` via `oras-go/v2` (compatible with Argo CD 3.1+ OCI sources and Flux `OCIRepository`).
* Engine bootstrap catalogs inspect whether `rendered` is Git or OCI and emit the corresponding source references automatically.

#### 3. Deterministic Render Lockfile (`.kubara-render.lock.yaml`)

Write a deterministic provenance file recording:

* `kubaraVersion`
* Catalog references and resolved OCI digests
* Per-service resolved chart versions and SHA256 digests (from `ChartSource`, [ADR-0009](ADR-0009-embedded-helm-v4-sdk-and-deterministic-chart-source.md))
* Per-cluster effective `kubernetesVersion` and synthesized + overridden `apiVersions`
* Input values hashes per `(cluster, service)`
* Rendered output digest (`OutputDigest`)

`kubara generate --check` validates `.kubara-render.lock.yaml` alongside rendered output to guarantee end-to-end reproducibility.

### Non-Goals

Specifically out of scope for this ADR:

* Core hydration pipeline semantics, hook handling, or secret guards ([ADR-0010](ADR-0010-platform-manifest-hydration-and-guardrails.md)).
* Container image discovery, image-ref rewriting, or air-gap mirror bundle assembly (belongs in a dedicated Air-Gap & Source Bundling ADR that builds on `ChartSource`, `Engine.RenderCluster`, `ManifestTransformer`, and `.kubara-render.lock.yaml`).
* Cryptographic signing (Cosign/Sigstore) of OCI artifacts (future supply-chain enhancement).

### Consequences

* **Good**, because teams can keep small Git repos for `config.yaml` and values while distributing large hydrated manifest trees via OCI registries.
* **Good**, because deterministic tar packaging prevents spurious OCI digest churn on unchanged renders.
* **Good**, because `.kubara-render.lock.yaml` gives CI pipelines and future air-gap tooling verifiable input-to-output provenance.
* **Neutral**, because `oras-go/v2` is already in `upstream/src/go.mod`, adding no new major OCI libraries.
* **Bad**, because OCI push requires registry authentication during `kubara generate` (or an explicit `--push` flag / CI step so local dry runs do not unexpectedly mutate remote registries—exact UX to be finalized during review).

### Confirmation

* Unit tests verifying `PlatformSetup` CEL rules for valid/invalid `git` + `oci.rendered` combinations.
* Unit tests verifying deterministic `tar+gzip` layer digests across repeated runs on different timestamps.
* Integration tests pushing hydrated manifests to a local OCI registry (`zot` / `registry:2`) and reconciling them via Argo CD 3.1+ OCI source and Flux `OCIRepository`.

---

## Pros and Cons of the Options

### Option 1: Local directory / Git output only

* **Good**, because `kubara` needs no OCI push logic or mixed-repo schema rules.
* **Bad**, because teams using Argo CD OCI or Flux `OCIRepository` have to script artifact packaging externally and manually patch generated source URLs.

### Option 2: Pluggable `Sink` (`DirSink` + `OCISink`) + `.kubara-render.lock.yaml`

* **Good**, because Git and OCI delivery share one declarative configuration and catalog contract, and lockfile provenance aligns cleanly with air-gap workflows.
* **Bad**, because pushing to a remote OCI registry introduces side effects into `generate` that must be gated carefully (e.g., dry-run vs. push semantics).

## More Information

* Builds on [ADR-0009](ADR-0009-embedded-helm-v4-sdk-and-deterministic-chart-source.md), [ADR-0010](ADR-0010-platform-manifest-hydration-and-guardrails.md), and [ADR-0011](ADR-0011-flux-v2-engine-and-multi-engine-bootstrap.md).
* Provides the lockfile and OCI artifact foundation for the follow-up Air-Gap & Source Bundling ADR.
