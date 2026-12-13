// Package storage provides an abstraction over local disk and Cloudflare R2
// (S3-compatible) object storage for uploaded blog media.
package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

var ErrNotFound = errors.New("media object not found")

type ObjectInfo struct {
	Key         string
	Size        int64
	ModTime     time.Time
	ContentType string
}

type Store interface {
	Put(ctx context.Context, key, contentType string, data []byte) error
	PutReader(ctx context.Context, key, contentType string, r io.Reader, size int64) error
	Exists(ctx context.Context, key string) (bool, error)
	Open(ctx context.Context, key string) (io.ReadCloser, ObjectInfo, error)
	Delete(ctx context.Context, key string) error
	List(ctx context.Context) ([]ObjectInfo, error)
	// Trash soft-deletes: the object is moved under a trash/ prefix instead
	// of being removed, so automatic cleanup stays recoverable. PurgeTrash
	// removes trashed objects older than maxAge.
	Trash(ctx context.Context, key string) error
	PurgeTrash(ctx context.Context, maxAge time.Duration) (int, error)
}

// TrashPrefix marks objects that automatic cleanup has moved aside.
const TrashPrefix = "trash/"

// CleanKey validates and normalizes a media object key (single filename, no traversal).
func CleanKey(key string) (string, error) {
	key = strings.TrimPrefix(key, "/")
	if key == "" || key == "." || key == ".." || strings.ContainsAny(key, `/\`) {
		return "", fmt.Errorf("invalid media key %q", key)
	}
	return key, nil
}

// LocalStore stores media files in a directory on the local filesystem.
type LocalStore struct {
	dir string
}

func NewLocalStore(dir string) (*LocalStore, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &LocalStore{dir: dir}, nil
}

func (s *LocalStore) path(key string) (string, error) {
	k, err := CleanKey(key)
	if err != nil {
		return "", err
	}
	return filepath.Join(s.dir, k), nil
}

func (s *LocalStore) Put(ctx context.Context, key, contentType string, data []byte) error {
	return s.PutReader(ctx, key, contentType, bytes.NewReader(data), int64(len(data)))
}

func (s *LocalStore) PutReader(_ context.Context, key, _ string, r io.Reader, _ int64) error {
	p, err := s.path(key)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := io.Copy(tmp, r); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, p); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

func (s *LocalStore) Exists(_ context.Context, key string) (bool, error) {
	p, err := s.path(key)
	if err != nil {
		return false, err
	}
	_, err = os.Stat(p)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (s *LocalStore) Open(_ context.Context, key string) (io.ReadCloser, ObjectInfo, error) {
	p, err := s.path(key)
	if err != nil {
		return nil, ObjectInfo{}, ErrNotFound
	}
	f, err := os.Open(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ObjectInfo{}, ErrNotFound
		}
		return nil, ObjectInfo{}, err
	}
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		f.Close()
		return nil, ObjectInfo{}, ErrNotFound
	}
	return f, ObjectInfo{
		Key:         filepath.Base(p),
		Size:        st.Size(),
		ModTime:     st.ModTime().UTC(),
		ContentType: ContentTypeByExt(p),
	}, nil
}

func (s *LocalStore) Delete(_ context.Context, key string) error {
	p, err := s.path(key)
	if err != nil {
		return err
	}
	err = os.Remove(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Trash moves a file into the trash/ subdirectory of the media dir.
func (s *LocalStore) Trash(_ context.Context, key string) error {
	k, err := CleanKey(key)
	if err != nil {
		return err
	}
	src := filepath.Join(s.dir, k)
	if _, err := os.Stat(src); err != nil {
		return ErrNotFound
	}
	trashDir := filepath.Join(s.dir, "trash")
	if err := os.MkdirAll(trashDir, 0o755); err != nil {
		return err
	}
	return os.Rename(src, filepath.Join(trashDir, k))
}

// PurgeTrash deletes trashed files older than maxAge and reports how many.
func (s *LocalStore) PurgeTrash(_ context.Context, maxAge time.Duration) (int, error) {
	entries, err := os.ReadDir(filepath.Join(s.dir, "trash"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	cutoff := time.Now().Add(-maxAge)
	removed := 0
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return removed, err
		}
		if info.ModTime().After(cutoff) {
			continue
		}
		if err := os.Remove(filepath.Join(s.dir, "trash", e.Name())); err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}

func (s *LocalStore) List(_ context.Context) ([]ObjectInfo, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	var out []ObjectInfo
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, ObjectInfo{
			Key:         e.Name(),
			Size:        info.Size(),
			ModTime:     info.ModTime().UTC(),
			ContentType: ContentTypeByExt(e.Name()),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ModTime.After(out[j].ModTime)
	})
	return out, nil
}

// ContentTypeByExt returns an HTTP Content-Type for common media extensions.
func ContentTypeByExt(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".mp4":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	}
	if ct := mime.TypeByExtension(filepath.Ext(name)); ct != "" {
		return ct
	}
	return "application/octet-stream"
}
