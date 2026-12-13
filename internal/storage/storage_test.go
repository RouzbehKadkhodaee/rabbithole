package storage

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLocalStoreCRUD(t *testing.T) {
	ctx := context.Background()
	store, err := NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	if err := store.Put(ctx, "hello.jpg", "image/jpeg", []byte("abc123")); err != nil {
		t.Fatal(err)
	}
	ok, err := store.Exists(ctx, "hello.jpg")
	if err != nil || !ok {
		t.Fatalf("Exists = %v, %v", ok, err)
	}

	rc, info, err := store.Open(ctx, "hello.jpg")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(rc)
	rc.Close()
	if string(got) != "abc123" || info.ContentType != "image/jpeg" {
		t.Fatalf("Open got %q (%s)", got, info.ContentType)
	}

	list, err := store.List(ctx)
	if err != nil || len(list) != 1 || list[0].Key != "hello.jpg" {
		t.Fatalf("List = %+v, %v", list, err)
	}

	if err := store.Delete(ctx, "hello.jpg"); err != nil {
		t.Fatal(err)
	}
	ok, _ = store.Exists(ctx, "hello.jpg")
	if ok {
		t.Fatal("object still exists after delete")
	}

	if _, err := CleanKey("../etc/passwd"); err == nil {
		t.Fatal("CleanKey allowed path traversal")
	}
}

// fakeS3 is a minimal in-memory S3-compatible server for testing R2Store.
type fakeS3 struct {
	mu      sync.Mutex
	objects map[string]fakeObj
}

type fakeObj struct {
	data        []byte
	contentType string
	modTime     time.Time
}

