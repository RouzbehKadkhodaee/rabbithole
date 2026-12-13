package models

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Post lifecycle states.
const (
	MaxPostTags = 12
	MaxTagChars = 40

	StatusDraft     = "draft"
	StatusPublished = "published"
	StatusArchived  = "archived"
)

type Tag struct {
	ID   int
	Name string
	Slug string
}

// TagCount is a tag with the number of published posts using it.
type TagCount struct {
	Tag
	Count int
}

type Post struct {
	ID          int
	Title       string
	Intro       string
	Slug        string
	Body        string
	Status      string
	Created     time.Time
	Updated     time.Time
	PublishedAt sql.NullTime
	PublishAt   sql.NullTime
	Tags        []Tag

	// Excerpt, ReadingTime and RTL are presentational only, populated by
	// the handlers for display; they are never stored in the database.
	// RTL follows the post's own language so metadata lines stay
	// aligned even when they start with a neutral date.
	Excerpt     string
	ReadingTime int
	RTL         bool
}

// IsScheduled reports whether a published post is scheduled for a future time.
func (p Post) IsScheduled() bool {
	return p.Status == StatusPublished && p.PublishAt.Valid && p.PublishAt.Time.After(time.Now().UTC())
}

// EffectivePublishedAt returns the scheduled publish time when set, otherwise PublishedAt.
func (p Post) EffectivePublishedAt() sql.NullTime {
	if p.PublishAt.Valid {
		return p.PublishAt
	}
	return p.PublishedAt
}

const publicWhere = "status = 'published' AND (publish_at IS NULL OR publish_at <= UTC_TIMESTAMP())"

type PostModel struct {
	DB *sql.DB
}

// dbtx is satisfied by both *sql.DB and *sql.Tx, letting the helper
// functions below run either standalone or inside a transaction.
type dbtx interface {
	QueryRow(query string, args ...any) *sql.Row
	Query(query string, args ...any) (*sql.Rows, error)
}

// Insert creates a new post (in a transaction so that the post and its
// tags are written atomically) and returns its id.
func (m *PostModel) Insert(title, body, status, rawTags, intro string) (int, error) {
	if utf8.RuneCountInString(intro) > 400 {
		return 0, fmt.Errorf("introduction must be at most 400 characters")
	}
	if err := ValidateTags(rawTags); err != nil {
		return 0, err
	}
	tx, err := m.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	slug, err := uniqueSlug(tx, "posts", slugify(title), 0)
	if err != nil {
		return 0, err
	}

	status = normalizeStatus(status)

	result, err := tx.Exec(`
		INSERT INTO posts (title, intro, slug, body, status, created, updated, published_at)
		VALUES (?, ?, ?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP(),
			IF(? = 'published', UTC_TIMESTAMP(), NULL))`,
		title, intro, slug, body, status, status)
	if err != nil {
		return 0, err
	}

	id, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}

	if err := setTags(tx, int(id), rawTags); err != nil {
		return 0, err
	}

	// Keep an initial snapshot so the very first edit is undoable too.
	if err := snapshotRevisionTx(tx, Post{ID: int(id), Title: title, Intro: intro, Slug: slug, Body: body}, rawTags); err != nil {
		return 0, err
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}

	return int(id), nil
}

