package main

import (
	"crypto/subtle"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"strings"
	"time"

	"lets.go/internal/spotify"
)

func (app *application) initSpotify() {
	if app.contactEmail != "" {
		address, err := mail.ParseAddress(app.contactEmail)
		if err != nil || address.Address != app.contactEmail {
			app.logger.Warn("CONTACT_EMAIL is invalid; contact link hidden")
			app.contactEmail = ""
		}
	}
	if app.githubURL != "" && !strings.HasPrefix(app.githubURL, "https://github.com/") {
		app.logger.Warn("CONTACT_GITHUB must be an HTTPS GitHub URL")
		app.githubURL = ""
	}
	if app.siteIcon != "" {
		u, err := url.Parse(app.siteIcon)
		if err != nil || !((u.Scheme == "https" && u.Host != "") || (u.Scheme == "" && u.Host == "" && strings.HasPrefix(u.Path, "/static/"))) {
			app.logger.Warn("SITE_ICON must be an HTTPS URL or /static/ asset path")
			app.siteIcon = ""
		}
	}
	cfg := spotify.Config{ClientID: strings.TrimSpace(os.Getenv("SPOTIFY_CLIENT_ID")), ClientSecret: strings.TrimSpace(os.Getenv("SPOTIFY_CLIENT_SECRET")), RefreshToken: strings.TrimSpace(os.Getenv("SPOTIFY_REFRESH_TOKEN")), RedirectURI: strings.TrimSpace(os.Getenv("SPOTIFY_REDIRECT_URI"))}
	if cfg.RedirectURI == "" && app.siteURL != "" {
		cfg.RedirectURI = app.siteURL + "/admin/spotify/callback"
	}
	if cfg.ClientID != "" && cfg.ClientSecret != "" {
		if token, err := app.admin.GetSetting("spotify_refresh_token"); err == nil && token != "" {
			cfg.RefreshToken = token
		}
	}
	app.spotify = spotify.New(cfg)
	app.spotify.PersistRefresh = func(token string) error {
		if token == "" {
			return app.admin.DeleteSetting("spotify_refresh_token")
		}
		return app.admin.SetSetting("spotify_refresh_token", token)
	}
	if share, err := app.admin.GetSetting("spotify_public"); err == nil && share == "0" {
		app.spotify.SetSharing(false)
	}
}
func (app *application) spotifyConnect(w http.ResponseWriter, r *http.Request) {
	state := randomToken(32)
	address, err := app.spotify.AuthorizationURL(state)
	if err != nil {
		app.sessionManager.Put(r.Context(), "flash_error", err.Error())
		http.Redirect(w, r, "/admin/now", http.StatusSeeOther)
		return
	}
	app.sessionManager.Put(r.Context(), "spotify_state", state)
	app.sessionManager.Put(r.Context(), "spotify_state_expires", time.Now().Add(10*time.Minute).Unix())
	http.Redirect(w, r, address, http.StatusSeeOther)
}
func (app *application) spotifyCallback(w http.ResponseWriter, r *http.Request) {
	state := app.sessionManager.GetString(r.Context(), "spotify_state")
	expires := app.sessionManager.GetInt64(r.Context(), "spotify_state_expires")
	app.sessionManager.Remove(r.Context(), "spotify_state")
	app.sessionManager.Remove(r.Context(), "spotify_state_expires")
	if state == "" || subtle.ConstantTimeCompare([]byte(state), []byte(r.URL.Query().Get("state"))) != 1 || time.Now().Unix() > expires {
		app.clientError(w, r, http.StatusBadRequest)
		return
	}
	if r.URL.Query().Get("error") != "" || r.URL.Query().Get("code") == "" {
		app.sessionManager.Put(r.Context(), "flash", "Spotify connection was cancelled.")
		http.Redirect(w, r, "/admin/now", http.StatusSeeOther)
		return
	}
	if err := app.spotify.Connect(r.Context(), r.URL.Query().Get("code")); err != nil {
		app.sessionManager.Put(r.Context(), "flash_error", err.Error())
		http.Redirect(w, r, "/admin/now", http.StatusSeeOther)
		return
	}
	app.sessionManager.Put(r.Context(), "flash", "Spotify connected. Your listening card will refresh shortly.")
	http.Redirect(w, r, "/admin/now", http.StatusSeeOther)
}
func (app *application) spotifyVisibility(w http.ResponseWriter, r *http.Request) {
	enabled := r.PostFormValue("public") == "1"
	value := "0"
	if enabled {
		value = "1"
	}
	if err := app.admin.SetSetting("spotify_public", value); err != nil {
		app.serverError(w, r, err)
		return
	}
	app.spotify.SetSharing(enabled)
	app.sessionManager.Put(r.Context(), "flash", "Listening visibility updated.")
	http.Redirect(w, r, "/admin/now", http.StatusSeeOther)
}

func (app *application) listeningAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !app.spotify.Sharing() || !app.spotify.Connected() {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, app.spotify.Snapshot())
}
