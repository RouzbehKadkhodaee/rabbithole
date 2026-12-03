package models

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

type LibraryItem struct {
	ID                                     int
	Kind, Title, Creator, CoverURL, Status string
	Progress, Total                        int
	Unit                                   string
	Rating                                 sql.NullFloat64
	Public                                 bool
	FinishedAt                             sql.NullTime
	Created, Updated                       time.Time
	LatestNote                             string
	LatestSpoiler                          bool
	UpdateCount                            int
}

func (i LibraryItem) Percent() int {
	if i.Total <= 0 {
		return 0
	}
	return min(100, int((int64(i.Progress)*100+int64(i.Total)/2)/int64(i.Total)))
}
func (i LibraryItem) ProgressLabel() string {
	if i.Kind == "film" {
		return i.StatusLabel()
	}
	if i.Unit == "percent" {
		return fmt.Sprintf("%d%%", i.Progress)
	}
	if i.Unit == "minutes" {
		elapsed := formatDuration(i.Progress)
		if i.Total > 0 {
			return elapsed + " of " + formatDuration(i.Total)
		}
		return elapsed + " listened"
	}
	unit := "Chapter"
	if i.Unit == "episodes" {
		unit = "Episode"
	}
	if i.Unit == "pages" {
		unit = "Page"
	}
	if i.Total > 0 {
		return fmt.Sprintf("%s %d of %d", unit, i.Progress, i.Total)
	}
	return fmt.Sprintf("%s %d", unit, i.Progress)
}
func formatDuration(minutes int) string {
	if minutes < 60 {
		return fmt.Sprintf("%d min", minutes)
	}
	if minutes%60 == 0 {
		return fmt.Sprintf("%d hr", minutes/60)
	}
	return fmt.Sprintf("%d hr %d min", minutes/60, minutes%60)
}

func (i LibraryItem) StatusLabel() string {
	if i.Status == "finished" {
		if i.Kind == "film" {
			return "Watched"
		}
		return "Finished"
	}
	if i.Status == "paused" {
		return "On hold"
	}
	if i.Status == "abandoned" {
		return "Set aside"
	}
	switch i.Kind {
	case "book":
		return "Reading"
	case "film":
		return "Watching"
	case "podcast":
		return "Listening"
	}
	return "Exploring"
}
func (i LibraryItem) KindLabel() string {
	switch i.Kind {
	case "book":
		return "Book"
	case "film":
		return "Film"
	case "podcast":
		return "Podcast"
	}
	return "Project"
}
func (i LibraryItem) NotePreview() string {
	r := []rune(i.LatestNote)
	if len(r) > 220 {
		return string(r[:220]) + "…"
	}
	return i.LatestNote
}

type LibraryUpdate struct {
	ID, ItemID      int
	Body            string
	Progress, Total int
	Unit, Status    string
	Rating          sql.NullFloat64
	Public, Spoiler bool
	Created         time.Time
}

func (u LibraryUpdate) ProgressLabel() string {
	return (LibraryItem{Progress: u.Progress, Total: u.Total, Unit: u.Unit}).ProgressLabel()
}

type LibraryModel struct{ DB *sql.DB }

const libraryColumns = `i.id,i.kind,i.title,i.creator,i.cover_url,i.status,i.progress,i.total,i.unit,i.rating,i.public,i.finished_at,i.created,i.updated,
 COALESCE((SELECT body FROM library_updates u WHERE u.item_id=i.id AND u.public=1 ORDER BY u.created DESC,u.id DESC LIMIT 1),''),
 COALESCE((SELECT spoiler FROM library_updates u WHERE u.item_id=i.id AND u.public=1 ORDER BY u.created DESC,u.id DESC LIMIT 1),0),
 (SELECT COUNT(*) FROM library_updates u WHERE u.item_id=i.id AND u.public=1)`

type rowScanner interface{ Scan(...any) error }

