package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func (app *application) buildCSP(isAdmin bool) string {
	imgSrc := "'self' https: blob:"
	if isAdmin {
		imgSrc = "'self' https: data: blob:"
	}
	mediaSrc := "'self' blob:"
	frameSrc := "https://www.youtube-nocookie.com"

	if app.mediaPublicURL != "" {
		if u, err := url.Parse(app.mediaPublicURL); err == nil && u.Scheme != "" && u.Host != "" {
			origin := u.Scheme + "://" + u.Host
			imgSrc += " " + origin
			mediaSrc += " " + origin
		}
	}

	csp := "default-src 'self'; " +
		"script-src 'self'; " +
		"style-src 'self'; " +
		"img-src " + imgSrc + "; " +
		"media-src " + mediaSrc + "; " +
		"frame-src " + frameSrc + "; " +
		"connect-src 'self'; " +
		"font-src 'self'; " +
		"object-src 'none'; " +
		"base-uri 'none'; " +
		"form-action 'self'; " +
		"frame-ancestors 'none'"

	if isAdmin {
		csp += "; style-src-attr 'unsafe-inline'"
	}
	return csp
}

func (app *application) commonHeaders(next http.Handler) http.Handler {
	publicCSP, adminCSP := app.buildCSP(false), app.buildCSP(true)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		csp := publicCSP
		if strings.HasPrefix(r.URL.Path, "/admin") {
			csp = adminCSP
		}
		h.Set("Content-Security-Policy", csp)
		h.Set("Referrer-Policy", "origin-when-cross-origin")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "deny")
		h.Set("X-XSS-Protection", "0")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Server", "Go")

		if app.secureCookies {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}

		next.ServeHTTP(w, r)
	})
}

// statusRecorder captures the response status for request logging.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (w *statusRecorder) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (app *application) logRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)

		status := rec.status
		if status == 0 {
			status = http.StatusOK
		}
		app.logger.Info("request",
			"ip", app.clientIP(r), "method", r.Method, "uri", safeRequestURI(r),
			"status", status, "ms", time.Since(start).Milliseconds())
	})
}

func (app *application) recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if err := recover(); err != nil {
				w.Header().Set("Connection", "close")
				app.serverError(w, r, fmt.Errorf("%s", err))
			}
		}()

		next.ServeHTTP(w, r)
	})
}

// noStore keeps admin pages out of browser and proxy caches, so the
// back button after logging out never reveals them.
func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// cacheStatic sets long-lived caching on assets. URLs carrying a ?v=
// content hash can never go stale, so they are cached "forever".
func cacheStatic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("v") != "" {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}
		next.ServeHTTP(w, r)
	})
}

// requireAdmin sends visitors who are not logged in to the login page.
// Script requests (autosave, uploads) get a JSON 401 instead, so the
// editor can say "session expired" rather than choke on login HTML.
func (app *application) requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !app.isAuthenticated(r) {
			if wantsJSON(r) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				w.Write([]byte(`{"error":"session expired"}`))
				return
			}

			http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func wantsJSON(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "application/json")
}

func (app *application) loadSessionEpoch() {
	if app.admin == nil {
		return
	}
	raw, err := app.admin.GetSetting("session_epoch")
	if err != nil || raw == "" {
		return
	}
	if v, err := strconv.ParseInt(raw, 10, 64); err == nil && v >= 0 {
		app.sessionEpoch.Store(v)
	}
}

func (app *application) currentSessionEpoch() int64 {
	return app.sessionEpoch.Load()
}

func (app *application) bumpSessionEpoch() (int64, error) {
	next := app.sessionEpoch.Add(1)
	if app.admin != nil {
		if err := app.admin.SetSetting("session_epoch", strconv.FormatInt(next, 10)); err != nil {
			return next, err
		}
	}
	return next, nil
}

func (app *application) isAuthenticated(r *http.Request) bool {
	// A false read here also covers contexts without session data
	// (routes outside the dynamic chain), where scs would panic.
	if !app.sessionBool(r, "isAuthenticated") {
		return false
	}
	return app.sessionManager.GetInt64(r.Context(), "sessionEpoch") == app.currentSessionEpoch()
}

// sessionBool reads a boolean session value safely: contexts that never
// passed through the session middleware carry no session data, and scs
// panics on reads from them.
func (app *application) sessionBool(r *http.Request, key string) (value bool) {
	defer func() {
		if recover() != nil {
			value = false
		}
	}()
	return app.sessionManager.GetBool(r.Context(), key)
}

// csrfProtect rejects any state-changing request that does not carry
// the CSRF token stored in the session. The token arrives as a hidden
// _csrf field (forms) or an X-CSRF-Token header (fetch). As defence in
// depth, requests that browsers label cross-site are refused outright.
func (app *application) csrfProtect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}

		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
			app.clientError(w, r, http.StatusForbidden)
			return
		}

		token := app.sessionManager.GetString(r.Context(), "csrf_token")

		posted := r.Header.Get("X-CSRF-Token")
		if posted == "" {
			posted = r.PostFormValue("_csrf")
		}

		if token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(posted)) != 1 {
			app.logger.Warn("csrf token mismatch", "method", r.Method, "uri", safeRequestURI(r))
			app.clientError(w, r, http.StatusBadRequest)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// csrfToken returns the CSRF token for the current session, creating
// one on first use. Only pages that contain forms call this, so
// anonymous readers never receive a session cookie.
func (app *application) csrfToken(r *http.Request) string {
	token := app.sessionManager.GetString(r.Context(), "csrf_token")
	if token == "" {
		token = randomToken(16)
		app.sessionManager.Put(r.Context(), "csrf_token", token)
	}

	return token
}

// passwordsMatch compares in constant time. Hashing first means the
// comparison also takes the same time for passwords of any length.
func passwordsMatch(a, b string) bool {
	ha, hb := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(ha[:], hb[:]) == 1
}

// OAuth authorization codes must not appear in request/error logs.
func safeRequestURI(r *http.Request) string {
	if r.URL.Path == "/admin/spotify/callback" {
		return r.URL.Path
	}
	return r.URL.RequestURI()
}
