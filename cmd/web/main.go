package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/alexedwards/scs/mysqlstore"
	"github.com/alexedwards/scs/v2"
	_ "github.com/go-sql-driver/mysql"
	"github.com/gorilla/schema"

	"lets.go/internal/markdown"
	"lets.go/internal/models"
	"lets.go/internal/storage"
	"lets.go/ui"
)

type giscusConfig struct {
	Repo       string
	RepoID     string
	Category   string
	CategoryID string
	Mapping    string
	Theme      string
	Lang       string
}

func (g giscusConfig) Enabled() bool {
	return g.Repo != "" && g.RepoID != "" && g.Category != "" && g.CategoryID != ""
}

type application struct {
	logger         *slog.Logger
	posts          *models.PostModel
	admin          *models.AdminModel
	templateCache  map[string]*template.Template
	formDecoder    *schema.Decoder
	sessionManager *scs.SessionManager
	renders        *renderCache
	loginLimiter   *loginLimiter
	store          storage.Store

	mediaMu  sync.RWMutex
	mediaSet map[string]bool

	siteName          string
	siteURL           string
	siteDescription   string
	adminPassword     string
	adminPasswordHash string
	assetVersion      string
	dataDir           string
	mediaDir          string
	mediaPublicURL    string
	secureCookies     bool
	trustProxy        bool

	plausibleDomain string
	plausibleSrc    string
	giscus          giscusConfig
}

func main() {
	// Secrets and per-machine settings live in .env (git-ignored) or in
	// real environment variables, never in source code.
	loadDotEnv(".env")

	addr := flag.String("addr", envOrDefault("ADDR", ":4000"), "HTTP network address")
	dsn := flag.String("dsn", os.Getenv("BLOG_DSN"), "MySQL data source name (or set BLOG_DSN)")
	dataDir := flag.String("data", envOrDefault("DATA_DIR", "./data"), "directory for uploaded media")
	migrateMedia := flag.Bool("migrate-media", false, "upload local DATA_DIR/media files to R2 and exit")

	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	if *migrateMedia || (flag.NArg() > 0 && flag.Arg(0) == "migrate-media") {
		if err := runMigrateMedia(*dataDir, logger); err != nil {
			logger.Error("migrate-media failed", "err", err)
			os.Exit(1)
		}
		return
	}

	if *dsn == "" {
		logger.Error("no database configured: set BLOG_DSN in .env (see .env.example) or pass -dsn")
		os.Exit(1)
	}

	adminPasswordHash := strings.TrimSpace(os.Getenv("ADMIN_PASSWORD_HASH"))
	adminPassword := os.Getenv("ADMIN_PASSWORD")
	if adminPasswordHash == "" {
		switch {
		case adminPassword == "":
			adminPassword = randomToken(9)
			logger.Warn("ADMIN_PASSWORD is not set - generated a temporary one for this run",
				"password", adminPassword)
		case len(adminPassword) < 8:
			logger.Error("ADMIN_PASSWORD must be at least 8 characters")
			os.Exit(1)
		}
	}

	db, err := openDB(*dsn)
	if err != nil {
		logger.Error(err.Error())
		os.Exit(1)
	}

	defer db.Close()

	templateCache, err := newTemplateCache()
	if err != nil {
		logger.Error(err.Error())
		os.Exit(1)
	}

	mediaDir := filepath.Join(*dataDir, "media")
	store, err := initStore(mediaDir, logger)
	if err != nil {
		logger.Error(err.Error())
		os.Exit(1)
	}

	secure := envBool("COOKIE_SECURE")

	sessionManager := scs.New()
	sessionManager.Store = mysqlstore.New(db)
	sessionManager.Lifetime = 12 * time.Hour
	sessionManager.IdleTimeout = 3 * time.Hour
	sessionManager.Cookie.Name = "session"
	sessionManager.Cookie.HttpOnly = true
	sessionManager.Cookie.SameSite = http.SameSiteLaxMode
	sessionManager.Cookie.Secure = secure

	app := &application{
		logger:            logger,
		posts:             &models.PostModel{DB: db},
		admin:             &models.AdminModel{DB: db},
		templateCache:     templateCache,
		formDecoder:       schema.NewDecoder(),
		sessionManager:    sessionManager,
		loginLimiter:      newLoginLimiter(5, 15*time.Minute, 15*time.Minute),
		store:             store,
		mediaSet:          make(map[string]bool),
		siteName:          envOrDefault("SITE_NAME", "My Blog"),
		siteURL:           strings.TrimRight(os.Getenv("SITE_URL"), "/"),
		siteDescription:   os.Getenv("SITE_DESCRIPTION"),
		adminPassword:     adminPassword,
		adminPasswordHash: adminPasswordHash,
		assetVersion:      assetVersion(ui.Files),
		dataDir:           *dataDir,
		mediaDir:          mediaDir,
		mediaPublicURL:    strings.TrimRight(os.Getenv("MEDIA_PUBLIC_URL"), "/"),
		secureCookies:     secure,
		trustProxy:        envBool("TRUST_PROXY"),
		plausibleDomain:   strings.TrimSpace(os.Getenv("PLAUSIBLE_DOMAIN")),
		plausibleSrc:      envOrDefault("PLAUSIBLE_SRC", "https://plausible.io/js/script.js"),
		giscus: giscusConfig{
			Repo:       strings.TrimSpace(os.Getenv("GISCUS_REPO")),
			RepoID:     strings.TrimSpace(os.Getenv("GISCUS_REPO_ID")),
			Category:   strings.TrimSpace(os.Getenv("GISCUS_CATEGORY")),
			CategoryID: strings.TrimSpace(os.Getenv("GISCUS_CATEGORY_ID")),
			Mapping:    envOrDefault("GISCUS_MAPPING", "pathname"),
			Theme:      envOrDefault("GISCUS_THEME", "preferred_color_scheme"),
			Lang:       envOrDefault("GISCUS_LANG", "en"),
		},
	}
	app.renders = newRenderCache(app.renderPostHTML)

	app.refreshMediaIndex(context.Background())

	// Our forms carry extra fields (like the CSRF token) that are not
	// part of the form structs, so unknown keys must be ignored.
	app.formDecoder.IgnoreUnknownKeys(true)

	srv := &http.Server{
		Addr:     *addr,
		Handler:  app.routes(),
		ErrorLog: slog.NewLogLogger(logger.Handler(), slog.LevelError),

		// ReadTimeout is deliberately modest; the upload handlers extend
		// their own deadlines so large videos still work on slow links.
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    1 << 16,
	}

	shutdown := make(chan struct{})

	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
		<-sig

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if err := srv.Shutdown(ctx); err != nil {
			logger.Error(err.Error())
		}
		close(shutdown)
	}()

	logger.Info("starting server", "addr", *addr, "secure_cookies", secure)

	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error(err.Error())
		os.Exit(1)
	}

	<-shutdown
	logger.Info("server stopped")
}

