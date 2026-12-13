package main

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"lets.go/internal/markdown"
	"lets.go/internal/media"
	"lets.go/internal/models"
	"lets.go/internal/storage"
	"lets.go/internal/totp"
	"lets.go/internal/validator"
)

const (
	maxImageSize  = 32 << 20  // intake limit; images are shrunk on upload
	maxAvatarSize = 8 << 20   //
	maxVideoSize  = 64 << 20  //
	maxBodySize   = 5_000_000 // editor HTML
)

// --------------------------------------------------------------------
// Authentication

type adminLoginForm struct {
	Password            string `schema:"password"`
	Code                string `schema:"code"`
	validator.Validator `schema:"-"`
}

func (app *application) verifyAdminPassword(candidate string) bool {
	if hash, err := app.admin.GetSetting("admin_password_hash"); err == nil && hash != "" {
		return bcrypt.CompareHashAndPassword([]byte(hash), []byte(candidate)) == nil
	}
	if app.adminPasswordHash != "" {
		return bcrypt.CompareHashAndPassword([]byte(app.adminPasswordHash), []byte(candidate)) == nil
	}
	return passwordsMatch(candidate, app.adminPassword)
}

func (app *application) isTOTPEnabled() (bool, string) {
	enabled, err := app.admin.GetSetting("totp_enabled")
	if err != nil || enabled != "1" {
		return false, ""
	}
	secret, err := app.admin.GetSetting("totp_secret")
	if err != nil || secret == "" {
		return false, ""
	}
	return true, secret
}

func (app *application) adminLogin(w http.ResponseWriter, r *http.Request) {
	if app.isAuthenticated(r) {
		http.Redirect(w, r, "/admin/", http.StatusSeeOther)
		return
	}

	data := app.newTemplateData(r)
	data.Form = adminLoginForm{}
	app.render(w, r, http.StatusOK, "login.tmpl", data)
}

func (app *application) adminLoginPost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)

	ip := app.clientIP(r)
	ua := r.UserAgent()

	var form adminLoginForm

	if ok, wait := app.loginLimiter.allow(ip); !ok {
		_ = app.admin.RecordLoginEvent(ip, ua, false, "rate_limited")
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		form.AddFieldError("password", fmt.Sprintf("Too many attempts. Try again in %d minutes.", int(wait.Minutes())+1))

		data := app.newTemplateData(r)
		data.Form = form
		app.render(w, r, http.StatusTooManyRequests, "login.tmpl", data)
		return
	}

	if err := app.decoderPostForm(r, &form); err != nil {
		app.clientError(w, r, http.StatusBadRequest)
		return
	}

	form.CheckField(validator.NotBlank(form.Password), "password", "Password is required")

	if form.Valid() && !app.verifyAdminPassword(form.Password) {
		app.loginLimiter.fail(ip)
		_ = app.admin.RecordLoginEvent(ip, ua, false, "bad_password")
		app.logger.Warn("failed admin login", "ip", ip)
		form.AddFieldError("password", "Incorrect password")
	}

	if !form.Valid() {
		form.Password = ""

		data := app.newTemplateData(r)
		data.Form = form
		app.render(w, r, http.StatusUnprocessableEntity, "login.tmpl", data)
		return
	}

	app.loginLimiter.reset(ip)

	// Rotate the session ID on login so a pre-authentication session
	// can never be reused.
	if err := app.sessionManager.RenewToken(r.Context()); err != nil {
		app.serverError(w, r, err)
		return
	}

	if enabled, _ := app.isTOTPEnabled(); enabled {
		app.sessionManager.Put(r.Context(), "totpPending", true)
		http.Redirect(w, r, "/admin/login/totp", http.StatusSeeOther)
		return
	}

	_ = app.admin.RecordLoginEvent(ip, ua, true, "ok")
	app.sessionManager.Put(r.Context(), "isAuthenticated", true)
	app.sessionManager.Put(r.Context(), "sessionEpoch", app.currentSessionEpoch())
	app.sessionManager.Put(r.Context(), "flash", "Welcome back!")

	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