// Update changes the title, body and tags of an existing post.
//
// While a post has never been published its slug follows the title (so
// a draft started as "Untitled" does not keep that URL forever). Once
// it has been published the slug is frozen so links never break.
func (m *PostModel) Update(id int, title, body, rawTags, intro string) error {
	if utf8.RuneCountInString(intro) > 400 {
		return fmt.Errorf("introduction must be at most 400 characters")
	}
	if err := ValidateTags(rawTags); err != nil {
		return err
	}
	tx, err := m.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var publishedAt sql.NullTime
	err = tx.QueryRow(`SELECT published_at FROM posts WHERE id = ? FOR UPDATE`, id).Scan(&publishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoRecord
	}
	if err != nil {
		return err
	}

	if publishedAt.Valid {
		_, err = tx.Exec(`UPDATE posts SET title = ?, intro = ?, body = ?, updated = UTC_TIMESTAMP() WHERE id = ?`,
			title, intro, body, id)
	} else {
		var slug string
		slug, err = uniqueSlug(tx, "posts", slugify(title), id)
		if err != nil {
			return err
		}
		_, err = tx.Exec(`UPDATE posts SET title = ?, intro = ?, slug = ?, body = ?, updated = UTC_TIMESTAMP() WHERE id = ?`,
			title, intro, slug, body, id)
	}
	if err != nil {
		return err
	}

	if err := setTags(tx, id, rawTags); err != nil {
		return err
	}

	return tx.Commit()
}

// SetStatus moves a post between draft, published and archived.
// The original publish date is preserved across unpublish/archive.
func (m *PostModel) SetStatus(id int, status string) error {
	switch normalizeStatus(status) {
	case StatusPublished:
		_, err := m.DB.Exec(`UPDATE posts SET status = ?,
			published_at = COALESCE(published_at, UTC_TIMESTAMP()), updated = UTC_TIMESTAMP()
			WHERE id = ?`, StatusPublished, id)
		return err
	case StatusArchived:
		_, err := m.DB.Exec(`UPDATE posts SET status = ?, updated = UTC_TIMESTAMP() WHERE id = ?`,
			StatusArchived, id)
		return err
	default:
		_, err := m.DB.Exec(`UPDATE posts SET status = ?, updated = UTC_TIMESTAMP() WHERE id = ?`,
			StatusDraft, id)
		return err
	}
}

// SetPublishAt updates the scheduled publication timestamp of a post.
func (m *PostModel) SetPublishAt(id int, at sql.NullTime) error {
	_, err := m.DB.Exec(`UPDATE posts SET publish_at = ?, updated = UTC_TIMESTAMP() WHERE id = ?`, at, id)
	return err
}

// UpdateSlug sets a custom unique slug on an existing post.
func (m *PostModel) UpdateSlug(id int, rawSlug string) (string, error) {
	tx, err := m.DB.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	slug, err := uniqueSlug(tx, "posts", slugify(rawSlug), id)
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(`UPDATE posts SET slug = ?, updated = UTC_TIMESTAMP() WHERE id = ?`, slug, id); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return slug, nil
}

func (m *PostModel) Delete(id int) error {
	// post_tags rows cascade; afterwards drop any tags that no longer
	// belong to any post.
	if _, err := m.DB.Exec(`DELETE FROM posts WHERE id = ?`, id); err != nil {
		return err
	}

	_, err := m.DB.Exec(`DELETE FROM tags
		WHERE NOT EXISTS (SELECT 1 FROM post_tags WHERE post_tags.tag_id = tags.id)`)
	return err
}

// Get returns one post by id, whatever its status (admin use).
func (m *PostModel) Get(id int) (Post, error) {
	var p Post
	err := m.DB.QueryRow(`
		SELECT id, title, intro, slug, body, status, created, updated, published_at, publish_at
		FROM posts WHERE id = ?`, id).
		Scan(&p.ID, &p.Title, &p.Intro, &p.Slug, &p.Body, &p.Status, &p.Created, &p.Updated, &p.PublishedAt, &p.PublishAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Post{}, ErrNoRecord
	}
	if err != nil {
		return Post{}, err
	}

	p.Tags, err = tagsFor(m.DB, p.ID)
	return p, err
}

