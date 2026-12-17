{{/* The one place an owned image is named: registry/repository:tag, or registry/repository@digest.
     Precedence: component digest, component tag, image.tag, the chart's appVersion ("+" becomes "-": an image tag
     cannot hold it). Arguments: root (the chart's root context), c (one component of .Values.image). */}}
{{- define "robotelos.image" -}}
{{- $repo := printf "%s/%s" .root.Values.image.registry (required "image component needs a repository" .c.repository) -}}
{{- if .c.digest -}}
{{- printf "%s@%s" $repo .c.digest -}}
{{- else -}}
{{- printf "%s:%s" $repo (.c.tag | default .root.Values.image.tag | default .root.Chart.AppVersion | replace "+" "-") -}}
{{- end -}}
{{- end -}}
{{/* imagePullSecrets of a pod spec; nothing when none are set. */}}
{{- define "robotelos.pullSecrets" -}}
{{- with .Values.imagePullSecrets -}}
imagePullSecrets:
{{- range . }}
  - name: {{ . | quote }}
{{- end }}
{{- end }}
{{- end -}}
{{- define "robotelos.labels" -}}
app.kubernetes.io/part-of: robotelos
app.kubernetes.io/managed-by: {{ .Release.Service }}
robotelos.io/plane: data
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
{{/* Fails on an egress rule of engine.mcp.networkPolicy that opens more than it names: Kubernetes reads a rule without to
     as every destination, without ports or a port entry without port as every port, an empty peer or a peer of empty
     selectors as every pod, and a wide ipBlock as most of the internet. Only known forms pass (an allow list): a to entry
     is an ipBlock alone, or a namespaceSelector and/or podSelector of which each present one restricts by itself
     (non-empty matchLabels, or a matchExpressions entry with operator In and values). A cidr is a plain IPv4 range of /8
     to /32, or an IPv6 range of /16 to /128 that is global unicast (2xxx, 3xxx; not 6to4 2002 or Teredo 2001:0) or unique
     local (fcxx, fdxx), written with four hex digits in the first group and without an embedded IPv4 address. Mapped,
     NAT64, 6to4, Teredo, link-local and unspecified ranges are refused: they reach other addresses than they show.
     Arguments: kind (the value's name), rule. */}}
{{- define "robotelos.closedEgressRule" -}}
{{- $what := printf "engine.mcp.networkPolicy.%s has an open rule" .kind -}}
{{- $r := .rule -}}
{{- if not (kindIs "map" $r) }}{{ fail (printf "%s: a rule must be a map with to and ports" $what) }}{{ end -}}
{{- if not $r.to }}{{ fail (printf "%s: it has no to, which allows every destination" $what) }}{{ end -}}
{{- if not $r.ports }}{{ fail (printf "%s: it has no ports, which allows every port" $what) }}{{ end -}}
{{- range $r.ports -}}
{{- if or (not (kindIs "map" .)) (empty (get . "port")) }}{{ fail (printf "%s: a ports entry has no port, which allows every port" $what) }}{{ end -}}
{{- if hasKey . "endPort" }}{{ fail (printf "%s: a ports entry has endPort; list each port" $what) }}{{ end -}}
{{- end -}}
{{- range $r.to -}}
{{- if not (kindIs "map" .) }}{{ fail (printf "%s: a to entry is not a map" $what) }}{{ end -}}
{{- $peer := . -}}
{{- if eq (len (keys $peer)) 0 }}{{ fail (printf "%s: a to entry is empty, which allows every pod" $what) }}{{ end -}}
{{- range $k := keys $peer -}}
{{- if not (has $k (list "ipBlock" "namespaceSelector" "podSelector")) }}{{ fail (printf "%s: a to entry has the unknown key %s; use ipBlock, namespaceSelector or podSelector" $what $k) }}{{ end -}}
{{- end -}}
{{- if hasKey $peer "ipBlock" -}}
{{- if ne (len (keys $peer)) 1 }}{{ fail (printf "%s: an ipBlock must stand alone in its to entry" $what) }}{{ end -}}
{{- $block := get $peer "ipBlock" -}}
{{- if not (kindIs "map" $block) }}{{ fail (printf "%s: an ipBlock needs a cidr with a prefix length" $what) }}{{ end -}}
{{- $raw := get $block "cidr" -}}
{{- if not (kindIs "string" $raw) }}{{ fail (printf "%s: an ipBlock needs a cidr with a prefix length" $what) }}{{ end -}}
{{- $parts := splitList "/" $raw -}}
{{- if ne (len $parts) 2 }}{{ fail (printf "%s: an ipBlock needs a cidr with a prefix length" $what) }}{{ end -}}
{{- $addr := index $parts 0 }}{{ $bits := index $parts 1 -}}
{{- $v4 := and (regexMatch "^((25[0-5]|2[0-4][0-9]|1[0-9][0-9]|[1-9]?[0-9])\\.){3}(25[0-5]|2[0-4][0-9]|1[0-9][0-9]|[1-9]?[0-9])$" $addr) (regexMatch "^([89]|[12][0-9]|3[0-2])$" $bits) -}}
{{- $v6 := and (regexMatch "^[0-9a-fA-F:]+$" $addr) (regexMatch "^([23][0-9a-fA-F]{3}|[fF][cCdD][0-9a-fA-F]{2}):" $addr) (not (regexMatch "^2002:" $addr)) (not (regexMatch "^2001:(0{1,4})?:" $addr)) (regexMatch "^(1[6-9]|[2-9][0-9]|1[01][0-9]|12[0-8])$" $bits) -}}
{{- if not (or $v4 $v6) }}{{ fail (printf "%s: the ipBlock %s is not a plain IPv4 range of /8 to /32 or a global unicast or unique local IPv6 range of /16 to /128; list several narrower ranges, and no mapped, NAT64, 6to4, Teredo or link-local range" $what $raw) }}{{ end -}}
{{- else -}}
{{- range $k := list "namespaceSelector" "podSelector" -}}
{{- if hasKey $peer $k -}}
{{- $sel := get $peer $k -}}
{{- $named := false -}}
{{- if kindIs "map" $sel -}}
{{- $labels := get $sel "matchLabels" -}}
{{- if and (kindIs "map" $labels) (gt (len $labels) 0) }}{{ $named = true }}{{ end -}}
{{- $exprs := get $sel "matchExpressions" -}}
{{- if kindIs "slice" $exprs -}}
{{- range $e := $exprs -}}
{{- if kindIs "map" $e -}}
{{- $vals := get $e "values" -}}
{{- if and (eq (toString (get $e "operator")) "In") (kindIs "slice" $vals) (gt (len $vals) 0) }}{{ $named = true }}{{ end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- if not $named }}{{ fail (printf "%s: the %s of a to entry does not restrict by itself (it needs matchLabels, or matchExpressions with operator In and values), which allows every pod" $what $k) }}{{ end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