func (app *application) adminLoginTOTP(w http.ResponseWriter, r *http.Request) {
	if app.isAuthenticated(r) {
		http.Redirect(w, r, "/admin/", http.StatusSeeOther)
		return
	}
	if !app.sessionManager.GetBool(r.Context(), "totpPending") {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}

	data := app.newTemplateData(r)
	data.Form = adminLoginForm{}
	app.render(w, r, http.StatusOK, "login_totp.tmpl", data)
}

func (app *application) adminLoginTOTPPost(w http.ResponseWriter, r *http.Request) {
	if !app.sessionManager.GetBool(r.Context(), "totpPending") {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	ip := app.clientIP(r)
	ua := r.UserAgent()

	var form adminLoginForm
	if ok, wait := app.loginLimiter.allow(ip); !ok {
		_ = app.admin.RecordLoginEvent(ip, ua, false, "totp_rate_limited")
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		form.AddFieldError("code", fmt.Sprintf("Too many attempts. Try again in %d minutes.", int(wait.Minutes())+1))
		data := app.newTemplateData(r)
		data.Form = form
		app.render(w, r, http.StatusTooManyRequests, "login_totp.tmpl", data)
		return
	}

	if err := app.decoderPostForm(r, &form); err != nil {
		app.clientError(w, r, http.StatusBadRequest)
		return
	}

	form.CheckField(validator.NotBlank(form.Code), "code", "Verification code is required")

	enabled, secret := app.isTOTPEnabled()
	if !enabled {
		app.sessionManager.Remove(r.Context(), "totpPending")
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}

	if form.Valid() && !totp.Verify(secret, form.Code, time.Now()) {
		app.loginLimiter.fail(ip)
		_ = app.admin.RecordLoginEvent(ip, ua, false, "bad_totp")
		form.AddFieldError("code", "Invalid or expired code")
	}

	if !form.Valid() {
		form.Code = ""
		data := app.newTemplateData(r)
		data.Form = form
		app.render(w, r, http.StatusUnprocessableEntity, "login_totp.tmpl", data)
		return
	}

	app.loginLimiter.reset(ip)
	if err := app.sessionManager.RenewToken(r.Context()); err != nil {
		app.serverError(w, r, err)
		return
	}
	app.sessionManager.Remove(r.Context(), "totpPending")
	app.sessionManager.Put(r.Context(), "isAuthenticated", true)
	app.sessionManager.Put(r.Context(), "sessionEpoch", app.currentSessionEpoch())
	app.sessionManager.Put(r.Context(), "flash", "Welcome back!")
	_ = app.admin.RecordLoginEvent(ip, ua, true, "ok_2fa")

	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

func (app *application) adminLogoutPost(w http.ResponseWriter, r *http.Request) {
	if err := app.sessionManager.Destroy(r.Context()); err != nil {
		app.serverError(w, r, err)
		return
	}

	app.sessionManager.Put(r.Context(), "flash", "You have been logged out.")
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// --------------------------------------------------------------------
// Dashboard

func (app *application) adminDashboard(w http.ResponseWriter, r *http.Request) {
	page := pageFromQuery(r)
	q := strings.TrimSpace(r.URL.Query().Get("q"))

	status := r.URL.Query().Get("status")
	switch status {
	case models.StatusDraft, models.StatusPublished, "scheduled", models.StatusArchived:
	default:
		status = ""
	}

	posts, total, err := app.posts.ListAdmin(status, q, page, 20)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	for i := range posts {
		posts[i].RTL = markdown.FirstStrongIsRTL(posts[i].Title)
	}
	counts, err := app.posts.AdminStatusCounts()
	if err != nil {
		app.serverError(w, r, err)
		return
	}

	data := app.newTemplateData(r)
	data.Posts = posts
	data.StatusFilter = status
	data.Query = q
	data.PostCounts = counts
	data.CurrentPage = page
	data.TotalPages = totalPages(total, 20)

	app.render(w, r, http.StatusOK, "dashboard.tmpl", data)
}

// --------------------------------------------------------------------
// Post create / edit form

type postForm struct {
	Title               string `schema:"title"`
	Slug                string `schema:"slug"`
	Intro               string `schema:"intro"`
	Body                string `schema:"body"`
	Tags                string `schema:"tags"`
	PublishAt           string `schema:"publish_at"`
	Action              string `schema:"action"` // save | publish | unpublish | archive | delete
	validator.Validator `schema:"-"`
}

func (app *application) validatePostForm(form *postForm) {
	if err := models.ValidateTags(form.Tags); err != nil {
		form.AddFieldError("tags", err.Error())
	}
	form.CheckField(validator.NotBlank(form.Title), "title", "Give your post a title")
	form.CheckField(validator.MaxChars(form.Intro, 400), "intro", "Introduction cannot be more than 400 characters")
	form.CheckField(validator.MaxChars(form.Title, 200), "title", "Title cannot be more than 200 characters")
	form.CheckField(validator.MaxChars(form.Slug, 191), "slug", "Slug cannot be more than 191 characters")
	form.CheckField(utf8.RuneCountInString(form.Body) <= 2_000_000, "body", "This post is too long")
	if strings.TrimSpace(form.PublishAt) != "" {
		if _, err := app.parsePublishAt(form.PublishAt); err != nil {
			form.AddFieldError("publish_at", "Invalid publish date/time format")
		}
	}
}

func (app *application) parsePublishAt(raw string) (sql.NullTime, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return sql.NullTime{}, nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return sql.NullTime{Time: t.UTC(), Valid: true}, nil
	}
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, raw, app.timezone()); err == nil {
			return sql.NullTime{Time: t.UTC(), Valid: true}, nil
		}
	}
	return sql.NullTime{}, fmt.Errorf("invalid timestamp")
}

