# Dify Enterprise Legacy · Helm

**English** · [简体中文](README.zh-CN.md)

Use this Helm chart to deploy and configure Dify Enterprise Legacy on Kubernetes.

## License and permitted uses

**Repository license — [Apache License 2.0](LICENSE) (open source).** Commercial use, modification, hosting and redistribution are permitted. When distributing, include the license, mark changed files, preserve applicable notices and follow section 4 for NOTICE attribution. Section 6 limits trademark use.

**Legacy scope.** The restrictions below apply only to files and versions expressly designated by LangGenius in a release notice under the [Legacy licensing rules](legacy/README.md). Existing Apache 2.0 rights remain in effect.

**[Dify Enterprise Legacy License v1.0](legacy/LICENSE) (source available)** imposes the following conditions on covered software.

- **Allowed** — Royalty-free internal production use across tenants and workspaces, private modifications, AI-assisted troubleshooting and paid maintenance. Clients must be able to revoke provider access and retain their deployment.
- **Allowed with conditions** — Charge for access to a specific application such as a support bot if customers only access that application’s functionality. Share copies and public forks for free with the license, applicable notices and marked changes. License distributed changes under the same terms.
- **Written permission from LangGenius required** — Selling, renting, paid sublicensing, commercial bundling or offering a hosted substitute to third parties, even for free or through a white-label service or general-purpose platform API. Do not claim official endorsement without authorization.

The license text governs. Separate component licenses and existing service contracts still apply. The Legacy license itself promises no support or security updates.

## Usage and releases

See the [chart reference](charts/dify/README.md) and [releases](https://langgenius.github.io/dify-enterprise-legacy-helm/).

1. Create a branch named `release/<version>`, for example `release/0.1.0`.
2. Update [Chart.yaml](charts/dify/Chart.yaml). Use SemVer for `version` and the Dify Community version for `appVersion`.
3. Update service versions in [values.yaml](charts/dify/values.yaml).
4. Open a PR, review vulnerability scans and benchmarks, and merge into `main`.
5. Push a tag such as `dify-3.9.17` to trigger the release or run the workflow manually in GitHub Actions.
6. After the build, update `_sidebar.md` and the release notes on `gh-pages`. Commit the changes and verify the published release.

## Tests

Install [helm-unittest](https://github.com/helm-unittest/helm-unittest), then run the following command.

```sh
make test
```

## Generate chart documentation

Run `make generate` to regenerate `charts/dify/README.md` from comments in `values.yaml` using [helm-docs](https://github.com/norwoodj/helm-docs).

```yaml
# -- Single-line description
image: "dify/api:latest"

# -- Preserve line breaks with @raw
# @raw
# First line
# Second line
volumeClaimTemplates: []

# -- Render a multiline default value
# @notationType -- multiline
squidConf: |
  http_access allow localhost
  http_access deny all

# -- Render a long list as CSV
# @notationType -- csv
celeryQueues: "dataset,pipeline,mail,ops_trace_v2"

# -- Render nested objects as YAML
resources:
  limits:
    cpu: 100m
    memory: 128Mi
```

## Related repositories

[Enterprise](https://github.com/langgenius/dify-enterprise-legacy-public) · [RBAC](https://github.com/langgenius/dify-rbac-legacy-public) · [Docker Compose](https://github.com/langgenius/dify-enterprise-legacy-docker-compose-public)
