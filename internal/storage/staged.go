package storage

import (
	"context"
	"errors"
	"io"
	"time"
)

// StagedStore keeps new media locally until Publish copies it to the remote
// store. Both draft previews and the media library can see staged objects.
type StagedStore struct {
	local  *LocalStore
	remote Store
}

func NewStagedStore(dir string, remote Store) (*StagedStore, error) {
	local, err := NewLocalStore(dir)
	if err != nil {
		return nil, err
	}
	return &StagedStore{local: local, remote: remote}, nil
}

func (s *StagedStore) IsStaged(key string) bool {
	exists, _ := s.local.Exists(context.Background(), key)
	return exists
}

func (s *StagedStore) Put(ctx context.Context, key, contentType string, data []byte) error {
	return s.local.Put(ctx, key, contentType, data)
}

func (s *StagedStore) Exists(ctx context.Context, key string) (bool, error) {
	if exists, err := s.local.Exists(ctx, key); err != nil || exists {
		return exists, err
	}
	return s.remote.Exists(ctx, key)
}

func (s *StagedStore) List(ctx context.Context) ([]ObjectInfo, error) {
	remote, err := s.remote.List(ctx)
	if err != nil {
		return nil, err
	}
	local, err := s.local.List(ctx)
	if err != nil {
		return nil, err
	}
	byKey := make(map[string]ObjectInfo, len(remote)+len(local))
	for _, obj := range remote {
		byKey[obj.Key] = obj
	}
	for _, obj := range local {
		byKey[obj.Key] = obj
	}
	objects := make([]ObjectInfo, 0, len(byKey))
	for _, obj := range byKey {
		objects = append(objects, obj)
	}
	return objects, nil
}

// Publish leaves local files intact until every remote write succeeds, so a
// failed publish can be retried without losing the draft's media.
func (s *StagedStore) Publish(ctx context.Context, keys []string) error {
	var copied []string
	rollback := func(cause error) error {
		rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		for _, key := range copied {
			if err := s.remote.Delete(rollbackCtx, key); err != nil {
				cause = errors.Join(cause, err)
			}
		}
		return cause
	}
	for _, key := range keys {
		if !s.IsStaged(key) {
			continue
		}
		exists, err := s.remote.Exists(ctx, key)
		if err != nil {
			return rollback(err)
		}
		if exists {
			continue
		}
		if err := func() error {
			r, info, err := s.local.Open(ctx, key)
			if err != nil {
				return err
			}
			defer r.Close()
			return s.remote.PutReader(ctx, key, info.ContentType, r, info.Size)
		}(); err != nil {
			return rollback(err)
		}
		copied = append(copied, key)
	}
	for _, key := range keys {
		if err := s.local.Delete(ctx, key); err != nil {
			return err
		}
	}
	return nil
}

func (s *StagedStore) Delete(ctx context.Context, key string) error {
	if err := s.remote.Delete(ctx, key); err != nil {
		return err
	}
	return s.local.Delete(ctx, key)
}

// Trash moves a draft locally or a published object remotely aside.
func (s *StagedStore) Trash(ctx context.Context, key string) error {
	if s.IsStaged(key) {
		return s.local.Trash(ctx, key)
	}
	return s.remote.Trash(ctx, key)
}

func (s *StagedStore) PurgeTrash(ctx context.Context, maxAge time.Duration) (int, error) {
	local, err := s.local.PurgeTrash(ctx, maxAge)
	if err != nil {
		return local, err
	}
	remote, err := s.remote.PurgeTrash(ctx, maxAge)
	return local + remote, err
}

func (s *StagedStore) PutReader(ctx context.Context, key, contentType string, r io.Reader, size int64) error {
	return s.local.PutReader(ctx, key, contentType, r, size)
}

func (s *StagedStore) Open(ctx context.Context, key string) (io.ReadCloser, ObjectInfo, error) {
	r, info, err := s.local.Open(ctx, key)
	if err == nil || !errors.Is(err, ErrNotFound) {
		return r, info, err
	}
	return s.remote.Open(ctx, key)
}