func (app *application) formatPublishAtInput(nt sql.NullTime) string {
	if !nt.Valid {
		return ""
	}
	return nt.Time.In(app.timezone()).Format("2006-01-02T15:04")
}

// cleanBody sanitizes editor HTML before it is stored. Markdown bodies
// are stored as typed; they are sanitized whenever they are rendered.
func cleanBody(body string) string {
	if markdown.IsHTML(body) {
		return markdown.Sanitize(body)
	}

	return body
}

// editorData builds the template data shared by every render of the
// post editor.
func (app *application) editorData(r *http.Request, post models.Post, form postForm) (templateData, error) {
	names, err := app.posts.AllTagNames()
	if err != nil {
		return templateData{}, err
	}

	data := app.newTemplateData(r)
	data.Post = post
	data.Form = form
	data.TagNames = names
	data.Preview = template.HTML(markdown.RenderEditable(form.Body))

	return data, nil
}

func (app *application) renderEditor(w http.ResponseWriter, r *http.Request, status int, post models.Post, form postForm) {
	data, err := app.editorData(r, post, form)
	if err != nil {
		app.serverError(w, r, err)
		return
	}

	app.render(w, r, status, "post_form.tmpl", data)
}

func (app *application) postFormNew(w http.ResponseWriter, r *http.Request) {
	app.renderEditor(w, r, http.StatusOK, models.Post{}, postForm{})
}

