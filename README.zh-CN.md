# Dify Enterprise Legacy · Helm

[English](README.md) · **简体中文**

使用本仓库的 Helm Chart 在 Kubernetes 上部署和配置旧版 Dify 企业版。

## 许可与用途限制

**仓库默认许可为 [Apache License 2.0](LICENSE)（开源）。** 允许商业使用、修改、托管和再分发。分发时须附上协议、标明改动、保留适用的声明，并按第 4 条处理 NOTICE。商标使用受第 6 条限制。

**Legacy 条款的范围**见[发布说明](legacy/README.md)。只有 LangGenius 在发布声明中明确指定的版本和文件才适用下列限制。原有的 Apache 2.0 授权继续有效。

**[Dify Enterprise Legacy License v1.0](legacy/LICENSE)（源码可用，Source Available）** 对所涵盖的软件有以下限制。

- **可以**免费用于内部生产环境，包括多租户和多工作区。可私下修改、使用 AI Agent 排障，也可委托服务商收费部署和维护。客户须能撤销服务商权限并保留部署。
- **可以**向客户提供收费应用，例如客服机器人，前提是客户只能使用该应用的功能。免费分发或公开 Fork 时须附协议、保留声明、标明改动，并按相同条款授权所分发的修改。
- **须另获 LangGenius 书面许可**才能销售、出租、收费再许可、捆绑进商业软件，或向第三方提供同等托管平台，包括免费服务、白标服务和提供通用平台能力的 API。未经授权不得声称获得官方背书。

以上为摘要，详见[中文解读](legacy/docs/license.zh-CN.md)和英文协议。单独授权的组件仍按各自条款使用。Legacy 协议本身不承诺技术支持或安全更新，已有服务合同继续有效。

## 使用与发布

参阅 [Chart 配置参考](charts/dify/README.md) 和 [发布记录](https://langgenius.github.io/dify-enterprise-legacy-helm/)。

1. 创建 `release/<version>` 分支，例如 `release/0.1.0`。
2. 更新 [Chart.yaml](charts/dify/Chart.yaml)。`version` 遵循 SemVer，`appVersion` 对应 Dify 社区版版本。
3. 在 [values.yaml](charts/dify/values.yaml) 中更新各服务版本。
4. 提交 PR，检查漏洞扫描和基准测试结果，合并到 `main`。
5. 推送形如 `dify-3.9.17` 的标签触发发布，也可在 GitHub Actions 手动启动。
6. 构建完成后，在 `gh-pages` 更新 `_sidebar.md` 和版本说明，提交后检查发布结果。

## 测试

安装 [helm-unittest](https://github.com/helm-unittest/helm-unittest)，然后运行以下命令。

```sh
make test
```

## 生成 Chart 文档

运行 `make generate`，由 [helm-docs](https://github.com/norwoodj/helm-docs) 根据 `values.yaml` 注释生成 `charts/dify/README.md`。

```yaml
# -- 普通单行注释
image: "dify/api:latest"

# -- 多行注释用 @raw 标记，换行会保留
# @raw
# 第一行描述
# 第二行描述
volumeClaimTemplates: []

# -- 多行 default value（YAML 多行字符串）
# @notationType -- multiline
squidConf: |
  http_access allow localhost
  http_access deny all

# -- 逗号分隔的长列表用 @notationType -- csv，渲染为每行一个
# @notationType -- csv
celeryQueues: "dataset,pipeline,mail,ops_trace_v2"

# -- 对象/列表会自动渲染为 YAML，无需额外标注
resources:
  limits:
    cpu: 100m
    memory: 128Mi
```

## 相关仓库

[企业版主仓库](https://github.com/langgenius/dify-enterprise-legacy-public) · [权限服务](https://github.com/langgenius/dify-rbac-legacy-public) · [Docker Compose](https://github.com/langgenius/dify-enterprise-legacy-docker-compose-public)
