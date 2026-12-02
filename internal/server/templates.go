package server

import (
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"os"

	"github.com/gorilla/csrf"

	"wobin/internal/server/web"
)

// pageTemplates maps a page name (e.g. "calendar") to a template set made of
// base.html (the "layout") plus the page's own "content" definition.
type pageTemplates map[string]*template.Template

// loadTemplates parses the embedded templates, or — when WOBIN_DEV_TEMPLATES
// points at a directory — templates from disk so they hot-reload in dev.
func loadTemplates() (pageTemplates, error) {
	var sub fs.FS = web.FS
	if dir := os.Getenv("WOBIN_DEV_TEMPLATES"); dir != "" {
		sub = os.DirFS(dir)
	}
	tfs, err := fs.Sub(sub, "templates")
	if err != nil {
		return nil, fmt.Errorf("templates subtree: %w", err)
	}

	funcs := template.FuncMap{
		"csrfField": csrf.TemplateField,
		"csrfToken": csrf.Token,
	}
	base, err := template.New("").Funcs(funcs).ParseFS(tfs, "base.html")
	if err != nil {
		return nil, fmt.Errorf("parse base.html: %w", err)
	}

	pages := []string{"login", "register", "calendar", "bulk", "settings", "report"}
	tpls := pageTemplates{}
	for _, name := range pages {
		cloned, err := base.Clone()
		if err != nil {
			return nil, err
		}
		if _, err := cloned.ParseFS(tfs, name+".html"); err != nil {
			return nil, fmt.Errorf("parse %s.html: %w", name, err)
		}
		tpls[name] = cloned
	}

	// Wave 2 backend defines fallback partials for the htmx response shapes
	// so the app works end-to-end before the frontend's own versions land.
	// Each fallback is only used when the page template does not define the
	// partial itself; once it does, the template wins and these are inert.
	fallbacks := map[string]map[string]string{
		"bulk": {"bulk-result": fallbackBulkResult},
		"settings": {
			"token-list":   fallbackTokenList,
			"token-reveal": fallbackTokenReveal,
		},
	}
	for name, partials := range fallbacks {
		for pname, src := range partials {
			if tpls[name].Lookup(pname) == nil {
				if _, err := tpls[name].Parse(src); err != nil {
					return nil, fmt.Errorf("fallback partial %s/%s: %w", name, pname, err)
				}
			}
		}
	}
	return tpls, nil
}

const fallbackBulkResult = `
{{define "bulk-result"}}
<div class="bg-white rounded-lg border border-black p-4 text-sm">
  {{if .Data.Errors}}
  <p class="font-semibold text-error">Nothing applied — fix these rows:</p>
  <ul class="mt-1 list-disc pl-5 text-xs">
    {{range .Data.Errors}}<li>{{.}}</li>{{end}}
  </ul>
  {{else}}
  <p class="font-semibold">Applied {{.Data.Applied}} day(s), skipped {{.Data.Skipped}} weekend day(s).</p>
  {{end}}
</div>
{{end}}`

const fallbackTokenList = `
{{define "token-list"}}
<ul class="space-y-2">
  {{range .Data.Tokens}}
  <li class="flex items-center justify-between border border-ink/10 rounded-lg px-3 py-2 text-sm">
    <span>
      {{.Name}}
      <span class="text-xs text-grey">created {{.CreatedAt.Format "2 Jan 2006"}}{{if .LastUsedAt}}, last used {{.LastUsedAt.Format "2 Jan 2006"}}{{end}}</span>
    </span>
    <form hx-post="/settings/tokens/revoke" hx-target="#token-list">
      <input type="hidden" name="id" value="{{.ID}}">
      <button type="submit" class="text-xs underline">Revoke</button>
    </form>
  </li>
  {{else}}
  <li class="text-xs text-grey">No tokens yet.</li>
  {{end}}
</ul>
{{end}}`

const fallbackTokenReveal = `
{{define "token-reveal"}}
<div class="border border-black rounded-lg p-3 text-sm">
  <p class="font-semibold">Token &ldquo;{{.Data.Name}}&rdquo; created:</p>
  <p class="mt-1 break-all font-mono text-xs">{{.Data.Token}}</p>
  <p class="mt-1 text-xs text-grey">Copy it now &mdash; it is shown only once.</p>
</div>
{{end}}`

// page is the data shape every template render receives.
type page struct {
	Request *http.Request
	Data    any
}
