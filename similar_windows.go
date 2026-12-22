package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A size/name match is informational only. It has no path to the cleanup
// allowlist. The optional byte comparison runs only on an explicit request.
type similarPair struct {
	First, Second string
	Bytes         int64
}
type fileSignature struct {
	name string
	size int64
}
type comparison struct {
	Equal bool
	SHA   string
}

func (w *diskWalk) matchFiles(s *Space, dir string, fi os.FileInfo) {
	size := fi.Size()
	if size < 256<<10 || size > 32<<20 || len(s.Similar) >= 32 || fi.ModTime().Unix() > time.Now().Unix()-86400 {
		return
	}
	switch lower(filepath.Ext(fi.Name())) {
	case ".parquet", ".csv", ".tsv", ".arrow", ".npy", ".npz", ".feather", ".zip", ".7z", ".tar", ".gz", ".zst", ".pdf", ".png", ".jpg", ".webp", ".wav", ".mp4":
	default:
		return
	}
	if w.matches == nil {
		w.matches = make(map[fileSignature]string)
	}
	key := fileSignature{lower(fi.Name()), size}
	prev, ok := w.matches[key]
	if !ok && len(w.matches) >= 4096 {
		return
	}
	path := filepath.Join(dir, fi.Name())
	for _, part := range strings.Split(lower(path), "\\") {
		if part == ".git" || part == ".ssh" || part == ".agents" || part == ".codex" || part == "pulsecodex" || strings.HasPrefix(part, ".env") {
			return
		}
	}
	if !ok {
		w.matches[key] = path
		return
	}
	if !strings.EqualFold(prev, path) {
		s.Similar = append(s.Similar, similarPair{prev, path, size})
	}
}

func (m *Monitor) compareFiles(ctx context.Context, p similarPair) (comparison, error) {
	var result comparison
	if p.Bytes < 256<<10 || p.Bytes > 32<<20 || strings.EqualFold(p.First, p.Second) {
		return result, badPath
	}
	m.mu.RLock()
	spaces, procs := m.index.Spaces, m.live.Procs
	m.mu.RUnlock()
	s, ok := enclosingSpace(spaces, p.First)
	if !ok || s.Kind != "project" || activeReview(Candidate{Path: p.First, root: s.Path}, procs) {
		return result, badPath
	}
	found := false
	for _, pair := range s.Similar {
		if pair == p {
			found = true
			break
		}
	}
	if !found {
		return result, badPath
	}
	cutoff := time.Now().Add(-24 * time.Hour)
	var sums [2]string
	buf := make([]byte, 128<<10)
	for i, path := range []string{p.First, p.Second} {
		space, _, err := verifiedPath(spaces, path)
		if err != nil || space.Path != s.Path || !markable(s, path, m.dir) || blocked(s, path, m.dir) != "" {
			return result, badPath
		}
		f, _, _, err := probeOpen(path, p.Bytes, cutoff)
		if err != nil {
			return result, err
		}
		defer f.Close()
		h := sha256.New()
		var count int64
		for {
			if err := ctx.Err(); err != nil {
				return result, err
			}
			n, err := f.Read(buf)
			count += int64(n)
			if count > p.Bytes {
				return result, badPath
			}
			h.Write(buf[:n])
			if err == io.EOF {
				break
			}
			if err != nil || n == 0 {
				return result, badPath
			}
		}
		if count != p.Bytes {
			return result, badPath
		}
		sums[i] = hex.EncodeToString(h.Sum(nil))
	}
	if sums[0] == sums[1] {
		return comparison{true, sums[0]}, nil
	}
	return result, nil
}
