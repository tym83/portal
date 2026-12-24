{{/* The name of a face's objects; called with (list $ face). */}}
{{- define "portal.name" -}}
{{- $root := index . 0 -}}
{{- printf "%s-%s" $root.Release.Name (index . 1) | trunc 50 | trimSuffix "-" -}}
{{- end }}

{{- define "portal.selector" -}}
app.kubernetes.io/name: portal
app.kubernetes.io/instance: {{ (index . 0).Release.Name }}
app.kubernetes.io/component: {{ index . 1 }}
{{- end }}

{{- define "portal.labels" -}}
{{ include "portal.selector" . }}
app.kubernetes.io/managed-by: {{ (index . 0).Release.Service }}
app.kubernetes.io/version: {{ (index . 0).Chart.AppVersion | quote }}
{{- end }}

{{/* The Secret with a face's internal certificate. */}}
{{- define "portal.tlsSecret" -}}
{{- $root := index . 0 -}}
{{- $face := index . 1 -}}
{{- if $root.Values.internalTLS.certManager -}}
{{ include "portal.name" . }}-internal-tls
{{- else -}}
{{ required (printf "internalTLS.existingSecrets.%s is required without cert-manager" $face) (index $root.Values.internalTLS.existingSecrets $face) }}
{{- end -}}
{{- end }}
