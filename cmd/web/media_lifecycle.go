package main

import (
	"context"
	"regexp"
	"strings"
	"time"

	"lets.go/internal/storage"
)

var localMediaRef = regexp.MustCompile(`/media/([A-Za-z0-9._-]+)`)

func (app *application) isStagedMedia(key string) bool {
	s, ok := app.store.(*storage.StagedStore)
	return ok && s.IsStaged(key)
}

func (app *application) mediaURL(key string) string {
	if app.mediaPublicURL != "" && !app.isStagedMedia(key) {
		return app.mediaPublicURL + "/" + key
	}
	return "/media/" + key
}

// References are exact filenames, including both editor-relative URLs and the
// configured CDN prefix. Never confuse a hash prefix with another asset.
func (app *application) mediaReferences(body string) map[string]bool {
	refs := make(map[string]bool)
	for _, match := range localMediaRef.FindAllStringSubmatch(body, -1) {
		refs[match[1]] = true
	}
	if app.mediaPublicURL != "" {
		re := regexp.MustCompile(regexp.QuoteMeta(strings.TrimRight(app.mediaPublicURL, "/")) + `/([A-Za-z0-9._-]+)`)
		for _, match := range re.FindAllStringSubmatch(body, -1) {
			refs[match[1]] = true
		}
	}
	return refs
}

func mediaGroups(objects []storage.ObjectInfo) (map[string][]string, map[string]string) {
	byKey := make(map[string]storage.ObjectInfo, len(objects))
	for _, obj := range objects {
		byKey[obj.Key] = obj
	}
	groups := make(map[string][]string)
	bases := make(map[string]string, len(objects))
	for _, obj := range objects {
		base := baseMediaKey(obj.Key, byKey)
		groups[base] = append(groups[base], obj.Key)
		bases[obj.Key] = base
	}
	return groups, bases
}

func (app *application) publishMedia(ctx context.Context, body string) error {
	staged, ok := app.store.(*storage.StagedStore)
	refs := app.mediaReferences(body)
	if !ok || len(refs) == 0 {
		return nil
	}
	objects, err := app.store.List(ctx)
	if err != nil {
		return err
	}
	groups, bases := mediaGroups(objects)
	var keys []string
	selected := make(map[string]bool)
	for key := range refs {
		base := bases[key]
		if base != "" && !selected[base] {
			selected[base] = true
			for _, groupKey := range groups[base] {
				if staged.IsStaged(groupKey) {
					keys = append(keys, groupKey)
				}
			}
		}
	}
	if len(keys) == 0 {
		return nil
	}
	if err := staged.Publish(ctx, keys); err != nil {
		return err
	}
	app.invalidateRenders()
	return nil
}

// cleanupUnusedMedia must be called with contentMu held. Saved references from
// every post (including drafts/archives) and shelf cover protect the variant group.
// candidates limits immediate cleanup to media removed from a particular post.
func (app *application) cleanupUnusedMedia(ctx context.Context, candidates map[string]bool, cutoff time.Time, keepStaged bool) error {
	if candidates != nil && len(candidates) == 0 {
		return nil
	}
	bodies, err := app.allMediaBodies()
	if err != nil {
		return err
	}
	objects, err := app.store.List(ctx)
	if err != nil {
		return err
	}
	groups, bases := mediaGroups(objects)
	used := make(map[string]bool)
	for _, body := range bodies {
		for key := range app.mediaReferences(body) {
			used[bases[key]] = true
		}
	}
	wanted := make(map[string]bool)
	for key := range candidates {
		wanted[bases[key]] = true
	}
	eligible := make(map[string]bool)
	for base := range groups {
		eligible[base] = !used[base] && (candidates == nil || wanted[base])
	}
	for _, obj := range objects {
		if (!cutoff.IsZero() && !obj.ModTime.Before(cutoff)) || (keepStaged && app.isStagedMedia(obj.Key)) {
			eligible[bases[obj.Key]] = false
		}
	}
	removed := false
	for base, keys := range groups {
		if !eligible[base] {
			continue
		}
		// Trash variants before the original so retries can still group them.
		// Automatic cleanup is soft: objects land under trash/ and PurgeTrash
		// removes them after the retention window.
		for _, key := range keys {
			if key == base {
				continue
			}
			if err := app.store.Trash(ctx, key); err != nil {
				return err
			}
			app.markMediaDeleted(key)
		}
		if err := app.store.Trash(ctx, base); err != nil {
			return err
		}
		app.markMediaDeleted(base)
		removed = true
		app.logger.Debug("trashed unused media", "key", base)
	}
	if removed {
		app.invalidateRenders()
	}
	return nil
}

func (app *application) invalidateRenders() {
	if app.renders == nil {
		return
	}
	app.renders.mu.Lock()
	clear(app.renders.m)
	app.renders.bytes = 0
	app.renders.mu.Unlock()
}

func (app *application) deletePostAndMedia(ctx context.Context, id int) error {
	post, err := app.posts.Get(id)
	if err != nil {
		return err
	}
	if err := app.posts.Delete(id); err != nil {
		return err
	}
	app.cleanupRemovedMedia(ctx, post.Body, false)
	return nil
}

func (app *application) cleanupRemovedMedia(ctx context.Context, body string, keepStaged bool) {
	if _, localOnly := app.store.(*storage.LocalStore); keepStaged && localOnly {
		return
	}
	if err := app.cleanupUnusedMedia(ctx, app.mediaReferences(body), time.Time{}, keepStaged); err != nil {
		app.logger.Error("post saved/deleted but media cleanup needs retry", "err", err)
	}
}

// maintainMedia runs the hourly housekeeping: unused-media cleanup and
// pruning of the login audit log (90-day retention).
func (app *application) maintainMedia(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		app.contentMu.Lock()
		runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		err := app.cleanupUnusedMedia(runCtx, nil, time.Now().Add(-24*time.Hour), false)
		cancel()
		app.contentMu.Unlock()
		if err != nil && ctx.Err() == nil {
			app.logger.Error("media cleanup failed; will retry", "err", err)
		}

		if n, err := app.store.PurgeTrash(ctx, 7*24*time.Hour); err != nil {
			if ctx.Err() == nil {
				app.logger.Error("trash purge failed", "err", err)
			}
		} else if n > 0 {
			app.logger.Info("purged trashed media", "count", n)
		}

		if app.admin != nil {
			if n, err := app.admin.PruneLoginEvents(90 * 24 * time.Hour); err != nil {
				if ctx.Err() == nil {
					app.logger.Error("login event prune failed", "err", err)
				}
			} else if n > 0 {
				app.logger.Info("pruned old login events", "count", n)
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (app *application) allMediaBodies() ([]string, error) {
	bodies, err := app.posts.AllBodies()
	if err != nil {
		return nil, err
	}
	if app.library != nil {
		more, err := app.library.MediaBodies()
		if err != nil {
			return nil, err
		}
		bodies = append(bodies, more...)
	}
	if app.admin != nil {
		pages, err := app.loadSitePages()
		if err != nil {
			return nil, err
		}
		bodies = append(bodies, pages.mediaBody())
	}
	return bodies, nil
}
