package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"lets.go/internal/models"
	"lets.go/internal/spotify"
)

func TestLibraryCoverProtectsSharedMedia(t *testing.T) {
	app, _ := newTestApp(t)
	ctx := context.Background()
	if err := app.store.Put(ctx, "cover.jpg", "image/jpeg", []byte("cover")); err != nil {
		t.Fatal(err)
	}
	id, err := app.library.SaveItem(models.LibraryItem{Kind: "book", Title: "Cover retention", Status: "active", Unit: "chapters", CoverURL: "/media/cover.jpg"}, "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.library.Delete(id) })
	clean := func() {
		t.Helper()
		app.contentMu.Lock()
		defer app.contentMu.Unlock()
		if err := app.cleanupUnusedMedia(ctx, map[string]bool{"cover.jpg": true}, time.Time{}, false); err != nil {
			t.Fatal(err)
		}
	}
	clean()
	if exists, _ := app.store.Exists(ctx, "cover.jpg"); !exists {
		t.Fatal("private shelf cover was deleted")
	}
	if err := app.library.Delete(id); err != nil {
		t.Fatal(err)
	}
	clean()
	if exists, _ := app.store.Exists(ctx, "cover.jpg"); exists {
		t.Fatal("unreferenced cover retained")
	}
}

func TestSpotifyCallbackRejectsMissingStateAndRedactsCode(t *testing.T) {
	app, _ := newTestApp(t)
	r := httptest.NewRequest(http.MethodGet, "/admin/spotify/callback?code=secret-code&state=secret-state", nil)
	if uri := safeRequestURI(r); strings.Contains(uri, "secret") || strings.Contains(uri, "code=") {
		t.Fatalf("OAuth query leaked: %s", uri)
	}
	w := httptest.NewRecorder()
	app.sessionManager.LoadAndSave(http.HandlerFunc(app.spotifyCallback)).ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("missing state accepted: %d", w.Code)
	}
	app.spotify = spotify.New(spotify.Config{ClientID: "private-id", ClientSecret: "private-secret", RefreshToken: "private-token"})
	app.spotify.SetSharing(false)
	w = httptest.NewRecorder()
	app.listeningAPI(w, httptest.NewRequest(http.MethodGet, "/api/listening", nil))
	if w.Code != http.StatusNoContent || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("private listening response exposed content")
	}
}

func TestCommonplaceTemplatesAndListening(t *testing.T) {
	cache, err := newTemplateCache()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		page string
		form any
	}{
		{"about.tmpl", nil}, {"now.tmpl", nil}, {"shelf.tmpl", nil}, {"shelf_item.tmpl", nil},
		{"site_pages.tmpl", nil}, {"commonplace.tmpl", nil}, {"library_form.tmpl", libraryForm{}}, {"library_history.tmpl", nil},
	} {
		t.Run(tc.page, func(t *testing.T) {
			var out bytes.Buffer
			if err := cache[tc.page].ExecuteTemplate(&out, "base", templateData{SiteName: "Blog", Form: tc.form}); err != nil {
				t.Fatal(err)
			}
		})
	}
	var out bytes.Buffer
	data := templateData{SpotifyConfigured: true, SpotifyConnected: true, SpotifySharing: true, SiteTimeZone: "Asia/Tehran", Spotify: spotify.View{Track: spotify.Track{Name: "<script>unsafe</script>", Artist: "Artist", URL: "https://open.spotify.com/track/example"}, Updated: time.Now(), Favorites: []spotify.Track{{Name: "Favorite", Artwork: "https://i.scdn.co/image/favorite"}}}}
	if err := cache["now.tmpl"].ExecuteTemplate(&out, "listeningCard", data); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `class="favorite-art" src="https://i.scdn.co/image/favorite"`) {
		t.Fatal("favorite artwork missing")
	}
	if strings.Contains(out.String(), "<script>") || !strings.Contains(out.String(), "spotify-logo.svg") || !strings.Contains(out.String(), "&lt;script&gt;") {
		t.Fatal("listening metadata not escaped or attribution missing")
	}
}