func (app *application) postFormNewPost(w http.ResponseWriter, r *http.Request) {
	app.contentMu.Lock()
	defer app.contentMu.Unlock()
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)

	var form postForm
	if err := app.decoderPostForm(r, &form); err != nil {
		app.logger.Warn("form decode failed", "err", err.Error())
		app.clientError(w, r, http.StatusBadRequest)
		return
	}

	form.Body = cleanBody(form.Body)
	app.validatePostForm(&form)

	if !form.Valid() {
		app.renderEditor(w, r, http.StatusUnprocessableEntity, models.Post{}, form)
		return
	}

	publishAt, _ := app.parsePublishAt(form.PublishAt)

	status := models.StatusDraft
	if form.Action == "publish" {
		status = models.StatusPublished
	}

	if status == models.StatusPublished {
		if err := app.publishMedia(r.Context(), form.Body); err != nil {
			app.serverError(w, r, err)
			return
		}
	}
	id, err := app.posts.Insert(form.Title, form.Body, status, form.Tags, form.Intro)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	if strings.TrimSpace(form.Slug) != "" {
		if _, err := app.posts.UpdateSlug(id, form.Slug); err != nil {
			app.serverError(w, r, err)
			return
		}
	}
	if publishAt.Valid {
		if err := app.posts.SetPublishAt(id, publishAt); err != nil {
			app.serverError(w, r, err)
			return
		}
	}

	if status == models.StatusPublished {
		if publishAt.Valid && publishAt.Time.After(time.Now().UTC()) {
			app.sessionManager.Put(r.Context(), "flash", "Post scheduled.")
		} else {
			app.sessionManager.Put(r.Context(), "flash", "Post published.")
		}
	} else {
		app.sessionManager.Put(r.Context(), "flash", "Draft saved.")
	}

	http.Redirect(w, r, fmt.Sprintf("/admin/posts/%d/edit", id), http.StatusSeeOther)
}

