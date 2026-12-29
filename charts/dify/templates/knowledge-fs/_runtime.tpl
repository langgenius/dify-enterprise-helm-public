{{/* API and native workers share the image, credentials, storage clients and rollout checksums. */}}
{{- define "dify.knowledgeFs.runtime" -}}
{{- $root := .root -}}
{{- $role := .role -}}
{{- $settings := .config -}}
{{- with $root -}}
{{- $name := printf "%s-knowledge-fs" (include "dify.fullname" .) -}}
{{- if $role -}}
  {{- $suffix := printf "-%s-worker" $role -}}
  {{- $name = printf "%s%s" (trunc (int (sub 63 (len $suffix))) $name) $suffix -}}
{{- end -}}
{{- $secretSuffix := ternary "-ext" "" .Values.global.externalSecret.enabled -}}
{{- /* Resolve the same provider as Dify, including bundled services and their precedence. */}}
{{- $configYaml := include (print .Template.BasePath "/shared/vectordb/vectordb-config.yaml") . }}
{{- $config := (fromYaml $configYaml).data | default dict }}
{{- $overrides := dict }}
{{- range .Values.knowledgeFs.extraEnv }}
  {{- $_ := set $overrides .name true }}
{{- end }}
{{- $direct := and (not (hasKey $overrides "VECTOR_STORE")) (has $config.VECTOR_STORE (list "qdrant" "weaviate" "elasticsearch" "pgvector")) }}
apiVersion: apps/v1
kind: Deployment
metadata:
  name: {{ $name }}
  labels: {{ include "dify.labels" . | nindent 4 }}
