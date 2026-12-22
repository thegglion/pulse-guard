package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

type fileManager struct {
	mu      sync.Mutex
	token   string
	until   time.Time
	list    []selection
	checked []Candidate
}
type fileRow struct {
	Path, Kind, Blocked   string
	Bytes, Updated, Files int64
	Links                 uint32
	Dir                   bool
}
type selection struct {
	fileRow
	hash [32]byte
	id   recycleIdentity
}
type fileRequest struct {
	Path, Ticket string
	Paths        []string
	Offset       int
	Reviewed     bool
}

var badPath = errors.New("Путь недоступен или находится вне каталога Pulse")
var lockedPath = errors.New("Здесь есть защищённые, занятые или недоступные файлы. Откройте папку и выберите отдельные объекты")

func largestDirs(a []BigFile, t BigFile) []BigFile {
	if t.Bytes == 0 || len(a) >= 24 && a[len(a)-1].Bytes >= t.Bytes {
		return a
	}
	if len(a) < 24 {
		a = append(a, BigFile{})
	}
	n := len(a) - 1
	for n > 0 && a[n-1].Bytes < t.Bytes {
		a[n] = a[n-1]
		n--
	}
	a[n] = t
	return a
}
func linkCount(path string) uint32 {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0
	}
	h, err := windows.CreateFile(p, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(h)
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &info) != nil {
		return 0
	}
	return info.NumberOfLinks
}
func enclosingSpace(spaces []Space, path string) (Space, bool) {
	var best Space
	p := lower(path)
	for _, s := range spaces {
		if len(s.Path) > len(best.Path) && inside(p, lower(s.Path)) {
			best = s
		}
	}
	return best, best.Path != ""
}
func verifiedPath(spaces []Space, path string) (Space, os.FileInfo, error) {
	s, ok := enclosingSpace(spaces, path)
	if !ok || len(path) < 4 || catalogPath(path) != path || !filepath.IsLocal(base(path)) || strings.TrimRight(path, " .") != path {
		return s, nil, badPath
	}
	parent := filepath.Dir(path)
	// A top-level directory may itself be tracked. Validate that directory,
	// without making its parent (the entire volume) browsable.
	if len(parent) == 3 && strings.EqualFold(s.Path, path) {
		parent = path
	}
	if !diskLocalDir(parent) {
		return s, nil, badPath
	}
	fi, err := os.Lstat(path)
	if err != nil || diskReparse(fi) || (!fi.IsDir() && !fi.Mode().IsRegular()) {
		return s, nil, badPath
	}
	return s, fi, nil
}
func cachePath(s Space, path string) bool {
	if diskFolder(base(s.Path)) == "cache" {
		return true
	}
	for _, part := range strings.Split(strings.TrimPrefix(lower(filepath.Dir(path)), lower(s.Path)), "\\") {
		if diskFolder(part) == "cache" {
			return true
		}
	}
	return diskFolder(base(path)) == "cache"
}
func archiveCopy(path string) bool {
	p := lower(path)
	return strings.Contains(p, "\\releases\\before-") || strings.Contains(p, "\\backups\\") || strings.HasSuffix(p, ".bak")
}
func blocked(s Space, path, storage string) string {
	if profileWarning != "" {
		return profileWarning
	}
	p := lower(path)
	if inside(p, lower(storage)) || inside(lower(storage), p) {
		return "Файлы работающего Pulse"
	}
	for _, part := range strings.Split(p, "\\") {
		switch part {
		case "pulsemcpruntime", "restore-launchers.json", "_npx", "memory.jsonl", "memory.json", "npm-cache":
			return "Файлы подключения MCP или память сервера"
		}
		if part == ".git" || part == ".ssh" || part == "pulse-mcp" || part == "pulsecodex" || part == "pulsemcp" || part == "pulse-mcp-runtime" || strings.HasPrefix(part, ".env") || part == "auth.json" || part == "config.toml" || part == "credentials.json" || part == "pulse.exe" || part == "pulse-test.exe" || part == "pulse-next.exe" {
			return "Системные файлы проекта или настройки доступа"
		}
	}
	if s.Kind != "project" {
		if s.Kind == "external" {
			return "Внешние данные · только проверенные копии и кэш доступны в разделе «Разбор»"
		}
		codeCache := s.Kind == "codex" && lower(base(s.Path)) == "cache"
		desktopCache := s.Kind == "desktop" && cachePath(s, path)
		if !codeCache && !desktopCache {
			return "Служебные данные Codex или приложения"
		}
	}
	if strings.EqualFold(path, s.Path) && (s.Kind == "project" || diskFolder(base(s.Path)) != "cache") {
		return "Корень проекта. Выберите содержимое"
	}
	switch filepath.Ext(p) {
	case ".vhdx", ".vhd", ".vmdk", ".vdi", ".qcow2":
		return "Виртуальный диск. Управляйте им через WSL или гипервизор"
	case ".db", ".db3", ".sqlite", ".sqlite3", ".duckdb", ".mdb":
		if !archiveCopy(path) {
			return "Рабочая база данных. Используйте управление данными приложения"
		}
	case ".key", ".pem", ".pfx", ".kdbx":
		return "Ключ или хранилище доступа"
	}
	if strings.HasSuffix(p, "-wal") || strings.HasSuffix(p, "-shm") || strings.HasSuffix(p, "-journal") {
		return "Журнал рабочей базы данных"
	}
	return ""
}
func fileKind(s Space, p string, isDir bool) string {
	if cachePath(s, p) {
		return "cache"
	}
	if isDir {
		return diskFolder(base(p))
	}
	return diskFile(base(p))
}
func browseRows(spaces []Space, storage string, q fileRequest) (obj, error) {
	s, fi, err := verifiedPath(spaces, q.Path)
	if err != nil || !fi.IsDir() {
		return nil, badPath
	}
	entries, err := os.ReadDir(q.Path)
	if err != nil {
		return nil, badPath
	}
	var rows []fileRow
	for _, e := range entries {
		f, err := e.Info()
		if err != nil || diskReparse(f) || (!f.Mode().IsRegular() && !f.IsDir()) {
			continue
		}
		path := filepath.Join(q.Path, e.Name())
		row := fileRow{Path: path, Kind: fileKind(s, path, f.IsDir()), Dir: f.IsDir(), Bytes: f.Size(), Updated: f.ModTime().Unix(), Blocked: blocked(s, path, storage)}
		if f.IsDir() {
			row.Bytes = -1
			for _, child := range s.Folders {
				if strings.EqualFold(child.Path, path) {
					row.Bytes = child.Bytes
					break
				}
			}
			for _, root := range spaces {
				if strings.EqualFold(root.Path, path) {
					row.Bytes = root.Bytes
					row.Blocked = blocked(root, path, storage)
					break
				}
			}
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Dir != b.Dir {
			return a.Dir
		}
		if a.Bytes != b.Bytes {
			return a.Bytes > b.Bytes
		}
		return a.Path < b.Path
	})
	start := max(0, min(q.Offset, len(rows)))
	page := rows[start:min(len(rows), start+100)]
	for i, r := range page {
		if !r.Dir && r.Bytes > 32<<20 {
			page[i].Links = linkCount(r.Path)
		}
	}
	return obj{"Path": q.Path, "Root": s.Path, "Rows": page, "Total": len(rows), "Offset": start}, nil
}

