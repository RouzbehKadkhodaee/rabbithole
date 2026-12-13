# My Blog

A single-author blog built with Go, following the architecture of Alex
Edwards' *Let's Go*: `cmd/web` for the HTTP application, `internal/` for
models and reusable packages, `ui/` for embedded templates and assets.

Public pages are server-rendered HTML with automatic light/dark theme support
(`prefers-color-scheme` plus a tiny progressive-enhancement `theme.js` toggle
with zero inline JavaScript), full RTL/Persian typography and
search across published posts. The admin has a Notion-style block editor
written in vanilla JS (no build step, no framework).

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
and responsive variants. With R2 configured, new uploads stay in `DATA_DIR/media`
while drafting; publishing copies referenced files and their variants to R2.
Editing an already published post uploads new files to R2 on explicit Save.

Templates and static assets are embedded in the Go binary. Shared template
partials are parsed once at startup and cloned for each page; rebuild the binary
after editing templates or assets. Adjacent and related post links query
metadata without loading full bodies.

## Run

```sh
cp .env.example .env     # then edit it
go run ./cmd/web
```

- Welcome: http://localhost:4000
- Posts: http://localhost:4000/posts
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
| `SITE_URL`             | Canonical origin, e.g. `https://example.com` (canonical and OG links) |
| `SITE_DESCRIPTION`     | Default meta description                  |
| `COOKIE_SECURE`        | `true` behind an HTTPS reverse proxy; automatically enabled with direct TLS |
| `TLS_CERT_FILE`        | PEM certificate chain path for direct HTTPS; requires `TLS_KEY_FILE` |
| `TLS_KEY_FILE`         | PEM private key path for direct HTTPS; requires `TLS_CERT_FILE` |
| `TRUST_PROXY`          | `true` behind a reverse proxy, so client IP uses `X-Forwarded-For`    |
| `SECRET_KEY`           | Optional; encrypts sensitive settings (TOTP secret, Spotify refresh token) at rest with AES-GCM. 32-byte hex/base64 or any passphrase (hashed). Changing it makes existing sealed values undecryptable — re-save them afterwards |
| `DATA_DIR`             | Where local uploads and the avatar live (default `./data`)            |
| `ADDR`                 | Listen address (default `:4000`)                                      |
| `LOG_LEVEL`            | Logging threshold: `debug`, `info` (default), `warn`, or `error`; override with `-log-level` |
| `R2_ACCOUNT_ID`        | Cloudflare R2 account ID (optional; omit to use local disk)           |
| `R2_ACCESS_KEY_ID`     | Cloudflare R2 S3 access key ID                                        |
| `R2_SECRET_ACCESS_KEY` | Cloudflare R2 S3 secret access key                                    |
| `R2_BUCKET`            | Cloudflare R2 bucket name                                             |
| `MEDIA_PUBLIC_URL`     | Public CDN/R2 base URL for media (e.g. `https://media.example.com`)   |

## Optional direct HTTPS

The server uses HTTP by default. To serve HTTPS directly, provide both PEM file
paths in `.env` (or environment variables), using paths readable by the service:

```dotenv
ADDR=:8443
SITE_URL=https://blog.example.com:8443
TLS_CERT_FILE=/etc/blog/tls/fullchain.pem
TLS_KEY_FILE=/etc/blog/tls/privkey.pem
TRUST_PROXY=false
```

Use the address and canonical URL appropriate for your deployment. Direct TLS
accepts TLS 1.2 or newer and automatically enables Secure session cookies and
HSTS, including when `COOKIE_SECURE=false`. An incomplete certificate/key pair,
unreadable file, or mismatched pair stops startup. Certificates are loaded at
startup; restart the service after renewal. Certificate files and private keys
should live outside the source repository.

When an HTTPS reverse proxy such as Caddy terminates TLS, leave both TLS paths
unset, bind the blog to localhost, and set `COOKIE_SECURE=true` and
`TRUST_PROXY=true`. Direct TLS uses one listener; it does not open an additional
HTTP port or obtain/renew certificates.

## Database

Schema files are embedded in the binary (`internal/schema/`) and applied by
the migration runner, which records each file in a `schema_migrations` table
so nothing runs twice:

```sh
go run ./cmd/web -migrate
```

Run it after deploying a new binary (the `make deploy` target does this
automatically). The hourly maintenance goroutine also prunes the `login_events`
audit log after 90 days; expired sessions are removed by scs itself every
5 minutes.