// GetBySlug returns a *published* post by its slug (public pages).
func (m *PostModel) GetBySlug(slug string) (Post, error) {
	var p Post
	err := m.DB.QueryRow(`
		SELECT id, title, intro, slug, body, status, created, updated, published_at, publish_at
		FROM posts WHERE slug = ? AND `+publicWhere, slug).
		Scan(&p.ID, &p.Title, &p.Intro, &p.Slug, &p.Body, &p.Status, &p.Created, &p.Updated, &p.PublishedAt, &p.PublishAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Post{}, ErrNoRecord
	}
	if err != nil {
		return Post{}, err
	}

	p.Tags, err = tagsFor(m.DB, p.ID)
	return p, err
}

// Latest returns a page of published posts (newest first) plus the
// total number of published posts.
func (m *PostModel) Latest(page, perPage int) ([]Post, int, error) {
	var total int
	if err := m.DB.QueryRow(`SELECT COUNT(*) FROM posts WHERE ` + publicWhere).Scan(&total); err != nil {
		return nil, 0, err
	}

	posts, err := m.queryPosts(`
		SELECT id, title, intro, slug, body, status, created, updated, published_at, publish_at
		FROM posts
		WHERE `+publicWhere+`
		ORDER BY COALESCE(publish_at, published_at) DESC, id DESC
		LIMIT ? OFFSET ?`, perPage, (page-1)*perPage)
	if err != nil {
		return nil, 0, err
	}

	if err := attachTags(m.DB, posts); err != nil {
		return nil, 0, err
	}

	return posts, total, nil
}