func (app *application) postFormEdit(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id < 1 {
		http.NotFound(w, r)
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

	app.renderEditor(w, r, http.StatusOK, post, postForm{
		Title:     post.Title,
		Slug:      post.Slug,
		Intro:     post.Intro,
		Body:      post.Body,
		Tags:      joinTagNames(post.Tags),
		PublishAt: app.formatPublishAtInput(post.PublishAt),
	})
}

func (app *application) postFormEditPost(w http.ResponseWriter, r *http.Request) {
	app.contentMu.Lock()
	defer app.contentMu.Unlock()
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id < 1 {
		http.NotFound(w, r)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)

	var form postForm
	if err := app.decoderPostForm(r, &form); err != nil {
		app.logger.Warn("form decode failed", "err", err.Error())
		app.clientError(w, r, http.StatusBadRequest)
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

	// Deleting needs no valid title or body.
	if form.Action == "delete" {
		if err := app.deletePostAndMedia(r.Context(), id); err != nil {
			app.serverError(w, r, err)
			return
		}

		app.sessionManager.Put(r.Context(), "flash", "Post deleted.")
		http.Redirect(w, r, "/admin/", http.StatusSeeOther)
		return
	}

	form.Body = cleanBody(form.Body)
	app.validatePostForm(&form)

	if !form.Valid() {
		app.renderEditor(w, r, http.StatusUnprocessableEntity, post, form)
		return
	}

	publishAt, _ := app.parsePublishAt(form.PublishAt)

	if form.Action == "publish" || (post.Status == models.StatusPublished && form.Action != "unpublish" && form.Action != "archive") {
		if err := app.publishMedia(r.Context(), form.Body); err != nil {
			app.serverError(w, r, err)
			return
		}
	}
	// Snapshot the pre-edit state so this save can be undone from History.
	if err := app.posts.SnapshotRevision(id); err != nil {
		app.serverError(w, r, err)
		return
	}
	if err := app.posts.Update(id, form.Title, form.Body, form.Tags, form.Intro); err != nil {
		app.serverError(w, r, err)
		return
	}
	if slug := strings.TrimSpace(form.Slug); slug != "" && slug != post.Slug {
		if _, err := app.posts.UpdateSlug(id, slug); err != nil {
			app.serverError(w, r, err)
			return
		}
	}
	if err := app.posts.SetPublishAt(id, publishAt); err != nil {
		app.serverError(w, r, err)
		return
	}

	flash := "Changes saved."

	switch form.Action {
	case "publish":
		err = app.posts.SetStatus(id, models.StatusPublished)
		if publishAt.Valid && publishAt.Time.After(time.Now().UTC()) {
			flash = "Post scheduled."
		} else {
			flash = "Post published."
		}
	case "unpublish":
		err = app.posts.SetStatus(id, models.StatusDraft)
		flash = "Post moved back to drafts."
	case "archive":
		err = app.posts.SetStatus(id, models.StatusArchived)
		flash = "Post archived."
	}
	if err != nil {
		app.serverError(w, r, err)
		return
	}

	app.cleanupRemovedMedia(r.Context(), post.Body, true)
	app.sessionManager.Put(r.Context(), "flash", flash)
	http.Redirect(w, r, fmt.Sprintf("/admin/posts/%d/edit", id), http.StatusSeeOther)
}

// --------------------------------------------------------------------
// Dashboard quick actions

func (app *application) postSetStatus(w http.ResponseWriter, r *http.Request) {
	app.contentMu.Lock()
	defer app.contentMu.Unlock()
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id < 1 {
		http.NotFound(w, r)
		return
	}

	var status string
	switch r.PostFormValue("action") {
	case "publish":
		status = models.StatusPublished
	case "unpublish", "draft":
		status = models.StatusDraft
	case "archive":
		status = models.StatusArchived
	default:
		app.clientError(w, r, http.StatusBadRequest)
		return
	}

	if status == models.StatusPublished {
		post, err := app.posts.Get(id)
		if err != nil {
			app.serverError(w, r, err)
			return
		}
		if err := app.publishMedia(r.Context(), post.Body); err != nil {
			app.serverError(w, r, err)
			return
		}
	}
	if err := app.posts.SetStatus(id, status); err != nil {
		app.serverError(w, r, err)
		return
	}

	app.sessionManager.Put(r.Context(), "flash", "Status updated.")
	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

func (app *application) postDelete(w http.ResponseWriter, r *http.Request) {
	app.contentMu.Lock()
	defer app.contentMu.Unlock()
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id < 1 {
		http.NotFound(w, r)
		return
	}

	if err := app.deletePostAndMedia(r.Context(), id); err != nil {
		app.serverError(w, r, err)
		return
	}

	app.sessionManager.Put(r.Context(), "flash", "Post deleted.")
	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

// --------------------------------------------------------------------
// Editor endpoints (called from script)

func (app *application) postAutosave(w http.ResponseWriter, r *http.Request) {
	app.contentMu.Lock()
	defer app.contentMu.Unlock()
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)

	if err := r.ParseForm(); err != nil {
		app.clientError(w, r, http.StatusBadRequest)
		return
	}

	title := strings.TrimSpace(r.PostFormValue("title"))
	if title == "" {
		title = "Untitled"
	}
	if utf8.RuneCountInString(title) > 200 {
		title = string([]rune(title)[:200])
	}

	intro := strings.TrimSpace(r.PostFormValue("intro"))
	if utf8.RuneCountInString(intro) > 400 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "Introduction cannot be more than 400 characters"})
		return
	}
	body := cleanBody(r.PostFormValue("body"))
	tags := r.PostFormValue("tags")
	if err := models.ValidateTags(tags); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	publishAt, _ := app.parsePublishAt(r.PostFormValue("publish_at"))
	customSlug := strings.TrimSpace(r.PostFormValue("slug"))
	id, _ := strconv.Atoi(r.PostFormValue("id"))

	if id == 0 {
		newID, err := app.posts.Insert(title, body, models.StatusDraft, tags, intro)
		if err != nil {
			app.serverError(w, r, err)
			return
		}
		id = newID
		if customSlug != "" {
			_, _ = app.posts.UpdateSlug(id, customSlug)
		}
		if publishAt.Valid {
			_ = app.posts.SetPublishAt(id, publishAt)
		}
	} else {
		post, err := app.posts.Get(id)
		if err != nil {
			if errors.Is(err, models.ErrNoRecord) {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": "post no longer exists"})
			} else {
				app.serverError(w, r, err)
			}
			return
		}

		if post.Status != models.StatusDraft {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "only drafts are autosaved"})
			return
		}

		if err := app.posts.Update(id, title, body, tags, intro); err != nil {
			app.serverError(w, r, err)
			return
		}
		if customSlug != "" && customSlug != post.Slug {
			_, _ = app.posts.UpdateSlug(id, customSlug)
		}
		if err := app.posts.SetPublishAt(id, publishAt); err != nil {
			app.serverError(w, r, err)
			return
		}
		app.cleanupRemovedMedia(r.Context(), post.Body, true)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"id":      id,
		"status":  models.StatusDraft,
		"savedAt": time.Now().UnixMilli(),
	})
}

