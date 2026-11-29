package main

import (
	"context"
	"html/template"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"lets.go/internal/storage"
	"lets.go/internal/totp"
	"lets.go/internal/validator"
)

var variantKeyRe = regexp.MustCompile(`^(.+?)-(?:480|800|1200|1600)(\.[A-Za-z0-9]+)$`)

// baseMediaKey maps a variant filename (e.g. abc-800.jpg or abc.webp) to its
// primary asset key when a primary file exists, so the media library groups
// variants under their main item.
func baseMediaKey(key string, all map[string]storage.ObjectInfo) string {
	if m := variantKeyRe.FindStringSubmatch(key); len(m) == 3 {
		exts := []string{m[2], ".jpg", ".png", ".jpeg"}
		if m[2] == ".webp" {
			exts = []string{".jpg", ".png", ".jpeg", ".webp"}
		}
		for _, ext := range exts {
			if _, ok := all[m[1]+ext]; ok {
				return m[1] + ext
			}
		}
	}
	if strings.HasSuffix(key, ".webp") {
		stem := strings.TrimSuffix(key, ".webp")
		for _, ext := range []string{".jpg", ".png", ".jpeg"} {
			if _, ok := all[stem+ext]; ok {
				return stem + ext
			}
		}
	}
	return key
}

func (app *application) listLibraryAssets(ctx context.Context) ([]mediaLibraryItem, int64, map[string][]string, error) {
	objects, err := app.store.List(ctx)
	if err != nil {
		return nil, 0, nil, err
	}

	byKey := make(map[string]storage.ObjectInfo, len(objects))
	for _, o := range objects {
		byKey[o.Key] = o
	}

	grouped := make(map[string][]string)
	var totalBytes int64
	for _, o := range objects {
		totalBytes += o.Size
		base := baseMediaKey(o.Key, byKey)
		grouped[base] = append(grouped[base], o.Key)
	}

	bodies, err := app.posts.AllBodies()
	if err != nil {
		return nil, 0, nil, err
	}

	refs := make(map[string]bool)
	for _, body := range bodies {
		for key := range app.mediaReferences(body) {
			refs[key] = true
		}
	}
	items := make([]mediaLibraryItem, 0, len(grouped))
	for base, keys := range grouped {
		info, ok := byKey[base]
		if !ok {
			info = byKey[keys[0]]
		}
		inUse := bodyUsesGroup(refs, keys)

		kind := "image"
		ext := strings.ToLower(path.Ext(base))
		if ext == ".mp4" || ext == ".webm" {
			kind = "video"
		}

		url := app.mediaURL(base)

		var groupSize int64
		for _, k := range keys {
			groupSize += byKey[k].Size
		}

		items = append(items, mediaLibraryItem{
			Key:          base,
			URL:          url,
			Kind:         kind,
			Size:         byteSize(groupSize),
			ModTime:      info.ModTime,
			VariantCount: len(keys) - 1,
			InUse:        inUse,
			IsOrphan:     !inUse,
		})
	}

	sort.Slice(items, func(i, j int) bool {
		return items[i].ModTime.After(items[j].ModTime)
	})

	return items, totalBytes, grouped, nil
}

func (app *application) adminMedia(w http.ResponseWriter, r *http.Request) {
	items, totalBytes, _, err := app.listLibraryAssets(r.Context())
	if err != nil {
		app.serverError(w, r, err)
		return
	}

	unused := 0
	for _, it := range items {
		if it.IsOrphan {
			unused++
		}
	}

	data := app.newTemplateData(r)
	data.MediaItems = items
	data.MediaTotal = totalBytes
	data.UnusedCount = unused

	app.render(w, r, http.StatusOK, "media.tmpl", data)
}

func (app *application) adminMediaDelete(w http.ResponseWriter, r *http.Request) {
	app.contentMu.Lock()
	defer app.contentMu.Unlock()
	key, err := storage.CleanKey(r.PostFormValue("key"))
	if err != nil {
		app.clientError(w, r, http.StatusBadRequest)
		return
	}

	items, _, grouped, err := app.listLibraryAssets(r.Context())
	if err != nil {
		app.serverError(w, r, err)
		return
	}

	for _, item := range items {
		if item.InUse && bodyUsesGroup(map[string]bool{key: true}, grouped[item.Key]) {
			app.clientError(w, r, http.StatusConflict)
			return
		}
	}
	toDelete := grouped[key]
	if len(toDelete) == 0 {
		toDelete = []string{key}
	}
	for _, k := range toDelete {
		if err := app.store.Delete(r.Context(), k); err != nil {
			app.serverError(w, r, err)
			return
		}
	}
	app.markMediaDeleted(toDelete...)

	app.sessionManager.Put(r.Context(), "flash", "Deleted "+key+".")
	http.Redirect(w, r, "/admin/media", http.StatusSeeOther)
}

func (app *application) adminMediaCleanup(w http.ResponseWriter, r *http.Request) {
	app.contentMu.Lock()
	defer app.contentMu.Unlock()
	hours, err := strconv.Atoi(r.PostFormValue("min_age_hours"))
	if err != nil || hours < 0 {
		hours = 24
	}
	cutoff := time.Now().UTC().Add(-time.Duration(hours) * time.Hour)

	items, _, grouped, err := app.listLibraryAssets(r.Context())
	if err != nil {
		app.serverError(w, r, err)
		return
	}

	deletedAssets := 0
	for _, it := range items {
		if !it.IsOrphan {
			continue
		}
		if hours > 0 && it.ModTime.After(cutoff) {
			continue
		}
		keys := grouped[it.Key]
		for _, k := range keys {
			if err := app.store.Delete(r.Context(), k); err != nil {
				app.serverError(w, r, err)
				return
			}
		}
		app.markMediaDeleted(keys...)
		deletedAssets++
	}

	app.sessionManager.Put(r.Context(), "flash", "Removed "+strconv.Itoa(deletedAssets)+" unused media files.")
	http.Redirect(w, r, "/admin/media", http.StatusSeeOther)
}

