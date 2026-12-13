package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/schema"

	"lets.go/internal/markdown"
	"lets.go/internal/models"
)

// render retrieves the appropriate template set from the cache based on
// the page name (like 'home.tmpl') and writes it to the response.
func (app *application) render(w http.ResponseWriter, r *http.Request, status int, page string, data templateData) {
	ts, ok := app.templateCache[page]
	if !ok {
		app.serverError(w, r, fmt.Errorf("the template %s does not exist", page))
		return
	}

	// Execute into a buffer first, so that if anything goes wrong we can
	// still send a clean 500 before any of the page has been written.
	buf := new(bytes.Buffer)

	if err := ts.ExecuteTemplate(buf, "base", data); err != nil {
		app.serverError(w, r, err)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)

	buf.WriteTo(w)
}

// newTemplateData returns a templateData struct initialized with the
// data that every page needs.
func (app *application) newTemplateData(r *http.Request) templateData {
	avatarInfo, avatarErr := os.Stat(app.avatarPath())
	hasAvatar := avatarErr == nil
	avatarVersion := ""
	if hasAvatar {
		avatarVersion = strconv.FormatInt(avatarInfo.ModTime().Unix(), 10)
	}

	data := templateData{
		CurrentYear:     time.Now().In(app.timezone()).Year(),
		ContactEmail:    app.contactEmail,
		SiteTimeZone:    app.timezone().String(),
		GitHubURL:       app.githubURL,
		SiteIcon:        app.siteIcon,
		MaxPostTags:     models.MaxPostTags,
		SiteName:        app.siteName,
		SiteURL:         app.siteURL,
		SiteDescription: app.siteDescription,
		Description:     app.siteDescription,
		Path:            r.URL.Path,
		Flash:           app.popSessionString(r, "flash"),
		FlashError:      app.popSessionString(r, "flash_error"),
		IsAdmin:         app.isAuthenticated(r),
		HasAvatar:       hasAvatar,
		AvatarVersion:   avatarVersion,
		AssetVersion:    app.assetVersion,
	}

	if app.siteURL != "" {
		data.CanonicalURL = app.siteURL + r.URL.Path
		if hasAvatar {
			data.OGImage = app.siteURL + "/avatar"
		}
	}

	// Only pages that contain forms need a CSRF token. Handing one to
	// every anonymous visitor would create a session (and cookie) for
	// each of them.
	if data.IsAdmin || strings.HasPrefix(r.URL.Path, "/admin") {
		data.CSRF = app.csrfToken(r)
	}

	return data
}

// popSessionString reads a session value, tolerating requests that never
// passed through the session middleware: such contexts carry no session
// data at all, and scs panics on reads from them. Error pages on routes
// outside the dynamic chain (like /media) rely on this.
func (app *application) popSessionString(r *http.Request, key string) (value string) {
	defer func() {
		if recover() != nil {
			value = ""
		}
	}()
	return app.sessionManager.PopString(r.Context(), key)
}

func (app *application) serverError(w http.ResponseWriter, r *http.Request, err error) {
	app.logger.Error(err.Error(), "method", r.Method, "uri", safeRequestURI(r))

	if wantsJSON(r) {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "server error"})
		return
	}

	if ts, ok := app.templateCache["error.tmpl"]; ok {
		data := app.newTemplateData(r)
		data.ErrorStatus = http.StatusInternalServerError
		data.ErrorTitle = "Something went wrong"
		data.ErrorMessage = "The server ran into an unexpected error. Please try again shortly."
		buf := new(bytes.Buffer)
		if execErr := ts.ExecuteTemplate(buf, "base", data); execErr == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusInternalServerError)
			buf.WriteTo(w)
			return
		}
	}

	http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
}

func (app *application) notFound(w http.ResponseWriter, r *http.Request) {
	if wantsJSON(r) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}

	data := app.newTemplateData(r)
	data.ErrorStatus = http.StatusNotFound
	data.ErrorTitle = "Page not found"
	data.ErrorMessage = "Nothing lives at this address. It may have moved or been deleted."
	app.render(w, r, http.StatusNotFound, "error.tmpl", data)
}

func (app *application) clientError(w http.ResponseWriter, r *http.Request, status int) {
	if wantsJSON(r) {
		writeJSON(w, status, map[string]string{"error": http.StatusText(status)})
		return
	}

	http.Error(w, http.StatusText(status), status)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func (app *application) decoderPostForm(r *http.Request, dst any) error {
	if err := r.ParseForm(); err != nil {
		return err
	}

	if err := app.formDecoder.Decode(dst, r.PostForm); err != nil {
		// A programmer error (dst is not a pointer to a struct) is
		// raised as a panic; bad client input is returned as an error.
		var multiErr schema.MultiError
		if !errors.As(err, &multiErr) {
			panic(err)
		}

		return err
	}

	return nil
}

// pageFromQuery parses the ?page= query parameter, defaulting to 1
// when it is missing or malformed.
func pageFromQuery(r *http.Request) int {
	page, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || page < 1 {
		return 1
	}

	if page > 1000 {
		page = 1000
	}

	return page
}

func totalPages(total, perPage int) int {
	if total <= 0 {
		return 0
	}

	return (total + perPage - 1) / perPage
}

// joinTagNames formats a post's tags as a comma-separated string for
// the edit form.
func joinTagNames(tags []models.Tag) string {
	names := make([]string, len(tags))
	for i, t := range tags {
		names[i] = t.Name
	}

	return strings.Join(names, ", ")
}

// byteSize formats a byte count for humans ("320 KB", "4.2 MB").
func byteSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// renderedPost is everything derived from a post body for display.
type renderedPost struct {
	HTML     template.HTML
	Excerpt  string
	Minutes  int
	Headings []markdown.Heading
}

// renderCache keeps at most one rendered body per post. Content hashes detect
// edits even when MySQL's second-resolution updated timestamp is unchanged.
// Both entry count and HTML size are bounded to limit retained memory.
const (
	maxRenderEntries = 500
	maxRenderBytes   = 16 << 20
)

type renderCache struct {
	mu     sync.RWMutex
	m      map[int]cachedRender
	bytes  int
	render func(string) string
}

type cachedRender struct {
	hash [sha256.Size]byte
	renderedPost
}

func newRenderCache(renderFn func(string) string) *renderCache {
	if renderFn == nil {
		renderFn = markdown.Render
	}
	return &renderCache{m: make(map[int]cachedRender), render: renderFn}
}

func (c *renderCache) get(p models.Post) renderedPost {
	hash := sha256.Sum256([]byte(p.Body))
	c.mu.RLock()
	entry, ok := c.m[p.ID]
	c.mu.RUnlock()
	if ok && entry.hash == hash {
		return entry.renderedPost
	}

	html, headings := markdown.WithHeadings(c.render(p.Body))
	r := renderedPost{
		HTML:     template.HTML(html),
		Excerpt:  markdown.ExcerptOfHTML(html, 180),
		Minutes:  markdown.ReadingMinutesOfHTML(html),
		Headings: headings,
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if old, ok := c.m[p.ID]; ok {
		c.bytes -= len(old.HTML) + len(old.Excerpt)
		delete(c.m, p.ID)
	}
	size := len(r.HTML) + len(r.Excerpt)
	if size > maxRenderBytes {
		return r
	}
	if len(c.m) >= maxRenderEntries || c.bytes+size > maxRenderBytes {
		clear(c.m)
		c.bytes = 0
	}
	c.m[p.ID] = cachedRender{hash: hash, renderedPost: r}
	c.bytes += size
	return r
}
