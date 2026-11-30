// Package spotify fetches an owner's listening data off the public request path.
package spotify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

var ErrReconnect = errors.New("Spotify needs to be reconnected")

type Config struct{ ClientID, ClientSecret, RefreshToken, RedirectURI string }
type Track struct {
	Name    string `json:"name"`
	Artist  string `json:"artist"`
	URL     string `json:"url"`
	Artwork string `json:"artwork"`
}
type View struct {
	Track     Track     `json:"track"`
	Playing   bool      `json:"playing"`
	PlayedAt  time.Time `json:"played_at"`
	Updated   time.Time `json:"updated"`
	Favorites []Track   `json:"favorites"`
}

type Client struct {
	mu                                                  sync.RWMutex
	pollMu                                              sync.Mutex
	cfg                                                 Config
	http                                                *http.Client
	apiURL, tokenURL                                    string
	access                                              string
	expires, nextAttempt, favoritesAt, favoritesUpdated time.Time
	view                                                View
	sharing, blocked                                    bool
	wake                                                chan struct{}
	// PersistRefresh stores rotated tokens on the server, never in a response.
	PersistRefresh func(string) error
}

func New(cfg Config) *Client {
	return &Client{cfg: cfg, http: &http.Client{Timeout: 8 * time.Second}, apiURL: "https://api.spotify.com/v1", tokenURL: "https://accounts.spotify.com/api/token", sharing: true, wake: make(chan struct{}, 1)}
}
func (c *Client) Configured() bool {
	return c != nil && c.cfg.ClientID != "" && c.cfg.ClientSecret != ""
}
func (c *Client) Connected() bool {
	if c == nil {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg.RefreshToken != "" && !c.blocked
}
func (c *Client) Sharing() bool {
	if c == nil {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.sharing
}
func (c *Client) SetSharing(enabled bool) {
	c.mu.Lock()
	c.sharing = enabled
	c.mu.Unlock()
	c.signal()
}
func (c *Client) signal() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}
func (c *Client) Snapshot() View {
	if c == nil {
		return View{}
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.sharing || c.blocked {
		return View{}
	}
	v := c.view
	v.Favorites = append([]Track(nil), v.Favorites...)
	if time.Since(c.favoritesUpdated) > 24*time.Hour {
		v.Favorites = nil
	}
	if time.Since(v.Updated) > 2*time.Minute {
		v.Playing = false
	}
	if time.Since(v.Updated) > 10*time.Minute {
		v.Track = Track{}
	}
	return v
}
func (c *Client) AuthorizationURL(state string) (string, error) {
	if !c.Configured() {
		return "", fmt.Errorf("set SPOTIFY_CLIENT_ID and SPOTIFY_CLIENT_SECRET first")
	}
	u, err := url.Parse(c.cfg.RedirectURI)
	if err != nil || u.Host == "" || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))) {
		return "", fmt.Errorf("set an HTTPS SPOTIFY_REDIRECT_URI (HTTP loopback IP addresses are allowed for local testing)")
	}
	q := url.Values{"client_id": {c.cfg.ClientID}, "response_type": {"code"}, "redirect_uri": {c.cfg.RedirectURI}, "state": {state}, "scope": {"user-read-currently-playing user-read-recently-played user-top-read"}}
	return "https://accounts.spotify.com/authorize?" + q.Encode(), nil
}

type tokenResponse struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Expires int    `json:"expires_in"`
	Error   string `json:"error"`
}