spec:
  replicas: {{ $settings.replicas }}
  selector:
    matchLabels:
      {{- include "dify.selectorLabels" . | nindent 6 }}
      app: {{ $name }}
  template:
    metadata:
      labels:
        {{- include "dify.selectorLabels" . | nindent 8 }}
        app: {{ $name }}
        {{- if and (not .Values.knowledgeFs.queue.existingSecret) (not .Values.externalRedis.enabled) .Values.redis.enabled .Values.redis.networkPolicy.enabled }}
        {{ include "dify.redis.svc" . | trimSuffix "-master" }}-client: "true"
        {{- end }}
        {{- include "dify.podExtraLabels" . | nindent 8 }}
      annotations:
        {{- if $direct }}
        checksum/shared-vectordb-config: {{ $configYaml | sha256sum }}
        checksum/shared-vectordb-secret: {{ include (printf "%s/shared/vectordb/vectordb-secret%s.yaml" .Template.BasePath $secretSuffix) . | sha256sum }}
        {{- end }}
        checksum/api-secret: {{ include (printf "%s/api/api-secret%s.yaml" .Template.BasePath $secretSuffix) . | sha256sum }}
        checksum/secret: {{ include (printf "%s/knowledge-fs/secret%s.yaml" .Template.BasePath $secretSuffix) . | sha256sum }}
    spec:
      {{- include "dify.knowledgeFs.podSettings" . | nindent 6 }}
      {{- if $role }}
      terminationGracePeriodSeconds: 45
      {{- end }}
      {{- if include "dify.customCA.enabled" . }}
      volumes:
        {{- include "dify.knowledgeFs.caVolume" . | nindent 8 }}
      {{- end }}
      containers:
        - name: knowledge-fs
          {{- include "dify.knowledgeFs.containerSettings" (dict "root" . "resources" $settings.resources) | nindent 10 }}
          {{- if $role }}
          command: ["node", "worker.mjs"]
          {{- else }}
          ports:
            - name: http
              containerPort: 8787
          {{- end }}
          env:
            {{- include "dify.knowledgeFs.databaseEnv" . | nindent 12 }}
            - name: NODE_ENV
              value: production
            {{- if $role }}
            - name: KNOWLEDGE_WORKER_ROLE
              value: {{ $role | quote }}
            - name: KNOWLEDGE_WORKER_CONCURRENCY
              value: {{ $settings.concurrency | quote }}
            - name: KNOWLEDGE_WORKER_POSTGRES_CONNECTION_BUDGET
              value: {{ .Values.knowledgeFs.nativeWorkers.connectionBudget | quote }}
            - name: KNOWLEDGE_WORKER_POSTGRES_POOL_MAX
              value: {{ .Values.knowledgeFs.nativeWorkers.poolMax | quote }}
            - name: KNOWLEDGE_WORKER_SHUTDOWN_TIMEOUT_MS
              value: "30000"
            {{- else }}
            - name: PORT
              value: "8787"
            {{- end }}
            - name: DEPLOYMENT_EDITION
              value: ENTERPRISE
            - name: ENTERPRISE_API_URL
              value: "http://{{ include "dify.fullname" . }}-enterprise-svc:8082/inner/api"
            - name: ENTERPRISE_API_SECRET_KEY
              valueFrom:
                secretKeyRef:
                  name: {{ include "dify.fullname" . }}-api-secret
                  key: ENTERPRISE_API_SECRET_KEY
            - name: DIFY_INNER_API_URL
              value: "http://{{ include "dify.fullname" . }}-api-svc:5001"
            - name: DIFY_INNER_API_KEY
              valueFrom:
                secretKeyRef:
                  name: {{ include "dify.fullname" . }}-api-secret
                  key: INNER_API_KEY_FOR_PLUGIN
            - name: UNSTRUCTURED_API_URL
              value: "http://{{ include "dify.fullname" . }}-unstructured-svc:8000"
            - name: KNOWLEDGE_DATABASE_REPOSITORIES
              value: "on"
            - name: KNOWLEDGE_DOCUMENT_COMPILATION_RUNTIME
              value: "on"
            - name: KNOWLEDGE_BACKGROUND_EXECUTION
              value: worker
            - name: KNOWLEDGE_QUEUE_PREFIX
              value: {{ include "dify.knowledgeFs.queuePrefix" . | quote }}
            - name: KNOWLEDGE_QUEUE_REDIS_URL
              valueFrom:
                secretKeyRef:
                  name: {{ .Values.knowledgeFs.queue.existingSecret | default (printf "%s-knowledge-fs-secret" (include "dify.fullname" .)) | quote }}
                  key: KNOWLEDGE_QUEUE_REDIS_URL
            - name: KNOWLEDGE_PRIORITY_DOCUMENT_QUEUE
              value: {{ ternary "on" "off" (gt (int .Values.knowledgeFs.nativeWorkers.roles.priorityDocument.replicas) 0) | quote }}
            - name: KNOWLEDGE_FS_CAPABILITY_V2_ENABLED
              value: "true"
            - name: KNOWLEDGE_INTEGRATED_MODE_ENABLED
              value: "true"
            - name: KNOWLEDGE_LEGACY_ACL_READ_ONLY
              value: "true"
            - name: KNOWLEDGE_DIRECT_UPLOAD_ENABLED
              value: "on"
            - name: DURABLE_DELETION_ENABLED
              value: "on"
            {{- range list "DURABLE_DELETION_HMAC_KEY_BASE64" "KNOWLEDGE_FS_CAPABILITY_V2_PUBLIC_JWKS" }}
            - name: {{ . }}
              valueFrom:
                secretKeyRef:
                  name: {{ include "dify.fullname" $root }}-knowledge-fs-secret
                  key: {{ . }}
            {{- end }}
            {{- if $direct }}
            {{- include "dify.knowledgeFs.vectorEnv" (dict "root" . "config" $config "overrides" $overrides) | nindent 12 }}
            {{- end }}
            {{- with .Values.knowledgeFs.extraEnv }}
            {{- toYaml . | nindent 12 }}
            {{- end }}
          {{- if $role }}
          readinessProbe:
            exec:
              command: ["node", "worker-health.mjs"]
            timeoutSeconds: 5
            periodSeconds: 10
          {{- else }}
          startupProbe:
            tcpSocket: {port: http}
            timeoutSeconds: 5
            failureThreshold: 30
            periodSeconds: 2
          livenessProbe:
            tcpSocket: {port: http}
            timeoutSeconds: 5
            periodSeconds: 10
          readinessProbe:
            httpGet: {path: /ready, port: http}
            timeoutSeconds: 5
            periodSeconds: 5
          {{- end }}
{{- end }}
{{- end }}
