# Helm integration tests

Cluster-backed integration tests for the `dify` chart, written in Go with
[Terratest](https://terratest.gruntwork.io/). Unlike the `helm unittest` suites
under `charts/dify/tests/` (which only render templates), these tests apply the
rendered manifests to a **real** Kubernetes cluster and assert on live objects.

## The `utils` package

`utils` is where all the reusable plumbing lives, so a suite only writes its
own values, templates, and assertions:

- **`utils.New(t, Options{ChartDir, NamespacePrefix, BuildDeps})`** — verifies
  `helm`/`kubectl` are on `PATH`, checks the cluster is reachable, and
  (optionally) runs `helm dependency build`.
- **`h.EnsureHelmRelease(HelmReleaseConfig{...})`** — idempotent
  `helm upgrade --install` for an operator/dependency, short-circuited by a CRD
  check.
- **`h.NewNamespace(role)`** — a uniquely-suffixed namespace with automatic
  teardown (set `DIFY_IT_KEEP=1` to keep it for debugging).
- **`h.Render(RenderOptions{...})`** — `helm template` returning parsed
  `Manifests` you can filter (`.Kind("Secret")`), name (`.Names()`), and apply
  (`ns.ApplyManifests(...)`).
- **`ns.WaitForCondition(kind, name, condition, timeout)`** — typed
  `kubectl wait` with a describe dump on failure.
- **Declarative selectors** — `ns.Secret(name)` / `ns.ConfigMap(name)` return a
  `*KV` supporting `.Field(key).Equals(...) / .NotEmpty() / .Absent()` and
  `.FieldCount(n)`, chained fluently.
- **`utils.AssertSecretParity(t, a, b)`** — byte-for-byte diff of every Secret
  in namespace `a` against its counterpart in `b`.

## Running

You provide the cluster (e.g. a local `kind` cluster); the tests never create or
destroy clusters, only namespaces inside the active `kubectl` context.

Requirements on `PATH`: `go`, `helm`, `kubectl`.

```bash
kubectl config use-context kind-kind   # point at your cluster

make test-integration                  # all suites
make test-integration-external-secret  # just the external-secret suite

# or directly:
cd test/integration && go test -v ./...
cd test/integration && go test -v ./external-secret/... -run TestExternalSecretParity

# keep namespaces + inspect on failure:
DIFY_IT_KEEP=1 go test -v ./external-secret/...
```

## Adding a suite

1. Create `test/integration/<suite>/` as its own package.
2. Build the flow on `utils` primitives; keep suite-specific helpers
   (values, templates, fixtures) in that package.
3. Embed any static values/templates with `//go:embed` and hand them to
   `h.WriteFile(...)` / `h.Render(...)`.

See `external-secret/` for a worked example.
