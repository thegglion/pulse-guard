package main

import (
	"encoding/binary"
	"errors"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Keep volume accounting separate from Space. A volume report is a read-only
// estimate. No path in this listing confers permission to change a file.
type VolumeReport struct {
	Disks                  []Volume
	Scanning               bool
	At                     int64
	Error, Active, Current string
	Progress               uint64
}

type Volume struct {
	Path                                        string
	Total, Used, Free                           uint64
	At                                          int64
	Allocated, Files, Skipped, Duplicates, More uint64
	Items                                       []VolumeItem
	Partial, InProgress                         bool
	Error                                       string
}

type VolumeItem struct {
	Path                                    string
	Dir                                     bool
	Bytes, Files, Skipped, Duplicates, More uint64
	Children                                []VolumeItem
}

type VolumeMeter struct {
	coverage        *coverageGuard
	mu              sync.RWMutex
	completed       map[string]Volume
	active, current string
	progress        atomic.Uint64
}

type fixedVolume struct {
	path, mount string
}

var errFixedVolume = errors.New("Укажите корень локального диска")

func volumeRoot(s string) (string, error) {
	if len(s) == 2 {
		s += "\\"
	}
	if len(s) != 3 || s[1] != ':' || s[2] != '\\' ||
		!(s[0] >= 'A' && s[0] <= 'Z' || s[0] >= 'a' && s[0] <= 'z') {
		return "", errFixedVolume
	}
	return strings.ToUpper(s), nil
}

func localVolumes() ([]fixedVolume, error) {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil, err
	}
	var disks []fixedVolume
	seen := map[string]bool{}
	for i := 0; i < 26; i++ {
		if mask&(1<<i) == 0 {
			continue
		}
		path := string(rune('A'+i)) + ":\\"
		// Exclude SUBST and mapped network shares before asking Windows for space.
		var dst [1024]uint16
		_, err := windows.QueryDosDevice(windows.StringToUTF16Ptr(path[:2]), &dst[0], uint32(len(dst)))
		if err != nil || !strings.HasPrefix(windows.UTF16ToString(dst[:]), "\\Device\\HarddiskVolume") {
			continue
		}
		root := windows.StringToUTF16Ptr(path)
		if windows.GetDriveType(root) != windows.DRIVE_FIXED {
			continue
		}
		var guid [64]uint16
		if windows.GetVolumeNameForVolumeMountPoint(root, &guid[0], uint32(len(guid))) != nil {
			continue
		}
		mount := windows.UTF16ToString(guid[:])
		if !seen[mount] {
			disks = append(disks, fixedVolume{path, mount})
			seen[mount] = true
		}
	}
	return disks, nil
}

func (d fixedVolume) key() string { return d.path + d.mount }

// Snapshot returns immutable entries. Windows totals are independent of
// the previous folder scan, including when that scan hit an access error.
func (m *VolumeMeter) Snapshot() VolumeReport {
	disks, err := localVolumes()
	r := VolumeReport{At: time.Now().Unix()}
	if err != nil {
		r.Error = "Не удалось получить список дисков"
	}
	m.mu.RLock()
	r.Active = m.active
	r.Current = m.current
	r.Scanning = m.active != ""
	r.Progress = m.progress.Load()
	for _, d := range disks {
		v := m.completed[d.key()]
		v.Path = d.path
		r.Disks = append(r.Disks, v)
	}
	m.mu.RUnlock()
	for i, d := range disks {
		v := &r.Disks[i]
		var available uint64
		if windows.GetDiskFreeSpaceEx(windows.StringToUTF16Ptr(d.mount), &available, &v.Total, &v.Free) != nil || v.Free > v.Total {
			v.Error = "Windows не сообщила объём диска"
			v.Total, v.Free = 0, 0
			continue
		}
		v.Used = v.Total - v.Free
	}
	return r
}

