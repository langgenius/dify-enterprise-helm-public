# dify

Release https://langgenius.github.io/dify-enterprise-legacy-helm/

## Requirements

| Repository | Name | Version |
|------------|------|---------|
| https://charts.bitnami.com/bitnami | postgresql | 12.5.6 |
| https://charts.bitnami.com/bitnami | redis | 16.13.2 |
| https://qdrant.github.io/qdrant-helm | qdrant | 0.8.5 |
| https://weaviate.github.io/weaviate-helm | weaviate | 16.1.0 |

## KnowledgeFS

Enable KnowledgeFS on an Enterprise release whose Dify API, Web, worker and Beat images support Capability v2, integrated provisioning and dataset upgrades. The Dify 1.17.1 components shipped with chart 3.13.0 use the earlier JWT protocol. Select compatible component images before enabling the service.

When Enterprise RBAC is enabled, use an RBAC image that implements `POST /inner/api/rbac/knowledge-fs/permission-keys/batch` and supports initial space sharing by the Workspace Owner. Dify uses this lookup to filter the spaces visible to each member.

KnowledgeFS keeps its metadata in PostgreSQL or MySQL, following `externalDatabase.engine` (`postgres` or `mysql`; `tidb` is not supported). Create the database named by `externalDatabase.databases.knowledge_fs` (default `knowledge_fs`) and give the role schema migration privileges. KnowledgeFS 1.1.3 and later support a standard PostgreSQL metadata database. Earlier builds require the `vector` extension there. For MySQL, use a new, empty database on MySQL 8.0.19 or later. Migrating an existing PostgreSQL metadata database to MySQL is unsupported. With `externalDatabase.dialectOptions.mysql.tls` the connection verifies the server certificate. The chart builds the connection string from `externalDatabase`; set `externalDatabase.databaseCredentials.knowledge_fs` to use a dedicated role.

| Value | Contents |
| --- | --- |
| `knowledgeFs.capability.signingKid`, `knowledgeFs.capability.signingPrivateKey` | The key id and RSA private key (PEM, RS256) that Dify signs KnowledgeFS requests with. The chart adds them to the Dify API, worker and Beat Secrets only. |
| `knowledgeFs.capability.publicJwks` | The public JWKS with the matching public key and the same `kid`. Only this half reaches KnowledgeFS. |
| `knowledgeFs.durableDeletionHmacKey` | A stable key generated once with `openssl rand -base64 32`. |

With `global.externalSecret.enabled`, store the same values in the external provider under their value paths (`knowledgeFs.capability.signingKid`, `knowledgeFs.capability.signingPrivateKey`, `knowledgeFs.capability.publicJwks`, `knowledgeFs.durableDeletionHmacKey`, and `externalDatabase.databaseCredentials.knowledge_fs.password` or `externalDatabase.password`).

KnowledgeFS is a cluster-internal Service that serves plain HTTP on port 8787, like the chart's other internal services, and the chart sets `KNOWLEDGE_FS_ALLOW_INSECURE_HTTP` so that Dify accepts it. This requires a Dify image that supports that setting; an older image refuses to start with a non-HTTPS KnowledgeFS URL in production. Dify reaches the service through Squid, which resolves the full name only, so set `global.clusterDomain` when the cluster uses another DNS domain. The default Dify Squid configuration permits requests to this service on port 8787. Apply the same host and port rule before the private-address deny rule in any custom `ssrfProxy.squidConf`. A NetworkPolicy admits only the Dify API, workers, Agent backend and SSRF proxy to the service.

```yaml
knowledgeFs:
  enabled: true
  durableDeletionHmacKey: "<openssl rand -base64 32>"
  capability:
    signingKid: "kfs-2026"
    signingPrivateKey: |
      -----BEGIN PRIVATE KEY-----
      ...
      -----END PRIVATE KEY-----
    publicJwks: '{"keys":[{"kty":"RSA","kid":"kfs-2026","alg":"RS256","use":"sig","n":"...","e":"AQAB"}]}'
```

The KnowledgeFS image tag defaults to the EE chart version. Set `knowledgeFs.image.tag` to use another compatible build. The pre-install and pre-upgrade Job runs `node migrate.mjs` against the KnowledgeFS database using a dedicated hook-scoped Secret (`<chart fullname>-knowledge-fs-migrate-secret`) that is deleted automatically once the Job succeeds; the runtime Secret (`<chart fullname>-knowledge-fs-secret`) is managed as a normal Helm resource. KnowledgeFS uses Dify for storage, model and datasource access and parses documents with the chart's Unstructured service. Keep Unstructured enabled. Dify Beat and the dedicated `knowledgeFs.worker` (prefork, queues `knowledge_fs_lifecycle` and `knowledge_fs_upgrade`) deliver lifecycle operations and legacy dataset upgrades. After rotating a key, roll the affected workloads to reload it.

### KnowledgeFS background jobs

The API publishes asynchronous jobs to BullMQ. Five independent Deployments run `node worker.mjs` from the API image, one each for `document`, `source`, `research`, `maintenance` and `dispatch`. The image must also include `background-engine.mjs` and `worker-health.mjs`. Keep the source and document pools separate because an import can wait for a child document to finish. The Dify control worker under `knowledgeFs.worker` continues to handle lifecycle and upgrade requests.

BullMQ reuses the main Redis endpoint, DB, TLS settings and credentials. With External Secrets, the password comes from `externalRedis.password` or `redis.global.redis.password`. Use persistent Redis with AOF enabled, `maxmemory-policy noeviction` and enough memory for Dify and pending jobs. When using Sentinel, client certificate authentication or a cache with eviction enabled, point `knowledgeFs.queue.existingSecret` at a Secret containing `KNOWLEDGE_QUEUE_REDIS_URL` for a compatible standalone endpoint. Use a `redis://` or `rediss://` URL with URL-encoded credentials and an optional numeric database path. The native client cannot discover a primary via Sentinel or Redis Cluster. The prefix defaults to a stable value per release and namespace. Specify a unique `knowledgeFs.queue.prefix` when different clusters share Redis and use the same release and namespace.

Scale each role under `knowledgeFs.nativeWorkers.roles`. For example, `document: {replicas: 2, concurrency: 2}` runs two Pods with two engines each. Per-role `resources` replace `knowledgeFs.resources`. Set `priorityDocument.replicas` above zero to reserve high-priority capacity. Before changing priority routing or a queue prefix, pause submissions and let the old queues drain. Resume after all new consumers are ready.

Each engine needs at least two metadata connections. The chart checks that `knowledgeFs.replicas × POSTGRES_POOL_MAX` (10 connections per API by default) plus the total native worker replicas times `nativeWorkers.connectionBudget` fits `knowledgeFs.databaseConnectionBudget`. Allow additional room for rolling updates, autoscaling and other database clients. Both metadata drivers use these pool settings.

### Switching from embedded or Celery execution

1. Back up the metadata database. Pause imports, scheduled sources and other submissions. Drain active work and any delayed deliveries. Preserve the deletion key, checkpoints and data stores.
2. Stop the old KnowledgeFS API and any legacy KnowledgeFS execution consumers before upgrading. Leave the Dify lifecycle and upgrade queues in place. Running old executors alongside BullMQ can process work twice.
3. Apply the chart with the updated values. Check the migration Job, API readiness and every native worker's readiness probe. Verify an import and retrieval before reopening submissions.
4. For rollback, pause submissions, drain BullMQ and stop the native workers and API before restoring the previous compatible chart, image and execution mode. Retain Redis and the database until recovery is complete.

### Upgrading the KnowledgeFS metadata database

When upgrading to an EE build that includes KnowledgeFS 1.1.3 or later, check whether migration `0067` is pending. On PostgreSQL it removes two legacy HNSW indexes and converts old vector columns to text. A populated column can require a table rewrite under an exclusive lock. The migration leaves the extension installed. MySQL records the migration without changing its schema.

1. Back up the metadata and vector stores. Pause writes and allow time for the migration before starting the new API and workers.
2. If any vectors remain in the metadata database, move them to the configured vector store before resuming retrieval. In the new API runtime, set `VECTOR_MIGRATION_TENANT_ID` to the tenant UUID and run `node /workspace/migrate-vectors.mjs` to preview pending rows. After checking the tenant and destination, repeat with `--apply`. Repeat for each affected tenant.

### Vector and full-text storage

Use a compatible Dify API and KnowledgeFS image. The KnowledgeFS API and native workers connect directly to the selected vector store. They reuse the Dify vector ConfigMap and Secret. The migration Job only needs the metadata database. Keep the selected backend and endpoint stable during an upgrade. Changing these values does not migrate data.

| Existing database selection | Settings shared with KnowledgeFS |
| --- | --- |
| Qdrant | `vectorDB.externalQdrant` or the bundled Qdrant HTTP Service and API key. Check native multilingual full-text matching on external servers. |
| Weaviate | `vectorDB.externalWeaviate` or the bundled Weaviate HTTP Service and its first API key when authentication is enabled. Enable `gse_ch` and verify that the Chinese dictionary loads. |
| Elasticsearch | `vectorDB.externalElasticsearch` supplies the host, port, username and password. For Elastic Cloud set `useCloud: true`, `cloudUrl` and `apiKey` in the same section. |
| pgvector | Enable the `vector` extension in the vector database named by `vectorDB.externalPgvector.database`. `vectorDB.externalPgvector` supplies the connection settings, pool limit and `pgBigm`. Set `sslMode: verify-full` to verify the server certificate and hostname. Only enable `pgBigm` on a database with the extension installed. |

For a new bundled Weaviate instance, merge `examples/values-knowledge-fs-weaviate.yaml` from the repository with your authentication and KnowledgeFS values. It pins an image with the Chinese tokenizer and sets its dictionary path. Review the Weaviate upgrade path before using this example with existing volumes. Allow network access from the KnowledgeFS Pods to the selected service.

An entry in `knowledgeFs.extraEnv` overrides the corresponding setting. An explicit `VECTOR_STORE` there leaves all client configuration to the operator. Other providers keep the existing Dify proxy path. When using External Secrets, keep the bundled Qdrant server key in sync with `vectorDB.externalQdrant.apiKey` in the secret store. Restart the consumers after remote secret rotation.

## Values

