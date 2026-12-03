# My Blog

A single-author blog built with Go, following the architecture of Alex
Edwards' *Let's Go*: `cmd/web` for the HTTP application, `internal/` for
models and reusable packages, `ui/` for embedded templates and assets.

Public pages are server-rendered HTML with automatic light/dark theme support
(`prefers-color-scheme` plus a tiny progressive-enhancement `theme.js` toggle
with zero inline JavaScript), full RTL/Persian typography, a sitemap, and
title search. The admin has a Notion-style block editor written in vanilla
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
and responsive variants. With R2 configured, new uploads stay in `DATA_DIR/media`
while drafting; publishing copies referenced files and their variants to R2.
Editing an already published post uploads new files to R2 on explicit Save.

Templates and static assets are embedded in the Go binary. Shared template
partials are parsed once at startup and cloned for each page; rebuild the binary
after editing templates or assets. Navigation links and the sitemap query post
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
| `SITE_URL`             | Canonical origin, e.g. `https://example.com` (canonical, OG, sitemap) |
| `SITE_DESCRIPTION`     | Default meta description                  |
| `COOKIE_SECURE`        | `true` behind an HTTPS reverse proxy; automatically enabled with direct TLS |
| `TLS_CERT_FILE`        | PEM certificate chain path for direct HTTPS; requires `TLS_KEY_FILE` |
| `TLS_KEY_FILE`         | PEM private key path for direct HTTPS; requires `TLS_CERT_FILE` |
| `TRUST_PROXY`          | `true` behind a reverse proxy, so client IP uses `X-Forwarded-For`    |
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

Schema lives in `schema/` and is applied manually as a privileged MySQL user:

```sh
mysql -u root snippetbox < schema/001_sessions.sql
mysql -u root snippetbox < schema/002_posts_tags.sql
mysql -u root snippetbox < schema/003_publish_security_search.sql
mysql -u root snippetbox < schema/004_post_introduction.sql
mysql -u root snippetbox < schema/005_commonplace.sql
mysql -u root snippetbox < schema/006_podcast_duration.sql
```

Existing installations must apply `004_post_introduction.sql` once before
starting this version. It adds an optional introduction with an empty default
for existing posts, and rebuilds the full-text index to include introductions.

Tables: `posts` (draft / published / archived, plus `publish_at` scheduling and
`FULLTEXT` search index), `tags`, `post_tags`, `sessions`, `login_events`,
`settings`, `library_items`, and `library_updates`.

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

Saving an edit removes previously referenced remote media when no saved post
uses it anymore. Permanently deleting a post removes its unshared media from
both local disk and R2, including variants. Drafts and archived posts protect
shared files too. Removed local draft uploads are retained for Undo; a startup
and hourly sweep removes unreferenced uploads older than 24 hours. Saved draft
media is retained regardless of age. Cleanup failures are logged and retried by
the sweep. These operations are serialized within one server process.

Legacy `/media/<name>` requests redirect (`301`) to
`MEDIA_PUBLIC_URL/<name>` when configured, except while that file is staged locally.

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
- **Upload feedback**: a reduced-motion-aware spinner stays visible during
  transfer and server processing; image controls show the current width percent.
- **Persian & RTL**: bundled local fonts (**Vazirmatn**, **Sahel**, **Shabnam**),
  automatic per-block RTL detection, and a toolbar/block-menu RTL/LTR toggle. Persian numbered lists use Persian
  digits; choosing a font on list items also styles their number markers.
- **Code highlighting**: language picker on code blocks + server-side Chroma
  CSS-class highlighting for readers.
- **Media library**: `/admin/media` lists assets, detects unused orphans, and
  deletes unused files safely by age threshold.
- **Scheduled publishing**: set an optional UTC publish date/time in the editor.

## Security & tests

- Everything is sanitized with a bluemonday allow-list on both save and render.
- Strict Content-Security-Policy (no inline scripts or styles on public pages;
  media CDN hosts are added only when configured).
- Admin passwords can be stored as bcrypt hashes (`/admin/security` or
  `ADMIN_PASSWORD_HASH`), with optional RFC 6238 TOTP 2FA and a `login_events`
  audit log on `/admin/security`.
- Login is rate limited (5 failures → 15 min lockout), sessions expire after
  3 hours idle, and state-changing requests require CSRF + `Sec-Fetch-Site`.

Run unit/integration tests and E2E suites:

```sh
go vet ./...
go test ./...
cd e2e && npm install && node smoke.mjs && node editor.mjs && node media.mjs && node flow.mjs && node resp.mjs && node features.mjs && node improvements.mjs && node reading.mjs
```

Check dependencies monthly for known vulnerabilities:

```sh
go install golang.org/x/vuln/cmd/govulncheck@latest
GOTOOLCHAIN=go1.26.11 govulncheck ./...
```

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

Search matches titles only, requiring every query term to occur in the title
(in any order, case-insensitively). It supports short and partial words, Persian
half-spaces, and common Arabic/Persian letter variants. `%`, `_`, and `=` are
literal characters, not wildcard commands. Bodies, HTML markup, introductions,
and tags do not affect results; draft, archived, and future posts stay hidden.
No fallback broadens a query when it has no matches. No database migration is
needed for this change. The existing full-text index is no longer queried.

RSS feeds and Plausible Analytics have been removed, including their public
links, routes, script, and environment settings. `/feed.xml` and `/rss.xml`
now return 404. The sitemap remains available.
