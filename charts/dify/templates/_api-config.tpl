{{/* Translate the chart's deployment mode to Dify's backend edition enum. */}}
{{- define "dify.deploymentEdition" -}}
{{- if not (has .Values.global.edition (list "SELF_HOSTED" "CLOUD")) -}}
{{- fail "global.edition must be SELF_HOSTED or CLOUD" -}}
{{- end -}}
{{- if .Values.enterprise.enabled -}}
ENTERPRISE
{{- else if eq .Values.global.edition "CLOUD" -}}
CLOUD
{{- else -}}
COMMUNITY
{{- end -}}
{{- end -}}

{{/* Celery imports and cleanup limits must agree across producers and workers. */}}
{{- define "dify.conversationCleanup.config" -}}
ENABLE_CONVERSATION_CLEANUP_TASK: {{ .Values.workerBeat.conversationCleanup.enabled | toString | quote }}
CONVERSATION_CLEANUP_TASK_INTERVAL: {{ .Values.workerBeat.conversationCleanup.intervalMinutes | int64 | quote }}
CONVERSATION_CLEANUP_BATCH_SIZE: {{ .Values.workerBeat.conversationCleanup.batchSize | int64 | quote }}
{{- end -}}

{{/* Runtime settings shared by the API, main worker, and additional workers. */}}
{{- define "dify.api.config" -}}
APP_MAX_EXECUTION_TIME: {{ .Values.api.appMaxExecutionTimeSeconds | int64 | quote }}
WORKFLOW_MAX_EXECUTION_TIME: {{ .Values.api.workflowMaxExecutionTimeSeconds | int64 | quote }}
UPLOAD_SKILL_FILE_SIZE_LIMIT: {{ .Values.api.limits.uploadSkillFileSize | int64 | quote }}
PLUGIN_MAX_FILE_SIZE: {{ .Values.api.limits.pluginFileSize | int64 | quote }}
FILE_SCAN_ENABLED: {{ .Values.api.fileScan.enabled | toString | quote }}
FILE_SCAN_REQUEST_TIMEOUT_SECONDS: {{ .Values.api.fileScan.requestTimeoutSeconds | int64 | quote }}
FILE_SCAN_MAX_ATTEMPTS: {{ .Values.api.fileScan.maxAttempts | int64 | quote }}
FILE_SCAN_CLEAN_VERDICT_TTL_HOURS: {{ .Values.api.fileScan.cleanVerdictTtlHours | int64 | quote }}
{{ include "dify.conversationCleanup.config" . }}
{{- if .Values.knowledgeFs.enabled }}
{{ include "dify.knowledgeFs.clientConfig" . }}
{{- end }}
{{- if ne .Values.evaluation.enabled nil }}
ENABLE_EVALUATION: {{ .Values.evaluation.enabled | toString | quote }}
{{- end }}
{{- if .Values.agentBackend.enabled }}
AGENT_BACKEND_BASE_URL: "http://{{ include "dify.fullname" . }}-agent-backend-svc:5050"
AGENT_BACKEND_HOME_SNAPSHOT_TIMEOUT_SECONDS: {{ .Values.api.agentBackend.homeSnapshotTimeoutSeconds | toString | quote }}
AGENT_BACKEND_BINDING_FILE_DOWNLOAD_TIMEOUT_SECONDS: {{ .Values.api.agentBackend.bindingFileDownloadTimeoutSeconds | toString | quote }}
{{- end }}
{{- end -}}