func (app *application) postPreview(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(app.renderPostHTML(r.PostFormValue("body"))))
}

func (app *application) markdownToHTML(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1_000_000)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(markdown.FromMarkdown(r.PostFormValue("text"))))
}

// --------------------------------------------------------------------
// Media

var allowedMedia = map[string]string{
	".png":  "image",
	".jpg":  "image",
	".jpeg": "image",
	".gif":  "image",
	".webp": "image",
	".mp4":  "video",
	".webm": "video",
}

func extendDeadlines(w http.ResponseWriter) {
	rc := http.NewResponseController(w)
	rc.SetReadDeadline(time.Now().Add(10 * time.Minute))
	rc.SetWriteDeadline(time.Now().Add(10 * time.Minute))
}

// mediaUpload stores an uploaded image or video under a content-hash name,
// generates responsive/WebP variants, and responds with its public URL.
// Heavy multipart parsing, image decoding, resizing, and video hashing run
// lock-free so concurrent autosaves are never stalled by slow uploads.
func (app *application) mediaUpload(w http.ResponseWriter, r *http.Request) {
	extendDeadlines(w)
	r.Body = http.MaxBytesReader(w, r.Body, maxVideoSize+(1<<20))

	if err := r.ParseMultipartForm(8 << 20); err != nil {
		app.clientError(w, r, http.StatusBadRequest)
		return
	}
	defer r.MultipartForm.RemoveAll()

	file, header, err := r.FormFile("file")
	if err != nil {
		app.clientError(w, r, http.StatusBadRequest)
		return
	}
	defer file.Close()

	ext := strings.ToLower(filepath.Ext(header.Filename))
	kind, ok := allowedMedia[ext]
	if !ok || (r.URL.Query().Get("kind") == "image" && kind != "image") {
		app.clientError(w, r, http.StatusUnsupportedMediaType)
		return
	}

	maxSize := int64(maxImageSize)
	if kind == "video" {
		maxSize = maxVideoSize
	}
	if header.Size > maxSize {
		app.clientError(w, r, http.StatusRequestEntityTooLarge)
		return
	}

	result := map[string]any{"kind": kind, "note": ""}
	ctx := r.Context()

	if kind == "image" {
		data, err := io.ReadAll(file)
		if err != nil {
			app.clientError(w, r, http.StatusBadRequest)
			return
		}

		processed, err := media.ProcessImage(data, ext)
		if err != nil {
			app.logger.Warn("image rejected", "err", err.Error())
			app.clientError(w, r, http.StatusUnsupportedMediaType)
			return
		}

		sum := sha256.Sum256(processed.Data)
		base := hex.EncodeToString(sum[:])[:16]

		finalExt := ext
		if processed.Ext != "" {
			finalExt = processed.Ext
		}
		if finalExt == ".jpeg" {
			finalExt = ".jpg"
		}
		name := base + finalExt

		variants := media.GenerateVariants(processed.Data, finalExt, processed.NewW)

		app.contentMu.Lock()
		exists, err := app.store.Exists(ctx, name)
		if err != nil {
			app.contentMu.Unlock()
			app.serverError(w, r, err)
			return
		}
		if !exists {
			if err := app.store.Put(ctx, name, storage.ContentTypeByExt(name), processed.Data); err != nil {
				app.contentMu.Unlock()
				app.serverError(w, r, err)
				return
			}
			app.markMediaPresent(name)

			var storedKeys []string
			for _, v := range variants {
				vKey := base + v.Suffix
				if err := app.store.Put(ctx, vKey, storage.ContentTypeByExt(vKey), v.Data); err != nil {
					app.logger.Warn("failed storing image variant", "key", vKey, "err", err)
					continue
				}
				storedKeys = append(storedKeys, vKey)
			}
			if len(storedKeys) > 0 {
				app.markMediaPresent(storedKeys...)
			}
		} else {
			app.markMediaPresent(name)
		}
		app.contentMu.Unlock()

		result["url"] = "/media/" + name
		result["width"] = processed.NewW
		result["height"] = processed.NewH

		if processed.Resized || processed.Reencoded {
			result["note"] = fmt.Sprintf("%d×%d → %d×%d · %s → %s",
				processed.OrigW, processed.OrigH, processed.NewW, processed.NewH,
				byteSize(header.Size), byteSize(int64(len(processed.Data))))
		}
	} else {
		head := make([]byte, 16)
		n, _ := io.ReadFull(file, head)

		detected := media.VideoKind(head[:n])
		if detected == "" {
			app.clientError(w, r, http.StatusUnsupportedMediaType)
			return
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			app.serverError(w, r, err)
			return
		}

		tmp, err := os.CreateTemp("", "blog-vid-*")
		if err != nil {
			app.serverError(w, r, err)
			return
		}
		tmpName := tmp.Name()
		defer os.Remove(tmpName)

		h := sha256.New()
		size, err := io.Copy(io.MultiWriter(tmp, h), file)
		if cerr := tmp.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			app.serverError(w, r, err)
			return
		}

		base := hex.EncodeToString(h.Sum(nil))[:16]
		name := base + "." + detected

		app.contentMu.Lock()
		exists, err := app.store.Exists(ctx, name)
		if err != nil {
			app.contentMu.Unlock()
			app.serverError(w, r, err)
			return
		}
		if !exists {
			f, err := os.Open(tmpName)
			if err != nil {
				app.contentMu.Unlock()
				app.serverError(w, r, err)
				return
			}
			err = app.store.PutReader(ctx, name, storage.ContentTypeByExt(name), f, size)
			f.Close()
			if err != nil {
				app.contentMu.Unlock()
				app.serverError(w, r, err)
				return
			}
		}
		app.markMediaPresent(name)
		app.contentMu.Unlock()
		result["url"] = "/media/" + name
	}

	writeJSON(w, http.StatusOK, result)
}

