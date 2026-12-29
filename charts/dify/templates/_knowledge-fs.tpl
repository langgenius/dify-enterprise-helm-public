{{- define "dify.knowledgeFs.host" -}}
{{- /* Squid resolves names without the resolv.conf search list, so Dify needs the full service name. */ -}}
{{- printf "%s-knowledge-fs-svc.%s.svc.%s" (include "dify.fullname" .) .Release.Namespace (required "global.clusterDomain is required" .Values.global.clusterDomain) -}}
{{- end -}}

{{- define "dify.knowledgeFs.clientConfig" -}}
KNOWLEDGE_FS_ENABLED: "true"
KNOWLEDGE_FS_BACKGROUND_WORKER_ENABLED: "false"
{{- /* A cluster-internal Service, like Dify's other internal services; Dify must opt in to plain HTTP. */}}
KNOWLEDGE_FS_BASE_URL: "http://{{ include "dify.knowledgeFs.host" . }}:8787"
KNOWLEDGE_FS_ALLOW_INSECURE_HTTP: "true"
KNOWLEDGE_FS_CAPABILITY_V2_ENABLED: "true"
KNOWLEDGE_FS_LIFECYCLE_WORKER_ENABLED: "true"
KNOWLEDGE_FS_INTEGRATED_PROVISION_READY: "true"
KNOWLEDGE_FS_LEGACY_ACL_FREEZE_READY: "true"
{{- end -}}

{{/* Capability signing key for the Dify Secrets that the API, Beat and every worker already load. */}}
{{- define "dify.knowledgeFs.signingSecretData" -}}
{{- if .Values.knowledgeFs.enabled }}
KNOWLEDGE_FS_CAPABILITY_V2_SIGNING_KID: {{ required "knowledgeFs.capability.signingKid is required when knowledgeFs.enabled is true" .Values.knowledgeFs.capability.signingKid | b64enc | quote }}
KNOWLEDGE_FS_CAPABILITY_V2_PRIVATE_KEY_PEM: {{ required "knowledgeFs.capability.signingPrivateKey is required when knowledgeFs.enabled is true" .Values.knowledgeFs.capability.signingPrivateKey | b64enc | quote }}
{{- end }}
{{- end -}}

{{/* The same two keys, read from the external secret store. */}}
{{- define "dify.knowledgeFs.signingSecretExtData" -}}
{{- if .Values.knowledgeFs.enabled }}
KNOWLEDGE_FS_CAPABILITY_V2_SIGNING_KID: '{{ `{{ index . "knowledgeFs.capability.signingKid" | default "" }}` }}'
KNOWLEDGE_FS_CAPABILITY_V2_PRIVATE_KEY_PEM: '{{ `{{ index . "knowledgeFs.capability.signingPrivateKey" | default "" }}` }}'
{{- end }}
{{- end -}}

{{/*
The metadata database URL selects the PostgreSQL or MySQL 8.0.19+ dialect.
`password` is spliced in by the caller: the rendered value for the chart Secret, or a template
expression that the external secret operator resolves.

MySQL: with `dialectOptions.mysql.tls` the connection uses TLS and verifies the server
certificate. Without it, the URL lets the driver fetch the server's public key, which MySQL 8's
default `caching_sha2_password` authentication needs on a plain connection.
*/}}
{{- define "dify.knowledgeFs.databaseUrl" -}}
{{- $root := .root -}}
{{- $engine := "postgres" -}}
{{- if $root.Values.externalDatabase.enabled -}}
{{- $engine = ($root.Values.externalDatabase.engine | default "postgres") -}}
{{- end -}}
{{- if not (has $engine (list "postgres" "mysql")) -}}
{{- fail "KnowledgeFS metadata requires PostgreSQL or MySQL 8.0.19+. Set externalDatabase.engine to postgres or mysql when knowledgeFs.enabled is true" -}}
{{- end -}}
{{- $db := include "dify.knowledgeFsDatasource" $root | fromJson -}}
{{- $user := (include "dify.dbCredentialUser" (dict "Values" $root.Values "credentialKey" "knowledge_fs")) | default $db.user -}}
{{- if eq $engine "mysql" -}}
{{- $query := ternary "ssl=%7B%22rejectUnauthorized%22%3Atrue%7D" "allowPublicKeyRetrieval=true" (eq $db.ssl_mode "require") -}}
{{- printf "mysql://%s:%s@%s:%s/%s?%s" ($user | urlquery | replace "+" "%20") .password $db.host $db.port $db.db_name $query -}}
{{- else -}}
{{- printf "postgresql://%s:%s@%s:%s/%s?sslmode=%s" ($user | urlquery | replace "+" "%20") .password $db.host $db.port $db.db_name $db.ssl_mode -}}
{{- end -}}
{{- end -}}

{{- define "dify.knowledgeFs.databaseUrlValue" -}}
{{- $db := include "dify.knowledgeFsDatasource" . | fromJson -}}
{{- $password := (include "dify.dbCredentialPassword" (dict "Values" .Values "credentialKey" "knowledge_fs")) | default $db.password -}}
{{- include "dify.knowledgeFs.databaseUrl" (dict "root" . "password" ($password | urlquery | replace "+" "%20")) -}}
{{- end -}}

{{- define "dify.knowledgeFs.databaseUrlExtValue" -}}
{{- $password := `{{ index . "externalDatabase.databaseCredentials.knowledge_fs.password" | default (index . "externalDatabase.password") | default "" | urlquery | replace "+" "%20" }}` -}}
{{- include "dify.knowledgeFs.databaseUrl" (dict "root" . "password" $password) -}}
{{- end -}}

