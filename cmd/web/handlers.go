package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"lets.go/internal/markdown"
	"lets.go/internal/models"
	"lets.go/internal/storage"
)

const postsPerPage = 10

// decorate fills in the display-only fields of a page of posts.
func (app *application) decorate(posts []models.Post) {
	for i := range posts {
		r := app.renders.get(posts[i])
		posts[i].Excerpt = r.Excerpt
		if posts[i].Intro != "" {
			posts[i].Excerpt = posts[i].Intro
		}
		posts[i].ReadingTime = r.Minutes
		posts[i].RTL = markdown.FirstStrongIsRTL(posts[i].Title)
	}
}

func (app *application) home(w http.ResponseWriter, r *http.Request) {
	// Keep old paginated home links useful after moving the archive.
	if r.URL.Query().Has("page") {
		http.Redirect(w, r, "/posts?"+r.URL.RawQuery, http.StatusMovedPermanently)
		return
	}
	posts, _, err := app.posts.Latest(1, 3)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	app.decorate(posts)
	data := app.newTemplateData(r)
	if !app.addSitePages(w, r, &data) {
		return
	}
	data.Posts = posts
	if err := app.nowData(&data); err != nil {
		app.serverError(w, r, err)
		return
	}
	app.render(w, r, http.StatusOK, "home.tmpl", data)
}

func (app *application) postsIndex(w http.ResponseWriter, r *http.Request) {
	page := pageFromQuery(r)

	posts, total, err := app.posts.Latest(page, postsPerPage)
	if err != nil {
		app.serverError(w, r, err)
		return
	}

	app.decorate(posts)

	data := app.newTemplateData(r)
	data.Posts = posts
	data.CurrentPage = page
	data.TotalPages = totalPages(total, postsPerPage)

	app.render(w, r, http.StatusOK, "posts.tmpl", data)
}

func (app *application) postView(w http.ResponseWriter, r *http.Request) {
	post, err := app.posts.GetBySlug(r.PathValue("slug"))
	if err != nil {
		if errors.Is(err, models.ErrNoRecord) {
			app.notFound(w, r)
		} else {
			app.serverError(w, r, err)
		}
		return
	}

	rendered := app.renders.get(post)

	prev, next, err := app.posts.PrevNext(post)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	related, err := app.posts.Related(post.ID, 3)
	if err != nil {
		app.serverError(w, r, err)
		return
	}

	data := app.newTemplateData(r)
	if !app.addSitePages(w, r, &data) {
		return
	}
	data.Post = post
	data.Post.RTL = markdown.FirstStrongIsRTL(post.Title)
	if pub := post.EffectivePublishedAt(); pub.Valid {
		data.ShowPostUpdated = post.Updated.Sub(pub.Time) >= 24*time.Hour
	}
	data.Post.ReadingTime = rendered.Minutes
	data.Content = rendered.HTML
	data.Headings = rendered.Headings
	data.Description = rendered.Excerpt
	if post.Intro != "" {
		data.Description = post.Intro
	}
	data.PrevPost = prev
	data.NextPost = next
	data.RelatedPosts = related

	if img := markdown.FirstImage(string(rendered.HTML)); img != "" {
		if strings.HasPrefix(img, "/") && app.siteURL != "" {
			img = app.siteURL + img
		}
		data.OGImage = img
	}

	app.render(w, r, http.StatusOK, "post.tmpl", data)
}

func (app *application) tagsIndex(w http.ResponseWriter, r *http.Request) {
	tags, err := app.posts.AllTags()
	if err != nil {
		app.serverError(w, r, err)
		return
	}

	data := app.newTemplateData(r)
	data.Tags = tags

	app.render(w, r, http.StatusOK, "tags.tmpl", data)
}

func (app *application) tagView(w http.ResponseWriter, r *http.Request) {
	page := pageFromQuery(r)

	tag, posts, total, err := app.posts.ListByTag(r.PathValue("slug"), page, postsPerPage)
	if err != nil {
		if errors.Is(err, models.ErrNoRecord) {
			app.notFound(w, r)
		} else {
			app.serverError(w, r, err)
		}
		return
	}

	app.decorate(posts)

	data := app.newTemplateData(r)
	data.Tag = tag
	data.Posts = posts
	data.CurrentPage = page
	data.TotalPages = totalPages(total, postsPerPage)

	app.render(w, r, http.StatusOK, "tag.tmpl", data)
}

// healthz reports liveness for uptime checks. It deliberately skips the
// session chain and exposes no secrets.
func (app *application) healthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	status := "ok"
	code := http.StatusOK
	if err := app.posts.DB.PingContext(ctx); err != nil {
		status, code = "unhealthy", http.StatusServiceUnavailable
	}
	writeJSON(w, code, map[string]string{"status": status, "version": app.version})
}

func (app *application) search(w http.ResponseWriter, r *http.Request) {
	if !app.searchLimiter.allow(app.clientIP(r)) {
		w.Header().Set("Retry-After", "60")
		app.clientError(w, r, http.StatusTooManyRequests)
		return
	}

	q := strings.TrimSpace(r.URL.Query().Get("q"))
	page := pageFromQuery(r)
	hits, total, err := app.posts.Search(r.Context(), q, page, postsPerPage)
	if err != nil {
		app.serverError(w, r, err)
		return
	}

	data := app.newTemplateData(r)
	data.Query = q
	data.SearchCount = total
	data.SearchHits = hits
	data.CurrentPage = page
	data.TotalPages = totalPages(total, postsPerPage)

	app.render(w, r, http.StatusOK, "search.tmpl", data)
}

// mediaServe streams media from the active store, or permanently redirects
// old /media/<name> links to MEDIA_PUBLIC_URL when a CDN/R2 URL is set.
func (app *application) mediaServe(w http.ResponseWriter, r *http.Request) {
	key, err := storage.CleanKey(r.PathValue("name"))
	if err != nil {
		http.NotFound(w, r)
		return
	}

	if app.mediaPublicURL != "" && !app.isStagedMedia(key) {
		http.Redirect(w, r, app.mediaPublicURL+"/"+key, http.StatusMovedPermanently)
		return
	}

	rc, info, err := app.store.Open(r.Context(), key)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			http.NotFound(w, r)
		} else {
			app.serverError(w, r, err)
		}
		return
	}
	defer rc.Close()

	w.Header().Set("Content-Type", info.ContentType)
	if app.isStagedMedia(key) {
		w.Header().Set("Cache-Control", "private, no-store")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}

	if rs, ok := rc.(io.ReadSeeker); ok {
		http.ServeContent(w, r, key, info.ModTime, rs)
		return
	}
	io.Copy(w, rc)
}

// avatar serves the admin avatar image, if one has been uploaded.
func (app *application) avatar(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=300")
	http.ServeFile(w, r, app.avatarPath())
}

func (app *application) favicon(w http.ResponseWriter, r *http.Request) {
	if app.siteIcon == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, app.siteIcon, http.StatusTemporaryRedirect)
}

func (app *application) robotsTxt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	robots := "User-agent: *\nAllow: /\nDisallow: /admin\n"
	if app.siteURL != "" {
		robots += "\nSitemap: " + app.siteURL + "/sitemap.xml\n"
	}
	io.WriteString(w, robots)
}
