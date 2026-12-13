package models

import (
	"context"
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
	if got := cachedPlainBody(9999, "<p>Hello <strong>world</strong></p>"); got != "Hello world" {
		t.Errorf("cachedPlainBody = %q", got)
	}
	if got := cachedPlainBody(9999, "<p>Updated <em>text</em></p>"); got != "Updated text" {
		t.Errorf("cachedPlainBody did not invalidate on body change: %q", got)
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
	found, total, err := m.Search(context.Background(), "Concurrency", 1, 10)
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
	if found, total, err := m.Search(context.Background(), "مقدمه", 1, 10); err != nil || total != 1 || len(found) != 1 || found[0].ID != id {
		t.Fatalf("intro-only term should match: posts=%+v total=%d err=%v", found, total, err)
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

func TestSearchPrecisionAndPagination(t *testing.T) {
	m := &PostModel{DB: openTestDB(t)}
	add := func(title, body, intro, status string) int {
		t.Helper()
		id, err := m.Insert(title, body, status, "", intro)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = m.Delete(id) })
		return id
	}
	first := add("Nebula Concurrency in Go", "<p>a <strong>bodyneedle</strong> inside an article.</p>", "an introneedle in the introduction.", StatusPublished)
	second := add("Nebula Go Services", "<p>Another post.</p>", "", StatusPublished)
	persian := add("Nebula کتاب‌های پزشكي", "", "", StatusPublished)
	literal := add("Nebula 100% a_b x=y", "", "", StatusPublished)
	add("Nebula private draft", "", "", StatusDraft)
	add("Nebula private archived", "", "", StatusArchived)
	future := add("Nebula private future", "", "", StatusPublished)
	if err := m.SetPublishAt(future, sql.NullTime{Time: time.Now().UTC().Add(time.Hour), Valid: true}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		q   string
		ids []int
	}{
		{"NEBULA go", []int{first, second}},
		{"Go Nebula concurrency", []int{first}},
		{"Nebula Go nonexistent", nil},
		{"bodyneedle", []int{first}}, {"introneedle", []int{first}}, {"bodyneedle concurrency introneedle", []int{first}}, {"<p>", nil},
		{"Nebula private", nil}, {" \t\n ", nil},
		{"Nebula کتابهاي پزشکی", []int{persian}},
		{"Nebula کتاب‌های پزشكي", []int{persian}},
		{"Nebula %", []int{literal}}, {"Nebula _", []int{literal}}, {"Nebula x=y", []int{literal}},
		{"' OR 1=1 --", nil},
	} {
		t.Run(tc.q, func(t *testing.T) {
			posts, total, err := m.Search(context.Background(), tc.q, 1, 10)
			if err != nil {
				t.Fatal(err)
			}
			if total != len(tc.ids) || len(posts) != len(tc.ids) {
				t.Fatalf("query %q total=%d results=%+v expected=%v", tc.q, total, posts, tc.ids)
			}
			want := map[int]bool{}
			for _, id := range tc.ids {
				want[id] = true
			}
			for _, p := range posts {
				if !want[p.ID] {
					t.Fatalf("unexpected match: %+v", p)
				}
			}
		})
	}
	page1, total, err := m.Search(context.Background(), "Nebula Go", 1, 1)
	if err != nil || total != 2 || len(page1) != 1 {
		t.Fatalf("first page: %+v %d %v", page1, total, err)
	}
	page2, total, err := m.Search(context.Background(), "Nebula Go", 2, 1)
	if err != nil || total != 2 || len(page2) != 1 || page1[0].ID == page2[0].ID {
		t.Fatalf("second page: %+v %d %v", page2, total, err)
	}
}

func TestPostRevisionsSnapshotAndRestore(t *testing.T) {
	db := openTestDB(t)
	m := &PostModel{DB: db}

	id, err := m.Insert("Original Title", "<p>First body.</p>", StatusDraft, "go", "intro one")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Delete(id) })

	// Insert keeps an initial snapshot.
	revs, err := m.Revisions(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(revs) != 1 || revs[0].Title != "Original Title" || revs[0].Tags != "go" {
		t.Fatalf("initial revisions = %+v", revs)
	}

	// An explicit save snapshots the pre-edit state, then applies changes.
	if err := m.SnapshotRevision(id); err != nil {
		t.Fatal(err)
	}
	if err := m.Update(id, "Updated Title", "<p>Second body.</p>", "go,backend", "intro two"); err != nil {
		t.Fatal(err)
	}
	revs, err = m.Revisions(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(revs) != 2 || revs[0].Title != "Original Title" {
		t.Fatalf("revisions after save = %+v", revs)
	}

	// Restoring the older revision reverts title/intro/body/tags and
	// snapshots the state being replaced; the slug never changes.
	if err := m.RestoreRevision(id, revs[0].ID); err != nil {
		t.Fatal(err)
	}
	post, err := m.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if post.Title != "Original Title" || post.Intro != "intro one" || post.Body != "<p>First body.</p>" || len(post.Tags) != 1 || post.Tags[0].Name != "go" {
		t.Fatalf("restored post = %+v", post)
	}
	revs, err = m.Revisions(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(revs) != 3 || revs[0].Title != "Updated Title" {
		t.Fatalf("revisions after restore = %+v", revs)
	}

	// Restoring a revision of another post is rejected.
	if _, err := m.GetRevision(id+99999, revs[0].ID); err != ErrNoRecord {
		t.Fatalf("cross-post revision access err = %v", err)
	}
}
