package storage

import (
	"context"
	"errors"
	"io"
	"testing"
)

func TestStagedStoreDraftPublishDelete(t *testing.T) {
	ctx := context.Background()
	remote, err := NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	staged, err := NewStagedStore(t.TempDir(), remote)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"photo.jpg", "photo-480.jpg", "photo.webp"} {
		if err := staged.Put(ctx, key, "image/jpeg", []byte(key)); err != nil {
			t.Fatal(err)
		}
		if exists, _ := remote.Exists(ctx, key); exists {
			t.Fatal("draft uploaded to remote storage")
		}
	}
	// Reopening staging after restart must retain draft media.
	staged, err = NewStagedStore(staged.local.dir, remote)
	if err != nil {
		t.Fatal(err)
	}
	r, _, err := staged.Open(ctx, "photo.jpg")
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	objects, err := staged.List(ctx)
	if err != nil || len(objects) != 3 {
		t.Fatalf("objects=%v error=%v", objects, err)
	}
	keys := []string{"photo.jpg", "photo-480.jpg", "photo.webp"}
	if err := staged.Publish(ctx, keys); err != nil {
		t.Fatal(err)
	}
	for _, key := range keys {
		if staged.IsStaged(key) {
			t.Fatal("published file still staged")
		}
		if exists, _ := remote.Exists(ctx, key); !exists {
			t.Fatal("published file absent from remote")
		}
		if err := staged.Delete(ctx, key); err != nil {
			t.Fatal(err)
		}
		if exists, _ := staged.Exists(ctx, key); exists {
			t.Fatal("deleted file retained")
		}
	}
}

type failingPublishStore struct {
	Store
	failKey string
}

func (s failingPublishStore) PutReader(ctx context.Context, key, contentType string, r io.Reader, size int64) error {
	if key == s.failKey {
		return errors.New("simulated R2 outage")
	}
	return s.Store.PutReader(ctx, key, contentType, r, size)
}

func TestStagedStoreFailedPublishPreservesDraftAndRollsBack(t *testing.T) {
	ctx := context.Background()
	remote, _ := NewLocalStore(t.TempDir())
	staged, _ := NewStagedStore(t.TempDir(), failingPublishStore{remote, "photo.webp"})
	keys := []string{"photo.jpg", "photo.webp"}
	for _, key := range keys {
		if err := staged.Put(ctx, key, "image/jpeg", []byte(key)); err != nil {
			t.Fatal(err)
		}
	}
	if err := staged.Publish(ctx, keys); err == nil {
		t.Fatal("expected publish failure")
	}
	for _, key := range keys {
		if !staged.IsStaged(key) {
			t.Fatal("failed publish lost draft media")
		}
		if exists, _ := remote.Exists(ctx, key); exists {
			t.Fatal("failed publish left a new remote object")
		}
	}
	staged.remote = remote
	if err := staged.Publish(ctx, keys); err != nil {
		t.Fatal(err)
	}
}