<table>
	<thead>
		<th>Key</th>
		<th>Type</th>
		<th>Default</th>
		<th>Description</th>
	</thead>
	<tbody>
		<tr>
			<td>additionalWorkers.dataset-worker</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">affinity: {}&#10;celeryQueues: dataset,priority_dataset,pipeline,priority_pipeline,dataset_summary&#10;celeryWorkerAmount: 4&#10;enabled: false&#10;extraEnv: []&#10;nodeSelector: {}&#10;replicas: 1&#10;resources: {}&#10;tolerations: []</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Dataset & RAG pipeline processing</td>
		</tr>
		<tr>
			<td>additionalWorkers.dataset-worker.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Affinity rules for pod scheduling</td>
		</tr>
		<tr>
			<td>additionalWorkers.dataset-worker.celeryQueues</td>
			<td>csv</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">dataset,&#10;priority_dataset,&#10;pipeline,&#10;priority_pipeline,&#10;dataset_summary</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Celery queue names to consume</td>
		</tr>
		<tr>
			<td>additionalWorkers.dataset-worker.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>additionalWorkers.dataset-worker.extraEnv</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Extra environment variables</td>
		</tr>
		<tr>
			<td>additionalWorkers.dataset-worker.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Node selector for pod scheduling</td>
		</tr>
		<tr>
			<td>additionalWorkers.dataset-worker.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of replicas</td>
		</tr>
		<tr>
			<td>additionalWorkers.dataset-worker.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Resource requests and limits</td>
		</tr>
		<tr>
			<td>additionalWorkers.dataset-worker.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tolerations for pod scheduling</td>
		</tr>
		<tr>
			<td>additionalWorkers.general-worker</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">affinity: {}&#10;celeryQueues: mail,human_input_delivery,human_input_contact_sync,ops_trace_v2,app_deletion,conversation,api_token,plugin,retention,enterprise_telemetry,app_rbac,knowledge_fs_lifecycle&#10;celeryWorkerAmount: 1&#10;enabled: false&#10;extraEnv: []&#10;nodeSelector: {}&#10;replicas: 1&#10;resources: {}&#10;tolerations: []</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Lightweight background tasks</td>
		</tr>
		<tr>
			<td>additionalWorkers.general-worker.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Affinity rules for pod scheduling</td>
		</tr>
		<tr>
			<td>additionalWorkers.general-worker.celeryQueues</td>
			<td>csv</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">mail,&#10;human_input_delivery,&#10;human_input_contact_sync,&#10;ops_trace_v2,&#10;app_deletion,&#10;conversation,&#10;api_token,&#10;plugin,&#10;retention,&#10;enterprise_telemetry,&#10;app_rbac,&#10;knowledge_fs_lifecycle</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Celery queue names to consume</td>
		</tr>
		<tr>
			<td>additionalWorkers.general-worker.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>additionalWorkers.general-worker.extraEnv</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Extra environment variables</td>
		</tr>
		<tr>
			<td>additionalWorkers.general-worker.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Node selector for pod scheduling</td>
		</tr>
		<tr>
			<td>additionalWorkers.general-worker.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of replicas</td>
		</tr>
		<tr>
			<td>additionalWorkers.general-worker.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Resource requests and limits</td>
		</tr>
		<tr>
			<td>additionalWorkers.general-worker.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tolerations for pod scheduling</td>
		</tr>
		<tr>
			<td>additionalWorkers.trigger-worker</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">affinity: {}&#10;celeryQueues: schedule_poller,schedule_executor,triggered_workflow_dispatcher,trigger_refresh_executor,trigger_refresh_publisher&#10;celeryWorkerAmount: 1&#10;enabled: true&#10;extraEnv: []&#10;nodeSelector: {}&#10;replicas: 1&#10;resources: {}&#10;tolerations: []</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Trigger worker</td>
		</tr>
		<tr>
			<td>additionalWorkers.trigger-worker.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Affinity rules for pod scheduling</td>
		</tr>
		<tr>
			<td>additionalWorkers.trigger-worker.celeryQueues</td>
			<td>csv</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">schedule_poller,&#10;schedule_executor,&#10;triggered_workflow_dispatcher,&#10;trigger_refresh_executor,&#10;trigger_refresh_publisher</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Celery queue names to consume</td>
		</tr>
		<tr>
			<td>additionalWorkers.trigger-worker.celeryWorkerAmount</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of Celery worker processes</td>
		</tr>
		<tr>
			<td>additionalWorkers.trigger-worker.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>additionalWorkers.trigger-worker.extraEnv</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Extra environment variables</td>
		</tr>
		<tr>
			<td>additionalWorkers.trigger-worker.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Node selector for pod scheduling</td>
		</tr>
		<tr>
			<td>additionalWorkers.trigger-worker.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of replicas</td>
		</tr>
		<tr>
			<td>additionalWorkers.trigger-worker.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Resource requests and limits</td>
		</tr>
		<tr>
			<td>additionalWorkers.trigger-worker.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tolerations for pod scheduling</td>
		</tr>
		<tr>
			<td>additionalWorkers.workflow-worker</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">affinity: {}&#10;celeryQueues: workflow,workflow_storage,workflow_based_app_execution&#10;celeryWorkerAmount: 2&#10;enabled: false&#10;extraEnv: []&#10;nodeSelector: {}&#10;replicas: 1&#10;resources: {}&#10;tolerations: []</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Workflow execution</td>
		</tr>
		<tr>
			<td>additionalWorkers.workflow-worker.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Affinity rules for pod scheduling</td>
		</tr>
		<tr>
			<td>additionalWorkers.workflow-worker.celeryQueues</td>
			<td>csv</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">workflow,&#10;workflow_storage,&#10;workflow_based_app_execution</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Celery queue names to consume</td>
		</tr>
		<tr>
			<td>additionalWorkers.workflow-worker.celeryWorkerAmount</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">2</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of Celery worker processes</td>
		</tr>
		<tr>
			<td>additionalWorkers.workflow-worker.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>additionalWorkers.workflow-worker.extraEnv</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Extra environment variables</td>
		</tr>
		<tr>
			<td>additionalWorkers.workflow-worker.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Node selector for pod scheduling</td>
		</tr>
		<tr>
			<td>additionalWorkers.workflow-worker.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of replicas</td>
		</tr>
		<tr>
			<td>additionalWorkers.workflow-worker.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Resource requests and limits</td>
		</tr>
		<tr>
			<td>additionalWorkers.workflow-worker.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tolerations for pod scheduling</td>
		</tr>
		<tr>
			<td>agentBackend.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Affinity rules for pod scheduling</td>
		</tr>
		<tr>
			<td>agentBackend.bindingFileDownloadCommandTimeoutSeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">210</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Sandbox command timeout in seconds for Binding file downloads. Keep above the CLI's 180-second upload deadline and below api.agentBackend.bindingFileDownloadTimeoutSeconds.</td>
		</tr>
		<tr>
			<td>agentBackend.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>agentBackend.extraEnv</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Extra environment variables</td>
		</tr>
		<tr>
			<td>agentBackend.image</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">repository: langgenius/dify-ee-agent-backend&#10;tag: 3.15.0</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container image configuration</td>
		</tr>
		<tr>
			<td>agentBackend.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">langgenius/dify-ee-agent-backend</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container image repository</td>
		</tr>
		<tr>
			<td>agentBackend.image.tag</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">3.15.0</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Image tag (overrides appVersion if non-empty)</td>
		</tr>
		<tr>
			<td>agentBackend.livenessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">failureThreshold: 3&#10;initialDelaySeconds: 30&#10;periodSeconds: 10&#10;successThreshold: 1&#10;tcpSocket:&#10;    port: 5050&#10;timeoutSeconds: 3</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Liveness probe configuration</td>
		</tr>
		<tr>
			<td>agentBackend.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Node selector for pod scheduling</td>
		</tr>
		<tr>
			<td>agentBackend.outboundHttp.connectTimeoutSeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">10</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Shared outbound HTTP connection timeout in seconds.</td>
		</tr>
		<tr>
			<td>agentBackend.outboundHttp.keepaliveExpirySeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">30</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Idle outbound HTTP keep-alive expiry in seconds.</td>
		</tr>
		<tr>
			<td>agentBackend.outboundHttp.maxConnections</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">100</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Maximum number of shared outbound HTTP connections.</td>
		</tr>
		<tr>
			<td>agentBackend.outboundHttp.maxKeepaliveConnections</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">20</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Maximum number of idle shared outbound HTTP connections.</td>
		</tr>
		<tr>
			<td>agentBackend.outboundHttp.poolTimeoutSeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">10</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Shared outbound HTTP connection-pool wait timeout in seconds.</td>
		</tr>
		<tr>
			<td>agentBackend.outboundHttp.readTimeoutSeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">600</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Shared outbound HTTP read timeout in seconds.</td>
		</tr>
		<tr>
			<td>agentBackend.outboundHttp.writeTimeoutSeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">30</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Shared outbound HTTP write timeout in seconds.</td>
		</tr>
		<tr>
			<td>agentBackend.readinessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">failureThreshold: 3&#10;initialDelaySeconds: 10&#10;periodSeconds: 10&#10;successThreshold: 1&#10;tcpSocket:&#10;    port: 5050&#10;timeoutSeconds: 3</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Readiness probe configuration</td>
		</tr>
		<tr>
			<td>agentBackend.redisPrefix</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">dify-agent</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Redis key prefix</td>
		</tr>
		<tr>
			<td>agentBackend.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of replicas</td>
		</tr>
		<tr>
			<td>agentBackend.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Resource requests and limits</td>
		</tr>
		<tr>
			<td>agentBackend.runEventStreamMaxLength</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">5000</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Approximate maximum number of replayable events retained per Agent run stream.</td>
		</tr>
		<tr>
			<td>agentBackend.runRetentionSeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">7200</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Retention of Agent run records and per-run event streams in Redis, in seconds.</td>
		</tr>
		<tr>
			<td>agentBackend.runTimeoutSeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">3600</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Deadline in seconds for the Agent model/tool loop. API and workflow execution limits apply independently.</td>
		</tr>
		<tr>
			<td>agentBackend.serverSecretKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">S1CifQNbgXXC_uVENGDlQ8gvHeLetqg8nLxlzlCuLWA</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Base64url-encoded 32-byte secret for DIFY_AGENT_SERVER_SECRET_KEY. Generate with: python -c "import secrets; print(secrets.token_urlsafe(32))"</td>
		</tr>
		<tr>
			<td>agentBackend.serviceAccountName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Service account name</td>
		</tr>
		<tr>
			<td>agentBackend.shutdownGraceSeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">30</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Grace period for shutdown in seconds</td>
		</tr>
		<tr>
			<td>agentBackend.streamTextDelta.coalescingEnabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Merge consecutive text deltas before writing them to Redis.</td>
		</tr>
		<tr>
			<td>agentBackend.streamTextDelta.flushIntervalMs</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">100</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Text delta coalescing flush interval in milliseconds. Must be positive; disable coalescing with coalescingEnabled.</td>
		</tr>
		<tr>
			<td>agentBackend.streamTextDelta.maxChars</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">4096</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Character threshold for immediately flushing buffered text deltas.</td>
		</tr>
		<tr>
			<td>agentBackend.stubUploadFileSizeLimit</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">50</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Maximum Agent Stub upload size in MiB.</td>
		</tr>
		<tr>
			<td>agentBackend.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tolerations for pod scheduling</td>
		</tr>
		<tr>
			<td>agentRuntime.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Affinity rules for pod scheduling</td>
		</tr>
		<tr>
			<td>agentRuntime.authToken</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>agentRuntime.extraEnv</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Extra environment variables</td>
		</tr>
		<tr>
			<td>agentRuntime.extraVolumeMounts</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Additional container volume mounts for the shared agent runtime (sandbox gateway disabled)</td>
		</tr>
		<tr>
			<td>agentRuntime.extraVolumes</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Additional pod volumes for the shared agent runtime (sandbox gateway disabled)</td>
		</tr>
		<tr>
			<td>agentRuntime.image</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">repository: langgenius/dify-ee-agent-runtime&#10;tag: 3.15.0</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container image configuration</td>
		</tr>
		<tr>
			<td>agentRuntime.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">langgenius/dify-ee-agent-runtime</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container image repository</td>
		</tr>
		<tr>
			<td>agentRuntime.livenessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">failureThreshold: 3&#10;httpGet:&#10;    path: /healthz&#10;    port: 5004&#10;initialDelaySeconds: 30&#10;periodSeconds: 10&#10;successThreshold: 1&#10;timeoutSeconds: 3</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Liveness probe configuration</td>
		</tr>
		<tr>
			<td>agentRuntime.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Node selector for pod scheduling</td>
		</tr>
		<tr>
			<td>agentRuntime.readinessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">failureThreshold: 3&#10;httpGet:&#10;    path: /healthz&#10;    port: 5004&#10;initialDelaySeconds: 10&#10;periodSeconds: 10&#10;successThreshold: 1&#10;timeoutSeconds: 3</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Readiness probe configuration</td>
		</tr>
		<tr>
			<td>agentRuntime.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>agentRuntime.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tolerations for pod scheduling</td>
		</tr>
		<tr>
			<td>api.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Affinity rules for pod scheduling</td>
		</tr>
		<tr>
			<td>api.agentBackend.bindingFileDownloadTimeoutSeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">240</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Timeout in seconds for Binding file downloads. Keep above agentBackend.bindingFileDownloadCommandTimeoutSeconds.</td>
		</tr>
		<tr>
			<td>api.agentBackend.homeSnapshotTimeoutSeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">45</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Timeout in seconds for Home Snapshot capture, deletion, and restore calls.</td>
		</tr>
		<tr>
			<td>api.appMaxExecutionTimeSeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">3600</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Maximum application execution time in seconds, shared by API and all workers.</td>
		</tr>
		<tr>
			<td>api.checkUpdateUrl</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">https://updates.dify.ai</code>
</div>
</td>
			<td style="white-space: pre-wrap;">URL for update checking</td>
		</tr>
		<tr>
			<td>api.consoleCorsAllowOrigins</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">*</code>
