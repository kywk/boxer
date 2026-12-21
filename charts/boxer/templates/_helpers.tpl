{{- define "boxer.selectorLabels" -}}
app.kubernetes.io/name: boxer
app.kubernetes.io/instance: {{ .Release.Name | quote }}
{{- end -}}

{{- define "boxer.pluginRoot" -}}
/opt/boxer/plugins/{{ .Values.installation.pluginVersion }}
{{- end -}}

{{- define "boxer.workerRoot" -}}
/opt/boxer/workers/{{ .Values.installation.workerVersion }}
{{- end -}}

{{- define "boxer.scriptData" -}}
common.sh: |
{{ .Files.Get "files/common.sh" | indent 2 }}
install.sh: |
{{ .Files.Get "files/install.sh" | indent 2 }}
entrypoint.sh: |
{{ .Files.Get "files/entrypoint.sh" | indent 2 }}
site.lua: |
{{ .Files.Get "files/site.lua" | indent 2 }}
start.sh: |
{{ .Files.Get "files/start.sh" | indent 2 }}
{{- end -}}

{{- define "boxer.scriptsName" -}}
{{ .Release.Name }}-scripts-{{ include "boxer.scriptData" . | sha256sum | trunc 12 }}
{{- end -}}

{{- define "boxer.siteName" -}}
{{ .Release.Name }}-site-{{ .Values.config.inline | sha256sum | trunc 12 }}
{{- end -}}

{{- define "boxer.image" -}}
{{- $ref := required "Provide an approved image reference" .reference -}}
{{- if not (has .pullPolicy (list "Never" "IfNotPresent" "Always")) -}}
  {{- fail "image pullPolicy must be Never, IfNotPresent or Always" -}}
{{- end -}}
{{- if not (regexMatch "@sha256:[0-9a-f]{64}$" $ref) -}}
  {{- if or (ne .pullPolicy "Never") (hasSuffix ":latest" $ref) (not (regexMatch ":[^/:@[:space:]]+$" $ref)) -}}
    {{- fail "Pin images by sha256 digest, or use an explicit local candidate tag with pullPolicy Never" -}}
  {{- end -}}
{{- end -}}
{{- $ref -}}
{{- end -}}

{{- define "boxer.validate" -}}
{{- if not (has .Values.installation.mode (list "prebuilt" "init")) -}}
  {{- fail "installation.mode must be prebuilt or init" -}}
{{- end -}}
{{- range $version := list .Values.installation.pluginVersion .Values.installation.workerVersion -}}
  {{- if not (regexMatch "^[A-Za-z0-9][A-Za-z0-9._+-]*$" $version) -}}
    {{- fail "Supply explicit plugin and worker versions" -}}
  {{- end -}}
{{- end -}}
{{- if not (has .Values.config.mode (list "db-less" "external")) -}}
  {{- fail "config.mode must be db-less or external" -}}
{{- end -}}
{{- if eq .Values.config.mode "db-less" -}}
  {{- if and .Values.config.existingConfigMap .Values.config.existingSecret -}}
    {{- fail "Select one declarative configuration source" -}}
  {{- end -}}
  {{- if not (or .Values.config.existingConfigMap .Values.config.existingSecret .Values.config.inline) -}}
    {{- fail "Supply a complete declarative configuration or an existing ConfigMap/Secret" -}}
  {{- end -}}
{{- else if not (has .Values.config.externalRole (list "traditional" "data_plane")) -}}
  {{- fail "config.externalRole must be traditional or data_plane" -}}
{{- end -}}
{{- $reserved := list "BOXER_JQ_WORKER" "KONG_LUA_PACKAGE_PATH" "KONG_PLUGINS" "KONG_NGINX_MAIN_ENV" "KONG_DATABASE" "KONG_ROLE" "KONG_DECLARATIVE_CONFIG" "KONG_DECLARATIVE_CONFIG_STRING" "KONG_PREFIX" "KONG_PROXY_LISTEN" "KONG_STATUS_LISTEN" "KONG_ADMIN_LISTEN" "KONG_ADMIN_GUI_LISTEN" "KONG_ANONYMOUS_REPORTS" -}}
{{- range .Values.kong.env -}}
  {{- if has .name $reserved -}}
    {{- fail (printf "Use the chart settings for %s" .name) -}}
  {{- end -}}
{{- end -}}
{{- end -}}
