# My Blog

A single-author blog built with Go, following the architecture of Alex
Edwards' *Let's Go*: `cmd/web` for the HTTP application, `internal/` for
models and reusable packages, `ui/` for embedded templates and assets.

Public pages are server-rendered HTML with automatic light/dark theme support
(`prefers-color-scheme` plus a tiny progressive-enhancement `theme.js` toggle
with zero inline JavaScript), full RTL/Persian typography, RSS/sitemap, and
full-text search. The admin has a Notion-style block editor written in vanilla
JS (no build step, no framework).

## Request and publishing workflow

Public requests pass through security headers, compression, and session handling
before handlers query MySQL and render cached templates. Post lists load tags in
one batch. Article pages sanitize and highlight the body, rewrite responsive media
URLs, and cache the resulting HTML, excerpt, and reading time. The render cache
keeps one body revision per post, with limits of 500 entries and 16 MiB of HTML
and excerpts; larger results are served without caching.

The admin editor keeps a local backup and autosaves drafts. Explicit save/publish
actions update posts and tags; public queries hide drafts, archived posts, and
future scheduled posts. Uploads are processed into content-addressed originals
and responsive variants, then stored on local disk or R2.

Templates and static assets are embedded in the Go binary. Shared template
partials are parsed once at startup and cloned for each page; rebuild the binary
after editing templates or assets. Navigation links and the sitemap query post
metadata without loading full bodies.

## Run

```sh
cp .env.example .env     # then edit it
go run ./cmd/web
```

- Site:  http://localhost:4000
- Admin: http://localhost:4000/admin

If neither `ADMIN_PASSWORD_HASH` nor `ADMIN_PASSWORD` is set (and no password
has been saved in `/admin/security`), a random password is generated and
printed once in the server log.

### Configuration

Read from the environment, or from a git-ignored `.env` file in the working
directory (real environment variables win).

| Variable               | Purpose                                                               |
|------------------------|-----------------------------------------------------------------------|
| `BLOG_DSN`             | MySQL DSN, e.g. `user:pass@/db?parseTime=true` (**required**)         |
| `ADMIN_PASSWORD`       | Admin password (used if no bcrypt hash is set)                        |
| `ADMIN_PASSWORD_HASH`  | Optional bcrypt hash of the admin password                            |
| `SITE_NAME`            | Title shown in the header (default "My Blog")                         |
| `SITE_URL`             | Canonical origin, e.g. `https://example.com` (canonical, OG, sitemap) |
| `SITE_DESCRIPTION`     | Default meta description and RSS channel description                  |
| `COOKIE_SECURE`        | `true` behind HTTPS: Secure cookies + HSTS                            |
| `TRUST_PROXY`          | `true` behind a reverse proxy, so client IP uses `X-Forwarded-For`    |
| `DATA_DIR`             | Where local uploads and the avatar live (default `./data`)            |
| `ADDR`                 | Listen address (default `:4000`)                                      |
| `R2_ACCOUNT_ID`        | Cloudflare R2 account ID (optional; omit to use local disk)           |
| `R2_ACCESS_KEY_ID`     | Cloudflare R2 S3 access key ID                                        |
| `R2_SECRET_ACCESS_KEY` | Cloudflare R2 S3 secret access key                                    |
| `R2_BUCKET`            | Cloudflare R2 bucket name                                             |
| `MEDIA_PUBLIC_URL`     | Public CDN/R2 base URL for media (e.g. `https://media.example.com`)   |
| `PLAUSIBLE_DOMAIN`     | Optional Plausible Analytics domain (disabled when empty)             |
| `PLAUSIBLE_SRC`        | Plausible script URL (default `https://plausible.io/js/script.js`)    |
| `GISCUS_REPO`          | Optional Giscus `owner/repo` for post comments (all 4 vars required)  |
| `GISCUS_REPO_ID`       | Giscus repository ID                                                  |
| `GISCUS_CATEGORY`      | Giscus category name                                                  |
| `GISCUS_CATEGORY_ID`   | Giscus category ID                                                    |
| `GISCUS_MAPPING`       | Giscus mapping (default `pathname`)                                   |
| `GISCUS_THEME`         | Giscus theme (default `preferred_color_scheme`)                       |
| `GISCUS_LANG`          | Giscus language (default `en`)                                        |

