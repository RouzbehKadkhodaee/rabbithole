package main

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"lets.go/internal/models"
)

func TestRenderCacheTracksBodyChanges(t *testing.T) {
	calls := 0
	cache := newRenderCache(func(body string) string {
		calls++
		return "<p>" + body + "</p>"
	})
	post := models.Post{ID: 1, Body: "first", Updated: time.Unix(100, 0)}
	if got := cache.get(post); got.Excerpt != "first" {
		t.Fatalf("first excerpt = %q", got.Excerpt)
	}

	// Metadata changes must reuse rendering; bodies can change within the
	// same MySQL timestamp and must immediately get fresh output.
	post.Title = "renamed"
	post.Updated = post.Updated.Add(time.Second)
	cache.get(post)
	if calls != 1 {
		t.Fatalf("metadata change rendered body again: %d calls", calls)
	}
	post.Body = "second"
	if got := cache.get(post); got.Excerpt != "second" {
		t.Fatalf("same-timestamp edit served stale excerpt: %q", got.Excerpt)
	}
	if calls != 2 || len(cache.m) != 1 {
		t.Fatalf("cache retained old revisions: calls=%d entries=%d", calls, len(cache.m))
	}
}

func TestRenderCacheLimits(t *testing.T) {
	cache := newRenderCache(func(body string) string { return body })
	for id := 1; id <= maxRenderEntries+1; id++ {
		cache.get(models.Post{ID: id, Body: "small"})
		if len(cache.m) > maxRenderEntries {
			t.Fatal("cache exceeded its entry limit")
		}
	}

	// Two entries each over half the byte budget must not both be retained.
	large := strings.Repeat("x", maxRenderBytes/2+1)
	cache.get(models.Post{ID: 1001, Body: large})
	cache.get(models.Post{ID: 1002, Body: large})
	if _, ok := cache.m[1001]; ok || cache.bytes > maxRenderBytes {
		t.Fatal("cache exceeded its HTML byte budget")
	}
}

func TestRenderCacheConcurrentReadsAndEdits(t *testing.T) {
	cache := newRenderCache(func(body string) string { return "<p>" + body + "</p>" })
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			body := fmt.Sprintf("revision %d", i)
			for range 10 {
				if got := cache.get(models.Post{ID: 1, Body: body}); got.Excerpt != body {
					t.Errorf("got excerpt %q, want %q", got.Excerpt, body)
				}
			}
		})
	}
	wg.Wait()
}
