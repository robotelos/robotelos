{{- define "robotelos.labels" -}}
app.kubernetes.io/part-of: robotelos
app.kubernetes.io/managed-by: {{ .Release.Service }}
robotelos.io/plane: control
{{- end -}}

{{- define "robotelos.dburl" -}}
{{- /* args: user, password */ -}}
postgres://{{ .user }}:{{ .password }}@robotelos-postgres:5432/robotelos?sslmode=disable
{{- end -}}

{{- define "robotelos.dbsecret" -}}
{{- if .Values.database.existingSecret -}}{{ .Values.database.existingSecret }}{{- else -}}robotelos-database{{- end -}}
{{- end -}}

{{- define "robotelos.issuer" -}}
{{- if .Values.oidc.issuer -}}{{ .Values.oidc.issuer }}{{- else -}}http://{{ .Values.keycloak.host }}:{{ .Values.keycloak.port }}/realms/robotelos{{- end -}}
{{- end -}}
{{/* CPU, allocs and heap, goroutine, mutex and block profiles: the kinds pyroscope.scrape collects by default. The
     interval is set here, not left to the default: the state panels of the profiles dashboard step in 15 s.
     Arguments: service (the service_name), url, error (what to say without a url). */}}
{{- define "robotelos.alloyConfig" -}}
pyroscope.scrape "{{ .service | replace "-" "_" }}" {
  targets = [{
    "__address__" = "127.0.0.1:6060",
    "service_name" = "{{ .service }}",
  }]
  forward_to = [pyroscope.write.dev.receiver]
  scrape_interval = "15s"
}

pyroscope.write "dev" {
  endpoint {
    url = {{ required .error .url | quote }}
  }
}
{{- end -}}
