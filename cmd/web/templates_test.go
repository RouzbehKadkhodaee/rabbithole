package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestEmbeddedTemplates(t *testing.T) {
	// Package tests run in cmd/web, away from the source template directory.
	// Loading must use the embedded files and keep page definitions isolated.
	cache, err := newTemplateCache()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		page string
		form any
		want string
	}{
		{"home.tmpl", nil, "Test Blog"},
		{"login.tmpl", adminLoginForm{}, "password"},
		{"post_form.tmpl", postForm{}, "editor"},
		{"security.tmpl", securityPasswordForm{}, "password"},
		{"error.tmpl", nil, "Nothing here"},
		{"home.tmpl", nil, "Test Blog"},
	} {
		t.Run(tc.page, func(t *testing.T) {
			var buf bytes.Buffer
			data := templateData{SiteName: "Test Blog", Form: tc.form, ErrorTitle: "Nothing here"}
			if err := cache[tc.page].ExecuteTemplate(&buf, "base", data); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(buf.String(), tc.want) {
				t.Fatalf("page missing %q", tc.want)
			}
			if tc.page == "home.tmpl" && strings.Contains(buf.String(), "Nothing here") {
				t.Fatal("page definitions leaked into home template")
			}
		})
	}
}
