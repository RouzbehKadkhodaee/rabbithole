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
	"sync/atomic"
	"syscall"
	"time"

	"github.com/alexedwards/scs/mysqlstore"
	"github.com/alexedwards/scs/v2"
	_ "github.com/go-sql-driver/mysql"
	"github.com/gorilla/schema"

	"lets.go/internal/markdown"
	"lets.go/internal/migrate"
	"lets.go/internal/models"
	"lets.go/internal/seal"
	"lets.go/internal/spotify"
	"lets.go/internal/storage"
	"lets.go/ui"
)

// version is stamped at build time via -ldflags "-X main.version=..."
// (see the Makefile). It is logged at startup and served by /healthz.
var version = "dev"

type application struct {
	logger         *slog.Logger
	posts          *models.PostModel
	admin          *models.AdminModel
	library        *models.LibraryModel
	spotify        *spotify.Client
	location       *time.Location
	contactEmail   string
	githubURL      string
	siteIcon       string
	templateCache  map[string]*template.Template
	formDecoder    *schema.Decoder
	sessionManager *scs.SessionManager
	renders        *renderCache
	loginLimiter   *loginLimiter
	searchLimiter  *searchLimiter
	store          storage.Store
	version        string

	contentMu    sync.Mutex // serializes media promotion, post mutations, and orphan cleanup
	mediaMu      sync.RWMutex
	mediaSet     map[string]bool
	sessionEpoch atomic.Int64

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
}

