{{/*
Expand the name of the chart.
*/}}
{{- define "cisco-restconf-operator.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
*/}}
{{- define "cisco-restconf-operator.fullname" -}}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- printf "%s" $name | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels
*/}}
{{- define "cisco-restconf-operator.labels" -}}
app.kubernetes.io/name: {{ include "cisco-restconf-operator.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Values.image.tag | default .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
control-plane: controller-manager
{{- end }}

{{/*
Selector labels
*/}}
{{- define "cisco-restconf-operator.selectorLabels" -}}
control-plane: controller-manager
app.kubernetes.io/name: {{ include "cisco-restconf-operator.name" . }}
{{- end }}

{{/*
Namespace
*/}}
{{- define "cisco-restconf-operator.namespace" -}}
{{ .Values.namespace | default "cisco-operator-system" }}
{{- end }}