// --------------------------------------------------------------------
// Security settings (password change, TOTP 2FA, login history)

type securityPasswordForm struct {
	CurrentPassword     string `schema:"current_password"`
	NewPassword         string `schema:"new_password"`
	ConfirmPassword     string `schema:"confirm_password"`
	validator.Validator `schema:"-"`
}

func (app *application) renderSecurity(w http.ResponseWriter, r *http.Request, status int, pwForm securityPasswordForm, pendingSecret string) {
	events, err := app.admin.RecentLoginEvents(40)
	if err != nil {
		app.serverError(w, r, err)
		return
	}

	enabled, _ := app.isTOTPEnabled()

	data := app.newTemplateData(r)
	data.LoginEvents = events
	data.TOTPEnabled = enabled
	data.Form = pwForm

	if pendingSecret != "" {
		uri := totp.OTPAuthURL(app.siteName, "admin", pendingSecret)
		if qr, err := totp.QRDataURI(uri); err == nil {
			data.TOTPQR = template.URL(qr)
		}
		data.TOTPSecret = pendingSecret
	}

	app.render(w, r, status, "security.tmpl", data)
}

func (app *application) adminSecurity(w http.ResponseWriter, r *http.Request) {
	pending := app.sessionManager.GetString(r.Context(), "totpSetupSecret")
	app.renderSecurity(w, r, http.StatusOK, securityPasswordForm{}, pending)
}

func (app *application) adminSecurityPassword(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)

	var form securityPasswordForm
	if err := app.decoderPostForm(r, &form); err != nil {
		app.clientError(w, r, http.StatusBadRequest)
		return
	}

	form.CheckField(validator.NotBlank(form.CurrentPassword), "current_password", "Enter your current password")
	if form.Valid() && !app.verifyAdminPassword(form.CurrentPassword) {
		form.AddFieldError("current_password", "Current password is incorrect")
	}
	form.CheckField(validator.MinChars(form.NewPassword, 8), "new_password", "New password must be at least 8 characters")
	form.CheckField(form.NewPassword == form.ConfirmPassword, "confirm_password", "Passwords do not match")

	if !form.Valid() {
		form.CurrentPassword = ""
		form.NewPassword = ""
		form.ConfirmPassword = ""
		app.renderSecurity(w, r, http.StatusUnprocessableEntity, form, app.sessionManager.GetString(r.Context(), "totpSetupSecret"))
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(form.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	if err := app.admin.SetSetting("admin_password_hash", string(hash)); err != nil {
		app.serverError(w, r, err)
		return
	}

	app.sessionManager.Put(r.Context(), "flash", "Password updated (stored as bcrypt hash).")
	http.Redirect(w, r, "/admin/security", http.StatusSeeOther)
}

func (app *application) adminSecurityTOTPSetup(w http.ResponseWriter, r *http.Request) {
	secret, err := totp.GenerateSecret()
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	app.sessionManager.Put(r.Context(), "totpSetupSecret", secret)
	http.Redirect(w, r, "/admin/security", http.StatusSeeOther)
}

func (app *application) adminSecurityTOTPEnable(w http.ResponseWriter, r *http.Request) {
	secret := app.sessionManager.GetString(r.Context(), "totpSetupSecret")
	if secret == "" {
		http.Redirect(w, r, "/admin/security", http.StatusSeeOther)
		return
	}

	code := strings.TrimSpace(r.PostFormValue("code"))
	if !totp.Verify(secret, code, time.Now()) {
		app.sessionManager.Put(r.Context(), "flash", "Invalid 6-digit code — please try again.")
		http.Redirect(w, r, "/admin/security", http.StatusSeeOther)
		return
	}

	if err := app.admin.SetSetting("totp_secret", secret); err != nil {
		app.serverError(w, r, err)
		return
	}
	if err := app.admin.SetSetting("totp_enabled", "1"); err != nil {
		app.serverError(w, r, err)
		return
	}
	app.sessionManager.Remove(r.Context(), "totpSetupSecret")

	app.sessionManager.Put(r.Context(), "flash", "Two-factor authentication enabled.")
	http.Redirect(w, r, "/admin/security", http.StatusSeeOther)
}

func (app *application) adminSecurityTOTPDisable(w http.ResponseWriter, r *http.Request) {
	pw := r.PostFormValue("password")
	if !app.verifyAdminPassword(pw) {
		app.sessionManager.Put(r.Context(), "flash", "Password was incorrect — 2FA stayed enabled.")
		http.Redirect(w, r, "/admin/security", http.StatusSeeOther)
		return
	}

	_ = app.admin.DeleteSetting("totp_enabled")
	_ = app.admin.DeleteSetting("totp_secret")
	app.sessionManager.Remove(r.Context(), "totpSetupSecret")

	app.sessionManager.Put(r.Context(), "flash", "Two-factor authentication disabled.")
	http.Redirect(w, r, "/admin/security", http.StatusSeeOther)
}

func bodyUsesGroup(refs map[string]bool, keys []string) bool {
	for _, key := range keys {
		if refs[key] {
			return true
		}
	}
	return false
}