func initStore(mediaDir string, logger *slog.Logger) (storage.Store, error) {
	bucket := strings.TrimSpace(os.Getenv("R2_BUCKET"))
	accountID := strings.TrimSpace(os.Getenv("R2_ACCOUNT_ID"))
	endpoint := strings.TrimSpace(os.Getenv("R2_ENDPOINT"))
	accessKey := strings.TrimSpace(os.Getenv("R2_ACCESS_KEY_ID"))
	secretKey := strings.TrimSpace(os.Getenv("R2_SECRET_ACCESS_KEY"))

	if bucket != "" && accessKey != "" && secretKey != "" && (accountID != "" || endpoint != "") {
		r2, err := storage.NewR2Store(storage.R2Config{
			AccountID:       accountID,
			Endpoint:        endpoint,
			AccessKeyID:     accessKey,
			SecretAccessKey: secretKey,
			Bucket:          bucket,
			Insecure:        envBool("R2_INSECURE"),
		})
		if err != nil {
			return nil, err
		}
		logger.Info("using Cloudflare R2 media storage", "bucket", bucket)
		return r2, nil
	}

	return storage.NewLocalStore(mediaDir)
}

func runMigrateMedia(dataDir string, logger *slog.Logger) error {
	mediaDir := filepath.Join(dataDir, "media")
	local, err := storage.NewLocalStore(mediaDir)
	if err != nil {
		return err
	}

	r2, err := storage.NewR2Store(storage.R2Config{
		AccountID:       strings.TrimSpace(os.Getenv("R2_ACCOUNT_ID")),
		Endpoint:        strings.TrimSpace(os.Getenv("R2_ENDPOINT")),
		AccessKeyID:     strings.TrimSpace(os.Getenv("R2_ACCESS_KEY_ID")),
		SecretAccessKey: strings.TrimSpace(os.Getenv("R2_SECRET_ACCESS_KEY")),
		Bucket:          strings.TrimSpace(os.Getenv("R2_BUCKET")),
		Insecure:        envBool("R2_INSECURE"),
	})
	if err != nil {
		return fmt.Errorf("R2 configuration required for migrate-media: %w", err)
	}

	ctx := context.Background()
	items, err := local.List(ctx)
	if err != nil {
		return err
	}

	uploaded, skipped := 0, 0
	for _, it := range items {
		exists, err := r2.Exists(ctx, it.Key)
		if err != nil {
			return err
		}
		if exists {
			skipped++
			continue
		}
		rc, info, err := local.Open(ctx, it.Key)
		if err != nil {
			return err
		}
		err = r2.PutReader(ctx, it.Key, info.ContentType, rc, info.Size)
		rc.Close()
		if err != nil {
			return err
		}
		uploaded++
		logger.Info("uploaded media to R2", "key", it.Key, "size", info.Size)
	}

	logger.Info("media migration complete", "uploaded", uploaded, "skipped", skipped)
	return nil
}

func (app *application) refreshMediaIndex(ctx context.Context) {
	items, err := app.store.List(ctx)
	if err != nil {
		app.logger.Warn("could not list media store", "err", err)
		return
	}
	next := make(map[string]bool, len(items))
	for _, it := range items {
		next[it.Key] = true
	}
	app.mediaMu.Lock()
	app.mediaSet = next
	app.mediaMu.Unlock()
}

func (app *application) markMediaPresent(keys ...string) {
	app.mediaMu.Lock()
	for _, k := range keys {
		app.mediaSet[k] = true
	}
	app.mediaMu.Unlock()
}

func (app *application) markMediaDeleted(keys ...string) {
	app.mediaMu.Lock()
	for _, k := range keys {
		delete(app.mediaSet, k)
	}
	app.mediaMu.Unlock()
}

func (app *application) hasMediaAsset(key string) bool {
	app.mediaMu.RLock()
	ok := app.mediaSet[key]
	app.mediaMu.RUnlock()
	return ok
}

func (app *application) renderPostHTML(body string) string {
	html := markdown.Render(body)
	return markdown.RewriteMedia(html, app.mediaPublicURL, app.hasMediaAsset)
}

func openDB(dsn string) (*sql.DB, error) {
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}

	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)

	if err = db.Ping(); err != nil {
		db.Close()
		return nil, err
	}

	return db, nil
}