Tables: `posts` (draft / published / archived, plus `publish_at` scheduling and
`FULLTEXT` search index), `post_revisions` (pre-save snapshots, newest 20 per
post), `tags`, `post_tags`, `sessions`, `login_events`, `settings`,
`library_items`, and `library_updates`.

## Cloudflare R2 Media Storage

By default, uploads are stored in `DATA_DIR/media` under a 16-char SHA-256
content hash (deduplicating identical uploads automatically) along with
responsive resized variants (`480`, `800`, `1200`, `1600`) and WebP copies
(when `cwebp` is available on `PATH`).

To use Cloudflare R2 for published media:

1. Create an R2 bucket and an S3 API token with read/write permissions.
2. Attach a custom domain (e.g. `https://media.example.com`) to the bucket.
3. Set `R2_ACCOUNT_ID`, `R2_ACCESS_KEY_ID`, `R2_SECRET_ACCESS_KEY`,
   `R2_BUCKET`, and `MEDIA_PUBLIC_URL` in `.env`.
4. Migrate media referenced by existing published/scheduled posts to R2
   (draft-only uploads stay local; `BLOG_DSN` is required):

```sh
go run ./cmd/web -migrate-media
```

New uploads remain on local disk until Publish (including scheduled publishing).
Draft previews and the media library serve these local files directly, even when
`MEDIA_PUBLIC_URL` is configured. Keep `DATA_DIR` on persistent storage: it now
holds draft media as well as the avatar. On publication, the original and its
responsive/WebP variants are copied to R2; local copies are removed only after
all copies succeed. Failed transfers retain the local files and roll back new
remote copies so publishing can be retried.

Saving an edit moves previously referenced remote media to a `trash/` prefix
when no saved post uses it anymore. Deleting a post trashes its unshared media
from both local disk and R2, including variants. Drafts and archived posts
protect shared files too. Removed local draft uploads are retained for Undo; a
startup and hourly sweep trashes unreferenced uploads older than 24 hours.
Automatic cleanup is therefore soft: trashed objects are purged for good only
after 7 days, and manual deletions from the media library use the same trash.
Saved draft media is retained regardless of age. Cleanup failures are logged
and retried by the sweep. These operations are serialized within one server
process.

Never point a local or test server at a production R2 bucket while its
database differs: the sweep decides "unused" from the database it can see, and
a mismatched database makes published media look orphaned.

Legacy `/media/<name>` requests redirect (`301`) to
`MEDIA_PUBLIC_URL/<name>` when configured, except while that file is staged locally.

## Backups

`scripts/backup.sh` dumps the MySQL database (`mysqldump`) and archives
`DATA_DIR` into timestamped directories under `backups/` (retaining 14 days
by default via `KEEP_DAYS`):

```sh
./scripts/backup.sh
```

When R2 is configured, published media lives in the bucket and is *not* part
of the `DATA_DIR` archive. Cover it with `scripts/backup-r2.sh` (uses rclone),
and enable bucket versioning in the Cloudflare dashboard so deleted or
overwritten objects stay recoverable:

```sh
./scripts/backup-r2.sh
```

Test restores periodically — an untested backup is a hope, not a plan.

Example daily cron job at 03:15 UTC:

```cron
15 3 * * * /path/to/repo/scripts/backup.sh >> /var/log/blog-backup.log 2>&1
30 3 * * * /path/to/repo/scripts/backup-r2.sh >> /var/log/blog-backup.log 2>&1
```

## Welcome page and reading experience

`/` is the welcome page with a short introduction, an about section, and the
latest three posts. The full archive lives at `/posts`; existing `/post/<slug>`
links are unchanged, and old `/?page=...` links redirect to the archive.

To reuse the blog, set your site name and URL in `.env`, sign in, and open
**Admin → Site pages**. Replace the sample author name, bio, and welcome text.
Home and About both accept Markdown for page content, and About has an image
picker. Save to publish the edits. Page content is stored in MySQL settings
and included in database backups. No source changes or rebuild are needed.

Posts support an optional, author-written introduction of up to 400 characters
in the editor. It appears beneath the title and supplies list excerpts and the
page description; it is separate from the article body and included in drafts,
autosave, local backups, and preview.

Articles have bilingual typography, quieter metadata, topic tags at the end,
and a table of contents when the body has at least three headings. Heading
anchors and contents are rendered by Go; they work without JavaScript. On wide
screens the contents stay in a sticky sidebar; smaller screens use a collapsible
outline. Heading IDs support Persian text and duplicate section names.

