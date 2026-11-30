package main

import (
	"bytes"
	"html"
	"net/url"
	"regexp"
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
		{"posts.tmpl", nil, "The archive"},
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

func TestSearchPaginationPreservesQuery(t *testing.T) {
	cache, err := newTemplateCache()
	if err != nil {
		t.Fatal(err)
	}
	query := "Go & فارسی"
	var out bytes.Buffer
	err = cache["search.tmpl"].ExecuteTemplate(&out, "base", templateData{Query: query, CurrentPage: 1, TotalPages: 2})
	if err != nil {
		t.Fatal(err)
	}
	matches := regexp.MustCompile(`href="(\?q=[^"]+)"`).FindStringSubmatch(out.String())
	if len(matches) != 2 {
		t.Fatalf("missing query pagination: %s", out.String())
	}
	link, err := url.Parse(html.UnescapeString(matches[1]))
	if err != nil || link.Query().Get("q") != query || link.Query().Get("page") != "2" {
		t.Fatalf("pagination=%v err=%v", link, err)
	}
}
