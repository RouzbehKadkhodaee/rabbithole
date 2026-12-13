package main

import (
	"net/http"

	"github.com/justinas/alice"

	"lets.go/ui"
)

func (app *application) routes() http.Handler {
	mux := http.NewServeMux()

	mux.Handle("GET /static/", cacheStatic(http.FileServerFS(noDirFS{ui.Files})))
	mux.HandleFunc("GET /media/{name}", app.mediaServe)
	mux.HandleFunc("GET /favicon.ico", app.favicon)
	mux.HandleFunc("GET /robots.txt", app.robotsTxt)
	mux.HandleFunc("GET /healthz", app.healthz)
	mux.HandleFunc("GET /feed.xml", app.feedXML)
	mux.HandleFunc("GET /sitemap.xml", app.sitemapXML)
	mux.HandleFunc("GET /api/listening", app.listeningAPI)

	// Public pages. These read the session only to notice a logged-in
	// admin; anonymous visitors never get a cookie.
	dynamic := alice.New(app.sessionManager.LoadAndSave)

	// Login-related pages carry forms, so they also verify CSRF tokens.
	protected := dynamic.Append(app.csrfProtect)

	// Everything in the admin area: must be logged in (checked first, so
	// an expired session redirects to login rather than failing CSRF),
	// then CSRF-verified, and never cached.
	admin := dynamic.Append(noStore, app.requireAdmin, app.csrfProtect)

	mux.Handle("GET /{$}", dynamic.ThenFunc(app.home))
	mux.Handle("GET /posts", dynamic.ThenFunc(app.postsIndex))
	mux.Handle("GET /about", dynamic.ThenFunc(app.about))
	mux.Handle("GET /now", dynamic.ThenFunc(app.now))
	mux.Handle("GET /shelf", dynamic.ThenFunc(app.shelf))
	mux.Handle("GET /shelf/{id}", dynamic.ThenFunc(app.shelfItem))
	mux.Handle("GET /post/{slug}", dynamic.ThenFunc(app.postView))
	mux.Handle("GET /tags", dynamic.ThenFunc(app.tagsIndex))
	mux.Handle("GET /tag/{slug}", dynamic.ThenFunc(app.tagView))
	mux.Handle("GET /search", dynamic.ThenFunc(app.search))
	mux.Handle("GET /avatar", dynamic.ThenFunc(app.avatar))

	mux.Handle("GET /admin/login", protected.Append(noStore).ThenFunc(app.adminLogin))
	mux.Handle("POST /admin/login", protected.Append(noStore).ThenFunc(app.adminLoginPost))
	mux.Handle("GET /admin/login/totp", protected.Append(noStore).ThenFunc(app.adminLoginTOTP))
	mux.Handle("POST /admin/login/totp", protected.Append(noStore).ThenFunc(app.adminLoginTOTPPost))
	mux.Handle("POST /admin/logout", protected.Append(noStore).ThenFunc(app.adminLogoutPost))

	mux.Handle("GET /admin/{$}", admin.ThenFunc(app.adminDashboard))
	mux.Handle("GET /admin/site-pages", admin.ThenFunc(app.editSitePages))
	mux.Handle("POST /admin/site-pages", admin.ThenFunc(app.saveSitePages))
	mux.Handle("GET /admin/posts/new", admin.ThenFunc(app.postFormNew))
	mux.Handle("POST /admin/posts/new", admin.ThenFunc(app.postFormNewPost))
	mux.Handle("GET /admin/posts/{id}/edit", admin.ThenFunc(app.postFormEdit))
	mux.Handle("POST /admin/posts/{id}/edit", admin.ThenFunc(app.postFormEditPost))
	mux.Handle("POST /admin/posts/{id}/status", admin.ThenFunc(app.postSetStatus))
	mux.Handle("POST /admin/posts/{id}/delete", admin.ThenFunc(app.postDelete))
	mux.Handle("GET /admin/posts/{id}/revisions", admin.ThenFunc(app.postRevisions))
	mux.Handle("GET /admin/posts/{id}/revisions/{rid}", admin.ThenFunc(app.revisionView))
	mux.Handle("POST /admin/posts/{id}/revisions/{rid}/restore", admin.ThenFunc(app.revisionRestore))

	mux.Handle("GET /admin/now", admin.ThenFunc(app.adminNow))
	mux.Handle("POST /admin/now/update", admin.ThenFunc(app.adminProgressUpdate))
	mux.Handle("GET /admin/shelf/new", admin.ThenFunc(app.libraryNew))
	mux.Handle("POST /admin/shelf/new", admin.ThenFunc(app.librarySave))
	mux.Handle("GET /admin/shelf/{id}/history", admin.ThenFunc(app.libraryHistory))
	mux.Handle("GET /admin/shelf/{id}/edit", admin.ThenFunc(app.libraryEdit))
	mux.Handle("POST /admin/shelf/{id}/edit", admin.ThenFunc(app.librarySave))
	mux.Handle("POST /admin/shelf/{id}/delete", admin.ThenFunc(app.libraryDelete))
	mux.Handle("POST /admin/spotify/connect", admin.ThenFunc(app.spotifyConnect))
	mux.Handle("GET /admin/spotify/callback", admin.ThenFunc(app.spotifyCallback))
	mux.Handle("POST /admin/spotify/visibility", admin.ThenFunc(app.spotifyVisibility))
	mux.Handle("GET /admin/media", admin.ThenFunc(app.adminMedia))
	mux.Handle("GET /admin/media/list", admin.ThenFunc(app.adminMediaList))
	mux.Handle("POST /admin/media/delete", admin.ThenFunc(app.adminMediaDelete))
	mux.Handle("POST /admin/media/cleanup", admin.ThenFunc(app.adminMediaCleanup))

	mux.Handle("GET /admin/security", admin.ThenFunc(app.adminSecurity))
	mux.Handle("POST /admin/security/password", admin.ThenFunc(app.adminSecurityPassword))
	mux.Handle("POST /admin/security/totp/setup", admin.ThenFunc(app.adminSecurityTOTPSetup))
	mux.Handle("POST /admin/security/totp/enable", admin.ThenFunc(app.adminSecurityTOTPEnable))
	mux.Handle("POST /admin/security/totp/disable", admin.ThenFunc(app.adminSecurityTOTPDisable))
	mux.Handle("POST /admin/security/logout-all", admin.ThenFunc(app.adminSecurityLogoutAll))

	mux.Handle("POST /admin/autosave", admin.ThenFunc(app.postAutosave))
	mux.Handle("POST /admin/preview", admin.ThenFunc(app.postPreview))
	mux.Handle("POST /admin/markdown", admin.ThenFunc(app.markdownToHTML))
	mux.Handle("POST /admin/media", admin.ThenFunc(app.mediaUpload))
	mux.Handle("POST /admin/avatar", admin.ThenFunc(app.avatarUpload))

	// Catch-all for custom 404 pages.
	mux.Handle("/", dynamic.ThenFunc(app.notFound))

	standard := alice.New(app.recoverPanic, app.logRequest, app.commonHeaders, compressResponses)

	return standard.Then(mux)
}