{{/* Dify pods that call KnowledgeFS, and the proxy their requests leave through. */}}
{{- define "dify.knowledgeFs.clients" -}}
{{- $fullname := include "dify.fullname" . -}}
{{- $clients := list -}}
{{- range list "api" "api-websocket" "worker" "worker-beat" "knowledge-fs-worker" "evaluation-worker" "agent-backend" "ssrf-proxy" -}}
{{- $clients = append $clients (printf "%s-%s" $fullname .) -}}
{{- end -}}
{{- range (include "dify.additionalWorkers" . | fromJsonArray) -}}
{{- if .enabled -}}
{{- $clients = append $clients (printf "%s-%s" $fullname .name) -}}
{{- end -}}
{{- end -}}
{{- $clients | toJson -}}
{{- end -}}

{{- define "dify.knowledgeFs.image" -}}
{{- printf "%s:%s" .Values.knowledgeFs.image.repository (default .Chart.Version .Values.knowledgeFs.image.tag) -}}
{{- end -}}

{{- define "dify.knowledgeFs.podSettings" -}}
automountServiceAccountToken: false
enableServiceLinks: false
securityContext:
  runAsNonRoot: true
  # The EE image runs as dify (1001).
  runAsUser: 1001
{{- with .Values.imagePullSecrets }}
imagePullSecrets: {{ toYaml . | nindent 2 }}
{{- end }}
{{- with .Values.knowledgeFs.nodeSelector }}
nodeSelector: {{ toYaml . | nindent 2 }}
{{- end }}
{{- with .Values.knowledgeFs.affinity }}
affinity: {{ toYaml . | nindent 2 }}
{{- end }}
{{- with .Values.knowledgeFs.tolerations }}
tolerations: {{ toYaml . | nindent 2 }}
{{- end }}
{{- end -}}

{{- define "dify.knowledgeFs.caVolume" -}}
- name: custom-ca
  secret:
    secretName: {{ .Values.global.customCA.existingSecret | quote }}
    items:
      - key: {{ .Values.global.customCA.key | quote }}
        path: ca.crt
{{- end -}}

{{- define "dify.knowledgeFs.containerSettings" -}}
{{- $resources := .resources -}}
{{- with .root | default . -}}
image: {{ include "dify.knowledgeFs.image" . | quote }}
imagePullPolicy: {{ .Values.knowledgeFs.image.pullPolicy | quote }}
securityContext:
  allowPrivilegeEscalation: false
  capabilities:
    drop: ["ALL"]
{{- with $resources | default .Values.knowledgeFs.resources }}
resources: {{ toYaml . | nindent 2 }}
{{- end }}
{{- if include "dify.customCA.enabled" . }}
volumeMounts:
  - name: custom-ca
    mountPath: /var/run/knowledge-fs-ca
    readOnly: true
{{- end }}
{{- end }}
{{- end -}}

{{- define "dify.knowledgeFs.databaseEnv" -}}
{{- $root := .root | default . -}}
{{- $secretName := .secretName | default (printf "%s-knowledge-fs-secret" (include "dify.fullname" $root)) -}}
- name: DATABASE_URL
  valueFrom:
    secretKeyRef:
      name: {{ $secretName }}
      key: DATABASE_URL
{{- if include "dify.customCA.enabled" $root }}
- name: NODE_EXTRA_CA_CERTS
  value: /var/run/knowledge-fs-ca/ca.crt
{{- end }}
{{- end -}}

{{/* Only expose the active client's settings. Keep manual extraEnv overrides unique. */}}
{{- define "dify.knowledgeFs.vectorEnv" -}}
{{- $name := printf "%s-shared-vectordb" (include "dify.fullname" .root) -}}
{{- $provider := .config.VECTOR_STORE -}}
{{- $credentials := dict "qdrant" "QDRANT_API_KEY" "weaviate" "WEAVIATE_API_KEY" "pgvector" "PGVECTOR_PASSWORD" "elasticsearch" "ELASTICSEARCH_PASSWORD" -}}
{{- $credential := get $credentials $provider -}}
{{- if eq .config.ELASTICSEARCH_USE_CLOUD "true" -}}
  {{- $credential = "ELASTICSEARCH_API_KEY" -}}
{{- else if and (eq $provider "weaviate") (not .root.Values.vectorDB.useExternal) (not (dig "authentication" "apikey" "enabled" false .root.Values.weaviate)) -}}
  {{- $credential = "" -}}
{{- end -}}
{{- $clientKeys := list "VECTOR_STORE" "QDRANT_URL" "WEAVIATE_ENDPOINT"
    "PGVECTOR_HOST" "PGVECTOR_PORT" "PGVECTOR_USER" "PGVECTOR_DATABASE" "PGVECTOR_MAX_CONNECTION" "PGVECTOR_SSLMODE" "PGVECTOR_PG_BIGM"
    "ELASTICSEARCH_HOST" "ELASTICSEARCH_PORT" "ELASTICSEARCH_USERNAME" "ELASTICSEARCH_USE_CLOUD" "ELASTICSEARCH_CLOUD_URL" -}}
{{- range $key := $clientKeys }}
{{- if and (hasKey $.config $key) (not (hasKey $.overrides $key)) }}
- name: {{ $key }}
  valueFrom:
    configMapKeyRef:
      name: {{ $name }}-config
      key: {{ $key }}
{{- end }}
{{- end }}
{{- if and $credential (not (hasKey .overrides $credential)) }}
- name: {{ $credential }}
  valueFrom:
    secretKeyRef:
      name: {{ $name }}-secret
      key: {{ $credential }}
{{- end }}
{{- end -}}
