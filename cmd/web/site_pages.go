package main

import (
	_ "embed"
	"encoding/json"
	"html/template"
	"net/http"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"lets.go/internal/markdown"
)

const sitePagesKey = "site_pages"

//go:embed about_default.md
var defaultAbout string

type sitePages struct {
	Author, Bio, HomeGreeting, HomeIntro, HomeBody             string
	AboutGreeting, AboutIntro, AboutBody, AboutImage, AboutAlt string
}

func (app *application) loadSitePages() (sitePages, error) {
	pages := sitePages{
		Author:        "Rouzbeh",
		Bio:           "Doctor by training, curious by default. Following threads through code, science, books, cinema, and everything in between.",
		HomeGreeting:  "Hi, I’m",
		HomeIntro:     "A doctor with a wandering curiosity. This is my public commonplace book: notes on code, science, stories, and the rabbit holes in between.",
		AboutGreeting: "Hi, I’m",
		AboutIntro:    "A doctor by training.\nA curious person by default.",
		AboutBody:     defaultAbout,
		AboutImage:    "/static/img/about-desk.webp",
		AboutAlt:      "An open notebook and a clothbound book in window light",
	}
	raw, err := app.admin.GetSetting(sitePagesKey)
	if err != nil {
		return sitePages{}, err
	}
	if raw != "" {
		err = json.Unmarshal([]byte(raw), &pages)
	}
	return pages, err
}

func (app *application) addSitePages(w http.ResponseWriter, r *http.Request, data *templateData) bool {
	pages, err := app.loadSitePages()
	if err != nil {
		app.serverError(w, r, err)
		return false
	}
	data.Pages = pages
	switch r.URL.Path {
	case "/":
		data.PageBody = app.renderPageMarkdown(pages.HomeBody)
	case "/about":
		data.PageBody = app.renderPageMarkdown(pages.AboutBody)
	}
	return true
}

func (app *application) renderPageMarkdown(body string) template.HTML {
	html := markdown.FromMarkdown(body)
	return template.HTML(markdown.RewriteMediaURLs(html, app.mediaURL, app.hasMediaAsset))
}

func (app *application) renderSitePagesForm(w http.ResponseWriter, r *http.Request, code int, pages sitePages, message string) {
	data := app.newTemplateData(r)
	data.Pages = pages
	data.ErrorMessage = message
	app.render(w, r, code, "site_pages.tmpl", data)
}

func (app *application) editSitePages(w http.ResponseWriter, r *http.Request) {
	pages, err := app.loadSitePages()
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	app.renderSitePagesForm(w, r, http.StatusOK, pages, "")
}

func (app *application) saveSitePages(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	if err := r.ParseForm(); err != nil {
		app.clientError(w, r, http.StatusBadRequest)
		return
	}
	get := func(key string) string { return strings.TrimSpace(r.PostForm.Get(key)) }
	pages := sitePages{
		Author: get("author"), Bio: get("bio"), HomeGreeting: get("home_greeting"), HomeIntro: get("home_intro"), HomeBody: get("home_body"),
		AboutGreeting: get("about_greeting"), AboutIntro: get("about_intro"), AboutBody: get("about_body"), AboutImage: get("about_image"), AboutAlt: get("about_alt"),
	}
	raw, err := json.Marshal(pages)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	if pages.Author == "" || utf8.RuneCountInString(pages.Author) > 100 || utf8.RuneCountInString(pages.HomeGreeting) > 100 || utf8.RuneCountInString(pages.AboutGreeting) > 100 ||
		utf8.RuneCountInString(pages.Bio) > 500 || utf8.RuneCountInString(pages.HomeIntro) > 1000 || utf8.RuneCountInString(pages.AboutIntro) > 1000 ||
		utf8.RuneCountInString(pages.AboutAlt) > 300 || utf8.RuneCountInString(pages.HomeBody) > 8000 ||
		utf8.RuneCountInString(pages.AboutBody) > 12000 || len(raw) > 60_000 {
		app.renderSitePagesForm(w, r, http.StatusUnprocessableEntity, pages, "Enter an author name and keep the page text within the field limits.")
		return
	}
	if pages.AboutImage != "" && pages.AboutImage != "/static/img/about-desk.webp" && !uploadedImageURL(pages.AboutImage) {
		app.renderSitePagesForm(w, r, http.StatusUnprocessableEntity, pages, "Choose an image file for About.")
		return
	}

	app.contentMu.Lock()
	defer app.contentMu.Unlock()
	old, err := app.loadSitePages()
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	if err := app.publishMedia(r.Context(), pages.mediaBody()); err != nil {
		app.serverError(w, r, err)
		return
	}
	if err := app.admin.SetSetting(sitePagesKey, string(raw)); err != nil {
		app.serverError(w, r, err)
		return
	}
	app.cleanupRemovedMedia(r.Context(), old.mediaBody(), true)
	app.sessionManager.Put(r.Context(), "flash", "Site pages saved.")
	http.Redirect(w, r, "/admin/site-pages", http.StatusSeeOther)
}

func (pages sitePages) mediaBody() string {
	return pages.AboutImage + "\n" + pages.HomeBody + "\n" + pages.AboutBody
}

func uploadedImageURL(value string) bool {
	key, ok := strings.CutPrefix(value, "/media/")
	match := localMediaRef.FindString(value)
	return ok && match == value && allowedMedia[strings.ToLower(filepath.Ext(key))] == "image"
}