// ListAll returns a page of all posts, optionally filtered by status
// (pass "" for everything), plus the matching total. Admin use.
func (m *PostModel) ListAll(status string, page, perPage int) ([]Post, int, error) {
	where := ""
	args := []any{}
	switch status {
	case StatusDraft, StatusPublished, StatusArchived:
		where = " WHERE status = ?"
		args = append(args, status)
	}

	var total int
	if err := m.DB.QueryRow(`SELECT COUNT(*) FROM posts`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	posts, err := m.queryPosts(`
		SELECT id, title, intro, slug, body, status, created, updated, published_at, publish_at
		FROM posts`+where+`
		ORDER BY updated DESC, id DESC
		LIMIT ? OFFSET ?`, append(args, perPage, (page-1)*perPage)...)
	if err != nil {
		return nil, 0, err
	}

	if err := attachTags(m.DB, posts); err != nil {
		return nil, 0, err
	}

	return posts, total, nil
}

type PostCounts struct {
	All, Draft, Published, Scheduled, Archived int
}

// AdminStatusCounts returns post totals grouped by admin dashboard tab.
func (m *PostModel) AdminStatusCounts() (PostCounts, error) {
	var c PostCounts
	err := m.DB.QueryRow(`
		SELECT
			COUNT(*),
			COALESCE(SUM(status = 'draft'), 0),
			COALESCE(SUM(status = 'published' AND (publish_at IS NULL OR publish_at <= UTC_TIMESTAMP())), 0),
			COALESCE(SUM(status = 'published' AND publish_at > UTC_TIMESTAMP()), 0),
			COALESCE(SUM(status = 'archived'), 0)
		FROM posts`).Scan(&c.All, &c.Draft, &c.Published, &c.Scheduled, &c.Archived)
	return c, err
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// ListAdmin returns a page of posts filtered by admin tab status (all, draft,
// published, scheduled, archived) and an optional title/tag search query.
func (m *PostModel) ListAdmin(status, query string, page, perPage int) ([]Post, int, error) {
	var conds []string
	var args []any

	switch status {
	case StatusDraft:
		conds = append(conds, "p.status = 'draft'")
	case StatusPublished:
		conds = append(conds, "p.status = 'published' AND (p.publish_at IS NULL OR p.publish_at <= UTC_TIMESTAMP())")
	case "scheduled":
		conds = append(conds, "p.status = 'published' AND p.publish_at > UTC_TIMESTAMP()")
	case StatusArchived:
		conds = append(conds, "p.status = 'archived'")
	}

	if q := strings.TrimSpace(query); q != "" {
		pat := "%" + escapeLike(q) + "%"
		conds = append(conds, `(p.title LIKE ? ESCAPE '\\' OR EXISTS (
			SELECT 1 FROM post_tags pt JOIN tags t ON t.id = pt.tag_id
			WHERE pt.post_id = p.id AND t.name LIKE ? ESCAPE '\\'
		))`)
		args = append(args, pat, pat)
	}

	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}

	var total int
	if err := m.DB.QueryRow(`SELECT COUNT(*) FROM posts p`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	posts, err := m.queryPosts(`
		SELECT p.id, p.title, p.intro, p.slug, p.body, p.status, p.created, p.updated, p.published_at, p.publish_at
		FROM posts p`+where+`
		ORDER BY p.updated DESC, p.id DESC
		LIMIT ? OFFSET ?`, append(args, perPage, (page-1)*perPage)...)
	if err != nil {
		return nil, 0, err
	}

	if err := attachTags(m.DB, posts); err != nil {
		return nil, 0, err
	}

	return posts, total, nil
}

// ListByTag returns a page of published posts carrying the given tag,
// plus the tag itself and the matching total.
func (m *PostModel) ListByTag(tagSlug string, page, perPage int) (Tag, []Post, int, error) {
	var tag Tag
	err := m.DB.QueryRow(`SELECT id, name, slug FROM tags WHERE slug = ?`, tagSlug).
		Scan(&tag.ID, &tag.Name, &tag.Slug)
	if errors.Is(err, sql.ErrNoRows) {
		return Tag{}, nil, 0, ErrNoRecord
	}
	if err != nil {
		return Tag{}, nil, 0, err
	}

	var total int
	if err := m.DB.QueryRow(`SELECT COUNT(*)
		FROM posts p JOIN post_tags pt ON pt.post_id = p.id
		WHERE pt.tag_id = ? AND p.status = 'published' AND (p.publish_at IS NULL OR p.publish_at <= UTC_TIMESTAMP())`, tag.ID).Scan(&total); err != nil {
		return tag, nil, 0, err
	}

	posts, err := m.queryPosts(`
		SELECT p.id, p.title, p.intro, p.slug, p.body, p.status, p.created, p.updated, p.published_at, p.publish_at
		FROM posts p JOIN post_tags pt ON pt.post_id = p.id
		WHERE pt.tag_id = ? AND p.status = 'published' AND (p.publish_at IS NULL OR p.publish_at <= UTC_TIMESTAMP())
		ORDER BY COALESCE(p.publish_at, p.published_at) DESC, p.id DESC
		LIMIT ? OFFSET ?`, tag.ID, perPage, (page-1)*perPage)
	if err != nil {
		return tag, nil, 0, err
	}

	if err := attachTags(m.DB, posts); err != nil {
		return tag, nil, 0, err
	}

	return tag, posts, total, nil
}

// AllTags returns every tag that appears on at least one published
// post, with its count, ordered by name.
func (m *PostModel) AllTags() ([]TagCount, error) {
	rows, err := m.DB.Query(`
		SELECT t.id, t.name, t.slug, COUNT(pt.post_id)
		FROM tags t
		JOIN post_tags pt ON pt.tag_id = t.id
		JOIN posts p ON p.id = pt.post_id
		WHERE p.status = 'published' AND (p.publish_at IS NULL OR p.publish_at <= UTC_TIMESTAMP())
		GROUP BY t.id, t.name, t.slug
		ORDER BY t.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tags := []TagCount{}
	for rows.Next() {
		var tc TagCount
		if err := rows.Scan(&tc.ID, &tc.Name, &tc.Slug, &tc.Count); err != nil {
			return nil, err
		}
		tags = append(tags, tc)
	}

	return tags, rows.Err()
}

// AllTagNames returns the name of every tag in use by any post
// (drafts included), for autocomplete in the editor.
func (m *PostModel) AllTagNames() ([]string, error) {
	rows, err := m.DB.Query(`
		SELECT DISTINCT t.name FROM tags t
		JOIN post_tags pt ON pt.tag_id = t.id
		ORDER BY t.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	names := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}

	return names, rows.Err()
}

// ValidateTags rejects tags that would otherwise be silently omitted on save.
func ValidateTags(raw string) error {
	seen := make(map[string]bool)
	for _, name := range strings.Split(raw, ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if utf8.RuneCountInString(name) > MaxTagChars {
			return fmt.Errorf("tags must be at most %d characters", MaxTagChars)
		}
		seen[strings.ToLower(name)] = true
	}
	if len(seen) > MaxPostTags {
		return fmt.Errorf("a post supports at most %d tags", MaxPostTags)
	}
	return nil
}

// PrevNext returns the ID, title and slug of the chronologically older
// (prev) and newer (next) published posts relative to post.
func (m *PostModel) PrevNext(post Post) (prev *Post, next *Post, err error) {
	eff := post.EffectivePublishedAt()
	if !eff.Valid {
		return nil, nil, nil
	}

	var p Post
	err = m.DB.QueryRow(`
		SELECT id, title, slug
		FROM posts
		WHERE `+publicWhere+` AND (COALESCE(publish_at, published_at) < ? OR (COALESCE(publish_at, published_at) = ? AND id < ?))
		ORDER BY COALESCE(publish_at, published_at) DESC, id DESC
		LIMIT 1`, eff.Time, eff.Time, post.ID).
		Scan(&p.ID, &p.Title, &p.Slug)
	if err == nil {
		prev = &p
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, nil, err
	}

	var n Post
	err = m.DB.QueryRow(`
		SELECT id, title, slug
		FROM posts
		WHERE `+publicWhere+` AND (COALESCE(publish_at, published_at) > ? OR (COALESCE(publish_at, published_at) = ? AND id > ?))
		ORDER BY COALESCE(publish_at, published_at) ASC, id ASC
		LIMIT 1`, eff.Time, eff.Time, post.ID).
		Scan(&n.ID, &n.Title, &n.Slug)
	if err == nil {
		next = &n
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, nil, err
	}

	return prev, next, nil
}

// Related returns summaries (without bodies or tags) of up to limit published
// posts sharing at least one tag with postID.
func (m *PostModel) Related(postID, limit int) ([]Post, error) {
	if limit <= 0 {
		limit = 3
	}
	return m.queryPostSummaries(`
		SELECT p.id, p.title, p.slug, p.updated, p.published_at, p.publish_at
		FROM posts p
		JOIN post_tags pt ON pt.post_id = p.id
		WHERE pt.tag_id IN (SELECT tag_id FROM post_tags WHERE post_id = ?)
			AND p.id <> ?
			AND p.status = 'published' AND (p.publish_at IS NULL OR p.publish_at <= UTC_TIMESTAMP())
		GROUP BY p.id, p.title, p.slug, p.updated, p.published_at, p.publish_at
		ORDER BY COUNT(pt.tag_id) DESC, COALESCE(p.publish_at, p.published_at) DESC, p.id DESC
		LIMIT ?`, postID, postID, limit)
}

// queryPostSummaries avoids loading post bodies for link-only views.
func (m *PostModel) queryPostSummaries(query string, args ...any) ([]Post, error) {
	rows, err := m.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	posts := []Post{}
	for rows.Next() {
		var p Post
		if err := rows.Scan(&p.ID, &p.Title, &p.Slug, &p.Updated, &p.PublishedAt, &p.PublishAt); err != nil {
			return nil, err
		}
		posts = append(posts, p)
	}
	return posts, rows.Err()
}

// AllBodies returns the body of every post (including drafts and archived) for media orphan checks.
func (m *PostModel) AllBodies() ([]string, error) {
	rows, err := m.DB.Query(`SELECT body FROM posts`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var bodies []string
	for rows.Next() {
		var b string
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		bodies = append(bodies, b)
	}
	return bodies, rows.Err()
}

type PostMediaRef struct {
	ID    int
	Title string
	Body  string
}

// AllMediaRefs returns ID, title, and body of every post for media usage attribution.
func (m *PostModel) AllMediaRefs() ([]PostMediaRef, error) {
	rows, err := m.DB.Query(`SELECT id, title, body FROM posts`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var refs []PostMediaRef
	for rows.Next() {
		var r PostMediaRef
		if err := rows.Scan(&r.ID, &r.Title, &r.Body); err != nil {
			return nil, err
		}
		refs = append(refs, r)
	}
	return refs, rows.Err()
}

// --------------------------------------------------------------------
// Unexported helpers

func (m *PostModel) queryPosts(query string, args ...any) ([]Post, error) {
	rows, err := m.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	posts := []Post{}
	for rows.Next() {
		var p Post
		if err := rows.Scan(&p.ID, &p.Title, &p.Intro, &p.Slug, &p.Body, &p.Status, &p.Created, &p.Updated, &p.PublishedAt, &p.PublishAt); err != nil {
			return nil, err
		}
		posts = append(posts, p)
	}

	return posts, rows.Err()
}

func tagsFor(q dbtx, postID int) ([]Tag, error) {
	rows, err := q.Query(`
		SELECT t.id, t.name, t.slug
		FROM tags t JOIN post_tags pt ON pt.tag_id = t.id
		WHERE pt.post_id = ?
		ORDER BY t.name`, postID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tags := []Tag{}
	for rows.Next() {
		var t Tag
		if err := rows.Scan(&t.ID, &t.Name, &t.Slug); err != nil {
			return nil, err
		}
		tags = append(tags, t)
	}

	return tags, rows.Err()
}

// attachTags batch-loads the tags for a page of posts in a single
// query (avoiding one query per post).
func attachTags(q dbtx, posts []Post) error {
	if len(posts) == 0 {
		return nil
	}

	index := make(map[int]int, len(posts))
	args := make([]any, len(posts))
	placeholders := strings.TrimSuffix(strings.Repeat("?, ", len(posts)), ", ")
	for i, p := range posts {
		args[i] = p.ID
		index[p.ID] = i
	}

	rows, err := q.Query(`
		SELECT pt.post_id, t.id, t.name, t.slug
		FROM post_tags pt JOIN tags t ON t.id = pt.tag_id
		WHERE pt.post_id IN (`+placeholders+`)`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var postID int
		var t Tag
		if err := rows.Scan(&postID, &t.ID, &t.Name, &t.Slug); err != nil {
			return err
		}
		if i, ok := index[postID]; ok {
			posts[i].Tags = append(posts[i].Tags, t)
		}
	}

	return rows.Err()
}

// setTags replaces the tags of a post inside a transaction: existing
// names are reused, new ones are created (with unique slugs).
func setTags(tx *sql.Tx, postID int, raw string) error {
	if _, err := tx.Exec(`DELETE FROM post_tags WHERE post_id = ?`, postID); err != nil {
		return err
	}

	seen := make(map[string]bool)
	count := 0
	for _, name := range strings.Split(raw, ",") {
		name = strings.TrimSpace(name)
		if name == "" || seen[strings.ToLower(name)] || utf8.RuneCountInString(name) > MaxTagChars {
			continue
		}
		if count >= MaxPostTags {
			break
		}
		seen[strings.ToLower(name)] = true
		count++

		var tag Tag
		err := tx.QueryRow(`SELECT id, name, slug FROM tags WHERE name = ?`, name).
			Scan(&tag.ID, &tag.Name, &tag.Slug)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			slug, err := uniqueSlug(tx, "tags", slugify(name), 0)
			if err != nil {
				return err
			}
			result, err := tx.Exec(`INSERT INTO tags (name, slug) VALUES (?, ?)`, name, slug)
			if err != nil {
				return err
			}
			id, err := result.LastInsertId()
			if err != nil {
				return err
			}
			tag = Tag{ID: int(id), Name: name, Slug: slug}
		case err != nil:
			return err
		}

		if _, err := tx.Exec(`INSERT INTO post_tags (post_id, tag_id) VALUES (?, ?)`,
			postID, tag.ID); err != nil {
			return err
		}
	}

	return nil
}

// uniqueSlug returns the first unused suffix of base ("go", "go-2",
// "go-3", ...) inside the given table, ignoring the row with excludeID
// (pass 0 to consider every row).
func uniqueSlug(q dbtx, table, base string, excludeID int) (string, error) {
	if base == "" {
		base = "post"
	}

	for i := 0; i < 100; i++ {
		candidate := base
		if i > 0 {
			candidate = fmt.Sprintf("%s-%d", base, i+1)
		}

		var exists bool
		stmt := fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s WHERE slug = ? AND id <> ?)`, table)
		if err := q.QueryRow(stmt, candidate, excludeID).Scan(&exists); err != nil {
			return "", err
		}
		if !exists {
			return candidate, nil
		}
	}

	return "", errors.New("could not generate a unique slug")
}

func normalizeStatus(status string) string {
	switch status {
	case StatusPublished, StatusArchived:
		return status
	default:
		return StatusDraft
	}
}

// PublicLink is a slug + last-modified pair for sitemap generation.
type PublicLink struct {
	Slug    string
	Updated time.Time
}

// PublicLinks returns every published post's slug and updated time
// (bodies excluded) for feed/sitemap generation.
func (m *PostModel) PublicLinks() ([]PublicLink, error) {
	rows, err := m.DB.Query(`
		SELECT slug, updated FROM posts WHERE ` + publicWhere + `
		ORDER BY COALESCE(publish_at, published_at) DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	links := []PublicLink{}
	for rows.Next() {
		var l PublicLink
		if err := rows.Scan(&l.Slug, &l.Updated); err != nil {
			return nil, err
		}
		links = append(links, l)
	}
	return links, rows.Err()
}

// --------------------------------------------------------------------
// Revisions: server-side snapshots so every edit can be undone.

// MaxRevisions is how many snapshots are kept per post.
const MaxRevisions = 20

// Revision is a snapshot of a post taken before an explicit save
// (or at creation). Restoring keeps the current slug so URLs never change.
type Revision struct {
	ID      int64
	PostID  int
	Title   string
	Intro   string
	Slug    string
	Body    string
	Tags    string
	Created time.Time
}

// snapshotRevisionTx stores the given post state as a revision inside tx
// and prunes snapshots beyond MaxRevisions (newest kept).
func snapshotRevisionTx(tx *sql.Tx, p Post, tags string) error {
	if len(tags) > 600 {
		tags = tags[:600]
	}
	if _, err := tx.Exec(`
		INSERT INTO post_revisions (post_id, title, intro, slug, body, tags, created)
		VALUES (?, ?, ?, ?, ?, ?, UTC_TIMESTAMP())`,
		p.ID, p.Title, p.Intro, p.Slug, p.Body, tags); err != nil {
		return err
	}
	_, err := tx.Exec(`
		DELETE FROM post_revisions
		WHERE post_id = ? AND id NOT IN (
			SELECT id FROM (
				SELECT id FROM post_revisions WHERE post_id = ?
				ORDER BY id DESC LIMIT ?
			) keep
		)`, p.ID, p.ID, MaxRevisions)
	return err
}

// loadPostForRevision reads the mutable fields of a post plus its tag
// names as a comma-separated string.
func loadPostForRevision(q dbtx, id int) (Post, string, error) {
	var p Post
	err := q.QueryRow(`SELECT id, title, intro, slug, body FROM posts WHERE id = ?`, id).
		Scan(&p.ID, &p.Title, &p.Intro, &p.Slug, &p.Body)
	if errors.Is(err, sql.ErrNoRows) {
		return Post{}, "", ErrNoRecord
	}
	if err != nil {
		return Post{}, "", err
	}

	rows, err := q.Query(`SELECT t.name FROM tags t
		JOIN post_tags pt ON pt.tag_id = t.id
		WHERE pt.post_id = ? ORDER BY t.name`, id)
	if err != nil {
		return Post{}, "", err
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return Post{}, "", err
		}
		names = append(names, name)
	}
	return p, strings.Join(names, ", "), rows.Err()
}

// SnapshotRevision stores the current state of a post as a revision.
// Explicit saves call this before applying changes.
func (m *PostModel) SnapshotRevision(id int) error {
	tx, err := m.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	p, tags, err := loadPostForRevision(tx, id)
	if err != nil {
		return err
	}
	if err := snapshotRevisionTx(tx, p, tags); err != nil {
		return err
	}
	return tx.Commit()
}

// Revisions returns the stored snapshots of a post, newest first.
func (m *PostModel) Revisions(postID int) ([]Revision, error) {
	rows, err := m.DB.Query(`
		SELECT id, post_id, title, intro, slug, body, tags, created
		FROM post_revisions WHERE post_id = ?
		ORDER BY id DESC LIMIT ?`, postID, MaxRevisions)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	revs := []Revision{}
	for rows.Next() {
		var rev Revision
		if err := rows.Scan(&rev.ID, &rev.PostID, &rev.Title, &rev.Intro, &rev.Slug, &rev.Body, &rev.Tags, &rev.Created); err != nil {
			return nil, err
		}
		revs = append(revs, rev)
	}
	return revs, rows.Err()
}

// GetRevision returns one snapshot, checking it belongs to the post.
func (m *PostModel) GetRevision(postID int, revisionID int64) (Revision, error) {
	var rev Revision
	err := m.DB.QueryRow(`
		SELECT id, post_id, title, intro, slug, body, tags, created
		FROM post_revisions WHERE id = ? AND post_id = ?`, revisionID, postID).
		Scan(&rev.ID, &rev.PostID, &rev.Title, &rev.Intro, &rev.Slug, &rev.Body, &rev.Tags, &rev.Created)
	if errors.Is(err, sql.ErrNoRows) {
		return Revision{}, ErrNoRecord
	}
	return rev, err
}

// RestoreRevision reverts a post to a stored snapshot. The state before
// restoring is itself snapshotted, so a restore can be undone. The slug
// (and therefore the URL) always stays as it is now.
func (m *PostModel) RestoreRevision(postID int, revisionID int64) error {
	tx, err := m.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	rev, err := m.GetRevision(postID, revisionID)
	if err != nil {
		return err
	}

	current, tags, err := loadPostForRevision(tx, postID)
	if err != nil {
		return err
	}
	if err := snapshotRevisionTx(tx, current, tags); err != nil {
		return err
	}

	if _, err := tx.Exec(`UPDATE posts SET title = ?, intro = ?, body = ?, updated = UTC_TIMESTAMP() WHERE id = ?`,
		rev.Title, rev.Intro, rev.Body, postID); err != nil {
		return err
	}
	if err := setTags(tx, postID, rev.Tags); err != nil {
		return err
	}
	return tx.Commit()
}

// slugify turns any title into a URL-safe slug. Unicode letters and
// digits are kept (so non-Latin titles still produce readable slugs);
// everything else becomes a single dash.
func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))

	var b strings.Builder
	dashed := false
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			dashed = false
		case (r == ' ' || r == '-' || r == '_' || r == '/' || r == '.') && !dashed && b.Len() > 0:
			b.WriteByte('-')
			dashed = true
		}
	}

	return strings.Trim(b.String(), "-")
}
