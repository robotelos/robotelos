{{- /*
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
*/ -}}
# {{ .Title }}

{{ with .Description }}{{ . }}

{{ end }}{{ .Content | transform.HTMLToMarkdown }}
