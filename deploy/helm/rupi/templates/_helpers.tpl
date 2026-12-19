{{/* Image reference for one service: <registry><prefix>/<service>:<tag>. */}}
{{- define "rupi.image" -}}
{{- $root := index . 0 -}}
{{- $name := index . 1 -}}
{{- $reg := ternary "" (printf "%s/" (trimSuffix "/" $root.Values.image.registry)) (empty $root.Values.image.registry) -}}
{{- printf "%s%s/%s:%s" $reg $root.Values.image.prefix $name (required "image.tag is required: images are tagged with the commit SHA, never latest" $root.Values.image.tag) -}}
{{- end -}}

{{/* gRPC target for a service through its headless Service, balanced client-side. */}}
{{- define "rupi.target" -}}
{{- $root := index . 0 -}}
{{- printf "dns:///%s.%s.svc.cluster.local:%v" (index . 1) $root.Release.Namespace $root.Values.config.grpcPort -}}
{{- end -}}

{{- define "rupi.labels" -}}
app.kubernetes.io/part-of: rupi
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ .Chart.Name }}-{{ .Chart.Version }}
{{- end -}}

{{- define "rupi.secretName" -}}
{{- required "secrets.existingSecret is required: create the Secret first (scripts/kind-secrets.sh)" .Values.secrets.existingSecret -}}
{{- end -}}

{{/* Hardened container settings for every Rupi image. */}}
{{- define "rupi.containerSecurity" -}}
allowPrivilegeEscalation: false
readOnlyRootFilesystem: true
runAsNonRoot: true
capabilities:
  drop: [ALL]
{{- end -}}
