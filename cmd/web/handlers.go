package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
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
	data.Post = post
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

func (app *application) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	page := pageFromQuery(r)

	var posts []models.Post
	var total int
	var err error
	if q != "" {
		posts, total, err = app.posts.Search(q, page, postsPerPage)
		if err != nil {
			app.serverError(w, r, err)
			return
		}
		app.decorate(posts)
	}

	data := app.newTemplateData(r)
	data.Query = q
	data.SearchCount = total
	data.Posts = posts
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
	var b strings.Builder
	b.WriteString("User-agent: *\nAllow: /\nDisallow: /admin\n")
	if base := app.baseURL(r); base != "" {
		fmt.Fprintf(&b, "Sitemap: %s/sitemap.xml\n", base)
	}
	w.Write([]byte(b.String()))
}

func (app *application) baseURL(r *http.Request) string {
	if app.siteURL != "" {
		return app.siteURL
	}
	if r.Host == "" {
		return ""
	}
	scheme := "http"
	if r.TLS != nil || app.secureCookies || (app.trustProxy && r.Header.Get("X-Forwarded-Proto") == "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

type rssDocument struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	Description string    `xml:"description"`
	PubDate     string    `xml:"pubDate,omitempty"`
	Items       []rssItem `xml:"item"`
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	PubDate     string `xml:"pubDate"`
	Description string `xml:"description"`
}

func (app *application) rssFeed(w http.ResponseWriter, r *http.Request) {
	posts, err := app.posts.AllPublishedForFeed(30)
	if err != nil {
		app.serverError(w, r, err)
		return
	}

	base := app.baseURL(r)
	desc := app.siteDescription
	if desc == "" {
		desc = app.siteName
	}

	items := make([]rssItem, 0, len(posts))
	for _, p := range posts {
		rendered := app.renders.get(p)
		link := base + "/post/" + p.Slug
		pub := p.EffectivePublishedAt()
		pubStr := ""
		if pub.Valid {
			pubStr = pub.Time.UTC().Format(time.RFC1123Z)
		}
		description := string(rendered.HTML)
		if p.Intro != "" {
			description = "<p>" + html.EscapeString(p.Intro) + "</p>" + description
		}
		items = append(items, rssItem{
			Title:       p.Title,
			Link:        link,
			GUID:        link,
			PubDate:     pubStr,
			Description: description,
		})
	}

	doc := rssDocument{
		Version: "2.0",
		Channel: rssChannel{
			Title:       app.siteName,
			Link:        base + "/",
			Description: desc,
			Items:       items,
		},
	}
	if len(items) > 0 && items[0].PubDate != "" {
		doc.Channel.PubDate = items[0].PubDate
	}

	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	if err := xml.NewEncoder(&buf).Encode(doc); err != nil {
		app.serverError(w, r, err)
		return
	}

	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=600")
	w.Write(buf.Bytes())
}

type sitemapURLSet struct {
	XMLName xml.Name     `xml:"urlset"`
	Xmlns   string       `xml:"xmlns,attr"`
	URLs    []sitemapURL `xml:"url"`
}

type sitemapURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

func (app *application) sitemapXML(w http.ResponseWriter, r *http.Request) {
	posts, err := app.posts.PublishedForSitemap(500)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	tags, err := app.posts.AllTags()
	if err != nil {
		app.serverError(w, r, err)
		return
	}

	base := app.baseURL(r)
	urls := []sitemapURL{
		{Loc: base + "/"},
		{Loc: base + "/posts"},
		{Loc: base + "/about"},
		{Loc: base + "/now"},
		{Loc: base + "/shelf"},
		{Loc: base + "/tags"},
	}
	for _, p := range posts {
		urls = append(urls, sitemapURL{
			Loc:     base + "/post/" + p.Slug,
			LastMod: p.Updated.UTC().Format("2006-01-02"),
		})
	}
	for _, t := range tags {
		urls = append(urls, sitemapURL{
			Loc: base + "/tag/" + t.Slug,
		})
	}

	doc := sitemapURLSet{
		Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9",
		URLs:  urls,
	}

	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	if err := xml.NewEncoder(&buf).Encode(doc); err != nil {
		app.serverError(w, r, err)
		return
	}

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=600")
	w.Write(buf.Bytes())
}