func (s *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/")
	parts := strings.SplitN(path, "/", 2)
	if len(parts) == 0 || parts[0] == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	key := ""
	if len(parts) == 2 {
		key = parts[1]
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if key == "" && r.Method == http.MethodGet {
		// ListObjectsV2
		type contents struct {
			Key          string `xml:"Key"`
			LastModified string `xml:"LastModified"`
			ETag         string `xml:"ETag"`
			Size         int64  `xml:"Size"`
		}
		type result struct {
			XMLName     xml.Name   `xml:"ListBucketResult"`
			Name        string     `xml:"Name"`
			IsTruncated bool       `xml:"IsTruncated"`
			Contents    []contents `xml:"Contents"`
		}
		res := result{Name: parts[0]}
		var keys []string
		for k := range s.objects {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			o := s.objects[k]
			sum := md5.Sum(o.data)
			res.Contents = append(res.Contents, contents{
				Key:          k,
				LastModified: o.modTime.UTC().Format(time.RFC3339),
				ETag:         `"` + hex.EncodeToString(sum[:]) + `"`,
				Size:         int64(len(o.data)),
			})
		}
		w.Header().Set("Content-Type", "application/xml")
		xml.NewEncoder(w).Encode(res)
		return
	}

	switch r.Method {
	case http.MethodPut:
		b, _ := io.ReadAll(r.Body)
		if r.Header.Get("X-Amz-Content-Sha256") == "STREAMING-AWS4-HMAC-SHA256-PAYLOAD" {
			b = decodeAWSChunked(b)
		}
		ct := r.Header.Get("Content-Type")
		s.objects[key] = fakeObj{data: b, contentType: ct, modTime: time.Now().UTC()}
		sum := md5.Sum(b)
		w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:])+`"`)
		w.WriteHeader(http.StatusOK)
	case http.MethodHead:
		o, ok := s.objects[key]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", o.contentType)
		w.Header().Set("Content-Length", itoa(len(o.data)))
		w.Header().Set("Last-Modified", o.modTime.UTC().Format(http.TimeFormat))
		w.WriteHeader(http.StatusOK)
	case http.MethodGet:
		o, ok := s.objects[key]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", o.contentType)
		w.Header().Set("Last-Modified", o.modTime.UTC().Format(http.TimeFormat))
		http.ServeContent(w, r, key, o.modTime, bytes.NewReader(o.data))
	case http.MethodDelete:
		delete(s.objects, key)
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func decodeAWSChunked(raw []byte) []byte {
	var out bytes.Buffer
	for len(raw) > 0 {
		lineEnd := bytes.Index(raw, []byte("\r\n"))
		if lineEnd < 0 {
			break
		}
		header := string(raw[:lineEnd])
		if semi := strings.IndexByte(header, ';'); semi >= 0 {
			header = header[:semi]
		}
		var n int
		for _, ch := range header {
			n *= 16
			switch {
			case ch >= '0' && ch <= '9':
				n += int(ch - '0')
			case ch >= 'a' && ch <= 'f':
				n += int(ch-'a') + 10
			case ch >= 'A' && ch <= 'F':
				n += int(ch-'A') + 10
			}
		}
		raw = raw[lineEnd+2:]
		if n == 0 {
			break
		}
		if n > len(raw) {
			n = len(raw)
		}
		out.Write(raw[:n])
		raw = raw[n:]
		if bytes.HasPrefix(raw, []byte("\r\n")) {
			raw = raw[2:]
		}
	}
	return out.Bytes()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func TestR2StoreAgainstLocalS3Emulator(t *testing.T) {
	srv := httptest.NewServer(&fakeS3{objects: make(map[string]fakeObj)})
	defer srv.Close()

	store, err := NewR2Store(R2Config{
		Endpoint:        strings.TrimPrefix(srv.URL, "http://"),
		AccessKeyID:     "test-key",
		SecretAccessKey: "test-secret",
		Bucket:          "blog-media",
		Insecure:        true,
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	if err := store.Put(ctx, "pic.jpg", "image/jpeg", []byte("jpegbytes")); err != nil {
		t.Fatalf("Put failed: %v", err)
	}

	ok, err := store.Exists(ctx, "pic.jpg")
	if err != nil || !ok {
		t.Fatalf("Exists(pic.jpg) = %v, %v", ok, err)
	}
	ok, err = store.Exists(ctx, "missing.jpg")
	if err != nil || ok {
		t.Fatalf("Exists(missing.jpg) = %v, %v", ok, err)
	}

	rc, info, err := store.Open(ctx, "pic.jpg")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	data, _ := io.ReadAll(rc)
	rc.Close()
	if string(data) != "jpegbytes" || info.Size != 9 {
		t.Fatalf("Open = %q (%d)", data, info.Size)
	}

	items, err := store.List(ctx)
	if err != nil || len(items) != 1 || items[0].Key != "pic.jpg" {
		t.Fatalf("List = %+v, %v", items, err)
	}

	if err := store.Delete(ctx, "pic.jpg"); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	ok, _ = store.Exists(ctx, "pic.jpg")
	if ok {
		t.Fatal("object still exists after delete")
	}
}

func TestLocalStoreTrashAndPurge(t *testing.T) {
	ctx := context.Background()
	store, err := NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, "photo.jpg", "image/jpeg", []byte("data")); err != nil {
		t.Fatal(err)
	}
	if err := store.Trash(ctx, "photo.jpg"); err != nil {
		t.Fatal(err)
	}
	if exists, _ := store.Exists(ctx, "photo.jpg"); exists {
		t.Fatal("trashed object still visible at its key")
	}
	if _, _, err := store.Open(ctx, "photo.jpg"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("trashed object still openable: %v", err)
	}

	// A recent trashed object survives the purge window.
	if n, err := store.PurgeTrash(ctx, time.Hour); err != nil || n != 0 {
		t.Fatalf("purge removed recent trash: n=%d err=%v", n, err)
	}

	// Age it past the window and purge.
	trashed := filepath.Join(store.dir, "trash", "photo.jpg")
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(trashed, old, old); err != nil {
		t.Fatal(err)
	}
	if n, err := store.PurgeTrash(ctx, time.Hour); err != nil || n != 1 {
		t.Fatalf("purge of aged trash: n=%d err=%v", n, err)
	}
	if _, err := os.Stat(trashed); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("aged trash survived purge")
	}

	if err := store.Trash(ctx, "missing.jpg"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("trashing a missing object: %v", err)
	}
	// Trash must not leak into listings.
	if err := store.Put(ctx, "kept.jpg", "image/jpeg", []byte("k")); err != nil {
		t.Fatal(err)
	}
	objects, err := store.List(ctx)
	if err != nil || len(objects) != 1 || objects[0].Key != "kept.jpg" {
		t.Fatalf("list leaked trash or missed objects: %v %v", objects, err)
	}
}

func TestStagedStoreTrash(t *testing.T) {
	ctx := context.Background()
	remote, err := NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	staged, err := NewStagedStore(t.TempDir(), remote)
	if err != nil {
		t.Fatal(err)
	}
	if err := staged.Put(ctx, "draft.jpg", "image/jpeg", []byte("d")); err != nil {
		t.Fatal(err)
	}
	if err := remote.Put(ctx, "pub.jpg", "image/jpeg", []byte("p")); err != nil {
		t.Fatal(err)
	}
	if err := staged.Trash(ctx, "draft.jpg"); err != nil {
		t.Fatal(err)
	}
	if err := staged.Trash(ctx, "pub.jpg"); err != nil {
		t.Fatal(err)
	}
	if exists, _ := staged.Exists(ctx, "draft.jpg"); exists {
		t.Fatal("trashed draft still visible")
	}
	if exists, _ := remote.Exists(ctx, "pub.jpg"); exists {
		t.Fatal("trashed published object still visible")
	}
	if _, err := os.Stat(filepath.Join(remote.dir, "trash", "pub.jpg")); err != nil {
		t.Fatalf("published object not in remote trash: %v", err)
	}
	if _, err := os.Stat(filepath.Join(staged.local.dir, "trash", "draft.jpg")); err != nil {
		t.Fatalf("draft not in local trash: %v", err)
	}
	n, err := staged.PurgeTrash(ctx, 0)
	if err != nil || n < 2 {
		t.Fatalf("purge of both trash layers: n=%d err=%v", n, err)
	}
}