func (m *VolumeMeter) Start(path string) error {
	path, err := volumeRoot(path)
	if err != nil {
		return err
	}
	disks, err := localVolumes()
	if err != nil {
		return errFixedVolume
	}
	for _, d := range disks {
		if d.path != path {
			continue
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.active != "" {
			return errors.New("Уже идёт подсчёт диска")
		}
		m.active, m.current = path, path
		m.progress.Store(0)
		if m.completed == nil {
			m.completed = make(map[string]Volume)
		}
		for key, r := range m.completed {
			if r.Path == path && key != d.key() {
				delete(m.completed, key)
			}
		}
		go m.run(d)
		return nil
	}
	return errFixedVolume
}

func (m *VolumeMeter) publish(d fixedVolume, current string, root *VolumeItem) {
	// Publish only complete root entries. Children are immutable when their
	// parent has finished. Copy the ranked parent slice before resuming.
	key := d.key()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.current = current
	prev := m.completed[key]
	if prev.At != 0 && !prev.InProgress {
		return
	}
	v := volumeSummary(d.path, root)
	v.Items = append([]VolumeItem(nil), v.Items...)
	v.Partial, v.InProgress = true, true
	m.completed[key] = v
}

func (m *VolumeMeter) run(d fixedVolume) {
	audit := m.coverage.begin(d)
	result := measureDrive(d, &m.progress, func(current string, root *VolumeItem) { m.publish(d, current, root) }, audit)
	if audit != nil {
		m.coverage.finish(audit, result)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.completed[d.key()] = result
	m.active, m.current = "", ""
}

const (
	volumeShare      = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE
	maxVolumeDepth   = 96
	maxVolumeEntries = 4_000_000
	maxVolumeIDs     = 2_000_000
	maxVolumePages   = 16_384
)

func volumeSummary(path string, root *VolumeItem) Volume {
	return Volume{Path: path, At: time.Now().Unix(), Allocated: root.Bytes, Files: root.Files, Items: root.Children, Skipped: root.Skipped,
		Partial: root.Skipped != 0, Duplicates: root.Duplicates, More: root.More}
}

func measureVolume(d fixedVolume, progress *atomic.Uint64, publish func(string, *VolumeItem)) Volume {
	return measureDrive(d, progress, publish, nil)
}
func measureDrive(d fixedVolume, progress *atomic.Uint64, publish func(string, *VolumeItem), audit *driveAudit) Volume {
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(d.mount), windows.FILE_LIST_DIRECTORY, volumeShare, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		audit.problem(d.path, "open", err)
		return Volume{Path: d.path, At: time.Now().Unix(), Partial: true, Skipped: 1, Error: "Не удалось открыть диск для подсчёта"}
	}
	defer windows.CloseHandle(h)
	w := volumeWalk{
		audit: audit, progress: progress, deadline: time.Now().Add(12 * time.Minute), publish: publish,
	}
	w.entryLimit = maxVolumeEntries
	if audit != nil && inputIdle() >= awayAfter && onAC() && !audit.busy() {
		w.entryLimit = 16_000_000
		w.deadline = time.Now().Add(45 * time.Minute)
	}
	root := VolumeItem{Path: d.path, Dir: true}
	w.walk(h, &root, 0)
	progress.Store(w.visited)
	v := volumeSummary(d.path, &root)
	if w.untracked {
		v.Partial = true
		v.Error = "Лимит учёта жёстких ссылок. Размер некоторых файлов может быть учтён повторно"
	}
	if w.stopped {
		v.Partial = true
		v.Error = "Достигнут лимит времени или числа файлов. Учтена часть диска"
	}
	if w.visited == 0 && v.Skipped > 0 {
		v.Error = "Не удалось перечислить файлы диска"
	}
	return v
}

// Open each child relative to its already open directory. Never resolve a
// full child path through potentially replaced parent directories, traverse a
// reparse point or ask Windows to recall offline data.
func volumeOpen(parent windows.Handle, name string, dir bool) (windows.Handle, error) {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "\\/:") {
		return 0, errFixedVolume
	}
	n, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return 0, err
	}
	attrs := windows.OBJECT_ATTRIBUTES{RootDirectory: parent, ObjectName: n, Attributes: windows.OBJ_DONT_REPARSE}
	attrs.Length = uint32(unsafe.Sizeof(attrs))
	var io windows.IO_STATUS_BLOCK
	var h windows.Handle
	mode, access := uint32(windows.FILE_NON_DIRECTORY_FILE|windows.FILE_OPEN_NO_RECALL), uint32(windows.FILE_READ_ATTRIBUTES)
	if dir {
		mode, access = windows.FILE_DIRECTORY_FILE, windows.FILE_LIST_DIRECTORY
	}
	err = windows.NtCreateFile(&h, access|windows.SYNCHRONIZE, &attrs, &io, nil, 0, volumeShare,
		windows.FILE_OPEN, mode|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0)
	return h, err
}

