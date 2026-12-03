package stream

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

type fakeSource struct {
	files    map[int][]byte
	failures atomic.Int32 // number of Chunk calls to fail before succeeding
	calls    atomic.Int32
}

func (s *fakeSource) File(_ context.Context, id int) (*File, error) {
	data, ok := s.files[id]
	if !ok {
		return nil, ErrNotFound
	}
	return &File{MessageID: id, UniqueID: int64(id) * 10, Name: "vidéo.mp4", MimeType: "video/mp4", Size: int64(len(data))}, nil
}

func (s *fakeSource) Chunk(_ context.Context, f *File, offset int64, limit int) ([]byte, error) {
	s.calls.Add(1)
	if offset%ChunkSize != 0 {
		return nil, errors.New("unaligned offset")
	}
	if s.failures.Add(-1) >= 0 {
		return nil, errors.New("transient")
	}
	data := s.files[f.MessageID]
	return data[offset:min(offset+int64(limit), int64(len(data)))], nil
}

func newTestServer(t *testing.T, size int) (*fakeSource, *httptest.Server, []byte) {
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i * 7)
	}
	src := &fakeSource{files: map[int][]byte{5: data, 6: {}}}
	srv := httptest.NewServer(NewServer(src, Options{HashLength: 6, Concurrency: 2, BufferCount: 3, Timeout: time.Second, MaxRetries: 2}))
	t.Cleanup(srv.Close)
	return src, srv, data
}

func get(t *testing.T, method, url, rng string) (*http.Response, []byte) {
	req, _ := http.NewRequest(method, url, nil)
	if rng != "" {
		req.Header.Set("Range", rng)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res, body
}

func TestStreamFullAndRanges(t *testing.T) {
	size := 3*ChunkSize + 12345
	src, srv, data := newTestServer(t, size)
	f, _ := src.File(context.Background(), 5)
	url := URL(srv.URL, f, 6, false)

	res, body := get(t, http.MethodGet, url, "")
	if res.StatusCode != 200 || !bytes.Equal(body, data) {
		t.Fatalf("full: status %d, len %d", res.StatusCode, len(body))
	}
	if res.Header.Get("Content-Type") != "video/mp4" || res.Header.Get("Accept-Ranges") != "bytes" {
		t.Errorf("headers: %v", res.Header)
	}
	if cd := res.Header.Get("Content-Disposition"); cd != "inline; filename*=utf-8''vid%C3%A9o.mp4" {
		t.Errorf("Content-Disposition = %q", cd)
	}

	for _, tc := range []struct {
		rng        string
		start, end int
	}{
		{"bytes=0-0", 0, 0},
		{"bytes=100-ChunkEdge", ChunkSize - 10, ChunkSize + 10},
		{"bytes=2097150-", 2097150, size - 1},
		{"bytes=-500", size - 500, size - 1},
		{"bytes=10-99999999999", 10, size - 1},
	} {
		rng := tc.rng
		if rng == "bytes=100-ChunkEdge" {
			rng = "bytes=" + strconv.Itoa(tc.start) + "-" + strconv.Itoa(tc.end)
		}
		res, body := get(t, http.MethodGet, url, rng)
		if res.StatusCode != 206 || !bytes.Equal(body, data[tc.start:tc.end+1]) {
			t.Errorf("%s: status %d, len %d", rng, res.StatusCode, len(body))
		}
		wantCR := "bytes " + strconv.Itoa(tc.start) + "-" + strconv.Itoa(tc.end) + "/" + strconv.Itoa(size)
		if res.Header.Get("Content-Range") != wantCR {
			t.Errorf("%s: Content-Range %q, want %q", rng, res.Header.Get("Content-Range"), wantCR)
		}
	}

	if res, _ := get(t, http.MethodGet, url, "bytes="+strconv.Itoa(size)+"-"); res.StatusCode != 416 {
		t.Errorf("out of range: status %d", res.StatusCode)
	}
}

func TestStreamDownloadAndHead(t *testing.T) {
	src, srv, _ := newTestServer(t, 1000)
	f, _ := src.File(context.Background(), 5)
	res, body := get(t, http.MethodHead, URL(srv.URL, f, 6, true), "")
	if res.StatusCode != 200 || len(body) != 0 || res.Header.Get("Content-Length") != "1000" {
		t.Errorf("HEAD: status %d len %d CL %q", res.StatusCode, len(body), res.Header.Get("Content-Length"))
	}
	if cd := res.Header.Get("Content-Disposition"); cd[:10] != "attachment" {
		t.Errorf("Content-Disposition = %q", cd)
	}
	if src.calls.Load() != 0 {
		t.Errorf("HEAD fetched %d chunks", src.calls.Load())
	}
}

func TestStreamErrors(t *testing.T) {
	src, srv, _ := newTestServer(t, 10)
	if res, _ := get(t, http.MethodGet, srv.URL+"/stream/5?hash=nope", ""); res.StatusCode != 403 {
		t.Errorf("bad hash: %d", res.StatusCode)
	}
	if res, _ := get(t, http.MethodGet, srv.URL+"/stream/99?hash=x", ""); res.StatusCode != 404 {
		t.Errorf("missing: %d", res.StatusCode)
	}
	if res, _ := get(t, http.MethodGet, srv.URL+"/stream/abc", ""); res.StatusCode != 400 {
		t.Errorf("bad id: %d", res.StatusCode)
	}
	empty, _ := src.File(context.Background(), 6)
	if res, body := get(t, http.MethodGet, URL(srv.URL, empty, 6, false), ""); res.StatusCode != 200 || len(body) != 0 {
		t.Errorf("empty file: %d len %d", res.StatusCode, len(body))
	}
	if res, _ := get(t, http.MethodGet, srv.URL+"/", ""); res.StatusCode != 200 {
		t.Errorf("status: %d", res.StatusCode)
	}
}

func TestStreamRetries(t *testing.T) {
	src, srv, data := newTestServer(t, 5000)
	src.failures.Store(2)
	f, _ := src.File(context.Background(), 5)
	res, body := get(t, http.MethodGet, URL(srv.URL, f, 6, false), "")
	if res.StatusCode != 200 || !bytes.Equal(body, data) {
		t.Errorf("status %d len %d", res.StatusCode, len(body))
	}
	if src.calls.Load() != 3 {
		t.Errorf("calls = %d, want 3", src.calls.Load())
	}
}

func TestHashStable(t *testing.T) {
	f := &File{MessageID: 1, UniqueID: 2, Name: "a", MimeType: "b", Size: 3}
	h := Hash(f, 6)
	if len(h) != 6 || h != Hash(f, 6) {
		t.Errorf("hash %q", h)
	}
	g := *f
	g.Size = 4
	if Hash(&g, 6) == h {
		t.Error("hash ignores size")
	}
}