func scanLibrary(row rowScanner) (LibraryItem, error) {
	var i LibraryItem
	err := row.Scan(&i.ID, &i.Kind, &i.Title, &i.Creator, &i.CoverURL, &i.Status, &i.Progress, &i.Total, &i.Unit, &i.Rating, &i.Public, &i.FinishedAt, &i.Created, &i.Updated, &i.LatestNote, &i.LatestSpoiler, &i.UpdateCount)
	return i, err
}
func (m *LibraryModel) query(query string, args ...any) ([]LibraryItem, error) {
	rows, err := m.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []LibraryItem{}
	for rows.Next() {
		i, err := scanLibrary(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, i)
	}
	return items, rows.Err()
}
func (m *LibraryModel) Now(since time.Time) ([]LibraryItem, error) {
	return m.query(`SELECT `+libraryColumns+` FROM library_items i WHERE i.public=1 AND
 (i.status='active' OR (i.kind='film' AND i.status='finished' AND i.finished_at>=?)) ORDER BY i.updated DESC,i.id DESC LIMIT 100`, since)
}
func (m *LibraryModel) List(publicOnly bool, kind, status, sort string, page, perPage int) ([]LibraryItem, int, error) {
	where := " WHERE 1=1"
	args := []any{}
	if publicOnly {
		where += " AND i.public=1"
	}
	if kind != "" {
		where += " AND i.kind=?"
		args = append(args, kind)
	}
	if status != "" {
		where += " AND i.status=?"
		args = append(args, status)
	}
	order := "i.updated DESC,i.id DESC"
	switch sort {
	case "rated":
		order = "i.rating DESC," + order
	case "finished":
		order = "i.finished_at DESC," + order
	}
	var count int
	if err := m.DB.QueryRow(`SELECT COUNT(*) FROM library_items i`+where, args...).Scan(&count); err != nil {
		return nil, 0, err
	}
	items, err := m.query(`SELECT `+libraryColumns+` FROM library_items i`+where+` ORDER BY `+order+` LIMIT ? OFFSET ?`, append(args, perPage, (page-1)*perPage)...)
	return items, count, err
}

type ShelfCount struct {
	Kind, Status string
	Count        int
}

func (m *LibraryModel) ShelfCounts() ([]ShelfCount, error) {
	rows, err := m.DB.Query("SELECT kind,status,COUNT(*) FROM library_items WHERE public=1 GROUP BY kind,status")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var counts []ShelfCount
	for rows.Next() {
		var count ShelfCount
		if err := rows.Scan(&count.Kind, &count.Status, &count.Count); err != nil {
			return nil, err
		}
		counts = append(counts, count)
	}
	return counts, rows.Err()
}

func (m *LibraryModel) Get(id int, publicOnly bool) (LibraryItem, error) {
	query := `SELECT ` + libraryColumns + ` FROM library_items i WHERE i.id=?`
	if publicOnly {
		query += ` AND i.public=1`
	}
	i, err := scanLibrary(m.DB.QueryRow(query, id))
	if errors.Is(err, sql.ErrNoRows) {
		return LibraryItem{}, ErrNoRecord
	}
	return i, err
}
func (m *LibraryModel) Updates(id int, publicOnly bool, page int) ([]LibraryUpdate, int, error) {
	where := ` WHERE item_id=?`
	if publicOnly {
		where += ` AND public=1`
	}
	var count int
	if err := m.DB.QueryRow(`SELECT COUNT(*) FROM library_updates`+where, id).Scan(&count); err != nil {
		return nil, 0, err
	}
	rows, err := m.DB.Query(`SELECT id,item_id,body,progress,total,unit,status,rating,public,spoiler,created FROM library_updates`+where+` ORDER BY created DESC,id DESC LIMIT 30 OFFSET ?`, id, (page-1)*30)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	updates := []LibraryUpdate{}
	for rows.Next() {
		var u LibraryUpdate
		if err := rows.Scan(&u.ID, &u.ItemID, &u.Body, &u.Progress, &u.Total, &u.Unit, &u.Status, &u.Rating, &u.Public, &u.Spoiler, &u.Created); err != nil {
			return nil, 0, err
		}
		updates = append(updates, u)
	}
	return updates, count, rows.Err()
}
func ValidateLibrary(i LibraryItem, note string) error {
	if !oneOf(i.Kind, "book", "film", "podcast", "project") || !oneOf(i.Status, "active", "finished", "paused", "abandoned") || !oneOf(i.Unit, "chapters", "pages", "episodes", "percent", "minutes") {
		return fmt.Errorf("invalid kind, status, or progress unit")
	}
	if strings.TrimSpace(i.Title) == "" || len([]rune(i.Title)) > 200 || len([]rune(i.Creator)) > 160 || len(i.CoverURL) > 1000 || len([]rune(note)) > 5000 {
		return fmt.Errorf("check title, creator, cover URL, and note lengths")
	}
	if i.Progress < 0 || i.Total < 0 || i.Progress > 1000000 || i.Total > 1000000 || (i.Total > 0 && i.Progress > i.Total) || (i.Unit == "percent" && i.Total != 100) {
		return fmt.Errorf("progress must be between zero and the total")
	}
	if i.Rating.Valid && (math.IsNaN(i.Rating.Float64) || math.IsInf(i.Rating.Float64, 0) || i.Rating.Float64 < 0 || i.Rating.Float64 > 5) {
		return fmt.Errorf("rating must be between 0 and 5")
	}
	return nil
}
func oneOf(value string, choices ...string) bool {
	for _, s := range choices {
		if value == s {
			return true
		}
	}
	return false
}