func (c *Client) token(ctx context.Context, values url.Values) (tokenResponse, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, c.tokenURL, strings.NewReader(values.Encode()))
	if err != nil {
		return tokenResponse{}, err
	}
	r.SetBasicAuth(c.cfg.ClientID, c.cfg.ClientSecret)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := c.http.Do(r)
	if err != nil {
		return tokenResponse{}, fmt.Errorf("Spotify authorization request failed")
	}
	defer response.Body.Close()
	var token tokenResponse
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&token); err != nil {
		return tokenResponse{}, fmt.Errorf("invalid Spotify authorization response")
	}
	if response.StatusCode != http.StatusOK {
		if token.Error == "invalid_grant" {
			return tokenResponse{}, ErrReconnect
		}
		return tokenResponse{}, fmt.Errorf("Spotify authorization returned HTTP %d", response.StatusCode)
	}
	if token.Access == "" || token.Expires <= 0 {
		return tokenResponse{}, fmt.Errorf("incomplete Spotify authorization response")
	}
	return token, nil
}
func (c *Client) install(token tokenResponse) error {
	if token.Refresh != "" && c.PersistRefresh != nil {
		if err := c.PersistRefresh(token.Refresh); err != nil {
			return fmt.Errorf("could not save Spotify connection")
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.access = token.Access
	c.expires = time.Now().Add(time.Duration(token.Expires) * time.Second)
	if token.Refresh != "" {
		c.cfg.RefreshToken = token.Refresh
	}
	c.blocked = false
	c.nextAttempt = time.Time{}
	return nil
}
func (c *Client) Connect(ctx context.Context, code string) error {
	c.pollMu.Lock()
	defer c.pollMu.Unlock()
	token, err := c.token(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {c.cfg.RedirectURI}})
	if err != nil {
		return err
	}
	if token.Refresh == "" {
		return fmt.Errorf("Spotify did not provide a refresh token; reconnect and approve access")
	}
	if err := c.install(token); err != nil {
		return err
	}
	c.signal()
	return nil
}

type apiTrack struct {
	Name    string `json:"name"`
	Artists []struct {
		Name string `json:"name"`
	} `json:"artists"`
	Links struct {
		Spotify string `json:"spotify"`
	} `json:"external_urls"`
	Album struct {
		Images []struct {
			URL string `json:"url"`
		} `json:"images"`
	} `json:"album"`
}

func (t apiTrack) display() Track {
	var artists []string
	for _, a := range t.Artists {
		artists = append(artists, a.Name)
	}
	track := Track{Name: t.Name, Artist: strings.Join(artists, ", "), URL: t.Links.Spotify}
	if !strings.HasPrefix(track.URL, "https://open.spotify.com/") {
		track.URL = ""
	}
	if len(t.Album.Images) > 0 {
		image := t.Album.Images[len(t.Album.Images)-1].URL
		if strings.HasPrefix(image, "https://") {
			track.Artwork = image
		}
	}
	return track
}
func (c *Client) get(ctx context.Context, path string, dst any) (bool, error) {
	c.mu.RLock()
	access := c.access
	c.mu.RUnlock()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, c.apiURL+path, nil)
	if err != nil {
		return false, err
	}
	r.Header.Set("Authorization", "Bearer "+access)
	response, err := c.http.Do(r)
	if err != nil {
		return false, fmt.Errorf("Spotify request failed")
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNoContent {
		return false, nil
	}
	if response.StatusCode == http.StatusTooManyRequests {
		seconds, _ := strconv.Atoi(response.Header.Get("Retry-After"))
		if seconds < 1 {
			seconds = 900
		}
		seconds = min(seconds, 86400)
		c.mu.Lock()
		c.nextAttempt = time.Now().Add(time.Duration(seconds) * time.Second)
		c.mu.Unlock()
		return false, fmt.Errorf("Spotify rate limit; refresh deferred")
	}
	if response.StatusCode == http.StatusUnauthorized {
		c.mu.Lock()
		c.access = ""
		c.mu.Unlock()
	}
	if response.StatusCode != http.StatusOK {
		return false, fmt.Errorf("Spotify returned HTTP %d", response.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(dst); err != nil {
		return false, fmt.Errorf("invalid Spotify response")
	}
	return true, nil
}
func (c *Client) Refresh(ctx context.Context) error {
	c.pollMu.Lock()
	defer c.pollMu.Unlock()
	c.mu.RLock()
	refresh, access, expires, blocked, sharing, next, favoritesAt := c.cfg.RefreshToken, c.access, c.expires, c.blocked, c.sharing, c.nextAttempt, c.favoritesAt
	c.mu.RUnlock()
	if !c.Configured() || refresh == "" || blocked || !sharing || time.Now().Before(next) {
		return nil
	}
	if access == "" || time.Until(expires) < time.Minute {
		token, err := c.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}})
		if err != nil {
			if errors.Is(err, ErrReconnect) {
				if c.PersistRefresh != nil {
					_ = c.PersistRefresh("")
				}
				c.mu.Lock()
				c.blocked = true
				c.access = ""
				c.cfg.RefreshToken = ""
				c.view = View{}
				c.mu.Unlock()
			}
			return err
		}
		if err := c.install(token); err != nil {
			return err
		}
	}
	var current struct {
		Playing bool      `json:"is_playing"`
		Type    string    `json:"currently_playing_type"`
		Item    *apiTrack `json:"item"`
	}
	ok, err := c.get(ctx, "/me/player/currently-playing", &current)
	if err != nil {
		return err
	}
	view := View{Updated: time.Now()}
	if ok && current.Item != nil && current.Type == "track" {
		view.Track = current.Item.display()
		view.Playing = current.Playing
	} else {
		var recent struct {
			Items []struct {
				Track    apiTrack  `json:"track"`
				PlayedAt time.Time `json:"played_at"`
			} `json:"items"`
		}
		if _, err := c.get(ctx, "/me/player/recently-played?limit=1", &recent); err != nil {
			return err
		}
		if len(recent.Items) > 0 {
			view.Track = recent.Items[0].Track.display()
			view.PlayedAt = recent.Items[0].PlayedAt
		}
	}
	c.mu.Lock()
	view.Favorites = c.view.Favorites
	c.view = view
	c.mu.Unlock()
	if time.Since(favoritesAt) > 6*time.Hour {
		var top struct {
			Items []apiTrack `json:"items"`
		}
		if _, err := c.get(ctx, "/me/top/tracks?limit=3&time_range=short_term", &top); err == nil {
			favorites := []Track{}
			for _, track := range top.Items {
				favorites = append(favorites, track.display())
			}
			c.mu.Lock()
			c.view.Favorites = favorites
			c.favoritesUpdated = time.Now()
			c.mu.Unlock()
		}
		c.mu.Lock()
		c.favoritesAt = time.Now()
		c.mu.Unlock()
	}
	return nil
}
func (c *Client) Run(ctx context.Context, onError func(error)) {
	if !c.Configured() {
		return
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	lastError := ""
	for {
		err := c.Refresh(ctx)
		if err != nil {
			if err.Error() != lastError && ctx.Err() == nil && onError != nil {
				onError(err)
			}
			lastError = err.Error()
		} else {
			lastError = ""
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-c.wake:
		}
	}
}