## Database

Schema lives in `schema/` and is applied manually as a privileged MySQL user:

```sh
mysql -u root snippetbox < schema/001_sessions.sql
mysql -u root snippetbox < schema/002_posts_tags.sql
mysql -u root snippetbox < schema/003_publish_security_search.sql
```

Tables: `posts` (draft / published / archived, plus `publish_at` scheduling and
`FULLTEXT` search index), `tags`, `post_tags`, `sessions`, `login_events`,
and `settings`.

## Cloudflare R2 Media Storage

By default, uploads are stored in `DATA_DIR/media` under a 16-char SHA-256
content hash (deduplicating identical uploads automatically) along with
responsive resized variants (`480`, `800`, `1200`, `1600`) and WebP copies
(when `cwebp` is available on `PATH`).

To store media in Cloudflare R2:

1. Create an R2 bucket and an S3 API token with read/write permissions.
2. Attach a custom domain (e.g. `https://media.example.com`) to the bucket.
3. Set `R2_ACCOUNT_ID`, `R2_ACCESS_KEY_ID`, `R2_SECRET_ACCESS_KEY`,
   `R2_BUCKET`, and `MEDIA_PUBLIC_URL` in `.env`.
4. Migrate existing local uploads to R2:

```sh
go run ./cmd/web -migrate-media
```

Legacy `/media/<name>` requests automatically redirect (`301`) to
`MEDIA_PUBLIC_URL/<name>` when configured.

## Backups

`scripts/backup.sh` dumps the MySQL database (`mysqldump`) and archives
`DATA_DIR` into timestamped directories under `backups/` (retaining 14 days
by default via `KEEP_DAYS`):

```sh
./scripts/backup.sh
```

Example daily cron job at 03:15 UTC:

```cron
15 3 * * * /path/to/repo/scripts/backup.sh >> /var/log/blog-backup.log 2>&1
```

## The editor

Open **New post**. It is a single column that looks like the published page.

- **Markdown as you type**: `# `, `## `, `- `, `1. `, `[] ` / `[x] ` (to-do),
  `> `, `---`, ```` ```lang ````, `**bold**`, `*italic*`, `` `code` ``,
  `==highlight==`, `~~strike~~`.
- **Slash menu**: type `/` on an empty line for headings, lists, to-do lists,
  quote, callout, toggle (`<details>`), code, table, divider, image, gallery,
  video, and YouTube.
- **Tables**: mini floating toolbar (`+Row`, `-Row`, `+Col`, `-Col`, `Delete`)
  plus `Tab` / `Shift+Tab` cell navigation.
- **Drag-reorder**: drag the gutter grip handle (`⋮⋮`) vertically to reorder blocks.
- **Find & replace**: press `Ctrl/Cmd+F` (or the search button).
- **Persian & RTL**: bundled local fonts (**Vazirmatn**, **Sahel**, **Shabnam**),
  automatic per-block RTL detection, and a toolbar/block-menu RTL/LTR toggle.
- **Code highlighting**: language picker on code blocks + server-side Chroma
  CSS-class highlighting for readers.
- **Media library**: `/admin/media` lists assets, detects unused orphans, and
  deletes unused files safely by age threshold.
- **Scheduled publishing**: set an optional UTC publish date/time in the editor.

## Security & tests

- Everything is sanitized with a bluemonday allow-list on both save and render.
- Strict Content-Security-Policy (no inline scripts or styles on public pages;
  Plausible/Giscus/CDN hosts are added only when configured).
- Admin passwords can be stored as bcrypt hashes (`/admin/security` or
  `ADMIN_PASSWORD_HASH`), with optional RFC 6238 TOTP 2FA and a `login_events`
  audit log on `/admin/security`.
- Login is rate limited (5 failures → 15 min lockout), sessions expire after
  3 hours idle, and state-changing requests require CSRF + `Sec-Fetch-Site`.

Run unit/integration tests and E2E suites:

```sh
go vet ./...
go test ./...
cd e2e && npm install && node smoke.mjs && node editor.mjs && node media.mjs && node flow.mjs && node resp.mjs && node features.mjs
```

Check dependencies monthly for known vulnerabilities:

```sh
go install golang.org/x/vuln/cmd/govulncheck@latest
GOTOOLCHAIN=go1.26.11 govulncheck ./...
```
