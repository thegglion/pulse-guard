package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"
)

type ShareStatus struct {
	Path     string
	Watching bool
	Imported int
	Last     int64
	Error    string
}

type shareTracker struct {
	mu     sync.RWMutex
	status ShareStatus
}

func (s *shareTracker) snapshot() ShareStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.status
}

func (s *shareTracker) publish(v ShareStatus) {
	s.mu.Lock()
	s.status = v
	s.mu.Unlock()
}

const (
	shareSuffix   = ".pulse.json"
	shareMaxBytes = 4096
	sharePending  = 256
)

var errShare = errors.New("Не удалось проверить метку общей папки")

func shareLeaf(name string) bool {
	stem, _, _ := strings.Cut(name, ".")
	if !filepath.IsLocal(strings.TrimRight(stem, " ")) {
		return false
	}
	if name == "" || !utf8.ValidString(name) || !validNote(name, 255) || !filepath.IsLocal(name) ||
		strings.ContainsAny(name, "\\/:*?\"<>|") || strings.TrimSpace(name) != name || strings.HasSuffix(name, ".") || strings.HasPrefix(name, ".") {
		return false
	}
	switch lower(name) {
	case "node_modules", "__pycache__", "auth.json", "credentials.json", "config.toml", "desktop.ini", "thumbs.db", "pulsecodex", "pulsemcpruntime":
		return false
	}
	return !strings.EqualFold(filepath.Ext(name), ".lnk")
}

func shareChild(root, rel string) string {
	if len(rel) == 0 || len(root)+1+len(rel) > 1000 || !filepath.IsLocal(rel) {
		return ""
	}
	for _, part := range strings.Split(rel, "\\") {
		if !shareLeaf(part) {
			return ""
		}
	}
	return filepath.Join(root, rel)
}

func isShareNote(path string) bool {
	return strings.HasSuffix(lower(path), shareSuffix)
}

type shareAccess int

const (
	shareAttributes shareAccess = iota
	shareList
	shareRead
)

// Handle-relative opens reject junctions and symlinks in every component.
// Never open a data file for reading or deny a recorder write access to one.
func openShareFile(root, path string, mode shareAccess) (*os.File, bool, error) {
	if len(root) < 4 || len(filepath.VolumeName(root)) != 2 || catalogPath(root) != root ||
		(path == root && mode != shareList) || (path != root && (!inside(path, root) || shareChild(root, path[len(root)+1:]) != path)) {
		return nil, false, errShare
	}
	drive, err := windows.UTF16PtrFromString(root[:3])
	if err != nil || windows.GetDriveType(drive) != windows.DRIVE_FIXED {
		return nil, false, errShare
	}
	volume, err := windows.CreateFile(drive, windows.FILE_TRAVERSE, volumeShare, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, false, errShare
	}
	defer windows.CloseHandle(volume)
	name, err := windows.NewNTUnicodeString(path[3:])
	if err != nil {
		return nil, false, errShare
	}
	attr := windows.OBJECT_ATTRIBUTES{RootDirectory: volume, ObjectName: name, Attributes: windows.OBJ_DONT_REPARSE}
	attr.Length = uint32(unsafe.Sizeof(attr))
	access := uint32(windows.FILE_READ_ATTRIBUTES | windows.SYNCHRONIZE)
	opts := uint32(windows.FILE_OPEN_NO_RECALL | windows.FILE_SYNCHRONOUS_IO_NONALERT)
	share := uint32(volumeShare)
	switch mode {
	case shareList:
		access |= windows.FILE_LIST_DIRECTORY
		opts = windows.FILE_SYNCHRONOUS_IO_NONALERT | windows.FILE_DIRECTORY_FILE
	case shareRead:
		if !isShareNote(path) {
			return nil, false, errShare
		}
		access |= windows.FILE_READ_DATA
		opts |= windows.FILE_NON_DIRECTORY_FILE
		share = windows.FILE_SHARE_READ
	}
	var h windows.Handle
	var status windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(&h, access, &attr, &status, nil, 0, share, windows.FILE_OPEN, opts, 0, 0)
	if err != nil {
		return nil, false, errShare
	}
	var meta windows.ByHandleFileInformation
	var actual [1024]uint16
	n, e := windows.GetFinalPathNameByHandle(h, &actual[0], uint32(len(actual)), 0)
	const reject = windows.FILE_ATTRIBUTE_SYSTEM | windows.FILE_ATTRIBUTE_REPARSE_POINT | windows.FILE_ATTRIBUTE_OFFLINE | windows.FILE_ATTRIBUTE_DEVICE
	if e != nil || n >= uint32(len(actual)) || !strings.EqualFold(strings.TrimPrefix(windows.UTF16ToString(actual[:n]), "\\\\?\\"), path) ||
		windows.GetFileInformationByHandle(h, &meta) != nil || meta.FileAttributes&reject != 0 {
		windows.CloseHandle(h)
		return nil, false, errShare
	}
	dir := meta.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0
	if (!dir && meta.NumberOfLinks != 1) || (mode == shareRead && (meta.FileSizeHigh != 0 || meta.FileSizeLow > shareMaxBytes || !cacheNoExtraStreams(h, false))) {
		windows.CloseHandle(h)
		return nil, false, errShare
	}
	f := os.NewFile(uintptr(h), path)
	if f == nil {
		windows.CloseHandle(h)
		return nil, false, errShare
	}
	return f, dir, nil
}

