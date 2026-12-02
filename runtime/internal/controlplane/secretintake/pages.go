// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package secretintake

import (
	"encoding/json"
	"html/template"
	"net/http"
)

func noStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
}

// pageHeaders are those of a page that holds a token in its address and receives a secret: nothing is kept, nothing
// is sent on to another site, nothing is loaded from elsewhere, and the page cannot be framed.
func pageHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	h.Set("Content-Type", "text/html; charset=utf-8")
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func render(w http.ResponseWriter, status int, t *template.Template, data any) {
	w.WriteHeader(status)
	_ = t.Execute(w, data)
}

const layout = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex"><title>Robotelos credential</title>
<style>
body{font:16px/1.5 system-ui,sans-serif;max-width:34rem;margin:3rem auto;padding:0 1rem;color:#1b1b1f;background:#fff}
@media (prefers-color-scheme:dark){body{color:#e8e8ec;background:#16161a}textarea{background:#202026;color:inherit}}
code{word-break:break-all}textarea{width:100%;box-sizing:border-box;font:inherit;padding:.5rem}
button{font:inherit;padding:.5rem 1rem;margin-top:.75rem}
</style></head><body>
{{block "body" .}}{{end}}
</body></html>`

func page(body string) *template.Template {
	return template.Must(template.Must(template.New("layout").Parse(layout)).Parse(`{{define "body"}}` + body + `{{end}}`))
}

var (
	formPage = page(`<h1>Set a credential</h1>
<p>You are setting the credential <code>{{.Ref}}</code>. Type or paste the value below. This link works once and expires soon.
The value is stored in the platform's secret store; it is not shown again and never appears in a log.</p>
{{if .Scope}}<p><strong>{{.Scope}}.</strong></p>{{end}}
<form method="post" action="{{.Action}}" autocomplete="off">
<label for="credential">Credential</label>
<textarea id="credential" name="credential" rows="5" required maxlength="16384" spellcheck="false" autocomplete="off" autocapitalize="off"
  style="-webkit-text-security:disc"></textarea>
<button type="submit">Save credential</button>
</form>`)
	donePage  = page(`<h1>Credential saved</h1><p>The credential <code>{{.Ref}}</code> was stored. You can close this page.</p>`)
	gonePage  = page(`<h1>This link cannot be used</h1><p>It has expired or was already used. Ask for a new one.</p>`)
	errorPage = page(`<h1>The credential was not saved</h1><p>{{.Message}}</p><p>If the link is still valid, go back and try again.</p>`)
)
