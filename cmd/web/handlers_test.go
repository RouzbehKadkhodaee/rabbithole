package main

import (
	"database/sql"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2"
	_ "github.com/go-sql-driver/mysql"
	"github.com/gorilla/schema"
	"golang.org/x/crypto/bcrypt"

	"lets.go/internal/models"
	"lets.go/internal/storage"
	"lets.go/ui"
)

func newTestApp(t *testing.T) (*application, *sql.DB) {
	t.Helper()

	dsn := os.Getenv("BLOG_TEST_DSN")

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Skipf("cannot open db: %v", err)
	}
	if err := db.Ping(); err != nil {
		db.Close()
		t.Skipf("db unreachable: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	tc, err := newTemplateCache()
	if err != nil {
		t.Fatal(err)
	}

	tmpDir := t.TempDir()
	store, err := storage.NewLocalStore(filepath.Join(tmpDir, "media"))
	if err != nil {
		t.Fatal(err)
	}

	sm := scs.New()
	sm.Lifetime = time.Hour

	hash, _ := bcrypt.GenerateFromPassword([]byte("test-secret-pass"), bcrypt.MinCost)

	app := &application{
		logger:            slog.New(slog.NewTextHandler(io.Discard, nil)),
		posts:             &models.PostModel{DB: db},
		admin:             &models.AdminModel{DB: db},
		library:           &models.LibraryModel{DB: db},
		templateCache:     tc,
		formDecoder:       schema.NewDecoder(),
		sessionManager:    sm,
		loginLimiter:      newLoginLimiter(5, time.Minute, time.Minute),
		searchLimiter:     newSearchLimiter(30, time.Minute),
		store:             store,
		mediaSet:          make(map[string]bool),
		siteName:          "Test Blog",
		siteURL:           "https://blog.example.com",
		siteDescription:   "Test description",
		adminPasswordHash: string(hash),
		assetVersion:      assetVersion(ui.Files),
		dataDir:           tmpDir,
		mediaDir:          filepath.Join(tmpDir, "media"),
	}
	app.renders = newRenderCache(app.renderPostHTML)
	app.formDecoder.IgnoreUnknownKeys(true)
	return app, db
}

func TestCSPBuilder(t *testing.T) {
	app := &application{}
	app.mediaPublicURL = "https://cdn.example.com/blog"
	for _, admin := range []bool{false, true} {
		csp := app.buildCSP(admin)
		if strings.Contains(csp, "plausible.io") || strings.Contains(csp, "giscus.app") || strings.Contains(csp, "script-src 'self' https:") {
			t.Fatalf("unexpected third-party script permission: %s", csp)
		}
		if !strings.Contains(csp, "https://cdn.example.com") {
			t.Fatalf("CDN media origin missing: %s", csp)
		}
		if strings.Contains(csp, "style-src-attr 'unsafe-inline'") != admin {
			t.Fatalf("admin style exception wrong: %s", csp)
		}
	}
}

func TestPublicEndpoints(t *testing.T) {
	app, _ := newTestApp(t)
	h := app.routes()

	id, err := app.posts.Insert("Public Test Post", "<p>Body for the public pages.</p>", models.StatusPublished, "go", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.posts.Delete(id) })

	for _, tc := range []struct {
		path   string
		status int
		substr string
	}{
		{"/", http.StatusOK, "welcome-title"},
		{"/posts", http.StatusOK, "Public Test Post"},
		{"/robots.txt", http.StatusOK, "Disallow: /admin"},
		{"/feed.xml", http.StatusOK, "Public Test Post"},
		{"/rss.xml", http.StatusNotFound, "Page not found"},
		{"/sitemap.xml", http.StatusOK, "/post/public-test-post"},
		{"/healthz", http.StatusOK, `"status":"ok"`},
		{"/search?q=Public", http.StatusOK, "<mark>Public</mark> Test Post"},
		{"/favicon.ico", http.StatusNoContent, ""},
		{"/no-such-page-xyz", http.StatusNotFound, "Page not found"},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != tc.status {
			t.Errorf("GET %s status = %d, want %d", tc.path, rr.Code, tc.status)
		}
		if tc.substr != "" && !strings.Contains(rr.Body.String(), tc.substr) {
			t.Errorf("GET %s body missing %q", tc.path, tc.substr)
		}
		if strings.Contains(rr.Body.String(), `href="/feed.xml"`) || strings.Contains(rr.Body.String(), "data-domain=") {
			t.Errorf("GET %s includes removed feed or analytics markup", tc.path)
		}
		if len(rr.Result().Cookies()) > 0 {
			t.Errorf("GET %s set cookies for anonymous visitor!", tc.path)
		}
	}
	r := httptest.NewRequest(http.MethodGet, "/post/public-test-post", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, r)
	if strings.Contains(rr.Body.String(), "Updated <time") {
		t.Fatal("a newly published post shows an update date")
	}
	old := sql.NullTime{Time: time.Now().UTC().Add(-48 * time.Hour), Valid: true}
	if err := app.posts.SetPublishAt(id, old); err != nil {
		t.Fatal(err)
	}
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/post/public-test-post", nil))
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "Updated <time") {
		t.Fatal("a post updated more than a day after publication lacks an update date")
	}
}