An article-only script adds reading progress, current-section highlighting,
heading links, code-copy controls with language labels, and keyboard-accessible
image enlargement. Images retain their saved width/height attributes. No new
frontend framework or external script is required. Search is available from the
magnifier in the header, including with JavaScript disabled.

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
- **Tag limits**: the editor shows a live count, with up to 12 tags per post and
  40 characters per tag; excess input is reported rather than silently dropped.
- **Introduction**: an optional opening sentence beneath the published title.
- **Font selection**: the font menu highlights the current font and identifies
  selections containing mixed fonts.
- **Save state**: Save fades and is disabled when the editor matches the last
  successful save, including after reverting an edit.
- **Post history**: a snapshot is recorded before every explicit save (the
  newest 20 are kept). **History** in the editor toolbar lists them; each can
  be viewed read-only and restored. Restoring reverts title, introduction,
  body and tags — the address never changes — and snapshots the state being
  replaced, so a restore is itself undoable.
- **Upload feedback**: a reduced-motion-aware spinner stays visible during
  transfer and server processing; image controls show the current width percent.
- **Persian & RTL**: bundled local fonts (**Vazirmatn**, **Sahel**, **Shabnam**),
  automatic per-block RTL detection, and a toolbar/block-menu RTL/LTR toggle. Persian numbered lists use Persian
  digits; choosing a font on list items also styles their number markers.
- **Code highlighting**: language picker on code blocks + server-side Chroma
  CSS-class highlighting for readers.
- **Media library**: `/admin/media` lists assets, detects unused orphans, and
  moves unused files to a recoverable 7-day trash by age threshold. The
  dropdown beside the button only sets that age threshold — the tabs above
  filter the grid.
- **Scheduled publishing**: set an optional UTC publish date/time in the editor.

## Security & tests

- Everything is sanitized with a bluemonday allow-list on both save and render.
- Strict Content-Security-Policy (no inline scripts or styles on public pages;
  media CDN hosts are added only when configured).
- Admin passwords can be stored as bcrypt hashes (`/admin/security` or
  `ADMIN_PASSWORD_HASH`), with optional RFC 6238 TOTP 2FA and a `login_events`
  audit log on `/admin/security`.
- With `SECRET_KEY` set, the TOTP secret and Spotify refresh token are
  encrypted at rest (AES-GCM); values written before that keep working as
  plaintext until they are rewritten.
- Login is rate limited (5 failures → 15 min lockout), public search is
  rate limited (30 queries/min/IP), sessions expire after 3 hours idle, and
  state-changing requests require CSRF + `Sec-Fetch-Site`.

Run unit/integration tests and E2E suites. DB-backed tests need a MySQL
test database (they skip without it):

```sh
go vet ./...
export BLOG_TEST_DSN='user:pass@/testdb?parseTime=true'   # a scratch database
go run ./cmd/web -migrate                                  # apply the schema once
go test -p 1 ./...                                         # -p 1: DB-backed packages share one test database
cd e2e && npm install && node smoke.mjs && node editor.mjs && node media.mjs && node flow.mjs && node resp.mjs && node features.mjs && node improvements.mjs && node reading.mjs && node search.mjs && node commonplace.mjs
npx eslint ui/static/js                                     # JavaScript linting
```

When running the suites against a local server, start it with the R2 and
`MEDIA_PUBLIC_URL` variables empty (and a scratch `DATA_DIR`). A server
pointed at the production bucket/CDN will 301 test uploads to real media
hosts, and the suites' "no failed requests" checks then fail on redirects
to objects that do not exist locally. `make e2e` generates the shared
`/tmp/genimg` fixtures first.

GitHub Actions runs vet, migrations, tests, govulncheck, and eslint on every
push (`.github/workflows/ci.yml`). Check dependencies monthly for known
vulnerabilities:

```sh
go install golang.org/x/vuln/cmd/govulncheck@latest
govulncheck ./...
```

CI fails on any known vulnerability, so dependency bumps (including the Go
toolchain in `go.mod`) are part of keeping the build green.

## Deployment

The VPS runs the blog as `myblog.service` (systemd) from its app directory,
serving HTTPS directly on :443. The Makefile automates the build → transfer →
migrate → restart → health-check loop:

```sh
make deploy      # cross-compiles for linux/amd64, scp's to the VPS, applies
                 # pending migrations, swaps the binary (keeping myblog.old),
                 # restarts, then curls /healthz
make rollback    # restores myblog.old and restarts, if a deploy misbehaves
make build       # native dev build with version stamped via -ldflags
```

The VPS keeps the app's MySQL user least-privilege (no DDL), so
`make deploy` applies migrations with `scripts/deploy-migrations.sh`
using a privileged user; the binary's own `-migrate` flag is for local
development where the DB user can create tables.