// --------------------------------------------------------------------
// Avatar

func (app *application) avatarPath() string {
	return filepath.Join(app.dataDir, "avatar.jpg")
}

func (app *application) avatarUpload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAvatarSize+(1<<20))

	if err := r.ParseMultipartForm(4 << 20); err != nil {
		app.clientError(w, r, http.StatusBadRequest)
		return
	}
	defer r.MultipartForm.RemoveAll()

	file, header, err := r.FormFile("file")
	if err != nil {
		app.clientError(w, r, http.StatusBadRequest)
		return
	}
	defer file.Close()

	ext := strings.ToLower(filepath.Ext(header.Filename))
	if kind, ok := allowedMedia[ext]; !ok || kind != "image" {
		app.clientError(w, r, http.StatusUnsupportedMediaType)
		return
	}

	data, err := io.ReadAll(file)
	if err != nil {
		app.clientError(w, r, http.StatusBadRequest)
		return
	}

	processed, err := media.ProcessAvatar(data)
	if err != nil {
		app.clientError(w, r, http.StatusUnsupportedMediaType)
		return
	}

	if err := os.MkdirAll(app.dataDir, 0o755); err != nil {
		app.serverError(w, r, err)
		return
	}
	if err := os.WriteFile(app.avatarPath(), processed, 0o644); err != nil {
		app.serverError(w, r, err)
		return
	}

	app.sessionManager.Put(r.Context(), "flash", "Avatar updated.")
	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

var _ = bytes.NewReader
