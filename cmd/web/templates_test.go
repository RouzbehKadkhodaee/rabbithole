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
		{"login_totp.tmpl", adminLoginForm{}, "one-time-code"},
		{"dashboard.tmpl", nil, "Scheduled"},
		{"media.tmpl", nil, "Media Library"},
		{"post_form.tmpl", postForm{}, "editor"},
		{"revisions.tmpl", nil, "Post history"},
		{"revision_view.tmpl", nil, "Restore this version"},
		{"security.tmpl", securityPasswordForm{}, "Sign out other sessions"},
		{"error.tmpl", nil, "Nothing here"},
		{"home.tmpl", nil, "Test Blog"},
	} {
		t.Run(tc.page, func(t *testing.T) {
			var buf bytes.Buffer
			data := templateData{SiteName: "Test Blog", Form: tc.form, ErrorTitle: "Nothing here", FlashError: "Alert msg"}
			if err := cache[tc.page].ExecuteTemplate(&buf, "base", data); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(buf.String(), tc.want) {
				t.Fatalf("page missing %q", tc.want)
			}
			if !strings.Contains(buf.String(), `class="flash flash-error"`) {
				t.Fatalf("page missing flash-error rendering")
			}
			if tc.page == "home.tmpl" && strings.Contains(buf.String(), "Nothing here") {
				t.Fatal("page definitions leaked into home template")
			}
		})
	}
}

func TestSummarizeUserAgent(t *testing.T) {
	if got := summarizeUserAgent("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"); got != "Chrome · macOS" {
		t.Fatalf("got %q", got)
	}
	if got := summarizeUserAgent("Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1"); got != "Safari · iOS" {
		t.Fatalf("got %q", got)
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
