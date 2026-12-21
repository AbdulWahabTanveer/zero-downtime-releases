{{- define "beacon.name" -}}beacon{{- end -}}

{{- define "beacon.fullname" -}}
{{- if contains (include "beacon.name" .) .Release.Name -}}{{ .Release.Name | trunc 40 | trimSuffix "-" }}{{- else -}}{{ printf "%s-%s" .Release.Name (include "beacon.name" .) | trunc 40 | trimSuffix "-" }}{{- end -}}
{{- end -}}

{{- define "beacon.tag" -}}{{ .Values.image.tag | default .Chart.AppVersion }}{{- end -}}
{{- define "beacon.version" -}}{{ .Values.release.version | default (include "beacon.tag" .) }}{{- end -}}
{{- define "beacon.image" -}}{{ .Values.image.repository }}:{{ include "beacon.tag" . }}{{- end -}}

{{- define "beacon.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version }}
app.kubernetes.io/part-of: zero-downtime-releases
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{/* Selector labels for one component: app, analysis or traffic. */}}
{{- define "beacon.selector" -}}
app.kubernetes.io/name: {{ include "beacon.name" .root }}
app.kubernetes.io/instance: {{ .root.Release.Name }}
app.kubernetes.io/component: {{ .component }}
{{- end -}}

{{/* Restricted Pod Security Standard, for every pod the chart creates. */}}
{{- define "beacon.podSecurityContext" -}}
runAsNonRoot: true
runAsUser: 65532
runAsGroup: 65532
seccompProfile: { type: RuntimeDefault }
{{- end -}}

{{- define "beacon.securityContext" -}}
allowPrivilegeEscalation: false
readOnlyRootFilesystem: true
runAsNonRoot: true
capabilities: { drop: [ALL] }
seccompProfile: { type: RuntimeDefault }
{{- end -}}

{{/* Service names. Canary: stable + canary. Blue-green: active + preview. */}}
{{- define "beacon.stableService" -}}{{ include "beacon.fullname" . }}-stable{{- end -}}
{{- define "beacon.canaryService" -}}{{ include "beacon.fullname" . }}-canary{{- end -}}
{{- define "beacon.activeService" -}}{{ include "beacon.fullname" . }}-active{{- end -}}
{{- define "beacon.previewService" -}}{{ include "beacon.fullname" . }}-preview{{- end -}}

{{/* PromQL selector for the pods of one ReplicaSet, by the hash Argo Rollouts gives it. */}}
{{- define "beacon.podsOf" -}}
namespace="{{ .Release.Namespace }}", app_kubernetes_io_instance="{{ .Release.Name }}", rollouts_pod_template_hash="{{ "{{" }}args.pod-hash{{ "}}" }}"
{{- end -}}
