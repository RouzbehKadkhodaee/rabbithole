package models

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"lets.go/internal/markdown"
)

type searchTextEntry struct {
	hash [sha256.Size]byte
	text string
}

var searchBodyCache = struct {
	mu sync.RWMutex
	m  map[int]searchTextEntry
}{m: make(map[int]searchTextEntry)}

func cachedPlainBody(postID int, source string) string {
	sum := sha256.Sum256([]byte(source))
	searchBodyCache.mu.RLock()
	entry, ok := searchBodyCache.m[postID]
	searchBodyCache.mu.RUnlock()
	if ok && entry.hash == sum {
		return entry.text
	}

	plain := markdown.TextOfHTML(markdown.RenderEditable(source))

	searchBodyCache.mu.Lock()
	if len(searchBodyCache.m) >= 500 {
		clear(searchBodyCache.m)
	}
	searchBodyCache.m[postID] = searchTextEntry{hash: sum, text: plain}
	searchBodyCache.mu.Unlock()
	return plain
}

type SearchPart struct {
	Text  string
	Match bool
}

type SearchHit struct {
	ID            int
	Slug          string
	Title         []SearchPart
	Snippet       []SearchPart
	SnippetSource string
}

// Search requires every term somewhere in the visible post text or tags.
// Only lightweight result excerpts are kept after scanning the public posts.
func (m *PostModel) Search(ctx context.Context, query string, page, perPage int) ([]SearchHit, int, error) {
	if utf8.RuneCountInString(query) > 160 {
		return nil, 0, nil
	}
	terms := strings.Fields(normalizeSearch(query))
	if len(terms) == 0 {
		return nil, 0, nil
	}
	page, perPage = max(page, 1), max(perPage, 1)
	rows, err := m.DB.QueryContext(ctx, `
		SELECT id,title,slug,intro,body,COALESCE((
			SELECT JSON_ARRAYAGG(t.name) FROM post_tags pt JOIN tags t ON t.id=pt.tag_id
			WHERE pt.post_id=posts.id
		), JSON_ARRAY())
		FROM posts WHERE `+publicWhere+`
		ORDER BY COALESCE(publish_at,published_at) DESC,id DESC`)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	type rankedHit struct {
		hit   SearchHit
		score int
	}
	var matches []rankedHit
	for rows.Next() {
		var hit SearchHit
		var title, intro, source string
		var tagJSON []byte
		if err := rows.Scan(&hit.ID, &title, &hit.Slug, &intro, &source, &tagJSON); err != nil {
			return nil, 0, err
		}
		var names []string
		if err := json.Unmarshal(tagJSON, &names); err != nil {
			return nil, 0, err
		}

		tags := strings.Join(names, " · ")
		body := cachedPlainBody(hit.ID, source)
		fields := []struct {
			text   string
			weight int
		}{
			{normalizeSearch(title), 8}, {normalizeSearch(tags), 4},
			{normalizeSearch(intro), 2}, {normalizeSearch(body), 1},
		}
		score := 0
		for _, term := range terms {
			found := false
			for _, field := range fields {
				if strings.Contains(field.text, term) {
					score += field.weight
					found = true
					break
				}
			}
			if !found {
				score = 0
				break
			}
		}
		if score == 0 {
			continue
		}
		hit.Title = searchParts(title, terms, 200)
		introMatches := matchCount(fields[2].text, terms)
		bodyMatches := matchCount(fields[3].text, terms)
		tagMatches := matchCount(fields[1].text, terms)
		switch {
		case introMatches > 0 && introMatches >= bodyMatches && introMatches >= tagMatches:
			hit.Snippet = searchParts(intro, terms, 180)
		case bodyMatches > 0 && bodyMatches >= tagMatches:
			hit.Snippet = searchParts(body, terms, 180)
		case tagMatches > 0:
			hit.Snippet = searchParts(tags, terms, 180)
			hit.SnippetSource = "Tags"
		case intro != "":
			hit.Snippet = searchParts(intro, terms, 180)
		default:
			hit.Snippet = searchParts(body, terms, 180)
		}
		matches = append(matches, rankedHit{hit, score})
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].score > matches[j].score })
	total := len(matches)
	if total == 0 || page-1 > (total-1)/perPage {
		return nil, total, nil
	}
	start := (page - 1) * perPage
	end := start + min(perPage, total-start)
	hits := make([]SearchHit, 0, end-start)
	for _, match := range matches[start:end] {
		hits = append(hits, match.hit)
	}
	return hits, total, nil
}

func searchRune(r rune) rune {
	switch r {
	case 'ي', 'ى':
		return 'ی'
	case 'ك':
		return 'ک'
	case '\u200c', '\u200b':
		return -1
	default:
		return unicode.ToLower(r)
	}
}

func normalizeSearch(text string) string {
	return strings.Map(searchRune, text)
}

func matchCount(text string, terms []string) int {
	n := 0
	for _, term := range terms {
		if strings.Contains(text, term) {
			n++
		}
	}
	return n
}

func firstMatch(text string, terms []string) int {
	first := -1
	for _, term := range terms {
		if i := strings.Index(text, term); i >= 0 && (first < 0 || i < first) {
			first = i
		}
	}
	return first
}

// Match on normalized runes while slicing the original text, including
// original casing and Persian half-spaces. Templates escape each part.
func searchParts(text string, terms []string, limit int) []SearchPart {
	original := []rune(text)
	start, end := 0, len(original)
	if end > limit {
		if found := firstMatch(normalizeSearch(text), terms); found >= 0 {
			var bytes int
			for i, r := range original {
				if bytes >= found {
					start = max(0, i-limit/4)
					break
				}
				if mapped := searchRune(r); mapped >= 0 {
					bytes += utf8.RuneLen(mapped)
				}
			}
		}
		end = min(end, start+limit)
	}

	var normalized strings.Builder
	var offsets []int
	for i, r := range original[start:end] {
		if mapped := searchRune(r); mapped >= 0 {
			for j := 0; j < utf8.RuneLen(mapped); j++ {
				offsets = append(offsets, start+i)
			}
			normalized.WriteRune(mapped)
		}
	}
	var parts []SearchPart
	add := func(value string, match bool) {
		if value != "" {
			parts = append(parts, SearchPart{Text: value, Match: match})
		}
	}
	if start > 0 {
		add("…", false)
	}
	next, cursor := 0, start
	for next < len(offsets) {
		at := firstMatch(normalized.String()[next:], terms)
		if at < 0 {
			break
		}
		at += next
		width := 0
		for _, term := range terms {
			if strings.HasPrefix(normalized.String()[at:], term) {
				width = max(width, len(term))
			}
		}
		from, to := offsets[at], offsets[at+width-1]+1
		add(string(original[cursor:from]), false)
		add(string(original[from:to]), true)
		cursor, next = to, at+width
	}
	add(string(original[cursor:end]), false)
	if end < len(original) {
		add("…", false)
	}
	return parts
}
