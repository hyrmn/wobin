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
	return tpls, nil
}

// page is the data shape every template render receives.
type page struct {
	Request *http.Request
	Data    any
}
