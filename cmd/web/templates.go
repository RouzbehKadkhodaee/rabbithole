package main

import (
	"database/sql"
	"html/template"
	"io/fs"
	"path"
	"strings"
	"time"

	"lets.go/internal/markdown"
	"lets.go/internal/models"
	"lets.go/internal/spotify"
	"lets.go/ui"
)

// templateData is the holding structure for any dynamic data that we
// pass to our HTML templates.
type templateData struct {
	CurrentYear                                                       int
	SiteName                                                          string
	SiteURL                                                           string
	SiteDescription                                                   string
	CanonicalURL                                                      string
	OGImage                                                           string
	Path                                                              string
	Flash                                                             string
	CSRF                                                              string
	IsAdmin                                                           bool
	HasAvatar                                                         bool
	AssetVersion                                                      string
	Description                                                       string
	ContactEmail, GitHubURL, SiteIcon, SiteTimeZone                   string
	LibraryItems, ReadingItems, FilmItems, ProjectItems, PodcastItems []models.LibraryItem
	LibraryItem                                                       models.LibraryItem
	LibraryUpdates                                                    []models.LibraryUpdate
	KindFilter                                                        string
	NowUpdated                                                        time.Time
	Spotify                                                           spotify.View
	SpotifyConfigured, SpotifyConnected, SpotifySharing               bool

	Pages                 sitePages
	RestoredProgressDraft bool
	PageBody              template.HTML

	Post models.Post
	// Posts backs list views (home, tag, search, admin dashboard).
	Posts        []models.Post
	PrevPost     *models.Post
	NextPost     *models.Post
	RelatedPosts []models.Post
	Headings     []markdown.Heading
	Content      template.HTML // rendered body of the viewed post
	Preview      template.HTML // initial content of the editor
	Tag          models.Tag
	Tags         []models.TagCount
	// TagNames feeds the editor's tag autocomplete.
	TagNames    []string
	MaxPostTags int

	Query                     string
	SearchCount               int
	SearchHits                []models.SearchHit
	CurrentPage               int
	TotalPages                int
	StatusFilter              string
	SortFilter                string
	ShelfKinds, ShelfStatuses []shelfFilter
	ShowPostUpdated           bool

	// Media library and security pages
	MediaItems  []mediaLibraryItem
	MediaTotal  int64
	UnusedCount int
	LoginEvents []models.LoginEvent
	TOTPEnabled bool
	TOTPQR      template.URL
	TOTPSecret  string

	ErrorStatus  int
	ErrorTitle   string
	ErrorMessage string

	// Form holds whichever form struct the page needs; it must always
	// be set to a struct value (never left nil) when rendering a page
	// with a form on it.
	Form any
}

type mediaLibraryItem struct {
	Key          string
	URL          string
	Kind         string
	Size         string
	ModTime      time.Time
	VariantCount int
	InUse        bool
	IsOrphan     bool
}

type imageUploadField struct {
	ID, Name, Label, URL string
}

var functions = template.FuncMap{
	"imageField": func(id, name, label, url string) imageUploadField {
		return imageUploadField{ID: id, Name: name, Label: label, URL: url}
	},
	"humanDate": humanDate,
	"hasPrefix": strings.HasPrefix,
	"add":       func(a, b int) int { return a + b },
	"byteSize":  byteSize,
}

func newTemplateCache() (map[string]*template.Template, error) {
	cache := map[string]*template.Template{}

	shared, err := template.New("base").Funcs(functions).ParseFS(ui.Files,
		"html/base.tmpl", "html/partials/*.tmpl")
	if err != nil {
		return nil, err
	}

	for _, pattern := range []string{"html/pages/*.tmpl", "html/pages/admin/*.tmpl"} {
		pages, err := fs.Glob(ui.Files, pattern)
		if err != nil {
			return nil, err
		}
		for _, page := range pages {
			ts, err := shared.Clone()
			if err != nil {
				return nil, err
			}
			if _, err := ts.ParseFS(ui.Files, page); err != nil {
				return nil, err
			}
			cache[path.Base(page)] = ts
		}
	}

	return cache, nil
}

// humanDate formats a date for display. It accepts either a time.Time
// or a sql.NullTime (so templates can pass post dates straight in).
func humanDate(t any) string {
	switch v := t.(type) {
	case time.Time:
		return v.Format("02 Jan 2006")
	case sql.NullTime:
		if v.Valid {
			return v.Time.Format("02 Jan 2006")
		}
	}

	return ""
}