// Require one flat UTF-8 object with unique, exact field names. A sidecar is
// untrusted data. It cannot provide an absolute path, source, or operation.
func decodeShareNote(data []byte) (MarkRequest, error) {
	if len(data) > shareMaxBytes || !utf8.Valid(data) {
		return MarkRequest{}, errShare
	}
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return MarkRequest{}, errShare
	}
	var v MarkRequest
	keys := map[string]*string{"target": &v.Path, "level": &v.Level, "reason": &v.Reason, "restore": &v.Restore}
	for dec.More() {
		tok, e := dec.Token()
		key, _ := tok.(string)
		ptr := keys[key]
		if e != nil || ptr == nil {
			return MarkRequest{}, errShare
		}
		val, e := dec.Token()
		str, ok := val.(string)
		if e != nil || !ok {
			return MarkRequest{}, errShare
		}
		*ptr = str
		delete(keys, key)
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return MarkRequest{}, errShare
	}
	if _, err := dec.Token(); err != io.EOF || !shareLeaf(v.Path) || isShareNote(v.Path) ||
		!validLevel(v.Level) || strings.TrimSpace(v.Reason) == "" || !validNote(v.Reason, 200) ||
		!validNote(v.Restore, 250) || (v.Level == "rebuildable" && strings.TrimSpace(v.Restore) == "") {
		return MarkRequest{}, errShare
	}
	return v, nil
}

func readShareNote(root, path string) (MarkRequest, [32]byte, error) {
	f, _, err := openShareFile(root, path, shareRead)
	if err != nil {
		return MarkRequest{}, [32]byte{}, err
	}
	data, err := io.ReadAll(io.LimitReader(f, shareMaxBytes+1))
	f.Close()
	if err != nil {
		return MarkRequest{}, [32]byte{}, err
	}
	req, err := decodeShareNote(data)
	if err != nil {
		return MarkRequest{}, [32]byte{}, err
	}
	req.Path = filepath.Join(filepath.Dir(path), req.Path)
	target, _, err := openShareFile(root, req.Path, shareAttributes)
	if err != nil {
		return MarkRequest{}, [32]byte{}, err
	}
	target.Close()
	return req, sha256.Sum256(data), nil
}

type shareInventory struct {
	notes, files []string
	partial      bool
}

// Catch already copied metadata on startup and recover after an event buffer
// overflow. Bound work independently from the general disk inventory.
func scanShare(ctx context.Context, root string, since time.Time) shareInventory {
	var result shareInventory
	dirs := []string{root}
	left := 16000
	for i := 0; i < len(dirs); i++ {
		dir := dirs[i]
		if ctx.Err() != nil || left <= 0 {
			result.partial = true
			break
		}
		f, _, err := openShareFile(root, dir, shareList)
		if err != nil {
			result.partial = true
			continue
		}
		for left > 0 && ctx.Err() == nil {
			items, err := f.Readdir(min(128, left))
			left -= len(items)
			for _, fi := range items {
				if diskReparse(fi) || !shareLeaf(fi.Name()) {
					continue
				}
				path := filepath.Join(dir, fi.Name())
				if fi.IsDir() {
					if len(dirs) < 512 {
						dirs = append(dirs, path)
					} else {
						result.partial = true
					}
				} else if isShareNote(path) {
					if len(result.notes) < sharePending {
						result.notes = append(result.notes, path)
					} else {
						result.partial = true
					}
				} else if info, ok := fi.Sys().(*syscall.Win32FileAttributeData); ok && !since.IsZero() && info.CreationTime.Nanoseconds() >= since.UnixNano() {
					if len(result.files) < sharePending {
						result.files = append(result.files, path)
					} else {
						result.partial = true
					}
				}
			}
			if err != nil || len(items) == 0 {
				if err != nil && err != io.EOF {
					result.partial = true
				}
				break
			}
		}
		f.Close()
	}
	result.partial = result.partial || left == 0 || ctx.Err() != nil
	return result
}

type shareAttempt struct {
	due     time.Time
	attempt int
}

func (m *Monitor) shareLoop() {
	m.share.run(context.Background(), sharedRoot, m.queueAuto, m.setShareMark)
}

