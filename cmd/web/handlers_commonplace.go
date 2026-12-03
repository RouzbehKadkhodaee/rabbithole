package main

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"lets.go/internal/models"
	"lets.go/internal/validator"
)

func (app *application) timezone() *time.Location {
	if app.location == nil {
		return time.UTC
	}
	return app.location
}
func (app *application) localItems(items []models.LibraryItem) {
	for n := range items {
		items[n].Created = items[n].Created.In(app.timezone())
		items[n].Updated = items[n].Updated.In(app.timezone())
		if items[n].FinishedAt.Valid {
			items[n].FinishedAt.Time = items[n].FinishedAt.Time.In(app.timezone())
		}
	}
}
func (app *application) nowData(data *templateData) error {
	data.Spotify = app.spotify.Snapshot()
	data.SpotifyConfigured = app.spotify.Configured()
	data.SpotifyConnected = app.spotify.Connected()
	data.SpotifySharing = app.spotify.Sharing()
	if !data.Spotify.Updated.IsZero() {
		data.Spotify.Updated = data.Spotify.Updated.In(app.timezone())
	}
	if !data.Spotify.PlayedAt.IsZero() {
		data.Spotify.PlayedAt = data.Spotify.PlayedAt.In(app.timezone())
	}
	if app.library == nil {
		return nil
	}
	items, err := app.library.Now(time.Now().In(app.timezone()).AddDate(0, 0, -7).UTC())
	if err != nil {
		return err
	}
	app.localItems(items)
	for _, item := range items {
		if item.Updated.After(data.NowUpdated) {
			data.NowUpdated = item.Updated
		}
		switch item.Kind {
		case "book":
			data.ReadingItems = append(data.ReadingItems, item)
		case "film":
			data.FilmItems = append(data.FilmItems, item)
		case "project":
			data.ProjectItems = append(data.ProjectItems, item)
		case "podcast":
			data.PodcastItems = append(data.PodcastItems, item)
		}
	}
	return nil
}
func (app *application) about(w http.ResponseWriter, r *http.Request) {
	data := app.newTemplateData(r)
	if !app.addSitePages(w, r, &data) {
		return
	}
	if err := app.nowData(&data); err != nil {
		app.serverError(w, r, err)
		return
	}
	app.render(w, r, http.StatusOK, "about.tmpl", data)
}
func (app *application) now(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	data := app.newTemplateData(r)
	if err := app.nowData(&data); err != nil {
		app.serverError(w, r, err)
		return
	}
	app.render(w, r, http.StatusOK, "now.tmpl", data)
}
func validKind(kind string) string {
	switch kind {
	case "book", "film", "project", "podcast":
		return kind
	}
	return ""
}
func shelfURL(kind, status, order string) string {
	query := url.Values{}
	for key, value := range map[string]string{"kind": kind, "status": status, "sort": order} {
		if value != "" {
			query.Set(key, value)
		}
	}
	if encoded := query.Encode(); encoded != "" {
		return "/shelf?" + encoded
	}
	return "/shelf"
}

type shelfFilter struct {
	Label, URL string
	Count      int
	Active     bool
}

func (app *application) shelf(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	page := pageFromQuery(r)
	query := r.URL.Query()
	kind := validKind(query.Get("kind"))
	status, order := query.Get("status"), query.Get("sort")
	switch status {
	case "active", "finished", "paused", "abandoned":
	default:
		status = ""
	}
	switch order {
	case "rated", "finished":
	default:
		order = ""
	}
	items, total, err := app.library.List(true, kind, status, order, page, 12)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	counts, err := app.library.ShelfCounts()
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	byKind, byStatus := map[string]int{}, map[string]int{}
	for _, count := range counts {
		if status == "" || status == count.Status {
			byKind[count.Kind] += count.Count
			byKind[""] += count.Count
		}
		if kind == "" || kind == count.Kind {
			byStatus[count.Status] += count.Count
			byStatus[""] += count.Count
		}
	}
	app.localItems(items)
	data := app.newTemplateData(r)
	data.LibraryItems = items
	data.CurrentPage = page
	data.TotalPages = totalPages(total, 12)
	data.KindFilter, data.StatusFilter, data.SortFilter = kind, status, order
	for _, filter := range []struct{ key, label string }{{"", "Everything"}, {"book", "Books"}, {"film", "Films"}, {"podcast", "Podcasts"}, {"project", "Projects"}} {
		data.ShelfKinds = append(data.ShelfKinds, shelfFilter{filter.label, shelfURL(filter.key, status, order), byKind[filter.key], kind == filter.key})
	}
	for _, filter := range []struct{ key, label string }{{"", "All statuses"}, {"active", "In progress"}, {"finished", "Finished"}, {"paused", "On hold"}, {"abandoned", "Set aside"}} {
		data.ShelfStatuses = append(data.ShelfStatuses, shelfFilter{filter.label, shelfURL(kind, filter.key, order), byStatus[filter.key], status == filter.key})
	}
	app.render(w, r, http.StatusOK, "shelf.tmpl", data)
}

