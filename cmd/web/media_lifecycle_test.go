package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"lets.go/internal/models"
	"lets.go/internal/storage"
)

func adminRequest(app *application, handler http.HandlerFunc, id int, values url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/admin/test", strings.NewReader(values.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetPathValue("id", strconv.Itoa(id))
	w := httptest.NewRecorder()
	app.sessionManager.LoadAndSave(handler).ServeHTTP(w, r)
	return w
}

func TestDraftMediaPublishAndSharedDeletion(t *testing.T) {
	app, _ := newTestApp(t)
	ctx := context.Background()
	remote, _ := storage.NewLocalStore(t.TempDir())
	stageDir := t.TempDir()
	staged, err := storage.NewStagedStore(stageDir, remote)
	if err != nil {
		t.Fatal(err)
	}
	app.store = staged
	app.mediaPublicURL = "https://cdn.example.com/files"
	keys := []string{"shared.jpg", "shared-480.jpg", "shared.webp", "shared-480.webp"}
	for _, key := range keys {
		if err := staged.Put(ctx, key, "image/jpeg", []byte("file")); err != nil {
			t.Fatal(err)
		}
		app.markMediaPresent(key)
	}
	body := `<figure class="media"><img src="/media/shared.jpg" width="1000" height="500"></figure>`
	id1, err := app.posts.Insert("Draft one", body, models.StatusDraft, "", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.posts.Delete(id1) })
	id2, err := app.posts.Insert("Draft two", body, models.StatusDraft, "", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.posts.Delete(id2) })
	for _, key := range keys {
		if exists, _ := remote.Exists(ctx, key); exists {
			t.Fatal("draft reached remote")
		}
	}
	if rendered := app.renderPostHTML(body); strings.Contains(rendered, app.mediaPublicURL) {
		t.Fatal("draft preview points to R2")
	}
	request := httptest.NewRequest(http.MethodGet, "/media/shared.jpg", nil)
	request.SetPathValue("name", "shared.jpg")
	w := httptest.NewRecorder()
	app.mediaServe(w, request)
	if w.Code != http.StatusOK || w.Body.String() != "file" {
		t.Fatalf("local preview: %d %s", w.Code, w.Body.String())
	}

	// Publish through the same handler used by dashboard actions.
	w = adminRequest(app, app.postSetStatus, id2, url.Values{"action": {"publish"}})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("publish failed: %d %s", w.Code, w.Body.String())
	}
	for _, key := range keys {
		if staged.IsStaged(key) {
			t.Fatal("published file still staged")
		}
		if exists, _ := remote.Exists(ctx, key); !exists {
			t.Fatal("published variant missing")
		}
	}
	if !strings.Contains(app.renderPostHTML(body), app.mediaPublicURL+"/shared.jpg") {
		t.Fatal("published media doesn't use CDN")
	}

	// A CDN reference in another saved post must also protect the files.
	if err := app.posts.Update(id2, "Published", strings.ReplaceAll(body, "/media/", app.mediaPublicURL+"/"), "", ""); err != nil {
		t.Fatal(err)
	}
	w = adminRequest(app, app.postDelete, id1, url.Values{})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("delete failed: %d", w.Code)
	}
	for _, key := range keys {
		if exists, _ := remote.Exists(ctx, key); !exists {
			t.Fatal("shared image was deleted")
		}
	}
	w = adminRequest(app, app.postDelete, id2, url.Values{})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("delete failed: %d", w.Code)
	}
	for _, key := range keys {
		if exists, _ := staged.Exists(ctx, key); exists {
			t.Fatal("last post deletion retained media")
		}
	}
}

func TestMediaCleanupProtectsSavedDraftsAndRecentUploads(t *testing.T) {
	app, _ := newTestApp(t)
	ctx := context.Background()
	remote, _ := storage.NewLocalStore(t.TempDir())
	stageDir := t.TempDir()
	app.store, _ = storage.NewStagedStore(stageDir, remote)
	old := time.Now().Add(-48 * time.Hour)
	for _, key := range []string{"abandoned.jpg", "saved.jpg", "recent.jpg"} {
		if err := app.store.Put(ctx, key, "image/jpeg", []byte(key)); err != nil {
			t.Fatal(err)
		}
		if key != "recent.jpg" {
			if err := os.Chtimes(filepath.Join(stageDir, key), old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	id, err := app.posts.Insert("Keep draft", `<img src="/media/saved.jpg">`, models.StatusDraft, "", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.posts.Delete(id) })
	app.contentMu.Lock()
	err = app.cleanupUnusedMedia(ctx, nil, time.Now().Add(-24*time.Hour), false)
	app.contentMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]bool{"abandoned.jpg": false, "saved.jpg": true, "recent.jpg": true} {
		if exists, _ := app.store.Exists(ctx, key); exists != want {
			t.Fatalf("%s exists=%v want=%v", key, exists, want)
		}
	}
	// Permanently deleting a draft frees its local upload immediately.
	w := adminRequest(app, app.postDelete, id, url.Values{})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("delete status=%d", w.Code)
	}
	if exists, _ := app.store.Exists(ctx, "saved.jpg"); exists {
		t.Fatal("deleted draft retained local media")
	}
}

func TestMediaReferencesUseExactNames(t *testing.T) {
	app := &application{mediaPublicURL: "https://cdn.example.com/assets"}
	refs := app.mediaReferences(`<img src="/media/abcdef.jpg"><img src="https://cdn.example.com/assets/other-480.webp">`)
	if !refs["abcdef.jpg"] || !refs["other-480.webp"] || refs["abc.jpg"] {
		t.Fatalf("wrong references: %v", refs)
	}
}
