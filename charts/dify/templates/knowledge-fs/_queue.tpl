{{/* Keep queue names stable across upgrades and isolated across releases sharing one Redis DB. */}}
{{- define "dify.knowledgeFs.queuePrefix" -}}
{{- $id := printf "%s/%s" .Release.Namespace .Release.Name -}}
{{- $default := printf "kfs-%s-%s" (.Release.Name | trunc 42) ($id | sha256sum | trunc 16) -}}
{{- $prefix := .Values.knowledgeFs.queue.prefix | default $default -}}
{{- if not (regexMatch "^[a-zA-Z0-9_-]{1,64}$" $prefix) -}}
  {{- fail "knowledgeFs.queue.prefix must contain 1-64 letters, digits, underscores or hyphens" -}}
{{- end -}}
{{- $prefix -}}
{{- end -}}

{{/* Use the same main Redis selection, credentials and TLS settings as Dify. KnowledgeFS
     requires a single URL. Let the External Secrets operator encode remote passwords. */}}
{{- define "dify.knowledgeFs.queueRedisUrl" -}}
{{- $external := .Values.externalRedis.enabled -}}
{{- if not (or $external .Values.redis.enabled) -}}
  {{- fail "KnowledgeFS requires Redis. Enable externalRedis or redis, or set knowledgeFs.queue.existingSecret" -}}
{{- end -}}
{{- $redis := include (ternary "dify.redis.envBlock" "dify.redis.envBlockInternal" $external) . | fromYaml -}}
{{- if or (ne $redis.REDIS_MODE "standalone") (and (not $external) .Values.redis.sentinel.enabled) -}}
  {{- fail "KnowledgeFS cannot use Redis Sentinel directly. Set knowledgeFs.queue.existingSecret to a Secret with a standalone Redis URL" -}}
{{- end -}}
{{- if and (not $external) .Values.redis.tls.enabled .Values.redis.tls.authClients -}}
  {{- fail "KnowledgeFS cannot present a Redis client certificate. Use a compatible endpoint via knowledgeFs.queue.existingSecret" -}}
{{- end -}}
{{- $host := required "KnowledgeFS requires a Redis host" $redis.REDIS_HOST -}}
{{- if contains ":" $host -}}
  {{- $ip := trimSuffix "]" (trimPrefix "[" $host) -}}
  {{- /* Validate before adding credentials. Node's URL error can include its entire input.
        A single :: must stand for at least one of the eight groups. */ -}}
  {{- $invalid := "KnowledgeFS requires a valid IPv6 address without a port" -}}
  {{- $parts := splitList "::" $ip -}}
  {{- $groups := 0 -}}
  {{- range $parts -}}
    {{- if . -}}
      {{- if not (regexMatch "^[0-9a-fA-F]{1,4}(:[0-9a-fA-F]{1,4})*$" .) -}}
        {{- fail $invalid -}}
      {{- end -}}
      {{- $groups = add $groups (len (splitList ":" .)) -}}
    {{- end -}}
  {{- end -}}
  {{- if or (ne (hasPrefix "[" $host) (hasSuffix "]" $host)) (gt (len $parts) 2)
            (and (eq (len $parts) 1) (ne $groups 8)) (and (eq (len $parts) 2) (ge $groups 8)) -}}
    {{- fail $invalid -}}
  {{- end -}}
  {{- $host = printf "[%s]" $ip -}}
{{- else if not (regexMatch "^[a-zA-Z0-9_-]+([.][a-zA-Z0-9_-]+)*[.]?$" $host) -}}
  {{- fail "KnowledgeFS requires a Redis host without URL components" -}}
{{- end -}}
{{- if or (not (regexMatch "^[0-9]+$" $redis.REDIS_PORT)) (lt (int $redis.REDIS_PORT) 1) (gt (int $redis.REDIS_PORT) 65535) -}}
  {{- fail "KnowledgeFS requires a Redis port from 1 to 65535" -}}
{{- end -}}
{{- if not (regexMatch "^[0-9]{1,9}$" $redis.REDIS_DB) -}}
  {{- fail "KnowledgeFS requires a non-negative Redis database number" -}}
{{- end -}}
{{- $scheme := ternary "rediss" "redis" (eq $redis.REDIS_USE_SSL "true") -}}
{{- $user := $redis.REDIS_USERNAME | urlquery | replace "+" "%20" -}}
{{- $password := "" -}}
{{- if or $external .Values.redis.auth.enabled -}}
  {{- if .Values.global.externalSecret.enabled -}}
    {{- $key := ternary "externalRedis.password" "redis.global.redis.password" $external -}}
    {{- $password = printf `{{ index . "%s" | default "" | urlquery | replace "+" "%%20" }}` $key -}}
  {{- else -}}
    {{- $password = ternary .Values.externalRedis.password .Values.redis.global.redis.password $external | toString | urlquery | replace "+" "%20" -}}
  {{- end -}}
{{- end -}}
{{- $auth := "" -}}
{{- if or $user $password -}}
  {{- $auth = printf "%s:%s@" $user $password -}}
{{- end -}}
{{- printf "%s://%s%s:%s/%s" $scheme $auth $host $redis.REDIS_PORT $redis.REDIS_DB -}}
{{- end -}}