// A preview is bound to the exact selected entries and their metadata. No
// client-provided path is accepted during the commit operation.
func selectionFor(ctx context.Context, spaces []Space, path, storage string) (selection, error) {
	var item selection
	if err := ctx.Err(); err != nil {
		return item, err
	}
	s, fi, err := verifiedPath(spaces, path)
	if err != nil {
		return item, err
	}
	if stop := blocked(s, path, storage); stop != "" {
		return item, errors.New(stop)
	}
	name, err := windows.UTF16FromString(path)
	if err != nil || len(name) > windows.MAX_PATH {
		return item, errors.New("Слишком длинный путь для корзины Windows")
	}
	p := lower(path)
	for _, other := range spaces {
		if root := lower(other.Path); root != p && inside(root, p) {
			return item, errors.New("Внутри находится другой учтённый проект")
		}
	}
	item.id, err = recycleIdentify(&name[0])
	if err != nil {
		return item, lockedPath
	}
	item.fileRow = fileRow{Path: path, Dir: fi.IsDir(), Kind: fileKind(s, path, fi.IsDir()), Updated: fi.ModTime().Unix()}
	if !item.Dir {
		item.Links = item.id.links
	}
	if err := item.measure(ctx, s, storage); err != nil {
		return item, err
	}
	return item, item.verifyIdentity(&name[0])
}

