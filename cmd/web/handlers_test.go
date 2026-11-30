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
	base := app.buildCSP(false)
	if strings.Contains(base, "giscus.app") || strings.Contains(base, "plausible.io") || strings.Contains(base, "unsafe-inline") {
		t.Fatalf("unexpected directives in default public CSP: %s", base)
	}

	app.plausibleDomain = "blog.example.com"
	app.plausibleSrc = "https://plausible.io/js/script.js"
	app.mediaPublicURL = "https://cdn.example.com/blog"

	pub := app.buildCSP(false)
	for _, want := range []string{"https://plausible.io", "https://cdn.example.com"} {
		if !strings.Contains(pub, want) {
			t.Errorf("public CSP missing %s: %s", want, pub)
		}
	}

	adm := app.buildCSP(true)
	if strings.Contains(adm, "plausible.io") || !strings.Contains(adm, "style-src-attr 'unsafe-inline'") {
		t.Errorf("admin CSP wrong: %s", adm)
	}
}

func TestPublicEndpointsAndFeeds(t *testing.T) {
	app, _ := newTestApp(t)
	h := app.routes()

	id, err := app.posts.Insert("RSS Test Post", "<p>Body for RSS and sitemap.</p>", models.StatusPublished, "go", "")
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
		{"/posts", http.StatusOK, "RSS Test Post"},
		{"/robots.txt", http.StatusOK, "Disallow: /admin"},
		{"/feed.xml", http.StatusOK, "<rss version=\"2.0\""},
		{"/sitemap.xml", http.StatusOK, "/post/rss-test-post"},
		{"/search?q=RSS", http.StatusOK, "RSS Test Post"},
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
		if len(rr.Result().Cookies()) > 0 {
			t.Errorf("GET %s set cookies for anonymous visitor!", tc.path)
		}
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