func (app *application) shelfItem(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id < 1 {
		app.notFound(w, r)
		return
	}
	item, err := app.library.Get(id, true)
	if err != nil {
		if errors.Is(err, models.ErrNoRecord) {
			app.notFound(w, r)
		} else {
			app.serverError(w, r, err)
		}
		return
	}
	page := pageFromQuery(r)
	updates, total, err := app.library.Updates(id, true, page)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	item.Updated = item.Updated.In(app.timezone())
	if item.FinishedAt.Valid {
		item.FinishedAt.Time = item.FinishedAt.Time.In(app.timezone())
	}
	for n := range updates {
		updates[n].Created = updates[n].Created.In(app.timezone())
	}
	data := app.newTemplateData(r)
	data.LibraryItem = item
	data.LibraryUpdates = updates
	data.CurrentPage = page
	data.TotalPages = totalPages(total, 30)
	data.Description = item.Title + " — notes and progress."
	app.render(w, r, http.StatusOK, "shelf_item.tmpl", data)
}

type libraryForm struct {
	ID                                                                                      int
	Kind, Title, Creator, CoverURL, Status, Progress, Total, Unit, Rating, FinishedOn, Note string
	Public, NotePublic, Spoiler                                                             bool
	validator.Validator
}

func formForItem(i models.LibraryItem) libraryForm {
	f := libraryForm{ID: i.ID, Kind: i.Kind, Title: i.Title, Creator: i.Creator, CoverURL: i.CoverURL, Status: i.Status, Progress: strconv.Itoa(i.Progress), Total: strconv.Itoa(i.Total), Unit: i.Unit, Public: i.Public, NotePublic: true}
	if i.Rating.Valid {
		f.Rating = strconv.FormatFloat(i.Rating.Float64, 'f', 1, 64)
	}
	if i.FinishedAt.Valid {
		f.FinishedOn = i.FinishedAt.Time.Format("2006-01-02")
	}
	return f
}
func (app *application) renderLibraryForm(w http.ResponseWriter, r *http.Request, status int, f libraryForm) {
	data := app.newTemplateData(r)
	data.Form = f
	app.render(w, r, status, "library_form.tmpl", data)
}
func (app *application) libraryNew(w http.ResponseWriter, r *http.Request) {
	app.renderLibraryForm(w, r, http.StatusOK, libraryForm{Kind: "book", Status: "active", Progress: "0", Total: "0", Unit: "chapters", Public: true, NotePublic: true})
}
func (app *application) libraryEdit(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id < 1 {
		app.notFound(w, r)
		return
	}
	item, err := app.library.Get(id, false)
	if err != nil {
		app.notFound(w, r)
		return
	}
	item.FinishedAt.Time = item.FinishedAt.Time.In(app.timezone())
	app.renderLibraryForm(w, r, http.StatusOK, formForItem(item))
}
func (app *application) librarySave(w http.ResponseWriter, r *http.Request) {
	app.contentMu.Lock()
	defer app.contentMu.Unlock()
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		app.clientError(w, r, http.StatusBadRequest)
		return
	}
	f := libraryForm{Kind: r.PostForm.Get("kind"), Title: strings.TrimSpace(r.PostForm.Get("title")), Creator: strings.TrimSpace(r.PostForm.Get("creator")), CoverURL: strings.TrimSpace(r.PostForm.Get("cover_url")), Status: r.PostForm.Get("status"), Progress: r.PostForm.Get("progress"), Total: r.PostForm.Get("total"), Unit: r.PostForm.Get("unit"), Rating: r.PostForm.Get("rating"), FinishedOn: r.PostForm.Get("finished_on"), Note: strings.TrimSpace(r.PostForm.Get("note")), Public: r.PostForm.Get("public") == "1", NotePublic: r.PostForm.Get("note_public") == "1", Spoiler: r.PostForm.Get("spoiler") == "1"}
	var old models.LibraryItem
	if r.PathValue("id") != "" {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil || id < 1 {
			app.notFound(w, r)
			return
		}
		f.ID = id
		old, err = app.library.Get(id, false)
		if err != nil {
			app.notFound(w, r)
			return
		}
	}
	progress, err := strconv.Atoi(f.Progress)
	if err != nil {
		f.AddFieldError("form", "Enter a whole number for progress.")
	}
	total, err := strconv.Atoi(f.Total)
	if err != nil {
		f.AddFieldError("form", "Enter a whole number for the total, or 0 if unknown.")
	}
	if f.Unit == "percent" {
		total = 100
		f.Total = "100"
	}
	if f.Kind == "film" {
		f.Unit = "percent"
		total = 100
		if f.Status == "finished" {
			progress = 100
		} else {
			progress = 0
		}
	}
	i := models.LibraryItem{ID: f.ID, Kind: f.Kind, Title: f.Title, Creator: f.Creator, CoverURL: f.CoverURL, Status: f.Status, Progress: progress, Total: total, Unit: f.Unit, Public: f.Public, FinishedAt: old.FinishedAt}
	if strings.TrimSpace(f.Rating) != "" {
		rating, err := strconv.ParseFloat(f.Rating, 64)
		if err != nil {
			f.AddFieldError("form", "Enter a rating from 0 to 5.")
		} else {
			i.Rating = sql.NullFloat64{Float64: rating, Valid: true}
		}
	}
	if f.FinishedOn != "" {
		at, err := time.ParseInLocation("2006-01-02", f.FinishedOn, app.timezone())
		if err != nil || at.After(time.Now()) {
			f.AddFieldError("form", "Choose a valid date, no later than today.")
		} else if !old.FinishedAt.Valid || f.FinishedOn != old.FinishedAt.Time.In(app.timezone()).Format("2006-01-02") {
			i.FinishedAt = sql.NullTime{Time: at.UTC(), Valid: true}
		}
	}
	if i.CoverURL != "" && i.CoverURL != old.CoverURL && !uploadedImageURL(i.CoverURL) {
		f.AddFieldError("form", "Choose an image file for the cover.")
	}
	if err := models.ValidateLibrary(i, f.Note); err != nil {
		f.AddFieldError("form", err.Error())
	}
	if !f.Valid() {
		app.renderLibraryForm(w, r, http.StatusUnprocessableEntity, f)
		return
	}
	if i.Public {
		if err := app.publishMedia(r.Context(), i.CoverURL); err != nil {
			app.serverError(w, r, err)
			return
		}
	}
	id, err := app.library.SaveItem(i, f.Note, f.NotePublic, f.Spoiler)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	app.cleanupRemovedMedia(r.Context(), old.CoverURL, true)
	app.sessionManager.Put(r.Context(), "flash", "Saved to your shelf.")
	http.Redirect(w, r, fmt.Sprintf("/admin/now?item=%d", id), http.StatusSeeOther)
}
func (app *application) adminNow(w http.ResponseWriter, r *http.Request) {
	items, _, err := app.library.List(false, "", "", "", 1, 500)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	app.localItems(items)
	data := app.newTemplateData(r)
	data.LibraryItems = items
	data.SpotifyConfigured = app.spotify.Configured()
	data.SpotifyConnected = app.spotify.Connected()
	data.SpotifySharing = app.spotify.Sharing()
	if id, err := strconv.Atoi(r.URL.Query().Get("item")); err == nil {
		for _, item := range items {
			if item.ID == id {
				data.LibraryItem = item
				break
			}
		}
	}
	f := formForItem(data.LibraryItem)
	f.NotePublic = true
	if raw := app.sessionManager.PopString(r.Context(), "library_update_draft"); raw != "" {
		if draft, err := url.ParseQuery(raw); err == nil && draft.Get("id") == strconv.Itoa(data.LibraryItem.ID) {
			data.RestoredProgressDraft = true
			if draft.Has("progress") {
				f.Progress = draft.Get("progress")
			}
			if draft.Has("status") {
				f.Status = draft.Get("status")
			}
			if draft.Has("rating") {
				f.Rating = draft.Get("rating")
			}
			f.Note = draft.Get("note")
			f.NotePublic = draft.Get("note_public") == "1"
			f.Spoiler = draft.Get("spoiler") == "1"
		}
	}
	data.Form = f
	app.render(w, r, http.StatusOK, "commonplace.tmpl", data)
}
func (app *application) adminProgressUpdate(w http.ResponseWriter, r *http.Request) {
	app.contentMu.Lock()
	defer app.contentMu.Unlock()
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		app.clientError(w, r, http.StatusBadRequest)
		return
	}
	id, err := strconv.Atoi(r.PostForm.Get("id"))
	if err != nil || id < 1 {
		app.clientError(w, r, http.StatusBadRequest)
		return
	}
	i, err := app.library.Get(id, false)
	if err != nil {
		app.notFound(w, r)
		return
	}
	old := i
	fail := func(msg string) {
		app.sessionManager.Put(r.Context(), "flash_error", msg)
		draft := url.Values{}
		for _, key := range []string{"id", "progress", "status", "rating", "note", "note_public", "spoiler"} {
			if r.PostForm.Has(key) {
				draft.Set(key, r.PostForm.Get(key))
			}
		}
		app.sessionManager.Put(r.Context(), "library_update_draft", draft.Encode())
		http.Redirect(w, r, fmt.Sprintf("/admin/now?item=%d", id), http.StatusSeeOther)
	}
	if raw := strings.TrimSpace(r.PostForm.Get("progress")); raw != "" && i.Kind != "film" {
		value, err := strconv.Atoi(raw)
		if err != nil {
			fail("Enter a whole number for progress; your note was not saved.")
			return
		}
		i.Progress = value
	}
	if raw := r.PostForm.Get("status"); raw != "" {
		i.Status = raw
	}
	if raw := strings.TrimSpace(r.PostForm.Get("rating")); raw != "" {
		rating, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			fail("Enter a rating from 0 to 5; your note was not saved.")
			return
		}
		i.Rating = sql.NullFloat64{Float64: rating, Valid: true}
	}
	if i.Kind == "film" && i.Status != old.Status {
		i.Unit = "percent"
		i.Total = 100
		if i.Status == "finished" {
			i.Progress = 100
		} else {
			i.Progress = 0
		}
	}
	if i.Status == "finished" && i.Status != old.Status && i.Total > 0 {
		i.Progress = i.Total
	}
	note := strings.TrimSpace(r.PostForm.Get("note"))
	if err := models.ValidateLibrary(i, note); err != nil {
		fail(err.Error() + " Your note was not saved.")
		return
	}
	if note == "" && !i.ProgressChangedFrom(old) {
		app.sessionManager.Put(r.Context(), "flash", "No changes to save.")
		http.Redirect(w, r, fmt.Sprintf("/admin/now?item=%d", id), http.StatusSeeOther)
		return
	}
	if _, err := app.library.SaveItem(i, note, r.PostForm.Get("note_public") == "1", r.PostForm.Get("spoiler") == "1"); err != nil {
		app.serverError(w, r, err)
		return
	}
	app.sessionManager.Put(r.Context(), "flash", "Progress updated. Your earlier notes are still here.")
	http.Redirect(w, r, fmt.Sprintf("/admin/now?item=%d", id), http.StatusSeeOther)
}
func (app *application) libraryDelete(w http.ResponseWriter, r *http.Request) {
	app.contentMu.Lock()
	defer app.contentMu.Unlock()
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id < 1 {
		app.notFound(w, r)
		return
	}
	item, err := app.library.Get(id, false)
	if err != nil {
		app.notFound(w, r)
		return
	}
	if err := app.library.Delete(id); err != nil {
		app.serverError(w, r, err)
		return
	}
	app.cleanupRemovedMedia(r.Context(), item.CoverURL, false)
	app.sessionManager.Put(r.Context(), "flash", "Removed from your shelf.")
	http.Redirect(w, r, "/admin/now", http.StatusSeeOther)
}

func (app *application) libraryHistory(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id < 1 {
		app.notFound(w, r)
		return
	}
	item, err := app.library.Get(id, false)
	if err != nil {
		app.notFound(w, r)
		return
	}
	page := pageFromQuery(r)
	updates, total, err := app.library.Updates(id, false, page)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	for n := range updates {
		updates[n].Created = updates[n].Created.In(app.timezone())
	}
	data := app.newTemplateData(r)
	data.LibraryItem = item
	data.LibraryUpdates = updates
	data.CurrentPage = page
	data.TotalPages = totalPages(total, 30)
	app.render(w, r, http.StatusOK, "library_history.tmpl", data)
}
