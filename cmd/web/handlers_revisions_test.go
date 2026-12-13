package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"lets.go/internal/models"
)

var csrfInputRe = regexp.MustCompile(`name="_csrf"\s+value="([^"]+)"`)

// loginAdmin performs the admin login over HTTP and returns the session
// cookie of the authenticated session.
func loginAdmin(t *testing.T, app *application) *http.Cookie {
	t.Helper()
	h := app.routes()

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/admin/login", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("login page status = %d", rr.Code)
	}
	cookies := rr.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("login page set no session cookie")
	}
	m := csrfInputRe.FindStringSubmatch(rr.Body.String())
	if m == nil {
		t.Fatal("login page has no CSRF token")
	}

	form := url.Values{}
	form.Set("password", "test-secret-pass")
	form.Set("_csrf", m[1])

	req := httptest.NewRequest(http.MethodPost, "/admin/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cookies[0])

	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("login POST status = %d, want 303 (body: %.200s)", rr.Code, rr.Body.String())
	}
	all := rr.Result().Cookies()
	if len(all) == 0 {
		t.Fatal("login response set no session cookie")
	}
	return all[len(all)-1]
}

func TestRevisionHistoryAndRestore(t *testing.T) {
	app, _ := newTestApp(t)
	h := app.routes()

	id, err := app.posts.Insert("History Post", "<p>One.</p>", models.StatusDraft, "go", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.posts.Delete(id) })

	// Simulate an explicit save: snapshot, then update.
	if err := app.posts.SnapshotRevision(id); err != nil {
		t.Fatal(err)
	}
	if err := app.posts.Update(id, "History Post v2", "<p>Two.</p>", "go,backend", ""); err != nil {
		t.Fatal(err)
	}

	cookie := loginAdmin(t, app)

	// History list renders with both snapshots.
	req := httptest.NewRequest(http.MethodGet, "/admin/posts/"+strconv.Itoa(id)+"/revisions", nil)
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "Post history") {
		t.Fatalf("history page status = %d", rr.Code)
	}
	m := csrfInputRe.FindStringSubmatch(rr.Body.String())
	if m == nil {
		t.Fatal("history page has no CSRF token")
	}

	// Revision view renders the stored body.
	revs, err := app.posts.Revisions(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(revs) != 2 {
		t.Fatalf("revisions = %d, want 2", len(revs))
	}
	req = httptest.NewRequest(http.MethodGet,
		"/admin/posts/"+strconv.Itoa(id)+"/revisions/"+strconv.FormatInt(revs[0].ID, 10), nil)
	req.AddCookie(cookie)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "<p>One.</p>") {
		t.Fatalf("revision view status = %d", rr.Code)
	}

	// Restore brings the original back; the state being replaced is
	// itself snapshotted, so the restore is undoable.
	form := url.Values{}
	form.Set("_csrf", m[1])
	req = httptest.NewRequest(http.MethodPost,
		"/admin/posts/"+strconv.Itoa(id)+"/revisions/"+strconv.FormatInt(revs[0].ID, 10)+"/restore",
		strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cookie)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("restore status = %d, want 303", rr.Code)
	}

	post, err := app.posts.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if post.Title != "History Post" || post.Body != "<p>One.</p>" || len(post.Tags) != 1 {
		t.Fatalf("post after restore = %+v", post)
	}
	revs, err = app.posts.Revisions(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(revs) != 3 || revs[0].Title != "History Post v2" {
		t.Fatalf("revisions after restore = %+v", revs)
	}

	// Unauthenticated requests to the history routes redirect to login.
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/admin/posts/"+strconv.Itoa(id)+"/revisions", nil))
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("anonymous history status = %d, want 303", rr.Code)
	}
}