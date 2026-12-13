package main

import (
	"encoding/xml"
	"net/http"
	"time"
)

// feedXML serves an RSS 2.0 feed of the latest published posts. It needs
// SITE_URL so every link can be absolute; without it the feed is 404.
func (app *application) feedXML(w http.ResponseWriter, r *http.Request) {
	if app.siteURL == "" {
		http.NotFound(w, r)
		return
	}

	posts, _, err := app.posts.Latest(1, 20)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	app.decorate(posts)

	type item struct {
		Title       string   `xml:"title"`
		Link        string   `xml:"link"`
		Description string   `xml:"description"`
		PubDate     string   `xml:"pubDate"`
		GUID        string   `xml:"guid"`
		Categories  []string `xml:"category"`
	}
	type channel struct {
		Title         string `xml:"title"`
		Link          string `xml:"link"`
		Description   string `xml:"description"`
		LastBuildDate string `xml:"lastBuildDate"`
		Generator     string `xml:"generator"`
		TTL           string `xml:"ttl"`
		Items         []item `xml:"item"`
	}
	type feed struct {
		XMLName xml.Name `xml:"rss"`
		Version string   `xml:"version,attr"`
		Channel channel  `xml:"channel"`
	}

	items := make([]item, 0, len(posts))
	for _, p := range posts {
		desc := p.Excerpt
		if p.Intro != "" {
			desc = p.Intro
		}
		cats := make([]string, len(p.Tags))
		for i, t := range p.Tags {
			cats[i] = t.Name
		}
		pub := p.EffectivePublishedAt()
		pubDate := time.Now()
		if pub.Valid {
			pubDate = pub.Time
		}
		items = append(items, item{
			Title:       p.Title,
			Link:        app.siteURL + "/post/" + p.Slug,
			Description: desc,
			PubDate:     pubDate.UTC().Format(time.RFC1123Z),
			GUID:        app.siteURL + "/post/" + p.Slug,
			Categories:  cats,
		})
	}

	doc := feed{
		Version: "2.0",
		Channel: channel{
			Title:         app.siteName,
			Link:          app.siteURL + "/",
			Description:   app.siteDescription,
			LastBuildDate: time.Now().UTC().Format(time.RFC1123Z),
			Generator:     "lets.go",
			TTL:           "60",
			Items:         items,
		},
	}

	body, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		app.serverError(w, r, err)
		return
	}

	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=600")
	w.Write([]byte(xml.Header))
	w.Write(body)
}

// sitemapXML serves a sitemap of the public pages. It needs SITE_URL;
// without it the sitemap is 404.
func (app *application) sitemapXML(w http.ResponseWriter, r *http.Request) {
	if app.siteURL == "" {
		http.NotFound(w, r)
		return
	}

	type urlEl struct {
		Loc        string `xml:"loc"`
		LastMod    string `xml:"lastmod"`
		ChangeFreq string `xml:"changefreq"`
		Priority   string `xml:"priority"`
	}
	type urlset struct {
		XMLName xml.Name `xml:"urlset"`
		Xmlns   string   `xml:"xmlns,attr"`
		Urls    []urlEl  `xml:"url"`
	}

	urls := []urlEl{
		{Loc: app.siteURL + "/", ChangeFreq: "weekly", Priority: "1.0"},
		{Loc: app.siteURL + "/posts", ChangeFreq: "weekly", Priority: "0.9"},
		{Loc: app.siteURL + "/about", ChangeFreq: "monthly", Priority: "0.6"},
		{Loc: app.siteURL + "/now", ChangeFreq: "weekly", Priority: "0.5"},
		{Loc: app.siteURL + "/shelf", ChangeFreq: "weekly", Priority: "0.5"},
		{Loc: app.siteURL + "/tags", ChangeFreq: "monthly", Priority: "0.4"},
	}

	links, err := app.posts.PublicLinks()
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	for _, l := range links {
		urls = append(urls, urlEl{
			Loc:        app.siteURL + "/post/" + l.Slug,
			LastMod:    l.Updated.UTC().Format("2006-01-02"),
			ChangeFreq: "monthly",
			Priority:   "0.8",
		})
	}

	tags, err := app.posts.AllTags()
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	for _, t := range tags {
		urls = append(urls, urlEl{
			Loc:        app.siteURL + "/tag/" + t.Slug,
			ChangeFreq: "monthly",
			Priority:   "0.4",
		})
	}

	doc := urlset{Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9", Urls: urls}
	body, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		app.serverError(w, r, err)
		return
	}

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Write([]byte(xml.Header))
	w.Write(body)
}