func volumeCompressed(parent windows.Handle, name string, def uint64) uint64 {
	h, err := volumeOpen(parent, name, false)
	if err != nil {
		return def
	}
	defer windows.CloseHandle(h)
	var data [16]byte // FILE_COMPRESSION_INFO
	if windows.GetFileInformationByHandleEx(h, windows.FileCompressionInfo, &data[0], uint32(len(data))) != nil {
		return def
	}
	return binary.LittleEndian.Uint64(data[:8])
}

type volumeWalk struct {
	entryLimit uint64
	audit      *driveAudit
	pages      map[uint64]*[64]uint64
	seen       map[uint64]struct{}
	untracked  bool
	buffers    [maxVolumeDepth + 1][]byte
	deadline   time.Time
	visited    uint64
	progress   *atomic.Uint64
	publish    func(string, *VolumeItem)
	stopped    bool
}

// Prioritize common workspaces without privileging individual projects.
func volumePriority(r volumeRecord) int {
	n := strings.ToLower(r.name())
	switch {
	case n == "codex", n == "users":
		return 1
	}
	return 2
}

// FILE_ID_BOTH_DIR_INFO on Windows has a fixed 104-byte header followed by
// FileNameLength bytes of UTF-16. Read the fields explicitly to keep variable
// length records bounded even on truncated results.
type volumeRecord struct {
	tag      uint32
	changed  uint64
	size, id uint64
	attr     uint32
	raw      []byte
}

func readVolumeRecord(b []byte) (volumeRecord, []byte, bool) {
	if len(b) < 104 {
		return volumeRecord{}, nil, false
	}
	le := binary.LittleEndian
	next := int(le.Uint32(b))
	size := int(le.Uint32(b[60:]))
	if size < 2 || size > 510 || size%2 != 0 || 104+size > len(b) ||
		next != 0 && (next < 104+size || next > len(b)-104) {
		return volumeRecord{}, nil, false
	}
	r := volumeRecord{tag: le.Uint32(b[64:]), changed: max(le.Uint64(b[32:]), le.Uint64(b[24:]), le.Uint64(b[8:])), size: le.Uint64(b[48:]), id: le.Uint64(b[96:]), attr: le.Uint32(b[56:]), raw: b[104 : 104+size]}
	if next == 0 {
		return r, nil, true
	}
	return r, b[next:], true
}

func (r volumeRecord) name() string {
	var b [255]uint16
	n := len(r.raw) / 2
	for i := range n {
		b[i] = binary.LittleEndian.Uint16(r.raw[2*i:])
	}
	return string(utf16.Decode(b[:n]))
}

func (w *volumeWalk) walk(h windows.Handle, item *VolumeItem, depth int) {
	if depth > maxVolumeDepth {
		w.audit.problem(item.Path, "depth", nil)
		item.Skipped++
		return
	}
	if w.buffers[depth] == nil {
		w.buffers[depth] = make([]byte, 64<<10)
	}
	buf := w.buffers[depth]
	var pending []volumeRecord
	for !w.stopped {
		w.progress.Store(w.visited)
		if time.Now().After(w.deadline) {
			w.audit.problem(item.Path, "limit", nil)
			item.Skipped++
			w.stopped = true
			return
		}
		n, err := w.readDirectory(h, buf)
		if err != nil {
			if err != windows.ERROR_NO_MORE_FILES && err != windows.ERROR_FILE_NOT_FOUND {
				w.audit.problem(item.Path, "read", err)
				item.Skipped++
			}
			break
		}
		for rest := buf[:n]; len(rest) != 0 && !w.stopped; {
			r, next, ok := readVolumeRecord(rest)
			if !ok {
				w.audit.problem(item.Path, "record", nil)
				item.Skipped++
				return
			}
			rest = next
			if w.entryLimit > 0 && w.visited >= w.entryLimit {
				w.audit.problem(item.Path, "limit", nil)
				item.Skipped++
				w.stopped = true
				return
			}
			w.visited++
			if w.visited%1024 == 0 {
				if w.audit != nil {
					w.audit.pace(w.visited)
				} else {
					time.Sleep(3 * time.Millisecond)
				}
			}
			if depth == 0 && r.attr&windows.FILE_ATTRIBUTE_DIRECTORY != 0 && len(pending) < 1024 {
				r.raw = append([]byte(nil), r.raw...)
				pending = append(pending, r)
				continue
			}
			w.add(h, item, r, depth)
		}
	}
	if len(pending) == 0 {
		return
	}
	sort.SliceStable(pending, func(i, j int) bool { return volumePriority(pending[i]) < volumePriority(pending[j]) })
	for _, r := range pending {
		if w.stopped {
			break
		}
		w.add(h, item, r, depth)
	}
}