</div>
</td>
			<td style="white-space: pre-wrap;">CORS allowed origins for Console API</td>
		</tr>
		<tr>
			<td>api.db</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">poolRecycle: 3600&#10;poolSize: 250</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Database configuration</td>
		</tr>
		<tr>
			<td>api.db.poolRecycle</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">3600</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Database connection pool recycle time in seconds</td>
		</tr>
		<tr>
			<td>api.db.poolSize</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">250</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Database connection pool size</td>
		</tr>
		<tr>
			<td>api.deployEnv</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">PRODUCTION</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Deployment environment</td>
		</tr>
		<tr>
			<td>api.enableOauthBearer</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable OAuth bearer middleware (device-flow tokens + Service API /v1/* bearer).</td>
		</tr>
		<tr>
			<td>api.enableSkill</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable Skills feature entry points</td>
		</tr>
		<tr>
			<td>api.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>api.extraEnv</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Apply your own Environment Variables if necessary. Below is demo.
extraEnv:
- name: ENV_FROM_COMMUNITY1
  value: env123
- name: ENV_FROM_COMMUNITY2
  value: env123</td>
		</tr>
		<tr>
			<td>api.fileScan.cleanVerdictTtlHours</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">24</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Hours a clean verdict for the same file content and scanner is reused.</td>
		</tr>
		<tr>
			<td>api.fileScan.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Expose file malware scanning (FILE_SCAN_ENABLED).</td>
		</tr>
		<tr>
			<td>api.fileScan.maxAttempts</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">3</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Attempts per file when a scanner is temporarily unreachable, 1-5.</td>
		</tr>
		<tr>
			<td>api.fileScan.requestTimeoutSeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">300</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Timeout in seconds for one scanner request, 5-3600.</td>
		</tr>
		<tr>
			<td>api.image</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">repository: langgenius/dify-ee-api&#10;tag: 3.15.0</code>
</div>
</td>
			<td style="white-space: pre-wrap;">https://github.com/langgenius/dify/commit/3d2aea11a30200d6bf4be3033b6b1ff63bb87ffc</td>
		</tr>
		<tr>
			<td>api.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">langgenius/dify-ee-api</code>
</div>
</td>
			<td style="white-space: pre-wrap;">g-hsod9681-docker.pkg.coding.net/dify-artifact/dify/dify-api</td>
		</tr>
		<tr>
			<td>api.innerApi</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">enabled: true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Inner API configuration</td>
		</tr>
		<tr>
			<td>api.innerApi.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>api.limits</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">pluginFileSize: 5.24288e+07&#10;uploadFileBatchCount: 5&#10;uploadFileSize: 15&#10;uploadImageFileSize: 5&#10;uploadSkillFileSize: 50</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Rate limits and file size limits</td>
		</tr>
		<tr>
			<td>api.limits.pluginFileSize</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">5.24288e+07</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Maximum plugin-generated file size in bytes, shared by API and all workers. This is not the plugin installation package limit.</td>
		</tr>
		<tr>
			<td>api.limits.uploadFileBatchCount</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">5</code>
</div>
</td>
			<td style="white-space: pre-wrap;">upload file batch count limit</td>
		</tr>
		<tr>
			<td>api.limits.uploadFileSize</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">15</code>
</div>
</td>
			<td style="white-space: pre-wrap;">upload file size limit in MB</td>
		</tr>
		<tr>
			<td>api.limits.uploadImageFileSize</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">5</code>
</div>
</td>
			<td style="white-space: pre-wrap;">upload image file size limit in MB</td>
		</tr>
		<tr>
			<td>api.limits.uploadSkillFileSize</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">50</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Maximum Skill upload size in MiB, shared by API and all workers.</td>
		</tr>
		<tr>
			<td>api.livenessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">failureThreshold: 3&#10;httpGet:&#10;    path: /health&#10;    port: 5001&#10;    scheme: HTTP&#10;initialDelaySeconds: 300&#10;periodSeconds: 10&#10;successThreshold: 1&#10;timeoutSeconds: 3</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Liveness probe configuration</td>
		</tr>
		<tr>
			<td>api.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Node selector for pod scheduling</td>
		</tr>
		<tr>
			<td>api.oauth</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">github:&#10;    clientId: ""&#10;    clientSecret: ""&#10;google:&#10;    clientId: ""&#10;    clientSecret: ""&#10;redirectPath: /console/api/oauth/authorize</code>
</div>
</td>
			<td style="white-space: pre-wrap;">OAuth configuration</td>
		</tr>
		<tr>
			<td>api.oauth.github.clientId</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">OAuth client ID</td>
		</tr>
		<tr>
			<td>api.oauth.github.clientSecret</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">OAuth client secret</td>
		</tr>
		<tr>
			<td>api.oauth.google.clientId</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">OAuth client ID</td>
		</tr>
		<tr>
			<td>api.oauth.google.clientSecret</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">OAuth client secret</td>
		</tr>
		<tr>
			<td>api.oauth.redirectPath</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">/console/api/oauth/authorize</code>
</div>
</td>
			<td style="white-space: pre-wrap;">OAuth redirect path</td>
		</tr>
		<tr>
			<td>api.openapi</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">corsAllowOrigins: ""&#10;enabled: true&#10;knownClientIds: difyctl&#10;rateLimitPerToken: 60</code>
</div>
</td>
			<td style="white-space: pre-wrap;">OpenAPI endpoint configuration</td>
		</tr>
		<tr>
			<td>api.openapi.corsAllowOrigins</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Comma-separated CORS origins for /openapi/v1/*. Empty = same-origin only.</td>
		</tr>
		<tr>
			<td>api.openapi.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable the /openapi/v1/* endpoint group (difyctl and other programmatic clients). When false, the Caddy route is also suppressed — no traffic reaches the app.</td>
		</tr>
		<tr>
			<td>api.openapi.knownClientIds</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">difyctl</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Comma-separated client_id values accepted at POST /openapi/v1/oauth/device/code. Unknown client_id returns 400 unsupported_client.</td>
		</tr>
		<tr>
			<td>api.openapi.rateLimitPerToken</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">60</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Per-token rate limit on /openapi/v1/* (requests per minute). Bucket keyed on sha256(token), shared across replicas via Redis.</td>
		</tr>
		<tr>
			<td>api.positionProvider.excludes</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Excluded tools</td>
		</tr>
		<tr>
			<td>api.positionProvider.includes</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Included tools</td>
		</tr>
		<tr>
			<td>api.positionProvider.pins</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Pinned tools</td>
		</tr>
		<tr>
			<td>api.positionTool.excludes</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Excluded tools</td>
		</tr>
		<tr>
			<td>api.positionTool.includes</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Included tools</td>
		</tr>
		<tr>
			<td>api.positionTool.pins</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Pinned tools</td>
		</tr>
		<tr>
			<td>api.readinessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">failureThreshold: 30&#10;httpGet:&#10;    path: /health&#10;    port: 5001&#10;    scheme: HTTP&#10;initialDelaySeconds: 120&#10;periodSeconds: 10&#10;successThreshold: 1&#10;timeoutSeconds: 3</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Probe settings adjusted for database migration time</td>
		</tr>
		<tr>
			<td>api.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>api.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Resource requests and limits</td>
		</tr>
		<tr>
			<td>api.sentry</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">dsn: ""&#10;enabled: false&#10;profilesSampleRate: 1&#10;tracesSampleRate: 1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Sentry error tracking configuration</td>
		</tr>
		<tr>
			<td>api.sentry.dsn</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Sentry DSN</td>
		</tr>
		<tr>
			<td>api.sentry.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>api.sentry.profilesSampleRate</td>
			<td>float</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Sentry profiles sample rate</td>
		</tr>
		<tr>
			<td>api.sentry.tracesSampleRate</td>
			<td>float</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Sentry traces sample rate</td>
		</tr>
		<tr>
			<td>api.serverWorkerAmount</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of server workers</td>
		</tr>
		<tr>
			<td>api.serviceAccountName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Service account name</td>
		</tr>
		<tr>
			<td>api.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tolerations for pod scheduling</td>
		</tr>
		<tr>
			<td>api.webApiCorsAllowOrigins</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">*</code>
</div>
</td>
			<td style="white-space: pre-wrap;">CORS allowed origins for Web API</td>
		</tr>
		<tr>
			<td>api.workflowMaxExecutionTimeSeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">3600</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Maximum workflow execution time in seconds, shared by API and all workers. Independent of enterprise.workflowMaxExecutionTimeSeconds.</td>
		</tr>
		<tr>
			<td>celery.brokerDb</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">0</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>collaboration.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>collaboration.websocket.gunicornTimeout</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">360</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>collaboration.websocket.maxHttpBufferSize</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1.048576e+07</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Maximum Socket.IO / Engine.IO HTTP buffer size in bytes.</td>
		</tr>
		<tr>
			<td>collaboration.websocket.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of replicas</td>
		</tr>
		<tr>
			<td>collaboration.websocket.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Resource requests and limits</td>
		</tr>
		<tr>
			<td>collaboration.websocket.serverWorkerAmount</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of server workers</td>
		</tr>
		<tr>
			<td>collaboration.websocket.serverWorkerConnections</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1000</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>enterprise.adminAPIsSecretKeySalt</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Salt for admin API secret keys</td>
		</tr>
		<tr>
			<td>enterprise.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Affinity rules for pod scheduling</td>
		</tr>
		<tr>
			<td>enterprise.appDeploy.clusterRole.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>enterprise.appRunner.controlSigningKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Signing key used to authenticate app-runner control connections</td>
		</tr>
		<tr>
			<td>enterprise.appRunner.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">langgenius/dify-ee-app-runner</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>enterprise.appRunner.image.tag</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">3.15.0</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>enterprise.appRunner.reconcileIntervalSeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">10</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Interval in seconds between AppRunner pulls from AppDeploy. Must be between 1 and 60.</td>
		</tr>
		<tr>
			<td>enterprise.appRunner.workerPoolSize</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">0</code>
</div>
</td>
			<td style="white-space: pre-wrap;">App-runner worker pool size. 0 lets the runtime derive it from available CPU.</td>
		</tr>
		<tr>
			<td>enterprise.appRunnerLog.retentionDays</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">30</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Days app runner logs are kept before the nightly cleanup removes them</td>
		</tr>
		<tr>
			<td>enterprise.appSecretKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enterprise app secret key</td>
		</tr>
		<tr>
			<td>enterprise.consoleSSOSkipCertVerify</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Skip cert verify for console SSO</td>
		</tr>
		<tr>
			<td>enterprise.dashboardSSOSkipCertVerify</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Skip cert verify for dashboard SSO</td>
		</tr>
		<tr>
			<td>enterprise.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>enterprise.extraEnv</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Apply your own Environment Variables if necessary. Below is demo.
extraEnv:
- name: ENV_FROM_COMMUNITY1
  value: env123
- name: ENV_FROM_COMMUNITY2
  value: env123</td>
		</tr>
		<tr>
			<td>enterprise.grpcServerTimeout</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">60s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">gRPC server timeout in seconds</td>
		</tr>
		<tr>
			<td>enterprise.image</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">repository: langgenius/dify-ee-enterprise&#10;tag: 3.15.0</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container image configuration</td>
		</tr>
		<tr>
			<td>enterprise.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">langgenius/dify-ee-enterprise</code>
</div>
</td>
			<td style="white-space: pre-wrap;">g-hsod9681-docker.pkg.coding.net/dify-artifact/dify/dify-enterprise</td>
		</tr>
		<tr>
			<td>enterprise.innerApi</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">enabled: true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Inner API configuration</td>
		</tr>
		<tr>
			<td>enterprise.innerApi.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>enterprise.licenseMode</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">online</code>
</div>
</td>
			<td style="white-space: pre-wrap;">License verification mode</td>
		</tr>
		<tr>
			<td>enterprise.licenseServer</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">https://licenses.dify.ai/server</code>
</div>
</td>
			<td style="white-space: pre-wrap;">License server URL</td>
		</tr>
		<tr>
			<td>enterprise.livenessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">failureThreshold: 3&#10;httpGet:&#10;    path: /v1/healthz&#10;    port: 8082&#10;    scheme: HTTP&#10;initialDelaySeconds: 20&#10;periodSeconds: 10&#10;successThreshold: 1&#10;timeoutSeconds: 3</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Liveness probe configuration</td>
		</tr>
		<tr>
			<td>enterprise.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Node selector for pod scheduling</td>
		</tr>
		<tr>
			<td>enterprise.passwordEncryptionKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">xHBzZKP288fiIUdCkYJW5Px/16kCqkJucXue6x/97eo=</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Base64 encoded 32-byte AES-256 key for encrypting password policy. You can generate a strong key using `openssl rand -base64 32`.</td>
		</tr>
		<tr>
			<td>enterprise.pluginManagerClientTimeout</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">60s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Plugin manager client timeout in seconds</td>
		</tr>
		<tr>
			<td>enterprise.readinessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">failureThreshold: 3&#10;httpGet:&#10;    path: /v1/healthz&#10;    port: 8082&#10;    scheme: HTTP&#10;initialDelaySeconds: 30&#10;periodSeconds: 10&#10;successThreshold: 1&#10;timeoutSeconds: 3</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Readiness probe configuration</td>
		</tr>
		<tr>
			<td>enterprise.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>enterprise.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Resource requests and limits</td>
		</tr>
		<tr>
			<td>enterprise.serverTimeout</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">60s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Server timeout in seconds</td>
		</tr>
		<tr>
			<td>enterprise.serviceAccountName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">dify-enterprise</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Service account name</td>
		</tr>
		<tr>
			<td>enterprise.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tolerations for pod scheduling</td>
		</tr>
		<tr>
			<td>enterprise.webSSOSkipCertVerify</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Skip cert verify for web SSO</td>
		</tr>
		<tr>
			<td>enterprise.webappPassportSigningKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>enterprise.webappPassportTtl</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">86400s</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>enterprise.webappPublicAccessEnabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable public access to webapps</td>
		</tr>
		<tr>
			<td>enterprise.workflowMaxExecutionTimeSeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1200</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>enterprise.workspaceSyncCron</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">*/5 * * * *</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Workspace sync cron expression</td>
		</tr>
		<tr>
			<td>enterprise.workspaceSyncTimeout</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">30s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Workspace sync timeout in seconds</td>
		</tr>
		<tr>
			<td>enterpriseAudit.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Affinity rules for pod scheduling</td>
		</tr>
		<tr>
			<td>enterpriseAudit.downloadTimeout</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">60s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Download timeout in seconds</td>
		</tr>
		<tr>
			<td>enterpriseAudit.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>enterpriseAudit.extraEnv</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Apply your own Environment Variables if necessary. Below is demo.
extraEnv:
- name: ENV_FROM_COMMUNITY1
  value: env123
- name: ENV_FROM_COMMUNITY2
  value: env123</td>
		</tr>
		<tr>
			<td>enterpriseAudit.grpcServerTimeout</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">60s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">gRPC server timeout in seconds</td>
		</tr>
		<tr>
			<td>enterpriseAudit.image</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">repository: langgenius/dify-ee-audit&#10;tag: 3.15.0</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container image configuration</td>
		</tr>
		<tr>
			<td>enterpriseAudit.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">langgenius/dify-ee-audit</code>
</div>
</td>
			<td style="white-space: pre-wrap;">g-hsod9681-docker.pkg.coding.net/dify-artifact/dify/dify-audit</td>
		</tr>
		<tr>
			<td>enterpriseAudit.livenessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">failureThreshold: 3&#10;httpGet:&#10;    path: /v1/healthz&#10;    port: 8083&#10;    scheme: HTTP&#10;initialDelaySeconds: 20&#10;periodSeconds: 10&#10;successThreshold: 1&#10;timeoutSeconds: 3</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Liveness probe configuration</td>
		</tr>
		<tr>
			<td>enterpriseAudit.mq.checkInterval</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">5s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Check interval in seconds</td>
		</tr>
		<tr>
			<td>enterpriseAudit.mq.maxWait</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">10s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Maximum wait time in seconds</td>
		</tr>
		<tr>
			<td>enterpriseAudit.mq.syncThreshold</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">200</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Sync threshold count</td>
		</tr>
		<tr>
			<td>enterpriseAudit.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Node selector for pod scheduling</td>
		</tr>
		<tr>
			<td>enterpriseAudit.readinessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">failureThreshold: 3&#10;httpGet:&#10;    path: /v1/healthz&#10;    port: 8083&#10;    scheme: HTTP&#10;initialDelaySeconds: 30&#10;periodSeconds: 10&#10;successThreshold: 1&#10;timeoutSeconds: 3</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Readiness probe configuration</td>
		</tr>
		<tr>
			<td>enterpriseAudit.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>enterpriseAudit.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Resource requests and limits</td>
		</tr>
		<tr>
			<td>enterpriseAudit.scheduler.solidifyCheckCron</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">0 0 */1 * *</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Cron expression for solidify check</td>
		</tr>
		<tr>
			<td>enterpriseAudit.scheduler.solidifyDelayDays</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">90</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Delay in days before solidifying audit logs</td>
		</tr>
		<tr>
			<td>enterpriseAudit.scheduler.timeout</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">600s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Timeout in seconds</td>
		</tr>
		<tr>
			<td>enterpriseAudit.serverTimeout</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">60s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Server timeout in seconds</td>
		</tr>
		<tr>
			<td>enterpriseAudit.serviceAccountName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Service account name</td>
		</tr>
		<tr>
			<td>enterpriseAudit.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tolerations for pod scheduling</td>
		</tr>
		<tr>
			<td>enterpriseCollector.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Affinity rules for pod scheduling</td>
		</tr>
		<tr>
			<td>enterpriseCollector.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>enterpriseCollector.extraConfig</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"># -- yaml config for otel collector&#10;# you can use this to fully customize the otel collector&#10;# see https://opentelemetry.io/docs/collector/configuration/&#10;</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>enterpriseCollector.extraEnv</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Apply your own Environment Variables if necessary. Below is demo.
extraEnv:
- name: ENV_FROM_COMMUNITY1
  value: env123
- name: ENV_FROM_COMMUNITY2
  value: env123</td>
		</tr>
		<tr>
			<td>enterpriseCollector.image</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">repository: langgenius/dify-ee-collector&#10;tag: 3.15.0</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container image configuration</td>
		</tr>
		<tr>
			<td>enterpriseCollector.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">langgenius/dify-ee-collector</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container image repository</td>
		</tr>
		<tr>
			<td>enterpriseCollector.livenessProbe.failureThreshold</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">3</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>enterpriseCollector.livenessProbe.initialDelaySeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">20</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>enterpriseCollector.livenessProbe.periodSeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">10</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>enterpriseCollector.livenessProbe.successThreshold</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>enterpriseCollector.livenessProbe.tcpSocket.port</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">4318</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>enterpriseCollector.livenessProbe.timeoutSeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">3</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>enterpriseCollector.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Node selector for pod scheduling</td>
		</tr>
		<tr>
			<td>enterpriseCollector.readinessProbe.failureThreshold</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">3</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>enterpriseCollector.readinessProbe.initialDelaySeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">30</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>enterpriseCollector.readinessProbe.periodSeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">10</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>enterpriseCollector.readinessProbe.successThreshold</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>enterpriseCollector.readinessProbe.tcpSocket.port</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">4318</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>enterpriseCollector.readinessProbe.timeoutSeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">3</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>enterpriseCollector.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>enterpriseCollector.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Resource requests and limits</td>
		</tr>
		<tr>
			<td>enterpriseCollector.sendingQueues</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">log:&#10;    size: 256&#10;metric:&#10;    size: 256&#10;trace:&#10;    size: 64</code>
</div>
</td>
			<td style="white-space: pre-wrap;">The size of the sending queues are related to the memory limit and the batch size the default value assumes 512 MiB memory limit and 512 batch size adjust correspondingly when you configure different memory limits and batch sizes</td>
		</tr>
		<tr>
			<td>enterpriseCollector.sendingQueues.metric.size</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">256</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Persistence volume size</td>
		</tr>
		<tr>
			<td>enterpriseCollector.sendingQueues.trace.size</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">64</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Persistence volume size</td>
		</tr>
		<tr>
			<td>enterpriseCollector.serviceAccountName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Service account name</td>
		</tr>
		<tr>
			<td>enterpriseCollector.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tolerations for pod scheduling</td>
		</tr>
		<tr>
			<td>enterpriseFrontend.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Affinity rules for pod scheduling</td>
		</tr>
		<tr>
			<td>enterpriseFrontend.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>enterpriseFrontend.extraEnv</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Apply your own Environment Variables if necessary. Below is demo.
extraEnv:
- name: ENV_FROM_COMMUNITY1
  value: env123
- name: ENV_FROM_COMMUNITY2
  value: env123</td>
		</tr>
		<tr>
			<td>enterpriseFrontend.image</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">repository: langgenius/dify-ee-enterprise-frontend&#10;tag: 3.15.0</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container image configuration</td>
		</tr>
		<tr>
			<td>enterpriseFrontend.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">langgenius/dify-ee-enterprise-frontend</code>
</div>
</td>
			<td style="white-space: pre-wrap;">g-hsod9681-docker.pkg.coding.net/dify-artifact/dify/dify-enterprise-frontend</td>
		</tr>
		<tr>
			<td>enterpriseFrontend.livenessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">failureThreshold: 3&#10;periodSeconds: 10&#10;successThreshold: 1&#10;tcpSocket:&#10;    port: 3000&#10;timeoutSeconds: 1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Liveness probe configuration</td>
		</tr>
		<tr>
			<td>enterpriseFrontend.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Node selector for pod scheduling</td>
		</tr>
		<tr>
			<td>enterpriseFrontend.readinessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">failureThreshold: 3&#10;initialDelaySeconds: 3&#10;periodSeconds: 10&#10;successThreshold: 1&#10;tcpSocket:&#10;    port: 3000&#10;timeoutSeconds: 1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Readiness probe configuration</td>
		</tr>
		<tr>
			<td>enterpriseFrontend.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">null</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of replicas. Null uses enterprise.replicas.</td>
		</tr>
		<tr>
			<td>enterpriseFrontend.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Resource requests and limits</td>
		</tr>
		<tr>
			<td>enterpriseFrontend.serviceAccountName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Service account name</td>
		</tr>
		<tr>
			<td>enterpriseFrontend.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tolerations for pod scheduling</td>
		</tr>
		<tr>
			<td>enterpriseRbac.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Affinity rules for pod scheduling</td>
		</tr>
		<tr>
			<td>enterpriseRbac.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>enterpriseRbac.extraEnv</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Apply your own Environment Variables if necessary. Below is demo.
extraEnv:
- name: ENV_FROM_COMMUNITY1
  value: env123</td>
		</tr>
		<tr>
			<td>enterpriseRbac.grpcServerTimeout</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">60s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">gRPC server timeout in seconds</td>
		</tr>
		<tr>
			<td>enterpriseRbac.image</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">repository: langgenius/dify-ee-rbac&#10;tag: 3.15.0</code>
</div>
</td>
			<td style="white-space: pre-wrap;">https://github.com/langgenius/dify-enterprise/releases/tag/0.14.4</td>
		</tr>
		<tr>
			<td>enterpriseRbac.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">langgenius/dify-ee-rbac</code>
</div>
</td>
			<td style="white-space: pre-wrap;">g-hsod9681-docker.pkg.coding.net/dify-artifact/dify/enterprise_rbac</td>
		</tr>
		<tr>
			<td>enterpriseRbac.livenessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">failureThreshold: 3&#10;initialDelaySeconds: 30&#10;periodSeconds: 10&#10;successThreshold: 1&#10;tcpSocket:&#10;    port: 8086&#10;timeoutSeconds: 3</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Liveness probe configuration</td>
		</tr>
		<tr>
			<td>enterpriseRbac.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Node selector for pod scheduling</td>
		</tr>
		<tr>
			<td>enterpriseRbac.readinessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">failureThreshold: 3&#10;initialDelaySeconds: 20&#10;periodSeconds: 10&#10;successThreshold: 1&#10;tcpSocket:&#10;    port: 8086&#10;timeoutSeconds: 3</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Readiness probe configuration</td>
		</tr>
		<tr>
			<td>enterpriseRbac.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>enterpriseRbac.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Resource requests and limits</td>
		</tr>
		<tr>
			<td>enterpriseRbac.serverTimeout</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">60s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Server timeout in seconds</td>
		</tr>
		<tr>
			<td>enterpriseRbac.serviceAccountName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Service account name</td>
		</tr>
		<tr>
			<td>enterpriseRbac.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tolerations for pod scheduling</td>
		</tr>
		<tr>
			<td>evaluation.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable the Evaluation feature (ENABLE_EVALUATION on the API and all workers) and deploy its dedicated worker. Null leaves ENABLE_EVALUATION unset and does not deploy the worker.</td>
		</tr>
		<tr>
			<td>evaluation.worker.celeryWorkerAmount</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">2</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of prefork worker processes per replica.</td>
		</tr>
		<tr>
			<td>evaluation.worker.extraEnv</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Extra environment variables for the Evaluation worker. CELERY_QUEUES, CELERY_WORKER_QUEUES, and CELERY_WORKER_POOL are fixed by the chart and rejected here.</td>
		</tr>
		<tr>
			<td>evaluation.worker.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of worker replicas. Set to 0 to keep the Deployment scaled down.</td>
		</tr>
		<tr>
			<td>evaluation.worker.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Resource requests and limits.</td>
		</tr>
		<tr>
			<td>evaluation.worker.serviceAccountName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Service account name</td>
		</tr>
		<tr>
			<td>externalDatabase.databaseCredentials</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">audit:&#10;    password: ""&#10;    user: ""&#10;dify:&#10;    password: ""&#10;    user: ""&#10;enterprise:&#10;    password: ""&#10;    user: ""&#10;knowledge_fs:&#10;    password: ""&#10;    user: ""&#10;plugin_daemon:&#10;    password: ""&#10;    user: ""</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Per-database credentials (optional). When set (non-empty), overrides global user/password for that logical database. When empty or unset, the application falls back to the global user/password above.</td>
		</tr>
		<tr>
			<td>externalDatabase.databaseCredentials.audit.password</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Password for the audit logical database</td>
		</tr>
		<tr>
			<td>externalDatabase.databaseCredentials.dify.password</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Password for the dify logical database</td>
		</tr>
		<tr>
			<td>externalDatabase.databaseCredentials.enterprise.password</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Password for the enterprise logical database</td>
		</tr>
		<tr>
			<td>externalDatabase.databaseCredentials.knowledge_fs.password</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Password for the knowledge_fs logical database</td>
		</tr>
		<tr>
			<td>externalDatabase.databaseCredentials.plugin_daemon.password</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Password for the plugin_daemon logical database</td>
		</tr>
		<tr>
			<td>externalDatabase.databases.audit</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">audit</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>externalDatabase.databases.dify</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">dify</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>externalDatabase.databases.enterprise</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">enterprise</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>externalDatabase.databases.knowledge_fs</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">knowledge_fs</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Dedicated KnowledgeFS metadata database (PostgreSQL or MySQL 8.0.19+). KnowledgeFS 1.1.3 and later can use standard PostgreSQL without pgvector.</td>
		</tr>
		<tr>
			<td>externalDatabase.databases.plugin_daemon</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">dify_plugin_daemon</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>externalDatabase.dialectOptions.mysql.params</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">charset=utf8mb4&amp;parseTime=true&amp;loc=UTC</code>
</div>
</td>
			<td style="white-space: pre-wrap;">MySQL/TiDB params, e.g. charset=utf8mb4&parseTime=true&loc=UTC</td>
		</tr>
		<tr>
			<td>externalDatabase.dialectOptions.mysql.tls</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">TLS configuration</td>
		</tr>
		<tr>
			<td>externalDatabase.dialectOptions.postgres.extras</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">extras: "options=-c search_path=your-schema -c your-other-option=xxx"</td>
		</tr>
		<tr>
			<td>externalDatabase.dialectOptions.postgres.sslMode</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">require</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>externalDatabase.dialectOptions.postgres.uriScheme</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">postgresql</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>externalDatabase.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>externalDatabase.engine</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">postgres</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>externalDatabase.host</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">localhost</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>externalDatabase.password</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;">PostgreSQL password</td>
		</tr>
		<tr>
			<td>externalDatabase.port</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">5432</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Default ports: postgres=5432, mysql=3306, tidb=4000 Note: when switching engine, remember to update port accordingly</td>
		</tr>
		<tr>
			<td>externalDatabase.timezone</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">UTC</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>externalDatabase.user</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">postgres</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>externalKubernetes.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>externalPrometheus</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">enabled: false&#10;endpoint: http://prometheus:9090&#10;insecure: true&#10;password: ""&#10;timeout: 10s&#10;username: ""</code>
</div>
</td>
			<td style="white-space: pre-wrap;">External Prometheus</td>
		</tr>
		<tr>
			<td>externalPrometheus.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">provide a prometheus for plugin metrics monitoring otherwise, the plugin manager requires a cluster role to collect metrics</td>
		</tr>
		<tr>
			<td>externalPrometheus.password</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Prometheus password</td>
		</tr>
		<tr>
			<td>externalPrometheus.timeout</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">10s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Timeout in seconds</td>
		</tr>
		<tr>
			<td>externalRedis.db</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">0</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Database configuration</td>
		</tr>
		<tr>
			<td>externalRedis.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>externalRedis.eventBus</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">url: ""&#10;useClusters: false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Event Bus — community-only API ↔ worker pub/sub stream. Set `url` to point the Event Bus at a separate Redis (typically a Redis Cluster); leave `url` empty to follow the main Redis. When `url` is set the chart emits EVENT_BUS_REDIS_URL / _USE_CLUSTERS into the shared ConfigMap. dify-enterprise Go services do not consume these envs.  Channel type defaults to `pubsub` on the Python side. Operators wanting `sharded` or `streams` can override via api / worker / worker-beat / additional-worker / plugin-daemon extraEnv: EVENT_BUS_REDIS_CHANNEL_TYPE=sharded</td>
		</tr>
		<tr>
			<td>externalRedis.host</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">redis.example</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>externalRedis.password</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Redis password</td>
		</tr>
		<tr>
			<td>externalRedis.port</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">6379</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>externalRedis.sentinel.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>externalRedis.sentinel.nodes</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>externalRedis.sentinel.password</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Redis password</td>
		</tr>
		<tr>
			<td>externalRedis.sentinel.serviceName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>externalRedis.sentinel.socketTimeout</td>
			<td>float</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">0.1</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>externalRedis.sentinel.username</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>externalRedis.useSSL</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>externalRedis.username</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>gateway.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Affinity rules for pod scheduling</td>
		</tr>
		<tr>
			<td>gateway.allowOrigins</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">- http://localhost:3000&#10;- http://localhost:3001&#10;- http://localhost:5001&#10;- http://localhost:3002</code>
</div>
</td>
			<td style="white-space: pre-wrap;">additional origins to allow CORS requests from if left empty, only dify domains will be allowed</td>
		</tr>
		<tr>
			<td>gateway.clientIPHeaders</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Headers the trusted proxies use to pass on the client IP. When empty, `X-Forwarded-For` is used. Set `CF-Connecting-IP` behind Cloudflare only if the ingress accepts traffic from Cloudflare alone.</td>
		</tr>
		<tr>
			<td>gateway.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>gateway.image</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">repository: langgenius/dify-ee-gateway&#10;tag: 3.15.0</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container image configuration</td>
		</tr>
		<tr>
			<td>gateway.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">langgenius/dify-ee-gateway</code>
</div>
</td>
			<td style="white-space: pre-wrap;">g-hsod9681-docker.pkg.coding.net/dify-artifact/dify/enterprise_gateway</td>
		</tr>
		<tr>
			<td>gateway.livenessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">httpGet:&#10;    path: /v1/gateway/healthz&#10;    port: 3080&#10;initialDelaySeconds: 10&#10;timeoutSeconds: 3</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Gateway liveness probe configuration. Set to null to disable.</td>
		</tr>
		<tr>
			<td>gateway.log.filterFields</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">- request&gt;headers&gt;X-Csrf-Token delete</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Log filter fields for gateway</td>
		</tr>
		<tr>
			<td>gateway.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Node selector for pod scheduling</td>
		</tr>
		<tr>
			<td>gateway.readinessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">httpGet:&#10;    path: /v1/gateway/healthz&#10;    port: 3080&#10;timeoutSeconds: 3</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Gateway readiness probe configuration. Set to null to disable.</td>
		</tr>
		<tr>
			<td>gateway.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of replicas</td>
		</tr>
		<tr>
			<td>gateway.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>gateway.siteHeaders</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">appApi:&#10;    Strict-Transport-Security: max-age=31536000;&#10;appWeb:&#10;    Strict-Transport-Security: max-age=31536000;&#10;consoleApi:&#10;    Content-Security-Policy: frame-ancestors 'none';&#10;    Strict-Transport-Security: max-age=31536000;&#10;consoleWeb:&#10;    Content-Security-Policy: frame-ancestors 'none';&#10;    Strict-Transport-Security: max-age=31536000;&#10;enterprise:&#10;    Content-Security-Policy: frame-ancestors 'none';&#10;    Strict-Transport-Security: max-age=31536000;&#10;files: {}&#10;pluginDaemon:&#10;    Content-Security-Policy: frame-ancestors 'none';&#10;    Strict-Transport-Security: max-age=31536000;&#10;serviceApi: {}&#10;trigger:&#10;    Content-Security-Policy: frame-ancestors 'none';&#10;    Strict-Transport-Security: max-age=31536000;</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Response headers per gateway site, on top of the Server, X-Powered-By and Via stripping applied everywhere. A domain serving both halves of a pair uses its `consoleApi` / `appApi` entry. Set a key to null to drop that header.</td>
		</tr>
		<tr>
			<td>gateway.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tolerations for pod scheduling</td>
		</tr>
		<tr>
			<td>gateway.transport</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">dialTimeout: 30s&#10;keepalive: 30s&#10;keepaliveInterval: 30s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Caddy reverse proxy transport timeouts</td>
		</tr>
		<tr>
			<td>gateway.trustedProxies</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">IP addresses or CIDR ranges of the proxies in front of the gateway, such as the ingress pods. List every proxy in the chain, as narrowly as possible: anything in these ranges can choose the client IP. When empty, the gateway treats the address that connects to it as the client.</td>
		</tr>
		<tr>
			<td>global.appApiDomain</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">WebApp API backend domain, used to declare the back-end URL for the front-end API. If empty, it is the same domain. Example: app.dify.ai</td>
		</tr>
		<tr>
			<td>global.appSecretKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;">A secret key that is used for securely signing the session cookie and encrypting sensitive information on the database. You can generate a strong key using `openssl rand -base64 42`.</td>
		</tr>
		<tr>
			<td>global.appWebDomain</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">WebApp domain, used to display WebAPP API Base Url to the front-end. If empty, it is the same domain. Example: app.dify.ai</td>
		</tr>
		<tr>
			<td>global.clusterDomain</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">cluster.local</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Kubernetes cluster DNS domain, used wherever a service must be addressed by its full name (<service>.<namespace>.svc.<clusterDomain>).</td>
		</tr>
		<tr>
			<td>global.consoleApiDomain</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">The backend domain of the console API, used to concatenate the authorization callback. If empty, it is the same domain. Example: console.dify.ai</td>
		</tr>
		<tr>
			<td>global.consoleWebDomain</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">The front-end domain of the console web, used to concatenate some front-end addresses and for CORS configuration use. If empty, it is the same domain. Example: console.dify.ai</td>
		</tr>
		<tr>
			<td>global.customCA.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Custom CA certificate configuration for environments with self-signed or private CA certificates</td>
		</tr>
		<tr>
			<td>global.customCA.existingSecret</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Name of existing Kubernetes secret containing the CA certificate NOTE: Changes to the custom CA secret require pod restart to take effect, as the combined CA bundle is generated once during pod initialization by an initContainer NOTE: Plugin runner pods also mount this secret, so it must exist in the plugin runtime namespace (plugin_connector.pluginNamespace) as well</td>
		</tr>
		<tr>
			<td>global.customCA.initImage</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">alpine:3.24</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Init container image used to combine system CAs with custom CA certificate For enterprise environments without public registry access, replace with your private registry image The image must contain either /etc/ssl/certs/ca-certificates.crt (Debian/Ubuntu) or /etc/ssl/cert.pem (Alpine) Examples: - alpine:3.24 (default, requires Docker Hub access) - your-registry.company.com/alpine:3.24 (private registry mirror) - your-registry.company.com/ubuntu:22.04 (Debian-based alternative)</td>
		</tr>
		<tr>
			<td>global.customCA.key</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">ca.crt</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Key name in the secret that contains the CA certificate</td>
		</tr>
		<tr>
			<td>global.customCA.mountPath</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">/etc/dify/custom-ca</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Mount path for the combined CA bundle</td>
		</tr>
		<tr>
			<td>global.dbMigrationEnabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">When enabled, migrations will be executed prior to application startup and the application will start after the migrations have completed.</td>
		</tr>
		<tr>
			<td>global.edition</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">SELF_HOSTED</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Deployment mode, SELF_HOSTED or CLOUD. enterprise.enabled selects ENTERPRISE for backend services.</td>
		</tr>
		<tr>
			<td>global.enterpriseDomain</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enterprise service domain, used to declare the back-end URL for the front-end API.</td>
		</tr>
		<tr>
			<td>global.externalPort</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">80</code>
</div>
</td>
			<td style="white-space: pre-wrap;">External port for accessing services (default: 80). Browser uses port 443 for HTTPS (useTLS: true) unless explicitly overridden. Set to a non-standard port (e.g., 8443 for HTTPS, 8080 for HTTP) when needed.</td>
		</tr>
		<tr>
			<td>global.externalSecret.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>global.externalSecret.remoteKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">dify</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>global.externalSecret.secretStoreRef.kind</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">SecretStore</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>global.externalSecret.secretStoreRef.name</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>global.filesDomain</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">File preview or download domain, used to display the file preview or download URL to the front-end or as a multi-modal model input; In order to prevent others from forging, the image preview URL is signed and has a 5-minute expiration time.</td>
		</tr>
		<tr>
			<td>global.innerApiKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">UY8Qri0LOKpDO9eckiY8dvOgtJynMGaO6XikQ6J1Tjdsafon0OeBYrXW</code>
</div>
</td>
			<td style="white-space: pre-wrap;">secret key for inner api calls. You can generate a strong key using `openssl rand -base64 42`.</td>
		</tr>
		<tr>
			<td>global.integrations.notion.clientId</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Notion OAuth client ID</td>
		</tr>
		<tr>
			<td>global.integrations.notion.clientSecret</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Notion OAuth client secret</td>
		</tr>
		<tr>
			<td>global.integrations.notion.integrationType</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">internal</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Notion import configuration, support public and internal</td>
		</tr>
		<tr>
			<td>global.integrations.notion.internalSecret</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>global.log.outputFormat</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">json</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>global.marketplace.apiUrl</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">https://marketplace.dify.ai</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>global.marketplace.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>global.marketplace.url</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">https://marketplace.dify.ai</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>global.otel.batchExportScheduleDelay</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">5000</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Batch export schedule delay in milliseconds</td>
		</tr>
		<tr>
			<td>global.otel.batchExportTimeout</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">30000</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Batch export timeout in milliseconds</td>
		</tr>
		<tr>
			<td>global.otel.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Requires enterpriseCollector.enabled to be true</td>
		</tr>
		<tr>
			<td>global.otel.maxExportBatchSize</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">512</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Maximum export batch size</td>
		</tr>
		<tr>
			<td>global.otel.maxQueueSize</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">2048</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Maximum queue size for batching</td>
		</tr>
		<tr>
			<td>global.otel.metricExportInterval</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">60000</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Metric export interval in milliseconds</td>
		</tr>
		<tr>
			<td>global.otel.metricExportTimeout</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">30000</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Metric export timeout in milliseconds</td>
		</tr>
		<tr>
			<td>global.otel.samplingRate</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">0.2</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Sampling rate (0.0 to 1.0, empty means default)</td>
		</tr>
		<tr>
			<td>global.otel.sender.includeContent</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Include input/output content in traces (privacy toggle)</td>
		</tr>
		<tr>
			<td>global.otel.sender.otlp.headers</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Custom headers for OTLP requests (key=value,key2=value2)</td>
		</tr>
		<tr>
			<td>global.otel.sender.serviceName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">dify-api-otel</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Service name reported to OTEL collector</td>
		</tr>
		<tr>
			<td>global.pluginDaemonDomain</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">This is useful if plugins are installed in a different cluster. If left empty, internal service domain will be used.</td>
		</tr>
		<tr>
			<td>global.pluginDr</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">enabled: false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Plugin DR - cross-cluster plugin synchronization</td>
		</tr>
		<tr>
			<td>global.pluginDr.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>global.pluginScaleToZero</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">enabled: false&#10;idleSeconds: 300&#10;keepaliveIntervalSeconds: 60</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Plugin scale-to-zero (experimental) - idle plugin runners scale to 0 replicas and wake on the next invocation. Only plugins installed or upgraded after enabling are opted in; annotate existing DifyPlugins with enterprise.dify.ai/scale-to-zero-enabled=true to opt them in. Before disabling, opt every plugin out (and restore its replicas), otherwise plugins already scaled to 0 will not be woken up again.</td>
		</tr>
		<tr>
			<td>global.pluginScaleToZero.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>global.pluginScaleToZero.idleSeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">300</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Seconds without activity before a plugin is scaled to zero. Must be at least 2x keepaliveIntervalSeconds.</td>
		</tr>
		<tr>
			<td>global.pluginScaleToZero.keepaliveIntervalSeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">60</code>
</div>
</td>
			<td style="white-space: pre-wrap;">How often (seconds) the plugin daemon renews a plugin's activity while an invocation is running</td>
		</tr>
		<tr>
			<td>global.podLabels</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Extra labels applied to all Dify workload Pods (Deployment pod templates). Ignored when empty.</td>
		</tr>
		<tr>
			<td>global.rag.etlType</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">dify</code>
</div>
</td>
			<td style="white-space: pre-wrap;">RAG ETL type, support: dify or Unstructured</td>
		</tr>
		<tr>
			<td>global.rag.indexingMaxSegmentationTokensLength</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">4000</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Configuration for document chunk length. It is used to control the size of text segments when processing long documents.</td>
		</tr>
		<tr>
			<td>global.rag.keywordDataSourceType</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">object_storage</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>global.rag.topKMaxValue</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">10</code>
</div>
</td>
			<td style="white-space: pre-wrap;">The maximum number of top-k value for RAG.</td>
		</tr>
		<tr>
			<td>global.serviceApiDomain</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Service API domain, used to display Service API Base Url to the front-end. If empty, it is the same domain. Example: api.dify.ai</td>
		</tr>
		<tr>
			<td>global.triggerDomain</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Trigger service domain, used by API and workers for trigger functionality. If empty, trigger functionality may not work properly. Example: trigger.dify.ai</td>
		</tr>
		<tr>
			<td>global.useTLS</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>imagePullSecrets</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Image pull secrets for private registries</td>
		</tr>
		<tr>
			<td>ingress.annotations</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Custom ingress annotations. The Gateway serves HTTP /v1/gateway/healthz on Service port 80 (container port 3080).
Azure AGIC can use the Gateway readiness probe; to override the path, set appgw.ingress.kubernetes.io/health-probe-path: /v1/gateway/healthz.
AWS ALB: set alb.ingress.kubernetes.io/healthcheck-path: /v1/gateway/healthz.
GKE Ingress: if using a BackendConfig for the Gateway Service, set healthCheck.requestPath to /v1/gateway/healthz and use container port 3080 for a Pod NEG or the Service's node port for an instance group.</td>
		</tr>
		<tr>
			<td>ingress.className</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Ingress class name</td>
		</tr>
		<tr>
			<td>ingress.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>ingress.tls</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">kubernetes.io/tls-acme: "true"</td>
		</tr>
		<tr>
			<td>ingress.useIpAsHost</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Use the IP address as the host name, which is used to access the service through the IP address. ! Only support non-enterprise version !</td>
		</tr>
		<tr>
			<td>knowledgeFs.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>knowledgeFs.capability.publicJwks</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Public JWKS (JSON) containing the matching public key and its `kid`.</td>
		</tr>
		<tr>
			<td>knowledgeFs.capability.signingKid</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Key id (`kid`) of the signing key. Must match the `kid` in publicJwks.</td>
		</tr>
		<tr>
			<td>knowledgeFs.capability.signingPrivateKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">RSA private key (PEM, RS256) that Dify signs KnowledgeFS requests with.</td>
		</tr>
		<tr>
			<td>knowledgeFs.databaseConnectionBudget</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">80</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Total metadata connection reservation for the API and native workers at steady state.</td>
		</tr>
		<tr>
			<td>knowledgeFs.durableDeletionHmacKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Stable key for the source removal workflow. Generate once with `openssl rand -base64 32` and never change it.</td>
		</tr>
		<tr>
			<td>knowledgeFs.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable KnowledgeFS and its dedicated Dify worker. Set `externalDatabase.engine` to `postgres` or `mysql` for metadata. Configure the database under `externalDatabase.databases.knowledge_fs` and optional credentials under `externalDatabase.databaseCredentials.knowledge_fs`.</td>
		</tr>
		<tr>
			<td>knowledgeFs.extraEnv</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Additional runtime variables shared by the KnowledgeFS API and native workers.</td>
		</tr>
		<tr>
			<td>knowledgeFs.image.pullPolicy</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">IfNotPresent</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>knowledgeFs.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">langgenius/dify-ee-knowledge-fs</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>knowledgeFs.image.tag</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Published EE release tag. Defaults to the chart version.</td>
		</tr>
		<tr>
			<td>knowledgeFs.nativeWorkers.connectionBudget</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">10</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Per-Pod database connection budget. Allocate at least two connections per concurrent engine.</td>
		</tr>
		<tr>
			<td>knowledgeFs.nativeWorkers.poolMax</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">2</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Maximum metadata connections per engine, bounded by the Pod budget.</td>
		</tr>
		<tr>
			<td>knowledgeFs.nativeWorkers.roles</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">dispatch:&#10;    concurrency: 1&#10;    replicas: 1&#10;document:&#10;    concurrency: 1&#10;    replicas: 1&#10;maintenance:&#10;    concurrency: 1&#10;    replicas: 1&#10;priorityDocument:&#10;    concurrency: 1&#10;    replicas: 0&#10;research:&#10;    concurrency: 1&#10;    replicas: 1&#10;source:&#10;    concurrency: 1&#10;    replicas: 1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">BullMQ worker roles. Replicas scale Pods, concurrency sets Node engines per Pod (1-16). Each role can override knowledgeFs.resources.</td>
		</tr>
		<tr>
			<td>knowledgeFs.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>knowledgeFs.queue.existingSecret</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Optional Secret with KNOWLEDGE_QUEUE_REDIS_URL. Leave empty to reuse Dify's standalone Redis.</td>
		</tr>
		<tr>
			<td>knowledgeFs.queue.prefix</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">BullMQ namespace. Defaults to a stable prefix per Kubernetes namespace and Helm release.</td>
		</tr>
		<tr>
			<td>knowledgeFs.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of KnowledgeFS API replicas. Node workers run separately.</td>
		</tr>
		<tr>
			<td>knowledgeFs.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>knowledgeFs.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>knowledgeFs.worker.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Affinity rules for pod scheduling</td>
		</tr>
		<tr>
			<td>knowledgeFs.worker.celeryWorkerAmount</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of prefork worker processes per replica.</td>
		</tr>
		<tr>
			<td>knowledgeFs.worker.extraEnv</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Extra environment variables. CELERY_QUEUES, CELERY_WORKER_QUEUES, and CELERY_WORKER_POOL are fixed by the chart and rejected here.</td>
		</tr>
		<tr>
			<td>knowledgeFs.worker.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Node selector for pod scheduling</td>
		</tr>
		<tr>
			<td>knowledgeFs.worker.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of worker replicas.</td>
		</tr>
		<tr>
			<td>knowledgeFs.worker.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Resource requests and limits.</td>
		</tr>
		<tr>
			<td>knowledgeFs.worker.serviceAccountName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Service account name</td>
		</tr>
		<tr>
			<td>knowledgeFs.worker.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tolerations for pod scheduling</td>
		</tr>
		<tr>
			<td>mail.defaultSender</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">YOUR EMAIL FROM (eg: no-reply &lt;no-reply@dify.ai&gt;)</code>
</div>
</td>
			<td style="white-space: pre-wrap;">default email sender from email address, if not not given specific address</td>
		</tr>
		<tr>
			<td>mail.resend</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">apiKey: ""&#10;apiUrl: https://api.resend.com</code>
</div>
</td>
			<td style="white-space: pre-wrap;">the api-key for resend (https://resend.com)</td>
		</tr>
		<tr>
			<td>mail.resend.apiKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Resend API key (https://resend.com)</td>
		</tr>
		<tr>
			<td>mail.smtp.password</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">SMTP server password</td>
		</tr>
		<tr>
			<td>mail.smtp.port</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">587</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>mail.smtp.server</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>mail.smtp.useTLS</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>mail.smtp.username</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>mail.type</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Mail configuration, support: resend, smtp</td>
		</tr>
		<tr>
			<td>persistence.aliyunOss.accessKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.aliyunOss.bucketName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">your-bucket-name</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.aliyunOss.endpoint</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">your-endpoint</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.aliyunOss.region</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">ap-southeast-1</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.aliyunOss.secretKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.azureBlob.accountKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.azureBlob.accountName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.azureBlob.accountUrl</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.azureBlob.containerName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.azureBlob.endpointSuffix</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Optional Azure EndpointSuffix, e.g. "core.windows.net" or "core.chinacloudapi.cn"</td>
		</tr>
		<tr>
			<td>persistence.azureBlob.useManagedIdentity</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">when using managed identity, make sure the service account of api, worker, audit and plugin daemon are set to aks provided service account  also add label `azure.workload.identity/use: "true"` to corresponding pod</td>
		</tr>
		<tr>
			<td>persistence.googleStorage.bucketName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">your-bucket-name</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.googleStorage.serviceAccountJson</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">The service account JSON key file content, base64 encoded</td>
		</tr>
		<tr>
			<td>persistence.huaweiObs.accessKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.huaweiObs.bucketName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">your-bucket-name</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.huaweiObs.secretKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.huaweiObs.server</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">your-server-url</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.local.annotations</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">helm.sh/resource-policy: keep</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Custom annotations</td>
		</tr>
		<tr>
			<td>persistence.local.mountPath</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">/app/api/storage</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.local.persistentVolumeClaim.accessModes</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">ReadWriteMany</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Persistence access modes</td>
		</tr>
		<tr>
			<td>persistence.local.persistentVolumeClaim.existingClaim</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.local.persistentVolumeClaim.hostPath</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">/data/dify</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.local.persistentVolumeClaim.size</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">5Gi</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Persistence volume size</td>
		</tr>
		<tr>
			<td>persistence.local.persistentVolumeClaim.storageClass</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">null</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Dify App Data Persistent Volume Storage Class If defined, storageClassName: <storageClass> If set to "-", storageClassName: "", which disables dynamic provisioning If undefined (the default) or set to null, no storageClassName spec is   set, choosing the default provisioner. ReadWriteMany access mode required for `api` and `worker`</td>
		</tr>
		<tr>
			<td>persistence.local.persistentVolumeClaim.subPath</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.s3.accessKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.s3.addressType</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.s3.bucketName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">your-bucket-name</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.s3.endpoint</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">https://xxx.r2.cloudflarestorage.com</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.s3.region</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">us-east-1</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.s3.secretKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.s3.useAwsManagedIam</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.s3.useAwsS3</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.tencentCos.bucketName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">your-bucket-name</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.tencentCos.region</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.tencentCos.scheme</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">https</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.tencentCos.secretId</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.tencentCos.secretKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.type</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">local</code>
</div>
</td>
			<td style="white-space: pre-wrap;">The storage type support: local, s3, azure-blob, aliyun-oss, google-storage, tencent-cos volcengine-tos huawei-obs</td>
		</tr>
		<tr>
			<td>persistence.volcengineTos.accessKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.volcengineTos.bucketName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">your-bucket-name</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.volcengineTos.endpoint</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">tos-endpoint</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.volcengineTos.region</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">your-region</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>persistence.volcengineTos.secretKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>plugin_connector.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Affinity rules for pod scheduling</td>
		</tr>
		<tr>
			<td>plugin_connector.awsCliImage</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">amazon/aws-cli:latest</code>
</div>
</td>
			<td style="white-space: pre-wrap;">AWS CLI image for plugin connector</td>
		</tr>
		<tr>
			<td>plugin_connector.builderName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">kaniko</code>
</div>
</td>
			<td style="white-space: pre-wrap;">g-hsod9681-docker.pkg.coding.net/dify-artifact/dify/plugin-build-base-python:3.13 g-hsod9681-docker.pkg.coding.net/dify-artifact/dify/plugin-build-base-python:3.12 g-hsod9681-docker.pkg.coding.net/dify-artifact/dify/plugin-build-base-python:3.11 g-hsod9681-docker.pkg.coding.net/dify-artifact/dify/plugin-build-base-python:3.10 Options: kaniko, github, none (external builds)</td>
		</tr>
		<tr>
			<td>plugin_connector.busyBoxImage</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">busybox:latest</code>
</div>
</td>
			<td style="white-space: pre-wrap;">g-hsod9681-docker.pkg.coding.net/dify-artifact/dify/busybox:latest</td>
		</tr>
		<tr>
			<td>plugin_connector.customServiceAccount</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Custom service account for plugin connector</td>
		</tr>
		<tr>
			<td>plugin_connector.ecrRegion</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">us-east-1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">AWS ECR region</td>
		</tr>
		<tr>
			<td>plugin_connector.gatewayClientBodyBufferSize</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">20M</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>plugin_connector.gatewayClientMaxBodySize</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">20M</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>plugin_connector.gatewayImage</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">nginx:1.31.9-alpine</code>
</div>
</td>
			<td style="white-space: pre-wrap;">g-hsod9681-docker.pkg.coding.net/dify-artifact/dify/nginx:1.31.9-alpine</td>
		</tr>
		<tr>
			<td>plugin_connector.generatorConf</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">generator:&#10;  repo: langgenius&#10;  python:&#10;    pipMirror: ""&#10;    preCompile: true&#10;    versions:&#10;      python3.14:&#10;        langgenius: docker.io/langgenius/dify-ee-plugin-build-base-python-3.14:3.15.0&#10;      python3.13:&#10;        langgenius: docker.io/langgenius/dify-ee-plugin-build-base-python-3.13:3.15.0&#10;      python3.12:&#10;        langgenius: docker.io/langgenius/dify-ee-plugin-build-base-python-3.12:3.15.0&#10;</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Plugin generator configuration</td>
		</tr>
		<tr>
			<td>plugin_connector.github</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">accessToken: ""&#10;actionFileName: build.yml&#10;app:&#10;    appId: "0"&#10;    enabled: false&#10;    installationId: "0"&#10;    privateKeySecretKey: app.pem&#10;authMethod: auto&#10;branch: main&#10;imagePrefix: docker.io/your-image-repo-prefix&#10;orgName: your-org-name&#10;repoName: your-repo-name&#10;shaderImage: gcr.io/kaniko-project/executor:latest</code>
</div>
</td>
			<td style="white-space: pre-wrap;">GitHub builder configuration</td>
		</tr>
		<tr>
			<td>plugin_connector.github.app.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>plugin_connector.github.app.privateKeySecretKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">app.pem</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Name of the file inside the pre-created Secret</td>
		</tr>
		<tr>
			<td>plugin_connector.image</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">repository: langgenius/dify-ee-plugin-connector&#10;tag: 3.15.0</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container image configuration</td>
		</tr>
		<tr>
			<td>plugin_connector.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">langgenius/dify-ee-plugin-connector</code>
</div>
</td>
			<td style="white-space: pre-wrap;">g-hsod9681-docker.pkg.coding.net/dify-artifact/dify/enterprise_plugin-connector</td>
		</tr>
		<tr>
			<td>plugin_connector.imageRepoPrefix</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">docker.io/your-image-repo-prefix</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Image repository prefix for plugins</td>
		</tr>
		<tr>
			<td>plugin_connector.imageRepoSecret</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">image-repo-secret</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Image repository pull secret for plugins</td>
		</tr>
		<tr>
			<td>plugin_connector.imageRepoType</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">docker</code>
</div>
</td>
			<td style="white-space: pre-wrap;">imageRepoType: docker / ecr</td>
		</tr>
		<tr>
			<td>plugin_connector.insecureImageRepo</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">If your image repo is not using https protocol, set this to true.</td>
		</tr>
		<tr>
			<td>plugin_connector.kube</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">config:&#10;    secret:&#10;        key: config&#10;        name: ""</code>
</div>
</td>
			<td style="white-space: pre-wrap;">External Kubernetes kubeconfig - provide your own secret. See examples/generate-kubeconfig-secret.sh</td>
		</tr>
		<tr>
			<td>plugin_connector.labels</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Custom labels for plugin connector</td>
		</tr>
		<tr>
			<td>plugin_connector.maxWaitSeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">3600</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Maximum wait time in seconds</td>
		</tr>
		<tr>
			<td>plugin_connector.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Node selector for pod scheduling</td>
		</tr>
		<tr>
			<td>plugin_connector.pluginDr.deadLetterThreshold</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">5</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Consecutive apply failures before an instance is moved to dead_letter.</td>
		</tr>
		<tr>
			<td>plugin_connector.pluginDr.fullReconcileInterval</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1800s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Interval between full (non-incremental) reconcile sweeps.</td>
		</tr>
		<tr>
			<td>plugin_connector.pluginDr.gcInterval</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">300s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Interval between garbage-collection runs.</td>
		</tr>
		<tr>
			<td>plugin_connector.pluginDr.reconcileBatchSize</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">100</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Max rows fetched per reconcile / GC pagination batch.</td>
		</tr>
		<tr>
			<td>plugin_connector.pluginDr.reconcileInterval</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">5s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">How often the incremental reconcile loop ticks.</td>
		</tr>
		<tr>
			<td>plugin_connector.pluginDr.softDeleteRetention</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">86400s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">How long soft-deleted rows are kept before hard-deletion.</td>
		</tr>
		<tr>
			<td>plugin_connector.pluginResourceLimits</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">cpu: 1000m&#10;ephemeralStorage: 5Gi&#10;memory: 3000Mi</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Resource limits for plugin pods</td>
		</tr>
		<tr>
			<td>plugin_connector.pluginResourceRequests</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">cpu: 25m&#10;ephemeralStorage: 128Mi&#10;memory: 50Mi</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Resource requests for plugin pods</td>
		</tr>
		<tr>
			<td>plugin_connector.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of replicas</td>
		</tr>
		<tr>
			<td>plugin_connector.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>plugin_connector.runnerServiceAccount</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Service account for plugin runner pods</td>
		</tr>
		<tr>
			<td>plugin_connector.secure</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable secure mode for plugin connector</td>
		</tr>
		<tr>
			<td>plugin_connector.securityContext</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Security context for plugin connector</td>
		</tr>
		<tr>
			<td>plugin_connector.shaderImage</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">gcr.io/kaniko-project/executor:latest</code>
</div>
</td>
			<td style="white-space: pre-wrap;">g-hsod9681-docker.pkg.coding.net/dify-artifact/dify/executor:latest</td>
		</tr>
		<tr>
			<td>plugin_connector.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tolerations for pod scheduling</td>
		</tr>
		<tr>
			<td>plugin_controller.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Affinity rules for pod scheduling</td>
		</tr>
		<tr>
			<td>plugin_controller.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>plugin_controller.image</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">repository: langgenius/dify-ee-plugin-crd&#10;tag: 3.15.0</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container image configuration</td>
		</tr>
		<tr>
			<td>plugin_controller.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">langgenius/dify-ee-plugin-crd</code>
</div>
</td>
			<td style="white-space: pre-wrap;">g-hsod9681-docker.pkg.coding.net/dify-artifact/dify/enterprise_plugin-crd</td>
		</tr>
		<tr>
			<td>plugin_controller.installCrd</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Install the plugin CRD</td>
		</tr>
		<tr>
			<td>plugin_controller.kube</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">config:&#10;    secret:&#10;        key: config&#10;        name: ""</code>
</div>
</td>
			<td style="white-space: pre-wrap;">External Kubernetes kubeconfig - provide your own secret. See examples/generate-kubeconfig-secret.sh</td>
		</tr>
		<tr>
			<td>plugin_controller.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Node selector for pod scheduling</td>
		</tr>
		<tr>
			<td>plugin_controller.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of replicas</td>
		</tr>
		<tr>
			<td>plugin_controller.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>plugin_controller.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tolerations for pod scheduling</td>
		</tr>
		<tr>
			<td>plugin_daemon.adminApiEnabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable plugin daemon admin API</td>
		</tr>
		<tr>
			<td>plugin_daemon.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Affinity rules for pod scheduling</td>
		</tr>
		<tr>
			<td>plugin_daemon.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>plugin_daemon.forceVerifyingSignature</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Force plugin signature verification</td>
		</tr>
		<tr>
			<td>plugin_daemon.image</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">repository: langgenius/dify-ee-plugin-daemon-serverless&#10;tag: 3.15.0</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container image configuration</td>
		</tr>
		<tr>
			<td>plugin_daemon.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">langgenius/dify-ee-plugin-daemon-serverless</code>
</div>
</td>
			<td style="white-space: pre-wrap;">g-hsod9681-docker.pkg.coding.net/dify-artifact/dify/dify-plugin-daemon</td>
		</tr>
		<tr>
			<td>plugin_daemon.maxLaunchSeconds</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">3600</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Maximum launch time in seconds</td>
		</tr>
		<tr>
			<td>plugin_daemon.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Node selector for pod scheduling</td>
		</tr>
		<tr>
			<td>plugin_daemon.pluginExecuteTimeout</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">360</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Plugin execution timeout in seconds</td>
		</tr>
		<tr>
			<td>plugin_daemon.remoteInstallHost</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">127.0.0.1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">loadbalancer or node ip</td>
		</tr>
		<tr>
			<td>plugin_daemon.remoteInstallPort</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">5003</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Remote install port for plugins</td>
		</tr>
		<tr>
			<td>plugin_daemon.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of replicas</td>
		</tr>
		<tr>
			<td>plugin_daemon.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>plugin_daemon.serviceAccountName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Service account name</td>
		</tr>
		<tr>
			<td>plugin_daemon.serviceType</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">NodePort</code>
</div>
</td>
			<td style="white-space: pre-wrap;">NodePort / LoadBalancer</td>
		</tr>
		<tr>
			<td>plugin_daemon.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tolerations for pod scheduling</td>
		</tr>
		<tr>
			<td>plugin_manager.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Affinity rules for pod scheduling</td>
		</tr>
		<tr>
			<td>plugin_manager.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>plugin_manager.extraEnv</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Extra environment variables</td>
		</tr>
		<tr>
			<td>plugin_manager.grpcServerTimeout</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">60s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">gRPC server timeout in seconds</td>
		</tr>
		<tr>
			<td>plugin_manager.image</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">repository: langgenius/dify-ee-plugin-manager&#10;tag: 3.15.0</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container image configuration</td>
		</tr>
		<tr>
			<td>plugin_manager.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">langgenius/dify-ee-plugin-manager</code>
</div>
</td>
			<td style="white-space: pre-wrap;">g-hsod9681-docker.pkg.coding.net/dify-artifact/dify/dify-plugin-manager</td>
		</tr>
		<tr>
			<td>plugin_manager.k8sEnabled</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">if disabled, plugin instance management will be disabled on UI</td>
		</tr>
		<tr>
			<td>plugin_manager.kube</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">config:&#10;    secret:&#10;        key: config&#10;        name: ""</code>
</div>
</td>
			<td style="white-space: pre-wrap;">External Kubernetes kubeconfig - provide your own secret. See examples/generate-kubeconfig-secret.sh</td>
		</tr>
		<tr>
			<td>plugin_manager.metric</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">scrape:&#10;    retainPeriod: 604800s&#10;    scrapeInterval: 20s&#10;    scrapeTimeout: 10s&#10;    tmpDir: /tmp&#10;    tsdbBlockSizeLimitBytes: 5.36870912e+08&#10;source: disabled</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Metric source is used for plugin resource (cpu, memory, network i/o) monitoring. can be one of following values: - disabled: no metrics will be collected - cadvisor: metrics will be collected from cadvisor, this requires **cluster roles** of reading nodes and nodes/proxy. the metrics will be stored in a local **ephemeral** tsdb. - (recommended) prometheus: metrics will be queried from prometheus make sure externalPrometheus is enabled and configured correctly.  following metrics are required: see https://kubernetes.io/docs/reference/instrumentation/metrics/
- container_cpu_usage_seconds_total
- container_memory_working_set_bytes
- container_network_receive_bytes_total
- container_network_transmit_bytes_total</td>
		</tr>
		<tr>
			<td>plugin_manager.metric.scrape</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">retainPeriod: 604800s&#10;scrapeInterval: 20s&#10;scrapeTimeout: 10s&#10;tmpDir: /tmp&#10;tsdbBlockSizeLimitBytes: 5.36870912e+08</code>
</div>
</td>
			<td style="white-space: pre-wrap;">used for cadvisor metric source</td>
		</tr>
		<tr>
			<td>plugin_manager.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Node selector for pod scheduling</td>
		</tr>
		<tr>
			<td>plugin_manager.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of replicas</td>
		</tr>
		<tr>
			<td>plugin_manager.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>plugin_manager.serverTimeout</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">60s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Server timeout in seconds</td>
		</tr>
		<tr>
			<td>plugin_manager.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tolerations for pod scheduling</td>
		</tr>
		<tr>
			<td>postgresql.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>postgresql.global.postgresql.auth.database</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">dify</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>postgresql.global.postgresql.auth.postgresPassword</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>postgresql.global.storageClass</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>postgresql.image</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">registry: docker.io&#10;repository: langgenius/postgresql</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container image configuration</td>
		</tr>
		<tr>
			<td>postgresql.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">langgenius/postgresql</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container image repository</td>
		</tr>
		<tr>
			<td>postgresql.name</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">postgres</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>postgresql.primary.initdb.scripts."my_init_script.sh"</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#!/bin/bash&#10;set -e&#10;echo "Creating database..."&#10;PGPASSWORD=$POSTGRES_PASSWORD psql -h localhost -U postgres &lt;&lt; 'EOF'&#10;SELECT 'CREATE DATABASE enterprise' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'enterprise')\gexec&#10;SELECT 'CREATE DATABASE audit' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'audit')\gexec&#10;EOF&#10;</code>
</div>
</td>
			<td style="white-space: pre-wrap;">PostgreSQL init script to create additional databases</td>
		</tr>
		<tr>
			<td>qdrant.apiKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">dify123456</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Qdrant API key</td>
		</tr>
		<tr>
			<td>qdrant.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>qdrant.image</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">pullPolicy: IfNotPresent&#10;repository: langgenius/qdrant&#10;tag: v1.7.3</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container image configuration</td>
		</tr>
		<tr>
			<td>qdrant.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">langgenius/qdrant</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container image repository</td>
		</tr>
		<tr>
			<td>qdrant.image.tag</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">v1.7.3</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Image tag (overrides appVersion if non-empty)</td>
		</tr>
		<tr>
			<td>qdrant.persistence.accessModes</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">- ReadWriteOnce</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Persistence access modes</td>
		</tr>
		<tr>
			<td>qdrant.persistence.size</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">10Gi</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Persistence volume size</td>
		</tr>
		<tr>
			<td>qdrant.replicaCount</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">3</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of replicas</td>
		</tr>
		<tr>
			<td>qdrant.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Resource requests and limits
limits:
  cpu: 100m
  memory: 128Mi
requests:
  cpu: 100m
  memory: 128Mi</td>
		</tr>
		<tr>
			<td>redis.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>redis.global.redis.password</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Redis password</td>
		</tr>
		<tr>
			<td>redis.image</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">registry: docker.io&#10;repository: langgenius/redis&#10;tag: 6.2.16-debian-12-r3</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container image configuration</td>
		</tr>
		<tr>
			<td>redis.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">langgenius/redis</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container image repository</td>
		</tr>
		<tr>
			<td>redis.image.tag</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">6.2.16-debian-12-r3</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Image tag (overrides appVersion if non-empty)</td>
		</tr>
		<tr>
			<td>sandbox.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Affinity rules for pod scheduling</td>
		</tr>
		<tr>
			<td>sandbox.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>sandbox.extraEnv</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Apply your own Environment Variables if necessary. Below is demo.
extraEnv:
- name: ENV_FROM_COMMUNITY1
  value: env123
- name: ENV_FROM_COMMUNITY2
  value: env123</td>
		</tr>
		<tr>
			<td>sandbox.image</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">repository: langgenius/dify-ee-sandbox&#10;tag: 3.15.0</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container image configuration</td>
		</tr>
		<tr>
			<td>sandbox.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">langgenius/dify-ee-sandbox</code>
</div>
</td>
			<td style="white-space: pre-wrap;">g-hsod9681-docker.pkg.coding.net/dify-artifact/dify/dify-sandbox</td>
		</tr>
		<tr>
			<td>sandbox.livenessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">failureThreshold: 3&#10;periodSeconds: 3&#10;successThreshold: 1&#10;tcpSocket:&#10;    port: 8194&#10;timeoutSeconds: 1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Liveness probe configuration</td>
		</tr>
		<tr>
			<td>sandbox.maxRequests</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">50</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Maximum concurrent requests</td>
		</tr>
		<tr>
			<td>sandbox.maxWorkers</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">4</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Maximum worker processes</td>
		</tr>
		<tr>
			<td>sandbox.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Node selector for pod scheduling</td>
		</tr>
		<tr>
			<td>sandbox.podSecurityContext</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Pod-level securityContext for the sandbox pod.
podSecurityContext:
  runAsUser: 1000
  fsGroup: 1000</td>
		</tr>
		<tr>
			<td>sandbox.pythonRequirements</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"># -- The requirements.txt file content&#10;# For example:&#10;# fastapi==0.104.1&#10;# pydantic==2.5.1&#10;</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Python packages to install in sandbox</td>
		</tr>
		<tr>
			<td>sandbox.readinessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">failureThreshold: 60&#10;initialDelaySeconds: 3&#10;periodSeconds: 3&#10;successThreshold: 1&#10;tcpSocket:&#10;    port: 8194&#10;timeoutSeconds: 3</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Readiness probe configuration</td>
		</tr>
		<tr>
			<td>sandbox.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>sandbox.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Resource requests and limits</td>
		</tr>
		<tr>
			<td>sandbox.securityContext</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container-level securityContext for the sandbox container. Empty by default, so the cluster's own defaults apply and nothing is granted implicitly. dify-sandbox calls chroot() before running user code, which requires the SYS_CHROOT capability. On clusters that drop capabilities (restricted Pod Security Standards, hardened runtimes) Code nodes fail with "operation not permitted" until SYS_CHROOT is added back here. Adding SYS_CHROOT widens what the sandbox container can do — evaluate it against your own security policy before enabling.
securityContext:
  allowPrivilegeEscalation: false
  capabilities:
    drop: ["ALL"]
    add: ["SYS_CHROOT"]
  seccompProfile:
    type: RuntimeDefault</td>
		</tr>
		<tr>
			<td>sandbox.serviceAccountName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Service account name</td>
		</tr>
		<tr>
			<td>sandbox.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tolerations for pod scheduling</td>
		</tr>
		<tr>
			<td>sandbox.workerTimeout</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">15</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Worker timeout in seconds</td>
		</tr>
		<tr>
			<td>sandboxGateway.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Affinity rules for pod scheduling</td>
		</tr>
		<tr>
			<td>sandboxGateway.defaultTemplate</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">dify-sandbox</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Default sandbox template</td>
		</tr>
		<tr>
			<td>sandboxGateway.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>sandboxGateway.extraEnv</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Apply your own Environment Variables if necessary. Below is demo.
extraEnv:
- name: ENV_FROM_COMMUNITY1
  value: env123</td>
		</tr>
		<tr>
			<td>sandboxGateway.homeSnapshot</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">enabled: true&#10;excludes: []&#10;keyPrefix: home-snapshots/&#10;maxConcurrent: 4&#10;maxSizeBytes: 6.7108864e+07&#10;snapshotTimeout: 30s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Home Snapshot captures a sandbox's home directory into object storage and restores it into a new sandbox. Archives live in the bucket configured under `persistence`, so there is nothing extra to configure here. Every `persistence.type` the gateway can load is supported: s3, aliyun-oss, google-storage, tencent-cos, huawei-obs, volcengine-tos and azure-blob, in both managed-identity and account-key modes.</td>
		</tr>
		<tr>
			<td>sandboxGateway.homeSnapshot.excludes</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Extra Home entries to leave out of snapshot archives, as gitignore patterns matched at any depth: "*.log", "**/node_modules", "/build" to anchor at the Home root, "cache/" for directories only, "!keep" to re-include.</td>
		</tr>
		<tr>
			<td>sandboxGateway.homeSnapshot.keyPrefix</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">home-snapshots/</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Key prefix for snapshot archives inside the bucket.</td>
		</tr>
		<tr>
			<td>sandboxGateway.homeSnapshot.maxConcurrent</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">4</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Saves and restores the gateway runs at once, across all sandboxes. Both operations draw on this one budget, a slot is held for the whole operation including the object-storage round trip, and requests past the limit are rejected with 429 snapshot_busy rather than queued.</td>
		</tr>
		<tr>
			<td>sandboxGateway.homeSnapshot.maxSizeBytes</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">6.7108864e+07</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Largest archive the gateway accepts from a sandbox, in bytes (64 MiB). The whole archive is buffered in memory; size sandboxGateway.resources against maxConcurrent * maxSizeBytes * 3 (the buffer grows geometrically, so a 64 MiB archive peaks near 192 MiB). The gateway ships with no resource limits, so an unsized pod is the OOM risk here, not this value.</td>
		</tr>
		<tr>
			<td>sandboxGateway.homeSnapshot.snapshotTimeout</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">30s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Deadline for the sandbox runtime call. Object storage reads and writes happen outside it and are not covered. Every caller above the gateway must allow more time than this.</td>
		</tr>
		<tr>
			<td>sandboxGateway.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">langgenius/dify-ee-agent-sandbox-gateway</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>sandboxGateway.image.tag</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">3.15.0</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>sandboxGateway.inactiveTtl</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">360s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Inactive period before a sandbox is suspended to cold storage (when workspaceCold.enabled is true) or reaped (when disabled), in protojson seconds format (e.g. "360s", "900s"). LEGACY sentinel: "0s" selects the gateway default (900s with cold storage enabled, 360s otherwise); explicit negative values fail startup.</td>
		</tr>
		<tr>
			<td>sandboxGateway.innerApiSecretKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Inner API secret key for authenticating requests from dify-api. Defaults to global.innerApiKey when left empty.</td>
		</tr>
		<tr>
			<td>sandboxGateway.livenessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">failureThreshold: 3&#10;initialDelaySeconds: 30&#10;periodSeconds: 10&#10;successThreshold: 1&#10;tcpSocket:&#10;    port: 8090&#10;timeoutSeconds: 3</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Liveness probe configuration</td>
		</tr>
		<tr>
			<td>sandboxGateway.namespace</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Namespace where the sandbox warm pool and claims live. Defaults to the release namespace when left empty.</td>
		</tr>
		<tr>
			<td>sandboxGateway.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Node selector for pod scheduling</td>
		</tr>
		<tr>
			<td>sandboxGateway.provision</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">dnsPolicy: ClusterFirst&#10;extraEnv: []&#10;limitsCpu: "1"&#10;limitsMemory: 1Gi&#10;managedByHelm: true&#10;maxHotLifetime: ""&#10;networkPolicy:&#10;    allowExternalEgress: true&#10;    enabled: true&#10;    extraEgressRules: []&#10;    extraIngressRules: []&#10;    management: Managed&#10;podSecurityContext: {}&#10;requestsCpu: 250m&#10;requestsMemory: 256Mi&#10;sandboxTtl: 1800s&#10;securityContext: {}&#10;volumeClaimTemplates: []&#10;warmPoolReplicas: 1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Provisioning config for the managed SandboxTemplate + SandboxWarmPool that the gateway reconciles at startup.</td>
		</tr>
		<tr>
			<td>sandboxGateway.provision.dnsPolicy</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">ClusterFirst</code>
</div>
</td>
			<td style="white-space: pre-wrap;">DNS policy for the sandbox pod (rendered into SandboxTemplate). One of: ClusterFirst, ClusterFirstWithHostNet, Default, None. Defaults to ClusterFirst.</td>
		</tr>
		<tr>
			<td>sandboxGateway.provision.extraEnv</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Extra environment variables injected into the sandbox container.</td>
		</tr>
		<tr>
			<td>sandboxGateway.provision.managedByHelm</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">When true, the Helm chart creates SandboxTemplate + SandboxWarmPool CRs</td>
		</tr>
		<tr>
			<td>sandboxGateway.provision.maxHotLifetime</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Optional maximum continuous lifetime of a single hot SandboxClaim (protojson seconds format, e.g. "21600s" for 6h). Empty means unlimited. When reached, ShutdownTime stops sliding and the gateway forces suspension (when OSS cold storage is enabled) or reaps legacy Claims.</td>
		</tr>
		<tr>
			<td>sandboxGateway.provision.networkPolicy</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">allowExternalEgress: true&#10;enabled: true&#10;extraEgressRules: []&#10;extraIngressRules: []&#10;management: Managed</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Network policy for sandbox pods. When enabled, custom egress/ingress rules are applied to the SandboxTemplate. By default sandbox can access agent-backend (port 5050), dify-api (port 5001), DNS, and external internet and be accessed by sandbox-gateway</td>
		</tr>
		<tr>
			<td>sandboxGateway.provision.networkPolicy.allowExternalEgress</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Allow sandbox pods to reach external internet (non-RFC1918).</td>
		</tr>
		<tr>
			<td>sandboxGateway.provision.networkPolicy.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Render a custom networkPolicy in the SandboxTemplate. When false the controller Secure Default applies (public internet only, blocks RFC1918 internal IPs).</td>
		</tr>
		<tr>
			<td>sandboxGateway.provision.networkPolicy.extraEgressRules</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Extra egress rules appended after the defaults (DNS, agent-backend, dify-api, external).</td>
		</tr>
		<tr>
			<td>sandboxGateway.provision.networkPolicy.extraIngressRules</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Extra ingress rules appended after the defaults.</td>
		</tr>
		<tr>
			<td>sandboxGateway.provision.networkPolicy.management</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">Managed</code>
</div>
</td>
			<td style="white-space: pre-wrap;">"Managed" (controller enforces) or "Unmanaged" (skip NetworkPolicy entirely).</td>
		</tr>
		<tr>
			<td>sandboxGateway.provision.podSecurityContext</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Pod-level securityContext for the sandbox pod.
podSecurityContext:
  runAsNonRoot: true
  runAsUser: 1000
  fsGroup: 1000</td>
		</tr>
		<tr>
			<td>sandboxGateway.provision.sandboxTtl</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1800s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Sliding Kubernetes Claim shutdown deadline window (protojson seconds format, e.g. "1800s", "7200s"). Renewed while the sandbox is active. LEGACY sentinel & fallback: "0s" selects the gateway default (7200s with cold storage enabled, 1800s otherwise); also acts as the fallback for `workspaceCold.retentionTtl` when `retentionTtl` is unset.</td>
		</tr>
		<tr>
			<td>sandboxGateway.provision.securityContext</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container-level securityContext for the sandbox pod. Uncomment and configure if your cluster enforces Pod Security Standards.
securityContext:
  runAsNonRoot: true
  allowPrivilegeEscalation: false
  capabilities:
    drop: ["ALL"]
  seccompProfile:
    type: RuntimeDefault</td>
		</tr>
		<tr>
			<td>sandboxGateway.provision.volumeClaimTemplates</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">VolumeClaimTemplates for the sandbox pod. Each entry creates a PVC that is mounted into the sandbox container.
volumeClaimTemplates:
  - metadata:
      name: workspace
    spec:
      accessModes: ["ReadWriteOnce"]
      resources:
        requests:
          storage: 10Gi
      storageClassName: standard</td>
		</tr>
		<tr>
			<td>sandboxGateway.rbac.create</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Create the ServiceAccount + Role + RoleBinding granting access to the agent-sandbox CRs and coordination leases in `namespace`.</td>
		</tr>
		<tr>
			<td>sandboxGateway.readinessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">failureThreshold: 3&#10;initialDelaySeconds: 20&#10;periodSeconds: 10&#10;successThreshold: 1&#10;tcpSocket:&#10;    port: 8090&#10;timeoutSeconds: 3</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Readiness probe configuration</td>
		</tr>
		<tr>
			<td>sandboxGateway.reapInterval</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">30s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">How often the gateway scans for inactive sandboxes and runs expiry maintenance (protojson seconds format).</td>
		</tr>
		<tr>
			<td>sandboxGateway.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>sandboxGateway.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Resource requests and limits</td>
		</tr>
		<tr>
			<td>sandboxGateway.runtimeAuth.token</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">replace-me</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Runtime authentication is always on when the Sandbox Gateway is enabled. Replace this placeholder with a long, random token before enabling the gateway. With global.externalSecret.enabled, set sandboxGateway.runtimeAuth.token in the remote secret instead. If namespaces differ, a namespaced SecretStore must exist in both. Restart the gateway and replace sandbox pods to rotate the token. Configure unmanaged SandboxTemplates separately.</td>
		</tr>
		<tr>
			<td>sandboxGateway.runtimePort</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">5004</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Port the sandbox runtime's shellctl HTTP server listens on. Used by /proxy, Home Snapshot, and Workspace Cold Storage.</td>
		</tr>
		<tr>
			<td>sandboxGateway.sandboxReadyTimeout</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">180s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Sandbox ready timeout in seconds</td>
		</tr>
		<tr>
			<td>sandboxGateway.serverTimeout</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">60s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Server timeout in seconds</td>
		</tr>
		<tr>
			<td>sandboxGateway.serviceAccountName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">If empty, the chart creates a ServiceAccount named "<fullname>-sandbox-gateway" (see rbac.create below).</td>
		</tr>
		<tr>
			<td>sandboxGateway.ssrfProxy.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">ubuntu/squid</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>sandboxGateway.ssrfProxy.image.tag</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">latest</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>sandboxGateway.ssrfProxy.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>sandboxGateway.ssrfProxy.resources.limits.cpu</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">200m</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>sandboxGateway.ssrfProxy.resources.limits.memory</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">256Mi</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>sandboxGateway.ssrfProxy.resources.requests.cpu</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">50m</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>sandboxGateway.ssrfProxy.resources.requests.memory</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">128Mi</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>sandboxGateway.ssrfProxy.squidConf</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">include /etc/squid/common/common.conf&#10;acl dst_dify_api dstdomain {{ template "dify.fullname" . }}-api-svc {{ template "dify.fullname" . }}-api-svc.{{ .Release.Namespace }}.svc {{ template "dify.fullname" . }}-api-svc.{{ .Release.Namespace }}.svc.{{ .Values.global.clusterDomain }}&#10;acl dst_dify_api_port port 5001&#10;acl dst_agent_backend dstdomain {{ template "dify.fullname" . }}-agent-backend-svc {{ template "dify.fullname" . }}-agent-backend-svc.{{ .Release.Namespace }}.svc {{ template "dify.fullname" . }}-agent-backend-svc.{{ .Release.Namespace }}.svc.{{ .Values.global.clusterDomain }}&#10;acl dst_agent_backend_port port 5050&#10;acl path_files urlpath_regex ^/files/&#10;acl path_agent_stub urlpath_regex ^/agent-stub/&#10;http_access allow dst_dify_api dst_dify_api_port path_files&#10;http_access allow dst_agent_backend dst_agent_backend_port path_agent_stub&#10;# Deny any other access to internal Dify services&#10;http_access deny dst_dify_api&#10;http_access deny dst_agent_backend&#10;# Block access to private/internal IPs (SSRF protection)&#10;http_access deny private_dst&#10;# Allow external internet access. Change to "http_access deny all" to&#10;# block all outbound traffic except the whitelisted paths above.&#10;http_access allow all&#10;http_port 3128&#10;</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Squid configuration for the sandbox gateway SSRF proxy</td>
		</tr>
		<tr>
			<td>sandboxGateway.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tolerations for pod scheduling</td>
		</tr>
		<tr>
			<td>sandboxGateway.warmPoolName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">dify-sandbox-warmpool</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Warm pool name for sandbox gateway</td>
		</tr>
		<tr>
			<td>sandboxGateway.workspaceCold</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">enabled: false&#10;failurePolicy: RETAIN&#10;maxConcurrent: 4&#10;maxSizeBytes: 1.073741824e+09&#10;orphanSweepInterval: 1800s&#10;oss:&#10;    keyPrefix: workspace-cold/&#10;retentionTtl: ""&#10;timeout: 180s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Workspace Cold Storage suspends an idle (or maxHotLifetime-exceeded) sandbox's workspace and home files to cold storage and restores them on demand. Currently supports the `oss` (object storage) backend, reusing the bucket configured under `persistence` (same as Home Snapshot). Explicit `<= 0` `maxSizeBytes`/`maxConcurrent`, or non-empty `<= 0s` durations (`timeout`, `retentionTtl`, `orphanSweepInterval`) fail gateway startup validation; setting an optional duration to `""` omits that key so the gateway default applies.</td>
		</tr>
		<tr>
			<td>sandboxGateway.workspaceCold.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enables new suspensions to cold storage. Existing archives remain readable/restorable when disabled (safe for rollout/rollback).</td>
		</tr>
		<tr>
			<td>sandboxGateway.workspaceCold.failurePolicy</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">RETAIN</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Backend-agnostic policy for non-retryable suspension failures (e.g. `size_exceeded`, `warm_pool_not_found`, `generation_overflow`). Case-sensitive; one of `RETAIN` (default; retains the running Pod in `blocked:` state until revisit or `ShutdownTime`) or `DELETE` (deletes the Claim under lifecycle lock, clears activity, and removes any previous cold archive and index). Explicit empty strings or unrecognized values fail gateway startup validation. `DELETE` only takes effect when `workspaceCold.enabled` is `true` (when disabled, cold-managed Claims fall back to `RETAIN`); retryable errors always use `backoff:`.</td>
		</tr>
		<tr>
			<td>sandboxGateway.workspaceCold.maxConcurrent</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">4</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Per-gateway concurrency limit shared by saves and restores.</td>
		</tr>
		<tr>
			<td>sandboxGateway.workspaceCold.maxSizeBytes</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1.073741824e+09</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Largest compressed workspace archive, in bytes (1 GiB).</td>
		</tr>
		<tr>
			<td>sandboxGateway.workspaceCold.orphanSweepInterval</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1800s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Minimum cluster-wide interval between full-prefix orphan sweeps and Redis cold index backfills (protojson seconds format, e.g. "1800s" for 30m). Setting to `""` omits that key so the gateway default (`1800s`) applies.</td>
		</tr>
		<tr>
			<td>sandboxGateway.workspaceCold.oss</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">keyPrefix: workspace-cold/</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Canonical object-storage cold archive backend (`workspace_cold.oss`). Reserved sibling namespace `workspaceCold.pvc` for a future PVC backend. Explicit `keyPrefix: ""` fails gateway startup validation.</td>
		</tr>
		<tr>
			<td>sandboxGateway.workspaceCold.oss.keyPrefix</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">workspace-cold/</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Relative key prefix for cold-storage archives inside the bucket.</td>
		</tr>
		<tr>
			<td>sandboxGateway.workspaceCold.retentionTtl</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Optional cold archive retention duration counted from suspend time (protojson seconds format, e.g. "604800s" for 7d). When empty, omits that key and falls back to the effective `provision.sandboxTtl`.</td>
		</tr>
		<tr>
			<td>sandboxGateway.workspaceCold.timeout</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">180s</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Deadline for workspace cold-storage operations (protojson seconds format). Setting to `""` omits that key so the gateway default (`180s`) applies.</td>
		</tr>
		<tr>
			<td>squidCommonConf</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">max_filedescriptors 65536&#10;# Private source network definitions&#10;acl localnet src 0.0.0.1-0.255.255.255	# RFC 1122 "this" network (LAN)&#10;acl localnet src 10.0.0.0/8		# RFC 1918 local private network (LAN)&#10;acl localnet src 100.64.0.0/10		# RFC 6598 shared address space (CGN)&#10;acl localnet src 169.254.0.0/16 	# RFC 3927 link-local (directly plugged) machines&#10;acl localnet src 172.16.0.0/12		# RFC 1918 local private network (LAN)&#10;acl localnet src 192.168.0.0/16		# RFC 1918 local private network (LAN)&#10;acl localnet src fc00::/7       	# RFC 4193 local private network range&#10;acl localnet src fe80::/10      	# RFC 4291 link-local (directly plugged) machines&#10;&#10;# Private destination network definitions (SSRF protection)&#10;acl private_dst dst 0.0.0.0/8		# "This" network&#10;acl private_dst dst 10.0.0.0/8		# Private network (Class A)&#10;acl private_dst dst 100.64.0.0/10	# Carrier-grade NAT&#10;acl private_dst dst 127.0.0.0/8		# Loopback&#10;acl private_dst dst 169.254.0.0/16	# Link-local&#10;acl private_dst dst 172.16.0.0/12	# Private network (Class B)&#10;acl private_dst dst 192.168.0.0/16	# Private network (Class C)&#10;acl private_dst dst fc00::/7		# IPv6 private network&#10;acl private_dst dst fe80::/10		# IPv6 link-local&#10;acl private_dst dst ::1/128		# IPv6 loopback&#10;&#10;# Standard port and transport ACLs&#10;acl SSL_ports port 443&#10;acl Safe_ports port 80		# http&#10;acl Safe_ports port 21		# ftp&#10;acl Safe_ports port 443		# https&#10;acl Safe_ports port 70		# gopher&#10;acl Safe_ports port 210		# wais&#10;acl Safe_ports port 1025-65535	# unregistered ports&#10;acl Safe_ports port 280		# http-mgmt&#10;acl Safe_ports port 488		# gss-http&#10;acl Safe_ports port 591		# filemaker&#10;acl Safe_ports port 777		# multiling http&#10;acl CONNECT method CONNECT&#10;&#10;# Basic transport safety rules&#10;http_access deny !Safe_ports&#10;http_access deny CONNECT !SSL_ports&#10;</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Common Squid ACL definitions shared by ssrfProxy and sandboxGateway.ssrfProxy. Mounted to /etc/squid/common/common.conf and included at the top of each proxy's squid.conf.</td>
		</tr>
		<tr>
			<td>ssrfProxy.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>ssrfProxy.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>ssrfProxy.extraEnv</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">null</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>ssrfProxy.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">ubuntu/squid</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>ssrfProxy.image.tag</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">6.13-25.04_beta</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>ssrfProxy.livenessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>ssrfProxy.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>ssrfProxy.readinessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>ssrfProxy.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>ssrfProxy.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>ssrfProxy.sandboxHost</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>ssrfProxy.serviceAccountName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>ssrfProxy.squidConf</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">include /etc/squid/common/common.conf&#10;http_access allow localhost manager&#10;http_access deny manager&#10;http_access allow localhost&#10;{{- if .Values.knowledgeFs.enabled }}&#10;acl dst_knowledge_fs dstdomain -n {{ include "dify.knowledgeFs.host" . }}&#10;acl dst_knowledge_fs_port port 8787&#10;http_access allow dst_knowledge_fs dst_knowledge_fs_port&#10;always_direct allow dst_knowledge_fs dst_knowledge_fs_port&#10;{{- end }}&#10;http_access deny private_dst		# Block access to private/internal IPs (SSRF protection)&#10;include /etc/squid/conf.d/*.conf&#10;http_access deny all&#10;&#10;################################## Proxy Server ################################&#10;http_port 3128&#10;coredump_dir /var/spool/squid&#10;refresh_pattern ^ftp:		1440	20%	10080&#10;refresh_pattern ^gopher:	1440	0%	1440&#10;refresh_pattern -i (/cgi-bin/|\?) 0	0%	0&#10;refresh_pattern \/(Packages|Sources)(|\.bz2|\.gz|\.xz)$ 0 0% 0 refresh-ims&#10;refresh_pattern \/Release(|\.gpg)$ 0 0% 0 refresh-ims&#10;refresh_pattern \/InRelease$ 0 0% 0 refresh-ims&#10;refresh_pattern \/(Translation-.*)(|\.bz2|\.gz|\.xz)$ 0 0% 0 refresh-ims&#10;refresh_pattern .		0	20%	4320&#10;&#10;# upstream proxy, set to your own upstream proxy IP to avoid SSRF attacks&#10;# ====== using the upstream proxy to access the internet without any authentication ======&#10;# cache_peer 127.0.0.1 parent 3128 0 no-query default&#10;# never_direct allow all&#10;# ====== using the upstream proxy to access the internet with authentication ======&#10;# cache_peer 172.1.1.1 parent 3128 0 no-query default login=your-username:your-password&#10;# never_direct allow all&#10;################################## Reverse Proxy To Sandbox ################################&#10;http_port 8194 accel vhost&#10;cache_peer {{ .Values.ssrfProxy.sandboxHost | default (printf "%s-sandbox-svc" (include "dify.fullname" .)) }} parent 8194 0 no-query originserver&#10;acl src_all src all&#10;http_access allow src_all&#10;</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Squid configuration for the SSRF proxy</td>
		</tr>
		<tr>
			<td>ssrfProxy.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>unstructured.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Affinity rules for pod scheduling</td>
		</tr>
		<tr>
			<td>unstructured.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>unstructured.extraEnv</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">null</code>
</div>
</td>
			<td style="white-space: pre-wrap;">unstructured_api_key:{ } Use the api key only if you are trying to access .ppt document analyze service provided by unstructured.io Apply your own Environment Variables if necessary. Below is demo.
extraEnv:
- name: ENV_FROM_COMMUNITY1
  value: env123
- name: ENV_FROM_COMMUNITY2
  value: env123</td>
		</tr>
		<tr>
			<td>unstructured.image</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">repository: downloads.unstructured.io/unstructured-io/unstructured-api&#10;tag: 0.1.16</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container image configuration</td>
		</tr>
		<tr>
			<td>unstructured.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">downloads.unstructured.io/unstructured-io/unstructured-api</code>
</div>
</td>
			<td style="white-space: pre-wrap;">g-hsod9681-docker.pkg.coding.net/dify-artifact/dify/unstructured-api</td>
		</tr>
		<tr>
			<td>unstructured.image.tag</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">0.1.16</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Image tag (overrides appVersion if non-empty)</td>
		</tr>
		<tr>
			<td>unstructured.livenessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Liveness probe configuration</td>
		</tr>
		<tr>
			<td>unstructured.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Node selector for pod scheduling</td>
		</tr>
		<tr>
			<td>unstructured.readinessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Readiness probe configuration</td>
		</tr>
		<tr>
			<td>unstructured.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of replicas</td>
		</tr>
		<tr>
			<td>unstructured.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Resource requests and limits</td>
		</tr>
		<tr>
			<td>unstructured.serviceAccountName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Service account name</td>
		</tr>
		<tr>
			<td>unstructured.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tolerations for pod scheduling</td>
		</tr>
		<tr>
			<td>vectorDB.externalAnalyticDB.account</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalAnalyticDB.host</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalAnalyticDB.instanceID</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalAnalyticDB.keyID</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalAnalyticDB.keySecret</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalAnalyticDB.maxConnection</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">5</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalAnalyticDB.minConnection</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalAnalyticDB.namespace</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalAnalyticDB.namespacePassword</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalAnalyticDB.password</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;">AnalyticDB password</td>
		</tr>
		<tr>
			<td>vectorDB.externalAnalyticDB.port</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">5432</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalAnalyticDB.regionID</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalElasticsearch.apiKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Elastic Cloud API key. Use the external secret store when enabled.</td>
		</tr>
		<tr>
			<td>vectorDB.externalElasticsearch.cloudUrl</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalElasticsearch.host</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">127.0.0.1</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalElasticsearch.password</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Elasticsearch password</td>
		</tr>
		<tr>
			<td>vectorDB.externalElasticsearch.port</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">9200</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalElasticsearch.useCloud</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Use an Elastic Cloud endpoint and an encoded API key in place of basic authentication.</td>
		</tr>
		<tr>
			<td>vectorDB.externalElasticsearch.username</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">elastic</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalLindorm.distanceType</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">l2</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalLindorm.indexType</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">hnsw</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalLindorm.password</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">admin</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Lindorm password</td>
		</tr>
		<tr>
			<td>vectorDB.externalLindorm.queryTimeout</td>
			<td>float</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">2</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalLindorm.url</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">http://localhost:30070</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalLindorm.username</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">admin</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalLindorm.usingUgc</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalMilvus</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">database: default&#10;password: ""&#10;token: ""&#10;uri: http://127.0.0.1:19530&#10;user: ""</code>
</div>
</td>
			<td style="white-space: pre-wrap;">External Milvus</td>
		</tr>
		<tr>
			<td>vectorDB.externalMilvus.password</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Milvus password</td>
		</tr>
		<tr>
			<td>vectorDB.externalMilvus.uri</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">http://127.0.0.1:19530</code>
</div>
</td>
			<td style="white-space: pre-wrap;">URI for connecting to the Milvus server (e.g., 'http://localhost:19530' or 'https://milvus-instance.example.com:19530')</td>
		</tr>
		<tr>
			<td>vectorDB.externalOpenSearch.host</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">your-opensearch.domain</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalOpenSearch.password</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;">OpenSearch password</td>
		</tr>
		<tr>
			<td>vectorDB.externalOpenSearch.port</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">9200</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalOpenSearch.useTLS</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalOpenSearch.user</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalPgVectoRS.database</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">pgvectors</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalPgVectoRS.host</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">your-pgvectors.domain</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalPgVectoRS.password</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;">PgVectoRS password</td>
		</tr>
		<tr>
			<td>vectorDB.externalPgVectoRS.port</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">5432</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalPgVectoRS.user</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">postgres</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalPgvector.database</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">dify</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalPgvector.host</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">your-pgvector.domain</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalPgvector.maxConnection</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">5</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalPgvector.minConnection</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalPgvector.password</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;">PGVector password</td>
		</tr>
		<tr>
			<td>vectorDB.externalPgvector.pgBigm</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalPgvector.port</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">5432</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalPgvector.sslMode</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">KnowledgeFS pgvector TLS mode. Set to verify-full for a trusted server certificate. Empty uses the client default (disable).</td>
		</tr>
		<tr>
			<td>vectorDB.externalPgvector.user</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">postgres</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalQdrant</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">apiKey: '#REPLACE_ME#'&#10;endpoint: http://your-qdrant-cluster-url.qdrant.tech/</code>
</div>
</td>
			<td style="white-space: pre-wrap;">External Qdrant</td>
		</tr>
		<tr>
			<td>vectorDB.externalQdrant.apiKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Qdrant API key</td>
		</tr>
		<tr>
			<td>vectorDB.externalRelyt.database</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">pgvectors</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalRelyt.host</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">your-relyt.domain</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalRelyt.password</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Relyt password</td>
		</tr>
		<tr>
			<td>vectorDB.externalRelyt.port</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">5431</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalRelyt.user</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">postgres</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalTencentVectorDB.apiKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tencent VectorDB API key</td>
		</tr>
		<tr>
			<td>vectorDB.externalTencentVectorDB.database</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">tencent</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalTencentVectorDB.host</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">your-tencent-vector-db.domain</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalTencentVectorDB.password</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tencent VectorDB password</td>
		</tr>
		<tr>
			<td>vectorDB.externalTencentVectorDB.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">2</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of replicas</td>
		</tr>
		<tr>
			<td>vectorDB.externalTencentVectorDB.shard</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalTencentVectorDB.timeout</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">30</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Timeout in seconds</td>
		</tr>
		<tr>
			<td>vectorDB.externalTencentVectorDB.username</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">tencent</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.externalType</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">qdrant</code>
</div>
</td>
			<td style="white-space: pre-wrap;">The type of vector database, support: weaviate, qdrant, milvus, relyt (pgvectors), pgvector, pgvecto-rs, tencent, opensearch, elasticsearch, analyticdb, lindorm For more details, please refer to the documentation: https://github.com/langgenius/dify/blob/main/api/core/rag/datasource/vdb/vector_type.py</td>
		</tr>
		<tr>
			<td>vectorDB.externalWeaviate.apiKey</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">#REPLACE_ME#</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Weaviate API key</td>
		</tr>
		<tr>
			<td>vectorDB.externalWeaviate.endpoint</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">http://weaviate:8080</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>vectorDB.useExternal</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>weaviate.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>web.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Affinity rules for pod scheduling</td>
		</tr>
		<tr>
			<td>web.enableAgentV2InChatflow</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Show the Agent V2 node in Chatflow apps. Requires agentBackend.enabled; does not control the Agents sidebar entry or RBAC permissions.</td>
		</tr>
		<tr>
			<td>web.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>web.extraEnv</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Apply your own Environment Variables if necessary. Below is demo.
extraEnv:
- name: ENV_FROM_COMMUNITY1
  value: env123
- name: ENV_FROM_COMMUNITY2
  value: env123</td>
		</tr>
		<tr>
			<td>web.image</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">repository: langgenius/dify-ee-web&#10;tag: 3.15.0</code>
</div>
</td>
			<td style="white-space: pre-wrap;">https://github.com/langgenius/dify/commit/3d2aea11a30200d6bf4be3033b6b1ff63bb87ffc</td>
		</tr>
		<tr>
			<td>web.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">langgenius/dify-ee-web</code>
</div>
</td>
			<td style="white-space: pre-wrap;">g-hsod9681-docker.pkg.coding.net/dify-artifact/dify/dify-web</td>
		</tr>
		<tr>
			<td>web.livenessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">failureThreshold: 3&#10;periodSeconds: 10&#10;successThreshold: 1&#10;tcpSocket:&#10;    port: 3000&#10;timeoutSeconds: 1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Liveness probe configuration</td>
		</tr>
		<tr>
			<td>web.logoConfig.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>web.logoConfig.faviconIcoBase64</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Base64-encoded favicon (ICO format)</td>
		</tr>
		<tr>
			<td>web.logoConfig.image</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">repository: busybox&#10;tag: 1.38.0</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container image configuration</td>
		</tr>
		<tr>
			<td>web.logoConfig.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">busybox</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Container image repository</td>
		</tr>
		<tr>
			<td>web.logoConfig.image.tag</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1.38.0</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Image tag (overrides appVersion if non-empty)</td>
		</tr>
		<tr>
			<td>web.logoConfig.logoSitePngBase64</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Base64-encoded site logo (PNG format)</td>
		</tr>
		<tr>
			<td>web.markdownFormFieldNameExtraChars</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Additional literal characters allowed in Markdown form field names.</td>
		</tr>
		<tr>
			<td>web.markdownFormFieldNameMaxLength</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">128</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Maximum length of Markdown form field names.</td>
		</tr>
		<tr>
			<td>web.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Node selector for pod scheduling</td>
		</tr>
		<tr>
			<td>web.readinessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">failureThreshold: 3&#10;initialDelaySeconds: 3&#10;periodSeconds: 10&#10;successThreshold: 1&#10;tcpSocket:&#10;    port: 3000&#10;timeoutSeconds: 1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Readiness probe configuration</td>
		</tr>
		<tr>
			<td>web.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Number of replicas</td>
		</tr>
		<tr>
			<td>web.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Resource requests and limits</td>
		</tr>
		<tr>
			<td>web.sentry</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">dsn: ""&#10;enabled: false&#10;profilesSampleRate: 1&#10;tracesSampleRate: 1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Sentry error tracking configuration</td>
		</tr>
		<tr>
			<td>web.sentry.dsn</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Sentry DSN</td>
		</tr>
		<tr>
			<td>web.sentry.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>web.sentry.profilesSampleRate</td>
			<td>float</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Sentry profiles sample rate</td>
		</tr>
		<tr>
			<td>web.sentry.tracesSampleRate</td>
			<td>float</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Sentry traces sample rate</td>
		</tr>
		<tr>
			<td>web.serviceAccountName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Service account name</td>
		</tr>
		<tr>
			<td>web.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tolerations for pod scheduling</td>
		</tr>
		<tr>
			<td>worker.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Affinity rules for pod scheduling</td>
		</tr>
		<tr>
			<td>worker.celeryQueues</td>
			<td>csv</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">dataset,&#10;priority_dataset,&#10;pipeline,&#10;priority_pipeline,&#10;mail,&#10;human_input_delivery,&#10;human_input_contact_sync,&#10;ops_trace_v2,&#10;app_deletion,&#10;plugin,&#10;workflow_storage,&#10;conversation,&#10;workflow,&#10;workflow_based_app_execution,&#10;api_token,&#10;schedule_poller,&#10;schedule_executor,&#10;triggered_workflow_dispatcher,&#10;trigger_refresh_executor,&#10;retention,&#10;enterprise_telemetry,&#10;trigger_refresh_publisher,&#10;dataset_summary,&#10;app_rbac,&#10;knowledge_fs_lifecycle</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Celery queue names to consume</td>
		</tr>
		<tr>
			<td>worker.celeryWorkerAmount</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>worker.db</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">poolRecycle: 3600&#10;poolSize: 250</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Database configuration</td>
		</tr>
		<tr>
			<td>worker.db.poolRecycle</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">3600</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Database connection pool recycle time in seconds</td>
		</tr>
		<tr>
			<td>worker.db.poolSize</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">250</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Database connection pool size</td>
		</tr>
		<tr>
			<td>worker.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>worker.extraEnv</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">null</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>worker.image</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">repository: langgenius/dify-ee-api&#10;tag: 3.15.0</code>
</div>
</td>
			<td style="white-space: pre-wrap;">https://github.com/langgenius/dify/commit/3d2aea11a30200d6bf4be3033b6b1ff63bb87ffc</td>
		</tr>
		<tr>
			<td>worker.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">langgenius/dify-ee-api</code>
</div>
</td>
			<td style="white-space: pre-wrap;">g-hsod9681-docker.pkg.coding.net/dify-artifact/dify/dify-api</td>
		</tr>
		<tr>
			<td>worker.livenessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Liveness probe configuration</td>
		</tr>
		<tr>
			<td>worker.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Node selector for pod scheduling</td>
		</tr>
		<tr>
			<td>worker.readinessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Readiness probe configuration</td>
		</tr>
		<tr>
			<td>worker.replicas</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>worker.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Resource requests and limits</td>
		</tr>
		<tr>
			<td>worker.sentry</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">dsn: ""&#10;enabled: false&#10;profilesSampleRate: 1&#10;tracesSampleRate: 1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Sentry error tracking configuration</td>
		</tr>
		<tr>
			<td>worker.sentry.dsn</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Sentry DSN</td>
		</tr>
		<tr>
			<td>worker.sentry.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>worker.sentry.profilesSampleRate</td>
			<td>float</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Sentry profiles sample rate</td>
		</tr>
		<tr>
			<td>worker.sentry.tracesSampleRate</td>
			<td>float</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">1</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Sentry traces sample rate</td>
		</tr>
		<tr>
			<td>worker.serviceAccountName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Service account name</td>
		</tr>
		<tr>
			<td>worker.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tolerations for pod scheduling</td>
		</tr>
		<tr>
			<td>workerBeat.affinity</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Affinity rules for pod scheduling</td>
		</tr>
		<tr>
			<td>workerBeat.conversationCleanup.batchSize</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">100</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Maximum soft-deleted conversations dispatched per cleanup sweep.</td>
		</tr>
		<tr>
			<td>workerBeat.conversationCleanup.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable periodic cleanup recovery for soft-deleted conversations.</td>
		</tr>
		<tr>
			<td>workerBeat.conversationCleanup.intervalMinutes</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">5</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Cleanup recovery interval in minutes.</td>
		</tr>
		<tr>
			<td>workerBeat.db</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">poolRecycle: 3600&#10;poolSize: 30</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Database configuration</td>
		</tr>
		<tr>
			<td>workerBeat.db.poolRecycle</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">3600</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Database connection pool recycle time in seconds</td>
		</tr>
		<tr>
			<td>workerBeat.db.poolSize</td>
			<td>int</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">30</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Database connection pool size</td>
		</tr>
		<tr>
			<td>workerBeat.enableWorkflowLogCleanup</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">false</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable workflow log cleanup</td>
		</tr>
		<tr>
			<td>workerBeat.enabled</td>
			<td>bool</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">true</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Enable this component</td>
		</tr>
		<tr>
			<td>workerBeat.extraEnv</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Apply your own Environment Variables if necessary. Below is demo.
extraEnv:
- name: ENV_FROM_COMMUNITY1
  value: env123
- name: ENV_FROM_COMMUNITY2
  value: env123</td>
		</tr>
		<tr>
			<td>workerBeat.image</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">repository: langgenius/dify-ee-api&#10;tag: 3.15.0</code>
</div>
</td>
			<td style="white-space: pre-wrap;">https://github.com/langgenius/dify/commit/3d2aea11a30200d6bf4be3033b6b1ff63bb87ffc</td>
		</tr>
		<tr>
			<td>workerBeat.image.repository</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">langgenius/dify-ee-api</code>
</div>
</td>
			<td style="white-space: pre-wrap;">g-hsod9681-docker.pkg.coding.net/dify-artifact/dify/dify-api</td>
		</tr>
		<tr>
			<td>workerBeat.livenessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Liveness probe configuration</td>
		</tr>
		<tr>
			<td>workerBeat.nodeSelector</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Node selector for pod scheduling</td>
		</tr>
		<tr>
			<td>workerBeat.readinessProbe</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Readiness probe configuration</td>
		</tr>
		<tr>
			<td>workerBeat.resources</td>
			<td>object</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">{}</code>
</div>
</td>
			<td style="white-space: pre-wrap;"></td>
		</tr>
		<tr>
			<td>workerBeat.serviceAccountName</td>
			<td>string</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;"></code>
</div>
</td>
			<td style="white-space: pre-wrap;">Service account name</td>
		</tr>
		<tr>
			<td>workerBeat.tolerations</td>
			<td>list</td>
			<td>
<div style="max-width: 420px; max-height: 260px; overflow: auto;"><code style="white-space: pre-wrap;">[]</code>
</div>
</td>
			<td style="white-space: pre-wrap;">Tolerations for pod scheduling</td>
		</tr>
	</tbody>
</table>

----------------------------------------------
Autogenerated from chart metadata using [helm-docs v1.16.1](https://github.com/norwoodj/helm-docs/releases/v1.16.1)
