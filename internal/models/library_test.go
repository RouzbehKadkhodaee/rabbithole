package models

import (
	"database/sql"
	"strings"
	"testing"
	"time"
)

func TestLibraryProgressHistoryAndVisibility(t *testing.T) {
	m := &LibraryModel{DB: openTestDB(t)}
	i := LibraryItem{Kind: "book", Title: "A book", Creator: "An author", Status: "active", Progress: 2, Total: 20, Unit: "chapters", Public: true}
	id, err := m.SaveItem(i, "First impression", true, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Delete(id) })
	i, err = m.Get(id, true)
	if err != nil || i.LatestNote != "First impression" || i.Percent() != 10 {
		t.Fatalf("item=%+v err=%v", i, err)
	}
	i.Progress = 7
	if _, err := m.SaveItem(i, "Changed my mind", true, false); err != nil {
		t.Fatal(err)
	}
	i.Progress = 8
	if _, err := m.SaveItem(i, "Private thought", false, false); err != nil {
		t.Fatal(err)
	}
	public, count, err := m.Updates(id, true, 1)
	if err != nil || count != 2 || public[0].Body != "Changed my mind" || public[1].Body != "First impression" {
		t.Fatalf("updates=%+v count=%d err=%v", public, count, err)
	}
	_, count, err = m.Updates(id, false, 1)
	if err != nil || count != 3 {
		t.Fatalf("private history count=%d err=%v", count, err)
	}
	i, err = m.Get(id, true)
	if err != nil || i.LatestNote != "Changed my mind" {
		t.Fatal("private note leaked into public card")
	}
	if _, err := m.SaveItem(i, " ", true, false); err != nil {
		t.Fatal(err)
	}
	i.Title = "A corrected title"
	if _, err := m.SaveItem(i, "", true, false); err != nil {
		t.Fatal(err)
	}
	_, count, err = m.Updates(id, false, 1)
	if err != nil || count != 3 {
		t.Fatalf("non-progress edits changed history: count=%d err=%v", count, err)
	}
	i.Public = false
	if _, err := m.SaveItem(i, "", false, false); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Get(id, true); err != ErrNoRecord {
		t.Fatal("private item is publicly visible")
	}
	if _, err := m.Get(id, false); err != nil {
		t.Fatal(err)
	}
	if err := m.Delete(id); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := m.DB.QueryRow(`SELECT COUNT(*) FROM library_updates WHERE item_id=?`, id).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatal("history didn't cascade")
	}
}
func TestLibraryNowAndValidation(t *testing.T) {
	m := &LibraryModel{DB: openTestDB(t)}
	film := LibraryItem{Kind: "film", Title: "A film", Status: "finished", Progress: 100, Total: 100, Unit: "percent", Public: true, Rating: sql.NullFloat64{Float64: 4.5, Valid: true}}
	id, err := m.SaveItem(film, "A quick takeaway", true, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Delete(id) })
	items, err := m.Now(time.Now().AddDate(0, 0, -7))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range items {
		if item.ID == id {
			found = true
			if !item.LatestSpoiler || item.StatusLabel() != "Watched" {
				t.Fatal("missing film metadata")
			}
		}
	}
	if !found {
		t.Fatal("recent film missing")
	}
	film.Progress = 101
	if err := ValidateLibrary(film, ""); err == nil {
		t.Fatal("accepted progress over total")
	}
	film.Progress = 100
	film.Title = strings.Repeat("x", 201)
	if err := ValidateLibrary(film, ""); err == nil {
		t.Fatal("accepted long title")
	}
}
