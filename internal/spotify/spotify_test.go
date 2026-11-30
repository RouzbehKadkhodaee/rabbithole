package spotify

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const trackJSON = `{"name":"A song","artists":[{"name":"An artist"}],"external_urls":{"spotify":"https://open.spotify.com/track/example"},"album":{"images":[{"url":"https://i.scdn.co/image/example"}]}}`

func fixtureClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	c := New(Config{ClientID: "test-client", ClientSecret: "test-secret", RefreshToken: "seed-token", RedirectURI: "https://example.test/admin/spotify/callback"})
	c.apiURL = server.URL + "/v1"
	c.tokenURL = server.URL + "/token"
	c.http = server.Client()
	return c
}
func TestRefreshCachesListeningAndRotatedTokens(t *testing.T) {
	var tokenCalls, topCalls atomic.Int32
	c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			tokenCalls.Add(1)
			user, password, ok := r.BasicAuth()
			if !ok || user != "test-client" || password != "test-secret" {
				t.Error("missing server-side credentials")
			}
			fmt.Fprint(w, `{"access_token":"access","refresh_token":"rotated","expires_in":3600}`)
		case "/v1/me/player/currently-playing":
			if r.Header.Get("Authorization") != "Bearer access" {
				t.Error("missing access token")
			}
			fmt.Fprintf(w, `{"is_playing":true,"currently_playing_type":"track","item":%s}`, trackJSON)
		case "/v1/me/top/tracks":
			topCalls.Add(1)
			if r.URL.Query().Get("time_range") != "short_term" {
				t.Error("wrong favorites window")
			}
			fmt.Fprintf(w, `{"items":[%s]}`, trackJSON)
		default:
			http.NotFound(w, r)
		}
	})
	var persisted string
	c.PersistRefresh = func(token string) error { persisted = token; return nil }
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	view := c.Snapshot()
	if !view.Playing || view.Track.Name != "A song" || len(view.Favorites) != 1 || persisted != "rotated" {
		t.Fatalf("view=%+v persisted=%q", view, persisted)
	}
	view.Favorites[0].Name = "mutated"
	if c.Snapshot().Favorites[0].Name != "A song" {
		t.Fatal("snapshot aliases internal state")
	}
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if tokenCalls.Load() != 1 || topCalls.Load() != 1 {
		t.Fatal("tokens/favorites refreshed unnecessarily")
	}
	c.SetSharing(false)
	if got := c.Snapshot(); got.Track.Name != "" || len(got.Favorites) > 0 {
		t.Fatal("private listening leaked")
	}
}
func TestRecentlyPlayedFallback(t *testing.T) {
	c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			fmt.Fprint(w, `{"access_token":"access","expires_in":3600}`)
		case "/v1/me/player/currently-playing":
			w.WriteHeader(http.StatusNoContent)
		case "/v1/me/player/recently-played":
			fmt.Fprintf(w, `{"items":[{"track":%s,"played_at":"2026-11-30T09:00:00Z"}]}`, trackJSON)
		case "/v1/me/top/tracks":
			fmt.Fprint(w, `{"items":[]}`)
		}
	})
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	view := c.Snapshot()
	if view.Playing || view.Track.Name != "A song" || view.PlayedAt.IsZero() {
		t.Fatalf("recent=%+v", view)
	}
	c.mu.Lock()
	c.view.Updated = time.Now().Add(-3 * time.Minute)
	c.view.Playing = true
	c.mu.Unlock()
	if c.Snapshot().Playing {
		t.Fatal("stale track presented as live")
	}
	c.mu.Lock()
	c.view.Updated = time.Now().Add(-11 * time.Minute)
	c.mu.Unlock()
	if c.Snapshot().Track.Name != "" {
		t.Fatal("outdated track retained")
	}
}
func TestRateLimitBackoff(t *testing.T) {
	var calls atomic.Int32
	c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			fmt.Fprint(w, `{"access_token":"access","expires_in":3600}`)
			return
		}
		calls.Add(1)
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	if err := c.Refresh(context.Background()); err == nil {
		t.Fatal("expected rate limit")
	}
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatal("ignored Retry-After")
	}
}
func TestExpiredRefreshRequiresReconnectWithoutRetry(t *testing.T) {
	var calls atomic.Int32
	c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":"invalid_grant","error_description":"never expose secret details"}`)
	})
	deleted := false
	c.PersistRefresh = func(token string) error { deleted = token == ""; return nil }
	err := c.Refresh(context.Background())
	if !errors.Is(err, ErrReconnect) || !deleted || c.Connected() {
		t.Fatalf("err=%v deleted=%v connected=%v", err, deleted, c.Connected())
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatal("provider response leaked")
	}
	_ = c.Refresh(context.Background())
	if calls.Load() != 1 {
		t.Fatal("retried expired refresh token")
	}
}
func TestAuthorizationAndCodeExchange(t *testing.T) {
	c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		if r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("code") != "one-use-code" {
			t.Error("wrong code exchange")
		}
		fmt.Fprint(w, `{"access_token":"access","refresh_token":"refresh","expires_in":3600}`)
	})
	address, err := c.AuthorizationURL("one-use-state")
	if err != nil || !strings.Contains(address, "one-use-state") || strings.Contains(address, "test-secret") {
		t.Fatalf("authorization=%s err=%v", address, err)
	}
	if err := c.Connect(context.Background(), "one-use-code"); err != nil {
		t.Fatal(err)
	}
	if !c.Connected() {
		t.Fatal("not connected")
	}
	for _, redirect := range []string{"http://localhost:4100/callback", "http://example.com/callback", "javascript:alert(1)"} {
		c.cfg.RedirectURI = redirect
		if _, err := c.AuthorizationURL("state"); err == nil {
			t.Fatalf("accepted %s", redirect)
		}
	}
	c.cfg.RedirectURI = "http://127.0.0.1:4100/admin/spotify/callback"
	if _, err := c.AuthorizationURL("state"); err != nil {
		t.Fatal(err)
	}
}
func TestConcurrentSnapshotsAndRefresh(t *testing.T) {
	c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			fmt.Fprint(w, `{"access_token":"access","expires_in":3600}`)
		case "/v1/me/player/currently-playing":
			fmt.Fprintf(w, `{"is_playing":true,"currently_playing_type":"track","item":%s}`, trackJSON)
		default:
			fmt.Fprint(w, `{"items":[]}`)
		}
	})
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			_ = c.Refresh(context.Background())
			for range 20 {
				_ = c.Snapshot()
			}
		})
	}
	wg.Wait()
}
