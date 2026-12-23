# ADR Index

This page provides an overview of all Architecture Decision Records (ADRs) in **kubara**.

**Location of ADR files:** `docs/content/10_decisions/`

## Overview

| ADR                                                                        | Title                                                                | Status   |
| -------------------------------------------------------------------------- | -------------------------------------------------------------------- | -------- |
| [ADR-0001](ADR-0001-replace-deprecated-nginx-ingress.md)                   | Replace Deprecated Nginx Ingress                                     | accepted |
| [ADR-0002](ADR-0002-declarative-service-catalogs.md)                       | Declarative Service Catalogs With ServiceDefinition                  | accepted |
| [ADR-0003](ADR-0003-versioned-per-cluster-catalogs.md)                     | Versioned Per-Cluster Catalog                                        | accepted |
| [ADR-0004](ADR-0004-integrate-libkubara-and-crd-configuration.md)          | Integrate libkubara and Declarative CRD-Based Platform Configuration | accepted |
| [ADR-0005](ADR-0005-improve-env-var-handling.md)                           | Improve Environment Variable Handling                                | accepted |
| [ADR-0006](ADR-0006-generic-gitops-engine.md)                              | Generic GitOps Engine Integration                                    | accepted |
| [ADR-0007](ADR-0007-declarative-service-metadata-and-component-graph.md) | Declarative Service Metadata and Component Graph                     | proposed |
| [ADR-0008](ADR-0008-pre-extracted-version-scoped-crd-management.md)      | Pre-Extracted, Version-Scoped CRD Management                         | proposed |
| [ADR-0009](ADR-0009-embedded-helm-v4-sdk-and-deterministic-chart-source.md) | Embedded Helm v4 SDK and Deterministic ChartSource                | proposed |
| [ADR-0010](ADR-0010-platform-manifest-hydration-and-guardrails.md)       | Platform Manifest Hydration (WET Mode) and Render Guardrails         | proposed |
| [ADR-0011](ADR-0011-flux-v2-engine-and-multi-engine-bootstrap.md)        | Flux v2 Engine Support and Multi-Engine Bootstrap                    | proposed |
| [ADR-0012](ADR-0012-pluggable-output-sinks-and-render-lockfile.md)       | Pluggable Output Sinks (OCI Artifacts) and Render Lockfile           | proposed |

!!! info
    Add new ADRs to this table once created (or generate this page automatically via CI.)

## Status values

- `proposed` – under discussion
- `accepted` – approved decision
- `active` – currently being implemented (optional)
- `superseded` – replaced by a newer ADR
- `deprecated` – no longer valid but kept for traceability