// Clustered file IDs fit in 512-byte bitmaps. Keep every high bit of the
// identifier, including the NTFS sequence number. Fall back to a bounded
// sparse set and keep walking even when the deduplication budget runs out.
func (w *volumeWalk) duplicate(id uint64) bool {
	if w.pages == nil {
		w.pages = make(map[uint64]*[64]uint64)
	}
	page := id >> 12
	bits := w.pages[page]
	if bits == nil && len(w.pages) < maxVolumePages {
		bits = new([64]uint64)
		w.pages[page] = bits
	}
	if bits != nil {
		word := id >> 6 & 63
		mask := uint64(1) << (id & 63)
		repeated := bits[word]&mask != 0
		bits[word] |= mask
		return repeated
	}
	if w.seen == nil {
		w.seen = map[uint64]struct{}{}
	}
	if _, exists := w.seen[id]; exists {
		return true
	}
	if len(w.seen) < maxVolumeIDs {
		w.seen[id] = struct{}{}
	} else {
		w.untracked = true
	}
	return false
}

// Keep directory traversal independent of how many names are displayed.
// File IDs are scoped to one volume. Hard links are charged to the first
// encountered name, including when links occur in different root folders.
func (w *volumeWalk) add(h windows.Handle, item *VolumeItem, r volumeRecord, depth int) {
	if r.attr&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_OFFLINE) != 0 {
		if w.audit != nil {
			w.audit.link(h, item.Path, r)
		}
		item.Skipped++
		return
	}
	dir := r.attr&windows.FILE_ATTRIBUTE_DIRECTORY != 0
	limit := 0
	if depth == 0 {
		limit = 128
	} else if depth < 3 {
		limit = 20
	}
	name := ""
	if dir || limit > 0 || r.attr&(windows.FILE_ATTRIBUTE_COMPRESSED|windows.FILE_ATTRIBUTE_SPARSE_FILE) != 0 {
		name = r.name()
		if name == "." || name == ".." {
			return
		}
	}
	child := VolumeItem{Dir: dir}
	if limit > 0 || dir && w.audit != nil {
		sep := "\\"
		if depth == 0 {
			sep = ""
		}
		child.Path = item.Path + sep + name
	}
	if dir {
		if depth == 0 && w.publish != nil {
			w.publish(child.Path, item)
		}
		sub, err := volumeOpen(h, name, true)
		if err != nil && w.audit != nil {
			if reduced, e := minimalDirectory(h, name); e == nil {
				w.audit.reduced[reduced] = true
				before := len(w.audit.rows)
				w.walk(reduced, &child, depth+1)
				delete(w.audit.reduced, reduced)
				windows.CloseHandle(reduced)
				if child.Skipped == 0 || len(w.audit.rows) > before && w.audit.rows[before].Path != child.Path {
					w.audit.add(coverageRow{Kind: "retry", Path: child.Path, Detail: "Прочитан список с минимальными правами"})
				}
			} else {
				w.audit.problem(child.Path, "open", e)
				child.Skipped++
			}
		} else if err != nil {
			child.Skipped++
		} else {
			w.walk(sub, &child, depth+1)
			windows.CloseHandle(sub)
		}
	} else {
		if w.audit != nil {
			w.audit.candidate(item.Path, r)
		}
		if r.id != 0 && w.duplicate(r.id) {
			item.Duplicates++
			return
		}
		child.Files = 1
		child.Bytes = r.size
		if r.attr&(windows.FILE_ATTRIBUTE_COMPRESSED|windows.FILE_ATTRIBUTE_SPARSE_FILE) != 0 {
			child.Bytes = volumeCompressed(h, name, child.Bytes)
		}
	}
	item.Bytes += child.Bytes
	item.Files += child.Files
	item.Skipped += child.Skipped
	item.Duplicates += child.Duplicates
	item.keep(child, limit)
}

func (item *VolumeItem) keep(c VolumeItem, limit int) {
	n := len(item.Children)
	if n >= limit {
		item.More++
		if limit == 0 || item.Children[n-1].Bytes >= c.Bytes {
			return
		}
	} else {
		item.Children = append(item.Children, VolumeItem{})
		n++
	}
	i := n - 1
	for i > 0 && item.Children[i-1].Bytes < c.Bytes {
		item.Children[i] = item.Children[i-1]
		i--
	}
	item.Children[i] = c
}
