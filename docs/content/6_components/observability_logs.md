
# Logs

Centralized log processing in our Kubernetes observability stack is handled by **Loki** and **Alloy**, with **Grafana** as the frontend for analysis. This stack provides a lightweight and scalable logging solution tailored for Kubernetes - similar to what Prometheus offers for metrics.

## Component Overview

- **Loki** is a log aggregation system that indexes logs by labels (e.g., pod, namespace, container). Unlike traditional logging systems (e.g., Elasticsearch), Loki does not index log content, which results in lower resource usage.
- **Alloy** runs as a DaemonSet on each node and collects logs directly from container log files. These logs are then pushed to Loki.
- **Grafana** acts as the user interface for exploring and analyzing logs with filters, queries, and correlations to metrics.

## Access & Integration

Logs can be accessed directly in Grafana under **Explore > Loki**. This interface allows you to search, filter, and group logs by labels, and even combine them with Prometheus metrics.

![Grafana Loki](../images/loki.jpeg)

You can find more about Grafana in the [Dashboards](../6_components/observability_dashboards.md) chapter.

## kubara Standardization

In kubara, **Alloy is enabled by default**. It is configured to automatically collect logs and enrich them with Kubernetes metadata such as namespace, pod name, container, and user-defined labels.

This ensures that logs from all applications are captured consistently and are immediately available for centralized analysis without per-project setup.

## Label-Based Logging

A core concept of Loki is **label-based filtering and grouping**. Typical labels applied automatically include:

- `namespace`
- `pod`
- `container`
- `app` (from pod labels)
- `loglevel` (optionally extracted from log content)

This enables precise queries like:

```
{namespace="my-app", loglevel="error"} |= "failed"
```

## Log format

Kubara configures JSON logging where supported. Not all components support it, so JSON output is not guaranteed for every container. Exceptions include:

- OAuth2 Proxy and kube-state-metrics.
- Redis, memcached, FRR, and NGINX/lighttpd error logs.
- Loki Canary, some sidecars, init containers, and helper scripts.

## Best Practices

- Use structured logging (e.g., JSON) whenever possible for better field extraction.
- Maintain consistent labels - especially `app`, `loglevel`, `team`, etc.
- Leverage Grafana's "Live Tail" feature for real-time log monitoring.
- Combine logs with metrics for faster root cause analysis (e.g., using "Split View").

## Chart Migration & Custom Overrides

Starting with the `general` catalog release migrating Loki to [`grafana-community/helm-charts`](https://github.com/grafana-community/helm-charts) (`loki` chart `>= 22.0.0` / umbrella chart `>= 2.0.0`, addressing [GHSA-jmcf-mrh6-hp33](https://github.com/grafana-community/helm-charts/security/advisories/GHSA-jmcf-mrh6-hp33)):

- **Default kubara setups:** No manual changes are required. Running `kubara generate` updates `deploymentMode` to `Monolithic` and removes deprecated keys (`loki.minio`, `loki.bloomCompactor`).
- **Custom `values-*.yaml` overrides:**
  - The upstream `values.schema.json` enforces `additionalProperties: false` at the chart root. Remove deprecated top-level keys such as `loki.minio`, `loki.bloomCompactor`, `loki.networkPolicy.flavor`, or `loki.rbac.pspEnabled`.
  - Prometheus metrics and rules now use the `app_instance` label instead of `cluster` to identify the Loki release. Update custom dashboards or alerts filtering on `cluster=~"..."` accordingly.
  - If you enable `loki.tenants` with gateway authentication, operational endpoints (`/flush`, `/ingester/*`, `/ring`, `/memberlist`, `/config`) are no longer exposed through the gateway (use `kubectl port-forward` instead), and `/ui/` is restricted to `gateway.admin`.

For full upstream details, see the [Loki Helm chart upgrade guide](https://github.com/grafana-community/helm-charts/tree/main/charts/loki#upgrading).