func (s *shareTracker) run(ctx context.Context, root string, queueAuto func(string), save func(MarkRequest) error) {
	v := ShareStatus{Path: root}
	events := make(chan change, 1024)
	lost := make(chan string, 8)
	scanned := make(chan shareInventory, 1)
	var watcher *fileWatch
	var closed <-chan struct{}
	defer func() {
		if watcher != nil {
			watcher.close()
		}
		v.Watching = false
		s.publish(v)
	}()
	start := time.Now()
	// Startup only imports explicit labels. The watcher is already listening
	// when inventory starts, and NTFS creation timestamps can be slightly
	// ahead of the local clock even for files predating the watcher.
	var since time.Time
	var nextConnect, nextScan, lastScan, expires time.Time
	scanning := false
	pending := map[string]shareAttempt{}
	arrivals := map[string]bool{}
	accepted := map[string][32]byte{}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	warn := func(msg string) {
		v.Error = msg
		expires = time.Now().Add(2 * time.Minute)
	}
	recoverSoon := func() {
		at := lastScan.Add(15 * time.Second)
		if at.Before(nextScan) {
			nextScan = at
		}
	}
	offer := func(path string, note bool) {
		if note {
			if _, ok := pending[path]; ok || len(pending) < sharePending {
				pending[path] = shareAttempt{due: time.Now().Add(400 * time.Millisecond)}
				return
			}
		} else if arrivals[path] || len(arrivals) < sharePending {
			arrivals[path] = true
			return
		}
		warn("Очередь общей папки заполнена. Возможны пропуски")
		recoverSoon()
	}
	maintain := func(now time.Time) {
		if watcher == nil && !now.Before(nextConnect) {
			nextConnect = now.Add(10 * time.Second)
			if f, _, err := openShareFile(root, root, shareList); err == nil {
				watcher = beginWatch(root, events, lost)
				f.Close()
			}
			v.Watching = watcher != nil
			if watcher == nil {
				v.Error = "Общая папка недоступна. Повтор через 10 с"
			} else {
				v.Error = ""
				closed = watcher.done
				nextScan = now
			}
		}
		if watcher == nil {
			return
		}
		if now.After(expires) {
			v.Error = ""
		}
		if !scanning && !now.Before(nextScan) {
			scanning = true
			lastScan = now
			nextScan = now.Add(10 * time.Minute)
			go func(after time.Time) {
				c, cancel := context.WithTimeout(ctx, 6*time.Second)
				defer cancel()
				scanned <- scanShare(c, root, after)
			}(since)
			since = now
		}
		budget := 6
		for p, a := range pending {
			if now.Before(a.due) {
				continue
			}
			req, hash, err := readShareNote(root, p)
			if err == nil && accepted[p] != hash {
				err = save(req)
				if err == nil {
					if len(accepted) >= 512 {
						clear(accepted)
					}
					accepted[p] = hash
					v.Imported++
				}
			}
			if err == nil {
				delete(pending, p)
			} else if a.attempt >= 6 {
				delete(pending, p)
				warn("Часть меток не принята. Проверьте формат, доступ и защиту данных")
			} else {
				a.due = now.Add(time.Second << a.attempt)
				a.attempt++
				pending[p] = a
			}
			budget--
			if budget == 0 {
				break
			}
		}
		budget = 48
		for p := range arrivals {
			delete(arrivals, p)
			f, dir, err := openShareFile(root, p, shareAttributes)
			if err == nil {
				f.Close()
				if dir {
					recoverSoon()
				} else {
					queueAuto(p)
				}
			} else {
				recoverSoon()
			}
			budget--
			if budget == 0 {
				break
			}
		}
	}
	maintain(start)
	s.publish(v)
	for {
		select {
		case <-ctx.Done():
			return
		case <-closed:
			watcher.close()
			watcher = nil
			closed = nil
			v.Watching = false
			v.Error = "Связь с общей папкой прервана. Повтор подключения"
			s.publish(v)
		case <-lost:
			warn("Возможны пропуски. Повторная проверка общей папки")
			recoverSoon()
		case batch := <-scanned:
			scanning = false
			if batch.partial {
				warn("Общая папка проверена частично")
			}
			for _, p := range batch.notes {
				offer(p, true)
			}
			for _, p := range batch.files {
				offer(p, false)
			}
		case c := <-events:
			p := shareChild(root, c.path)
			if p == "" {
				continue
			}
			switch c.action {
			case windows.FILE_ACTION_ADDED, windows.FILE_ACTION_RENAMED_NEW_NAME, windows.FILE_ACTION_MODIFIED:
				v.Last = time.Now().Unix()
				if isShareNote(p) {
					offer(p, true)
				} else if c.action != windows.FILE_ACTION_MODIFIED {
					offer(p, false)
				}
			case windows.FILE_ACTION_REMOVED, windows.FILE_ACTION_RENAMED_OLD_NAME:
				delete(arrivals, p)
				delete(pending, p)
				delete(accepted, p)
			}
		case now := <-tick.C:
			maintain(now)
			s.publish(v)
		}
	}
}