// ProgressChangedFrom compares the state recorded in a progress entry.
func (i LibraryItem) ProgressChangedFrom(old LibraryItem) bool {
	return i.Progress != old.Progress || i.Total != old.Total || i.Unit != old.Unit ||
		i.Status != old.Status || i.Rating.Valid != old.Rating.Valid ||
		(i.Rating.Valid && math.Round(i.Rating.Float64*10) != math.Round(old.Rating.Float64*10))
}

// SaveItem records new items, progress changes, and notes in one transaction.
// Metadata-only changes do not create progress entries.
func (m *LibraryModel) SaveItem(i LibraryItem, note string, notePublic, spoiler bool) (int, error) {
	if err := ValidateLibrary(i, note); err != nil {
		return 0, err
	}
	tx, err := m.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if i.Status == "finished" && !i.FinishedAt.Valid {
		i.FinishedAt = sql.NullTime{Time: time.Now().UTC(), Valid: true}
	}
	if i.Status != "finished" {
		i.FinishedAt = sql.NullTime{}
	}

	appendHistory := true
	if i.ID == 0 {
		r, err := tx.Exec(`INSERT INTO library_items (kind,title,creator,cover_url,status,progress,total,unit,rating,public,finished_at,created,updated) VALUES (?,?,?,?,?,?,?,?,?,?,?,UTC_TIMESTAMP(),UTC_TIMESTAMP())`, i.Kind, i.Title, i.Creator, i.CoverURL, i.Status, i.Progress, i.Total, i.Unit, i.Rating, i.Public, i.FinishedAt)
		if err != nil {
			return 0, err
		}
		id, err := r.LastInsertId()
		if err != nil {
			return 0, err
		}
		i.ID = int(id)
	} else {
		var old LibraryItem
		err := tx.QueryRow(`SELECT kind,title,creator,cover_url,status,progress,total,unit,rating,public,finished_at
   FROM library_items WHERE id=? FOR UPDATE`, i.ID).Scan(
			&old.Kind, &old.Title, &old.Creator, &old.CoverURL, &old.Status, &old.Progress, &old.Total,
			&old.Unit, &old.Rating, &old.Public, &old.FinishedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNoRecord
		}
		if err != nil {
			return 0, err
		}
		progressChanged := i.ProgressChangedFrom(old)
		appendHistory = progressChanged || strings.TrimSpace(note) != ""
		if !appendHistory && i.Kind == old.Kind && i.Title == old.Title && i.Creator == old.Creator &&
			i.CoverURL == old.CoverURL && i.Public == old.Public &&
			i.FinishedAt.Valid == old.FinishedAt.Valid && (!i.FinishedAt.Valid || i.FinishedAt.Time.Equal(old.FinishedAt.Time)) {
			return i.ID, nil
		}
		if !progressChanged {
			i.Rating = old.Rating
		}
		_, err = tx.Exec(`UPDATE library_items SET kind=?,title=?,creator=?,cover_url=?,status=?,progress=?,total=?,unit=?,rating=?,public=?,finished_at=?,updated=UTC_TIMESTAMP() WHERE id=?`, i.Kind, i.Title, i.Creator, i.CoverURL, i.Status, i.Progress, i.Total, i.Unit, i.Rating, i.Public, i.FinishedAt, i.ID)
		if err != nil {
			return 0, err
		}
	}
	if appendHistory {
		_, err = tx.Exec(`INSERT INTO library_updates (item_id,body,progress,total,unit,status,rating,public,spoiler,created) VALUES (?,?,?,?,?,?,?,?,?,UTC_TIMESTAMP())`, i.ID, note, i.Progress, i.Total, i.Unit, i.Status, i.Rating, notePublic, spoiler)
		if err != nil {
			return 0, err
		}
	}
	return i.ID, tx.Commit()
}
func (m *LibraryModel) Delete(id int) error {
	_, err := m.DB.Exec(`DELETE FROM library_items WHERE id=?`, id)
	return err
}
func (m *LibraryModel) MediaBodies() ([]string, error) {
	rows, err := m.DB.Query(`SELECT cover_url FROM library_items WHERE cover_url<>''`)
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

type LibraryMediaRef struct {
	ID       int
	Title    string
	CoverURL string
}

func (m *LibraryModel) MediaRefs() ([]LibraryMediaRef, error) {
	rows, err := m.DB.Query(`SELECT id, title, cover_url FROM library_items WHERE cover_url<>''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var refs []LibraryMediaRef
	for rows.Next() {
		var r LibraryMediaRef
		if err := rows.Scan(&r.ID, &r.Title, &r.CoverURL); err != nil {
			return nil, err
		}
		refs = append(refs, r)
	}
	return refs, rows.Err()
}
