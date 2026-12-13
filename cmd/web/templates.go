package main

import (
	"database/sql"
	"html/template"
	"io/fs"
	"net/url"
	"path"
	"strconv"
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
	FlashError                                                        string
	CSRF                                                              string
	IsAdmin                                                           bool
	HasAvatar                                                         bool
	AvatarVersion                                                     string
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
	// Revision/Revisions back the post history pages.
	Revision  models.Revision
	Revisions []models.Revision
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
	PostCounts                models.PostCounts

	// Media library and security pages
	MediaItems      []mediaLibraryItem
	MediaTotal      int64
	MediaInUseCount int
	UnusedCount     int
	MediaFilter     string
	LoginEvents     []models.LoginEvent
	TOTPEnabled     bool
	TOTPQR          template.URL
	TOTPSecret      string

	ErrorStatus  int
	ErrorTitle   string
	ErrorMessage string

	// Form holds whichever form struct the page needs; it must always
	// be set to a struct value (never left nil) when rendering a page
	// with a form on it.
	Form any
}

type mediaUsage struct {
	Label string
	URL   string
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
	UsedBy       []mediaUsage
}

type imageUploadField struct {
	ID, Name, Label, URL string
}

var functions = template.FuncMap{
	"imageField": func(id, name, label, url string) imageUploadField {
		return imageUploadField{ID: id, Name: name, Label: label, URL: url}
	},
	"humanDate":     humanDate,
	"humanDateTime": humanDateTime,
	"hasPrefix":     strings.HasPrefix,
	"add":       func(a, b int) int { return a + b },
	"byteSize":  byteSize,
	"pageURL": func(kind, q, status, sort string, page int) string {
		var parts []string
		if kind != "" {
			parts = append(parts, "kind="+url.QueryEscape(kind))
		}
		if q != "" {
			parts = append(parts, "q="+url.QueryEscape(q))
		}
		if status != "" {
			parts = append(parts, "status="+url.QueryEscape(status))
		}
		if sort != "" {
			parts = append(parts, "sort="+url.QueryEscape(sort))
		}
		if page > 1 {
			parts = append(parts, "page="+strconv.Itoa(page))
		}
		if len(parts) == 0 {
			return "?"
		}
		return "?" + strings.Join(parts, "&")
	},
	"uaSummary": summarizeUserAgent,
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

// humanDateTime formats a time.Time with date and clock time, used for
// revision snapshots where the exact moment matters.
func humanDateTime(t time.Time) string {
	return t.Format("02 Jan 2006 · 15:04")
}

func summarizeUserAgent(ua string) string {
	if ua == "" {
		return "Unknown"
	}
	browser := "Browser"
	switch {
	case strings.Contains(ua, "Edg/"):
		browser = "Edge"
	case strings.Contains(ua, "OPR/") || strings.Contains(ua, "Opera"):
		browser = "Opera"
	case strings.Contains(ua, "Firefox/"):
		browser = "Firefox"
	case strings.Contains(ua, "Chrome/") || strings.Contains(ua, "CriOS/"):
		browser = "Chrome"
	case strings.Contains(ua, "Safari/") && !strings.Contains(ua, "Chrome"):
		browser = "Safari"
	case strings.Contains(ua, "curl/"):
		return "curl"
	}
	osName := ""
	switch {
	case strings.Contains(ua, "iPhone") || strings.Contains(ua, "iPad"):
		osName = "iOS"
	case strings.Contains(ua, "Android"):
		osName = "Android"
	case strings.Contains(ua, "Mac OS X") || strings.Contains(ua, "Macintosh"):
		osName = "macOS"
	case strings.Contains(ua, "Windows"):
		osName = "Windows"
	case strings.Contains(ua, "Linux"):
		osName = "Linux"
	}
	if osName != "" {
		return browser + " · " + osName
	}
	return browser
}