func TestBcryptVerifyAndMediaRedirect(t *testing.T) {
	app, _ := newTestApp(t)
	if !app.verifyAdminPassword("test-secret-pass") {
		t.Fatal("verifyAdminPassword rejected valid bcrypt password")
	}
	if app.verifyAdminPassword("wrong-pass") {
		t.Fatal("verifyAdminPassword accepted wrong password")
	}

	app.mediaPublicURL = "https://media.example.com"
	h := app.routes()
	req := httptest.NewRequest(http.MethodGet, "/media/abc123.jpg", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusMovedPermanently || rr.Header().Get("Location") != "https://media.example.com/abc123.jpg" {
		t.Fatalf("media redirect got %d -> %s", rr.Code, rr.Header().Get("Location"))
	}
}

func TestAvatarConditionalRequests(t *testing.T) {
	app := &application{dataDir: t.TempDir()}
	if err := os.WriteFile(app.avatarPath(), []byte{0xff, 0xd8, 0xff, 0xd9}, 0o644); err != nil {
		t.Fatal(err)
	}
	rr := httptest.NewRecorder()
	app.avatar(rr, httptest.NewRequest(http.MethodGet, "/avatar", nil))
	if rr.Code != http.StatusOK || rr.Header().Get("Last-Modified") == "" {
		t.Fatalf("avatar status=%d headers=%v", rr.Code, rr.Header())
	}

	req := httptest.NewRequest(http.MethodGet, "/avatar", nil)
	req.Header.Set("If-Modified-Since", rr.Header().Get("Last-Modified"))
	rr = httptest.NewRecorder()
	app.avatar(rr, req)
	if rr.Code != http.StatusNotModified || rr.Body.Len() != 0 {
		t.Fatalf("unchanged avatar sent again: status=%d bytes=%d", rr.Code, rr.Body.Len())
	}
}

func TestLegacyHomePaginationRedirect(t *testing.T) {
	app := &application{}
	w := httptest.NewRecorder()
	app.home(w, httptest.NewRequest(http.MethodGet, "/?page=2", nil))
	if w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != "/posts?page=2" {
		t.Fatalf("status=%d location=%s", w.Code, w.Header().Get("Location"))
	}
}

func TestSessionEpochAndTimezoneScheduling(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Tehran")
	if err != nil {
		t.Fatal(err)
	}
	sm := scs.New()
	app := &application{location: loc, sessionManager: sm}

	// Parsing a local datetime string converts from SiteTimeZone (UTC+3:30) to UTC.
	parsed, err := app.parsePublishAt("2026-12-03T15:30")
	if err != nil || !parsed.Valid || parsed.Time.UTC().Format("2006-01-02T15:04") != "2026-12-03T12:00" {
		t.Fatalf("parsePublishAt=%v err=%v", parsed, err)
	}
	if formatted := app.formatPublishAtInput(parsed); formatted != "2026-12-03T15:30" {
		t.Fatalf("formatPublishAtInput=%q", formatted)
	}

	// Bumping sessionEpoch invalidates sessions carrying an older epoch.
	var authenticated bool
	var bumped bool
	h := sm.LoadAndSave(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			sm.Put(r.Context(), "isAuthenticated", true)
			sm.Put(r.Context(), "sessionEpoch", app.currentSessionEpoch())
			return
		}
		if r.URL.Path == "/bump" {
			_, _ = app.bumpSessionEpoch()
			bumped = true
			return
		}
		authenticated = app.isAuthenticated(r)
	}))

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/login", nil))
	cookie := rr.Result().Cookies()[0]

	req := httptest.NewRequest(http.MethodGet, "/check", nil)
	req.AddCookie(cookie)
	h.ServeHTTP(httptest.NewRecorder(), req)
	if !authenticated {
		t.Fatal("expected session to be authenticated before epoch bump")
	}

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/bump", nil))
	if !bumped {
		t.Fatal("bump did not execute")
	}

	req2 := httptest.NewRequest(http.MethodGet, "/check", nil)
	req2.AddCookie(cookie)
	h.ServeHTTP(httptest.NewRecorder(), req2)
	if authenticated {
		t.Fatal("expected session to be invalidated after epoch bump")
	}
}
