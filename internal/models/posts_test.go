package models

import (
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

func TestSlugifyAndScheduleHelpers(t *testing.T) {
	if got := slugify("Hello, World! 2026"); got != "hello-world-2026" {
		t.Errorf("slugify = %q", got)
	}
	if got := slugify("سلام دنیا"); got != "سلام-دنیا" {
		t.Errorf("persian slugify = %q", got)
	}

	future := Post{Status: StatusPublished, PublishAt: sql.NullTime{Time: time.Now().UTC().Add(time.Hour), Valid: true}}
	if !future.IsScheduled() {
		t.Error("expected future post to be scheduled")
	}
	past := Post{Status: StatusPublished, PublishAt: sql.NullTime{Time: time.Now().UTC().Add(-time.Hour), Valid: true}}
	if past.IsScheduled() {
		t.Error("expected past post not to be scheduled")
	}
}

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("BLOG_TEST_DSN")

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Skipf("cannot open test db: %v", err)
	}
	if err := db.Ping(); err != nil {
		db.Close()
		t.Skipf("test db unreachable: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestPostModelLifecycleSearchScheduleAndRelated(t *testing.T) {
	db := openTestDB(t)
	m := &PostModel{DB: db}

	id1, err := m.Insert("Go Concurrency Patterns", "<p>Goroutines and channels are great.</p>", StatusPublished, "go,backend", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Delete(id1) })

	id2, err := m.Insert("Testing Go Services", "<p>Unit tests keep regressions away.</p>", StatusPublished, "go,testing", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Delete(id2) })

	// Scheduled future post must stay hidden from public queries.
	id3, err := m.Insert("Future Post Secret", "<p>Not public yet.</p>", StatusPublished, "go", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Delete(id3) })
	if err := m.SetPublishAt(id3, sql.NullTime{Time: time.Now().UTC().Add(24 * time.Hour), Valid: true}); err != nil {
		t.Fatal(err)
	}

	p3, err := m.Get(id3)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.GetBySlug(p3.Slug); err != ErrNoRecord {
		t.Fatalf("scheduled post leaked on GetBySlug: %v", err)
	}

	// Search should find id1 and not id3.
	found, total, err := m.Search("Goroutines", 1, 10)
	if err != nil {
		t.Fatal(err)
	}
	if total < 1 || found[0].ID != id1 {
		t.Fatalf("Search unexpected: total=%d found=%+v", total, found)
	}

	// Related posts for id1 should include id2 (shares "go" tag) and not id3.
	rel, err := m.Related(id1, 3)
	if err != nil {
		t.Fatal(err)
	}
	hasID2, hasID3 := false, false
	for _, r := range rel {
		if r.ID == id2 {
			hasID2 = true
		}
		if r.ID == id3 {
			hasID3 = true
		}
	}
	if !hasID2 || hasID3 {
		t.Fatalf("Related wrong: hasID2=%v hasID3=%v", hasID2, hasID3)
	}

	// Sitemap metadata excludes scheduled posts and never loads full bodies.
	entries, err := m.PublishedForSitemap(500)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int]bool{}
	for _, entry := range entries {
		seen[entry.ID] = true
		if entry.Body != "" || entry.Updated.IsZero() || entry.Slug == "" {
			t.Fatalf("invalid sitemap metadata: %+v", entry)
		}
	}
	if !seen[id1] || !seen[id2] || seen[id3] {
		t.Fatalf("sitemap visibility incorrect: %v", seen)
	}

	// PrevNext between id1 and id2.
	p1, _ := m.Get(id1)
	_, next, err := m.PrevNext(p1)
	if err != nil || next == nil || next.ID != id2 {
		t.Fatalf("PrevNext next = %+v, err = %v", next, err)
	}
}

func TestTagLimits(t *testing.T) {
	if err := ValidateTags("go, Go, فارسی"); err != nil {
		t.Fatal(err)
	}
	var tags []string
	for i := range MaxPostTags {
		tags = append(tags, fmt.Sprintf("tag%d", i))
	}
	if err := ValidateTags(strings.Join(tags, ",")); err != nil {
		t.Fatal(err)
	}
	if err := ValidateTags(strings.Join(append(tags, "overflow"), ",")); err == nil {
		t.Fatal("accepted too many tags")
	}
	if err := ValidateTags(strings.Repeat("ف", MaxTagChars)); err != nil {
		t.Fatal(err)
	}
	if err := ValidateTags(strings.Repeat("ف", MaxTagChars+1)); err == nil {
		t.Fatal("accepted too long tag")
	}
}

func TestPostIntroductionRoundTrip(t *testing.T) {
	m := &PostModel{DB: openTestDB(t)}
	id, err := m.Insert("Introduction test", "<p>The body is separate.</p>", StatusPublished, "writing", "A short opening. مقدمه کوتاه")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Delete(id) })
	post, err := m.Get(id)
	if err != nil || post.Intro != "A short opening. مقدمه کوتاه" {
		t.Fatalf("post=%+v error=%v", post, err)
	}
	published, err := m.GetBySlug(post.Slug)
	if err != nil || published.Intro != post.Intro {
		t.Fatalf("published=%+v error=%v", published, err)
	}
	if found, total, err := m.Search("مقدمه", 1, 10); err != nil || total != 1 || found[0].ID != id {
		t.Fatalf("intro search: posts=%+v total=%d err=%v", found, total, err)
	}
	if err := m.Update(id, post.Title, post.Body, "writing", "Updated introduction."); err != nil {
		t.Fatal(err)
	}
	post, err = m.Get(id)
	if err != nil || post.Intro != "Updated introduction." {
		t.Fatalf("updated=%+v error=%v", post, err)
	}
	if _, err := m.Insert("Too long", "", StatusDraft, "", strings.Repeat("ف", 401)); err == nil {
		t.Fatal("accepted introduction over 400 characters")
	}
}