func (item *selection) measure(ctx context.Context, s Space, storage string) error {
	digest := sha256.New()
	deadline := time.Now().Add(25 * time.Second)
	seen := 0
	err := filepath.WalkDir(item.Path, func(p string, d fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		seen++
		if walkErr != nil || d == nil || seen > 100000 || time.Now().After(deadline) || blocked(s, p, storage) != "" {
			return lockedPath
		}
		info, e := d.Info()
		if e != nil || diskReparse(info) {
			return lockedPath
		}
		if !d.IsDir() && !info.Mode().IsRegular() {
			return lockedPath
		}
		if !d.IsDir() {
			item.Bytes += info.Size()
			item.Files++
		}
		fmt.Fprintf(digest, "%s\x00%d/%d/%d\n", p, info.Size(), info.ModTime().UnixNano(), info.Mode())
		return nil
	})
	if err != nil {
		return err
	}
	copy(item.hash[:], digest.Sum(nil))
	return ctx.Err()
}

func (item *selection) verifyIdentity(name *uint16) error {
	// A reparse point, short alias or busy file must not bypass the preview.
	h, err := windows.CreateFile(name, windows.DELETE|windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return lockedPath
	}
	defer windows.CloseHandle(h)
	id, err := recycleHandleIdentity(h)
	if err != nil || id != item.id {
		return lockedPath
	}
	var real [1024]uint16
	n, err := windows.GetFinalPathNameByHandle(h, &real[0], uint32(len(real)), 0)
	if err != nil || n >= uint32(len(real)) || !strings.EqualFold(strings.TrimPrefix(windows.UTF16ToString(real[:n]), "\\\\?\\"), item.Path) {
		return badPath
	}
	return nil
}
func (fm *fileManager) preview(ctx context.Context, spaces []Space, storage string, paths []string) (obj, error) {
	fm.token = ""
	fm.list = nil
	if len(paths) < 1 || len(paths) > 50 {
		return nil, errors.New("За один раз можно выбрать от 1 до 50 объектов")
	}
	var bytes, files int64
	for _, path := range paths {
		for _, prior := range fm.list {
			if inside(lower(path), lower(prior.Path)) || inside(lower(prior.Path), lower(path)) {
				return nil, errors.New("Выберите либо папку, либо её содержимое")
			}
		}
		item, err := selectionFor(ctx, spaces, path, storage)
		if err != nil {
			return nil, fmt.Errorf("%s · %w", base(path), err)
		}
		fm.list = append(fm.list, item)
		bytes += item.Bytes
		files += item.Files
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return nil, err
	}
	fm.token = hex.EncodeToString(b[:])
	fm.until = time.Now().Add(2 * time.Minute)
	return obj{"Items": fm.list, "Ticket": fm.token, "Bytes": bytes, "Files": files}, nil
}
func (fm *fileManager) commit(ctx context.Context, spaces []Space, storage, ticket string, send func(context.Context, []selection) error) error {
	if fm.token == "" || fm.token != ticket || time.Now().After(fm.until) {
		return errors.New("Подтверждение устарело. Повторите выбор")
	}
	fm.token = ""
	ctx, cancel := context.WithDeadline(ctx, fm.until)
	defer cancel()
	for _, prev := range fm.list {
		item, err := selectionFor(ctx, spaces, prev.Path, storage)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || item.hash != prev.hash || item.id != prev.id {
			return errors.New("Состав или состояние файлов изменились. Проверьте выбор заново")
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := send(ctx, fm.list); err != nil {
		return fmt.Errorf("Windows не подтвердила перенос всех объектов. Проверьте корзину и обновите список. %w", err)
	}
	return nil
}
func openInExplorer(path string) error {
	folder, err := windows.GetWindowsDirectory()
	if err != nil {
		return err
	}
	target := "shell:RecycleBinFolder"
	if path != "" {
		target = "/select,\"" + path + "\""
	}
	return windows.ShellExecute(0, nil, windows.StringToUTF16Ptr(filepath.Join(folder, "explorer.exe")), windows.StringToUTF16Ptr(target), nil, windows.SW_SHOWNORMAL)
}
func (m *Monitor) fileAction(w http.ResponseWriter, r *http.Request) {
	var in fileRequest
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&in) != nil {
		http.Error(w, "Некорректный запрос", 400)
		return
	}
	m.mu.RLock()
	spaces := m.index.Spaces
	m.mu.RUnlock()
	var out any = true
	var err error
	switch r.URL.Path {
	case "/api/reveal":
		if _, _, err = verifiedPath(spaces, in.Path); err == nil {
			err = openInExplorer(in.Path)
		}
	case "/api/bin":
		err = openInExplorer("")
	case "/api/browse":
		out, err = browseRows(spaces, m.dir, in)
	case "/api/preview", "/api/recycle":
		if !m.files.mu.TryLock() {
			http.Error(w, "Дождитесь завершения операции", 409)
			return
		}
		defer m.files.mu.Unlock()
		// Cap the entire batch below the HTTP write timeout, even when several
		// individually valid directory walks each take tens of seconds.
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()
		if r.URL.Path == "/api/preview" {
			m.files.token = ""
			m.files.checked = nil
			if in.Reviewed {
				m.files.checked, err = m.reviewPaths(in.Paths)
			}
			if err == nil {
				scoped, release, e := m.checkedSpaces(ctx, spaces, in.Paths, m.files.checked)
				defer release()
				err = e
				if err == nil {
					out, err = m.files.preview(ctx, scoped, m.dir, in.Paths)
				}
				if err == nil {
					err = bindChecked(m.files.list, m.files.checked)
				}
				if err != nil {
					m.files.token = ""
				}
				if err == nil && in.Reviewed {
					var estimate int64
					for _, c := range m.files.checked {
						estimate += c.Allocated
					}
					out.(obj)["Estimated"] = estimate
					out.(obj)["Verified"] = m.files.checked
				}
			}
		} else {
			if in.Ticket == "" || in.Ticket != m.files.token || time.Now().After(m.files.until) {
				http.Error(w, "Подтверждение устарело. Повторите выбор", 400)
				return
			}
			paths := make([]string, 0, len(m.files.list))
			for _, item := range m.files.list {
				paths = append(paths, item.Path)
			}
			scoped, release, e := m.checkedSpaces(ctx, spaces, paths, m.files.checked)
			defer release()
			err = e
			if err == nil {
				err = bindChecked(m.files.list, m.files.checked)
			}
			if err == nil {
				err = m.files.commit(ctx, scoped, m.dir, in.Ticket, recycleSelections)
			} else {
				m.files.token = ""
			}
			if err == nil {
				m.mu.Lock()
				for _, v := range m.files.list {
					m.event(Event{Kind: "recycle", Name: base(v.Path), Detail: "Перемещено в корзину", Bytes: uint64(v.Bytes)})
				}
				m.mu.Unlock()
			}
			m.review.mu.Lock()
			m.review.generation++
			m.review.items = nil
			m.review.at = 0
			m.review.mu.Unlock()
			m.signal()
		}
	}
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			http.Error(w, "Операция прервана. Проверьте корзину и повторите выбор меньшей группы файлов", http.StatusRequestTimeout)
			return
		}
		http.Error(w, err.Error(), 400)
		return
	}
	json.NewEncoder(w).Encode(out)
}
