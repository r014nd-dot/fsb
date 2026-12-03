// Package stream serves Telegram files over HTTP with Range support.
package stream

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"time"
)

// ChunkSize is the upload.getFile request size: the maximum allowed, and
// 1 MiB-aligned offsets never cross the 1 MiB boundary Telegram requires.
const ChunkSize = 1 << 20

var ErrNotFound = errors.New("file not found")

type File struct {
	MessageID int
	// UniqueID is the Telegram document/photo ID.
	UniqueID int64
	Name     string
	MimeType string
	Size     int64
}

// Hash is the link token that stops clients from enumerating message IDs.
func Hash(f *File, length int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d:%d:%d:%s:%s", f.MessageID, f.UniqueID, f.Size, f.MimeType, f.Name)))
	h := hex.EncodeToString(sum[:])
	if length > len(h) {
		length = len(h)
	}
	return h[:length]
}

type Source interface {
	// File returns metadata for the file in the given log channel message, or ErrNotFound.
	File(ctx context.Context, messageID int) (*File, error)
	// Chunk returns up to limit bytes at offset; offset is a multiple of ChunkSize.
	Chunk(ctx context.Context, f *File, offset int64, limit int) ([]byte, error)
}

type chunkResult struct {
	data []byte
	err  error
}

// copyRange writes bytes [start, end] of f to w, prefetching up to buffers chunks ahead.
func (s *Server) copyRange(ctx context.Context, w io.Writer, f *File, start, end int64) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	first := start / ChunkSize * ChunkSize
	pending := make(chan chan chunkResult, s.opt.BufferCount-1)
	go func() {
		defer close(pending)
		for off := first; off <= end; off += ChunkSize {
			ch := make(chan chunkResult, 1)
			select {
			case pending <- ch:
			case <-ctx.Done():
				return
			}
			go func(off int64) {
				data, err := s.fetch(ctx, f, off)
				ch <- chunkResult{data, err}
			}(off)
		}
	}()

	off := first
	for ch := range pending {
		var r chunkResult
		select {
		case r = <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
		if r.err != nil {
			return fmt.Errorf("chunk at %d: %w", off, r.err)
		}
		lo := max(start-off, 0)
		hi := min(end+1-off, int64(len(r.data)))
		if _, err := w.Write(r.data[lo:hi]); err != nil {
			return err
		}
		off += ChunkSize
	}
	return ctx.Err()
}

// fetch downloads one chunk with a per-attempt timeout and retries.
func (s *Server) fetch(ctx context.Context, f *File, off int64) ([]byte, error) {
	want := int(min(ChunkSize, f.Size-off))
	var err error
	for attempt := 0; attempt <= s.opt.MaxRetries; attempt++ {
		if attempt > 0 {
			select {
			case <-time.After(time.Duration(attempt) * 500 * time.Millisecond):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		actx, cancel := context.WithTimeout(ctx, s.opt.Timeout)
		var data []byte
		data, err = s.src.Chunk(actx, f, off, ChunkSize)
		cancel()
		if err == nil && len(data) < want {
			err = fmt.Errorf("short chunk: got %d bytes, want %d", len(data), want)
		}
		if err == nil {
			return data, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		s.opt.Logger.Debug("chunk fetch failed", "msg", f.MessageID, "offset", off, "attempt", attempt+1, "err", err)
	}
	return nil, err
}
