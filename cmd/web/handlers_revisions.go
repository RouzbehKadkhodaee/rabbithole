package main

import (
	"errors"
	"html/template"
	"net/http"
	"strconv"

	"lets.go/internal/markdown"
	"lets.go/internal/models"
)

// postIDFromPath reads the {id} path value, 404-ing on garbage.
func (app *application) postIDFromPath(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id < 1 {
		http.NotFound(w, r)
		return 0, false
	}
	return id, true
}

// postRevisions lists the stored snapshots of a post, newest first.
func (app *application) postRevisions(w http.ResponseWriter, r *http.Request) {
	id, ok := app.postIDFromPath(w, r)
	if !ok {
		return
	}

	post, err := app.posts.Get(id)
	if err != nil {
		if errors.Is(err, models.ErrNoRecord) {
			app.notFound(w, r)
		} else {
			app.serverError(w, r, err)
		}
		return
	}

	revs, err := app.posts.Revisions(id)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	for i := range revs {
		revs[i].Created = revs[i].Created.In(app.timezone())
	}

	data := app.newTemplateData(r)
	data.Post = post
	data.Revisions = revs
	app.render(w, r, http.StatusOK, "revisions.tmpl", data)
}

// revisionView renders one stored snapshot read-only, styled like the
// published post so the restore decision can be made with full context.
func (app *application) revisionView(w http.ResponseWriter, r *http.Request) {
	id, ok := app.postIDFromPath(w, r)
	if !ok {
		return
	}
	rid, err := strconv.ParseInt(r.PathValue("rid"), 10, 64)
	if err != nil || rid < 1 {
		http.NotFound(w, r)
		return
	}

	rev, err := app.posts.GetRevision(id, rid)
	if err != nil {
		if errors.Is(err, models.ErrNoRecord) {
			app.notFound(w, r)
		} else {
			app.serverError(w, r, err)
		}
		return
	}

	rev.Created = rev.Created.In(app.timezone())

	data := app.newTemplateData(r)
	data.Post = models.Post{
		ID:    rev.PostID,
		Title: rev.Title,
		Intro: rev.Intro,
		Slug:  rev.Slug,
	}
	data.Revision = rev
	data.Content = template.HTML(markdown.Render(rev.Body))
	app.render(w, r, http.StatusOK, "revision_view.tmpl", data)
}

// revisionRestore applies a stored snapshot to the post.
func (app *application) revisionRestore(w http.ResponseWriter, r *http.Request) {
	app.contentMu.Lock()
	defer app.contentMu.Unlock()

	id, ok := app.postIDFromPath(w, r)
	if !ok {
		return
	}
	rid, err := strconv.ParseInt(r.PathValue("rid"), 10, 64)
	if err != nil || rid < 1 {
		http.NotFound(w, r)
		return
	}

	if err := app.posts.RestoreRevision(id, rid); err != nil {
		if errors.Is(err, models.ErrNoRecord) {
			app.notFound(w, r)
		} else {
			app.serverError(w, r, err)
		}
		return
	}

	app.invalidateRenders()
	app.sessionManager.Put(r.Context(), "flash", "Revision restored.")
	http.Redirect(w, r, "/admin/posts/"+strconv.Itoa(id)+"/edit", http.StatusSeeOther)
}