The server and directory are configurable: `make deploy SERVER=user@host
APP_DIR='/path/to/app' HEALTHZ=https://example.com/healthz`.

`GET /healthz` reports `{"status":"ok","version":"..."}` (503 when the
database is unreachable) — point an uptime monitor at it.

**Single instance:** the render cache, rate limiters, media index, and session
epoch live in process memory. Run one blog process; horizontal scaling would
need that state moved to MySQL or Redis first.

## Feeds & sitemap

`/feed.xml` (RSS 2.0, latest 20 posts) and `/sitemap.xml` are served when
`SITE_URL` is set; without it both return 404. `robots.txt` references the
sitemap. Both are cached briefly at the edge.

## About, Now, and Shelf

`/about` displays the introduction and image from Site pages. `/now` shows current
books, projects, podcasts, and films finished in the past seven days. `/shelf`
keeps the full public archive, with a dated progress and notes timeline per item.
Use **Now & shelf** in the admin dashboard to add items and quickly record a
chapter, page, percentage, rating, or thought. Earlier notes remain in history.
Items and individual notes can be private; spoiler notes require opening a
labelled disclosure. Upload cover images directly from the shelf item form.
Saved covers and page images protect shared uploads from media cleanup. Progress
history grows when a tracked value changes or you add a note.

Apply `schema/005_commonplace.sql` once before starting this version (and `004`
if your installation has not applied it yet). Apply `006_podcast_duration.sql` after
`005` to enable podcast duration. Enter elapsed and total minutes. Use zero for an
unknown total. Existing episode counts remain available, and switching units
requires entering the corresponding progress and total for the new unit.

Optional profile configuration in `.env`:

```dotenv
CONTACT_EMAIL=hello@your-domain.example
CONTACT_GITHUB=https://github.com/your-username
SITE_TIMEZONE=Asia/Tehran
# Leave empty until you have designed your own icon:
SITE_ICON=
```

Email/GitHub contact links are hidden when unset. This is a `mailto:` contact
link, so the blog needs no SMTP credentials. Configure email delivery separately:
Cloudflare Email Routing handles incoming forwarding. Gmail is ending third-party
“Send mail as” support in January 2027, according to
[Google's notice](https://support.google.com/mail/answer/22370?hl=en); use a domain
mailbox or another sending provider for a lasting setup. `SITE_ICON` can later
point to an embedded `/static/` asset or HTTPS URL; rebuild after adding assets.

### Optional Spotify listening card

1. Create a Spotify developer app with your Premium account. Register the exact
   redirect URI `https://your-domain.example/admin/spotify/callback`.
2. Add `SPOTIFY_CLIENT_ID`, `SPOTIFY_CLIENT_SECRET`, and
   `SPOTIFY_REDIRECT_URI` to `.env`, then restart the server.
3. Open **Admin → Now & shelf → Connect Spotify** and authorize your account.
   The refresh token is stored server-side in `settings`, including token
   rotations; no manual token copying is needed. `SPOTIFY_REFRESH_TOKEN` is an
   optional initial seed, not normally required. Saved tokens take precedence.
4. Use the listening visibility control to hide/show the public card.

Spotify requires HTTPS redirect URIs, except literal loopback addresses such as
`http://127.0.0.1:4000/admin/spotify/callback` for local development (`localhost`
is not supported). Match the origin you use to sign into the admin so the OAuth
session cookie remains available. Keep the three read scopes requested by the
app: current playback, recently played, and top items.

A background worker polls at most once a minute, with request timeouts and
rate-limit backoff; public requests read a memory snapshot. The Now page refreshes
that snapshot only while visible. The card shows current/recent playback and
Spotify's native short-term favorites (approximately four weeks), rather than
claiming daily or weekly rankings. No playback history is stored in the blog.
Disconnected, private, and empty cards stay hidden. Stale playback loses its
“playing” status and is eventually removed. Reconnect if Spotify expires or
revokes the refresh token; current developer refresh tokens have a six-month
lifetime. Remove any optional environment seed if it is no longer valid.

The Spotify logo in `ui/static/img/spotify-logo.svg` comes from the
[official Spotify design assets](https://developer.spotify.com/documentation/design).
It is used only to attribute and link the listening card to Spotify.

## Search

Search requires all terms to appear across the title, introduction, visible
post text, or tags. Results favor title and tag matches and show highlighted
excerpts. Use `/` or `Ctrl/Cmd+K` outside text fields to open search. Search
reads the public post collection, with no new index migration required, and
is rate limited to 30 queries per minute per IP.