func main() {
	// Secrets and per-machine settings live in .env (git-ignored) or in
	// real environment variables, never in source code.
	loadDotEnv(".env")

	addr := flag.String("addr", envOrDefault("ADDR", ":4000"), "HTTP network address")
	dsn := flag.String("dsn", os.Getenv("BLOG_DSN"), "MySQL data source name (or set BLOG_DSN)")
	dataDir := flag.String("data", envOrDefault("DATA_DIR", "./data"), "directory for uploaded media")
	logLevel := flag.String("log-level", envOrDefault("LOG_LEVEL", "info"), "log level: debug, info, warn, error")
	migrateMedia := flag.Bool("migrate-media", false, "upload local DATA_DIR/media files to R2 and exit")
	migrateDB := flag.Bool("migrate", false, "apply pending schema files from internal/schema and exit")

	flag.Parse()

	var level slog.Level
	if err := level.UnmarshalText([]byte(strings.ToUpper(strings.TrimSpace(*logLevel)))); err != nil {
		fmt.Fprintln(os.Stderr, "invalid log level: use debug, info, warn, or error")
		os.Exit(1)
	}
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}))

	if *migrateMedia || (flag.NArg() > 0 && flag.Arg(0) == "migrate-media") {
		if err := runMigrateMedia(*dataDir, *dsn, logger); err != nil {
			logger.Error("migrate-media failed", "err", err)
			os.Exit(1)
		}
		return
	}

	if *migrateDB {
		if *dsn == "" {
			logger.Error("no database configured: set BLOG_DSN in .env (see .env.example) or pass -dsn")
			os.Exit(1)
		}
		db, err := openDB(*dsn)
		if err != nil {
			logger.Error(err.Error())
			os.Exit(1)
		}
		done, err := migrate.Apply(db)
		db.Close()
		if err != nil {
			logger.Error("migration failed", "err", err)
			os.Exit(1)
		}
		if len(done) == 0 {
			logger.Info("schema is up to date; nothing to migrate")
		} else {
			logger.Info("applied migrations", "count", len(done), "names", strings.Join(done, ", "))
		}
		return
	}

	tlsConfig, err := loadServerTLSConfig(os.Getenv("TLS_CERT_FILE"), os.Getenv("TLS_KEY_FILE"))
	if err != nil {
		logger.Error("invalid TLS configuration", "err", err)
		os.Exit(1)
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

	location, err := time.LoadLocation(envOrDefault("SITE_TIMEZONE", "Asia/Tehran"))
	if err != nil {
		logger.Error("invalid SITE_TIMEZONE", "err", err)
		os.Exit(1)
	}

	// SECRET_KEY (optional) encrypts sensitive settings such as the TOTP
	// secret and the Spotify refresh token at rest. Without it those
	// values stay plaintext in the settings table.
	var sealer *seal.Sealer
	if secret := strings.TrimSpace(os.Getenv("SECRET_KEY")); secret != "" {
		sealer, err = seal.New(secret)
		if err != nil {
			logger.Error("invalid SECRET_KEY", "err", err)
			os.Exit(1)
		}
	}

	secure := tlsConfig != nil || envBool("COOKIE_SECURE")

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
		admin:             &models.AdminModel{DB: db, Sealer: sealer},
		library:           &models.LibraryModel{DB: db},
		location:          location,
		contactEmail:      strings.TrimSpace(os.Getenv("CONTACT_EMAIL")),
		githubURL:         strings.TrimSpace(os.Getenv("CONTACT_GITHUB")),
		siteIcon:          strings.TrimSpace(os.Getenv("SITE_ICON")),
		templateCache:     templateCache,
		formDecoder:       schema.NewDecoder(),
		sessionManager:    sessionManager,
		loginLimiter:      newLoginLimiter(5, 15*time.Minute, 15*time.Minute),
		searchLimiter:     newSearchLimiter(30, time.Minute),
		store:             store,
		version:           version,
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
	}
	app.renders = newRenderCache(app.renderPostHTML)
	app.initSpotify()
	app.loadSessionEpoch()

	app.refreshMediaIndex(context.Background())

	// Our forms carry extra fields (like the CSRF token) that are not
	// part of the form structs, so unknown keys must be ignored.
	app.formDecoder.IgnoreUnknownKeys(true)

	srv := &http.Server{
		Addr:      *addr,
		TLSConfig: tlsConfig,
		Handler:   app.routes(),
		ErrorLog:  slog.NewLogLogger(logger.Handler(), slog.LevelError),

		// ReadTimeout is deliberately modest; the upload handlers extend
		// their own deadlines so large videos still work on slow links.
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    1 << 16,
	}

	maintenanceCtx, stopMaintenance := context.WithCancel(context.Background())
	defer stopMaintenance()
	go app.maintainMedia(maintenanceCtx)
	go app.spotify.Run(maintenanceCtx, func(err error) { app.logger.Warn("Spotify refresh unavailable", "err", err) })

	shutdown := make(chan struct{})

	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
		<-sig

		stopMaintenance()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if err := srv.Shutdown(ctx); err != nil {
			logger.Error(err.Error())
		}
		close(shutdown)
	}()

	logger.Info("starting server", "addr", *addr, "version", app.version, "secure_cookies", secure, "tls", tlsConfig != nil, "settings_sealed", sealer != nil)

	if tlsConfig != nil {
		err = srv.ListenAndServeTLS("", "")
	} else {
		err = srv.ListenAndServe()
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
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
		logger.Info("using Cloudflare R2 with local draft media", "bucket", bucket)
		return storage.NewStagedStore(mediaDir, r2)
	}

	return storage.NewLocalStore(mediaDir)
}

func runMigrateMedia(dataDir, dsn string, logger *slog.Logger) error {
	if dsn == "" {
		return fmt.Errorf("BLOG_DSN is required to distinguish published media from draft uploads")
	}
	db, err := openDB(dsn)
	if err != nil {
		return err
	}
	defer db.Close()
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
	store, err := storage.NewStagedStore(filepath.Join(dataDir, "media"), r2)
	if err != nil {
		return err
	}
	app := &application{
		logger:         logger,
		posts:          &models.PostModel{DB: db},
		store:          store,
		mediaPublicURL: strings.TrimRight(os.Getenv("MEDIA_PUBLIC_URL"), "/"),
	}
	// Include scheduled posts, but never promote media used only by drafts or
	// archives. Page through all published posts rather than imposing a limit.
	for page := 1; ; page++ {
		posts, _, err := app.posts.ListAll(models.StatusPublished, page, 100)
		if err != nil {
			return err
		}
		for _, post := range posts {
			if err := app.publishMedia(context.Background(), post.Body); err != nil {
				return err
			}
			logger.Info("migrated published post media", "post_id", post.ID)
		}
		if len(posts) < 100 {
			break
		}
	}
	logger.Info("media migration complete; draft uploads retained locally")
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
	return markdown.RewriteMediaURLs(html, app.mediaURL, app.hasMediaAsset)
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
