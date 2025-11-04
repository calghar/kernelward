{{/*
Expand the name of the chart.
*/}}
{{- define "tetragon-mcp.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
We truncate at 63 chars because some Kubernetes name fields are limited to this (by the DNS naming spec).
If release name contains chart name it will be used as a full name.
*/}}
{{- define "tetragon-mcp.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{/*
Create chart name and version as used by the chart label.
*/}}
{{- define "tetragon-mcp.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels
*/}}
{{- define "tetragon-mcp.labels" -}}
helm.sh/chart: {{ include "tetragon-mcp.chart" . }}
{{ include "tetragon-mcp.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*
Selector labels
*/}}
{{- define "tetragon-mcp.selectorLabels" -}}
app.kubernetes.io/name: {{ include "tetragon-mcp.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
Create the name of the service account to use
*/}}
{{- define "tetragon-mcp.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "tetragon-mcp.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
Create the image name
*/}}
{{- define "tetragon-mcp.image" -}}
{{- $tag := .Values.image.tag | default .Chart.AppVersion -}}
{{- printf "%s:%s" .Values.image.repository $tag }}
{{- end }}

{{/*
Create the config file name
*/}}
{{- define "tetragon-mcp.configName" -}}
{{- printf "%s-config" (include "tetragon-mcp.fullname" .) }}
{{- end }}

{{/*
Generate certificates for TLS if needed
*/}}
{{- define "tetragon-mcp.gen-certs" -}}
{{- $ca := genCA "tetragon-mcp-ca" 365 }}
{{- $cert := genSignedCert (include "tetragon-mcp.fullname" .) nil (list (printf "%s.%s.svc.cluster.local" (include "tetragon-mcp.fullname" .) .Release.Namespace) (printf "%s.%s" (include "tetragon-mcp.fullname" .) .Release.Namespace)) 365 $ca }}
tls.crt: {{ $cert.Cert | b64enc }}
tls.key: {{ $cert.Key | b64enc }}
ca.crt: {{ $ca.Cert | b64enc }}
{{- end }}