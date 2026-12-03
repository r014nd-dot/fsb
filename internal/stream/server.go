package stream

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

type Options struct {
	HashLength  int
	Concurrency int
	BufferCount int
	Timeout     time.Duration
	MaxRetries  int
	Logger      *slog.Logger
}

type Server struct {
	src    Source
	opt    Options
	slots  chan struct{}
	active atomic.Int64
	mux    *http.ServeMux
}

func NewServer(src Source, opt Options) *Server {
	if opt.Logger == nil {
		opt.Logger = slog.Default()
	}
	s := &Server{src: src, opt: opt, slots: make(chan struct{}, opt.Concurrency), mux: http.NewServeMux()}
	s.mux.HandleFunc("GET /{$}", s.handleStatus)
	s.mux.HandleFunc("GET /stream/{id}", s.handleStream)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

// URL builds the stream link for f; download adds ?d=true for Content-Disposition: attachment.
func URL(base string, f *File, hashLength int, download bool) string {
	u := fmt.Sprintf("%s/stream/%d?hash=%s", base, f.MessageID, Hash(f, hashLength))
	if download {
		u += "&d=true"
	}
	return u
}

func (s *Server) handleStatus(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "active_streams": s.active.Load()})
}

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	f, err := s.src.File(ctx, id)
	if errors.Is(err, ErrNotFound) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if err != nil {
		s.opt.Logger.Error("lookup failed", "msg", id, "err", err)
		http.Error(w, "upstream error", http.StatusBadGateway)
		return
	}
	if subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("hash")), []byte(Hash(f, s.opt.HashLength))) != 1 {
		http.Error(w, "invalid hash", http.StatusForbidden)
		return
	}

	h := w.Header()
	h.Set("Accept-Ranges", "bytes")
	start, end, partial, err := parseRange(r.Header.Get("Range"), f.Size)
	if err != nil {
		h.Set("Content-Range", fmt.Sprintf("bytes */%d", f.Size))
		http.Error(w, err.Error(), http.StatusRequestedRangeNotSatisfiable)
		return
	}

	if r.Method != http.MethodHead {
		select {
		case s.slots <- struct{}{}:
			defer func() { <-s.slots }()
		case <-time.After(s.opt.Timeout):
			h.Set("Retry-After", "5")
			http.Error(w, "too many concurrent streams", http.StatusServiceUnavailable)
			return
		case <-ctx.Done():
			return
		}
	}

	ctype := f.MimeType
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	disposition := "inline"
	if r.URL.Query().Get("d") == "true" {
		disposition = "attachment"
	}
	h.Set("Content-Type", ctype)
	h.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": f.Name}))
	h.Set("Content-Length", strconv.FormatInt(end-start+1, 10))
	status := http.StatusOK
	if partial {
		h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, f.Size))
		status = http.StatusPartialContent
	}
	w.WriteHeader(status)
	if r.Method == http.MethodHead || f.Size == 0 {
		return
	}

	s.active.Add(1)
	defer s.active.Add(-1)
	if err := s.copyRange(ctx, w, f, start, end); err != nil && ctx.Err() == nil {
		s.opt.Logger.Warn("stream aborted", "msg", id, "err", err)
	}
}

// parseRange handles a single "bytes=" range; anything else serves the full file.
func parseRange(header string, size int64) (start, end int64, partial bool, err error) {
	full := func() (int64, int64, bool, error) { return 0, size - 1, false, nil }
	spec, ok := strings.CutPrefix(header, "bytes=")
	if header == "" || !ok || strings.Contains(spec, ",") {
		return full()
	}
	errRange := errors.New("invalid range")
	a, b, ok := strings.Cut(strings.TrimSpace(spec), "-")
	if !ok {
		return 0, 0, false, errRange
	}
	if a == "" {
		n, err := strconv.ParseInt(b, 10, 64)
		if err != nil || n <= 0 || size == 0 {
			return 0, 0, false, errRange
		}
		return max(size-n, 0), size - 1, true, nil
	}
	start, err = strconv.ParseInt(a, 10, 64)
	if err != nil || start < 0 || start >= size {
		return 0, 0, false, errRange
	}
	end = size - 1
	if b != "" {
		end, err = strconv.ParseInt(b, 10, 64)
		if err != nil || end < start {
			return 0, 0, false, errRange
		}
		end = min(end, size-1)
	}
	return start, end, true, nil
}
