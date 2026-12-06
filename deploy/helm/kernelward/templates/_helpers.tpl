{{- define "kernelward.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "kernelward.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- $name := default .Chart.Name .Values.nameOverride -}}
{{- if contains $name .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "kernelward.selectorLabels" -}}
app.kubernetes.io/name: {{ include "kernelward.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}

{{- define "kernelward.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{ include "kernelward.selectorLabels" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{/* Image reference: digest wins over tag; tag defaults to v<appVersion>. */}}
{{- define "kernelward.image" -}}
{{- $i := .Values.image -}}
{{- if $i.digest -}}
{{- printf "%s/%s@%s" $i.registry $i.repository $i.digest -}}
{{- else -}}
{{- printf "%s/%s:%s" $i.registry $i.repository (default (printf "v%s" .Chart.AppVersion) $i.tag) -}}
{{- end -}}
{{- end -}}

{{/* Headless discovery Service name, also used to build the default dns:/// target. */}}
{{- define "kernelward.discoveryName" -}}
{{- printf "%s-tetragon" (include "kernelward.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/* tetragon.targets, or the discovery Service DNS name when targets is empty. */}}
{{- define "kernelward.targets" -}}
{{- if .Values.tetragon.targets -}}
{{- toJson .Values.tetragon.targets -}}
{{- else -}}
{{- list (printf "dns:///%s.%s.svc.cluster.local:%d" (include "kernelward.discoveryName" .) .Values.tetragon.discovery.namespace (int .Values.tetragon.grpcPort)) | toJson -}}
{{- end -}}
{{- end -}}
