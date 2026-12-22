package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Labels are advisory except for keep, which is an explicit path lock.
// A label cannot override the system or authorize a recycle operation.
type Mark struct {
	Path, Level, Reason, Restore, Source, Project string
	At                                            int64
}
type MarkRequest struct {
	Path, Level, Reason, Restore string
	Expected                     *uint64
}
type importanceStore struct {
	mu            sync.RWMutex
	file, problem string
	marks         []Mark
	rev           uint64
}

func (st *importanceStore) load(dir string) {
	st.file = filepath.Join(dir, "importance.json")
	data, err := os.ReadFile(st.file)
	if os.IsNotExist(err) {
		return
	}
	var v []Mark
	if err != nil || len(data) > 8<<20 || json.Unmarshal(data, &v) != nil || len(v) > 2000 || v == nil {
		st.problem = "Не удалось прочитать importance.json. Перенос в корзину приостановлен"
		return
	}
	seen := map[string]bool{}
	for _, m := range v {
		if m.Path == "" || catalogPath(m.Path) != m.Path || seen[lower(m.Path)] || !validLevel(m.Level) || !validMarkSource(m) {
			st.problem = "Повреждён список меток. Перенос в корзину приостановлен"
			return
		}
		seen[lower(m.Path)] = true
	}
	st.marks = v
}
func (st *importanceStore) snapshot() ([]Mark, string, uint64) {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.marks, st.problem, st.rev
}
func validLevel(s string) bool {
	return s == "keep" || s == "review" || s == "rebuildable" || s == "temporary"
}
func validNote(s string, max int) bool {
	return len([]rune(s)) <= max && strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) }) < 0
}
func markBlocks(marks []Mark, path string, review bool) bool {
	p := lower(path)
	for _, m := range marks {
		if m.Level != "keep" && (!review || m.Level == "temporary") {
			continue
		}
		key := lower(m.Path)
		if inside(p, key) || inside(key, p) {
			return true
		}
	}
	return false
}
func markable(s Space, path, storage string) bool {
	if s.Kind != "project" && s.Kind != "external" {
		return false
	}
	if inside(lower(path), lower(storage)) || inside(lower(storage), lower(path)) {
		return false
	}
	for _, part := range strings.Split(lower(path), "\\") {
		if part == ".git" || part == ".ssh" || part == "auth.json" || strings.HasPrefix(part, ".env") || part == "credentials.json" || part == "config.toml" || part == "pulsemcpruntime" || part == "pulsecodex" {
			return false
		}
	}
	return true
}
func canonicalMark(path string) bool {
	n, e := windows.UTF16PtrFromString(path)
	if e != nil {
		return false
	}
	h, e := windows.CreateFile(n, windows.FILE_READ_ATTRIBUTES, volumeShare, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if e != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var b [32768]uint16
	size, e := windows.GetFinalPathNameByHandle(h, &b[0], uint32(len(b)), 0)
	return e == nil && size < uint32(len(b)) && strings.EqualFold(strings.TrimPrefix(windows.UTF16ToString(b[:size]), "\\\\?\\"), path)
}
func (m *Monitor) setMark(req MarkRequest, viaMCP bool) (obj, error) {
	source := "Pulse"
	if viaMCP {
		source = "MCP"
	}
	return m.storeMark(req, source)
}
func (m *Monitor) setShareMark(req MarkRequest) error {
	if !inShare(req.Path) {
		return badPath
	}
	_, err := m.storeMark(req, "Обмен")
	return err
}
func (m *Monitor) storeMark(req MarkRequest, source string) (obj, error) {
	viaMCP := source != "Pulse"
	// Hold the same lock as preview / commit so that a new protection cannot
	// race a recycle operation. Background suggestions invalidate only
	// affected previews, while explicit edits invalidate all open ones.
	if !m.files.mu.TryLock() {
		return nil, errors.New("Дождитесь завершения операции с файлами")
	}
	defer m.files.mu.Unlock()
	p := catalogPath(req.Path)
	if len(p) < 4 || filepath.FromSlash(req.Path) != p || len(p) > 1000 || len(filepath.VolumeName(p)) != 2 {
		return nil, badPath
	}
	remove := !viaMCP && req.Level == "remove"
	req.Reason = strings.TrimSpace(req.Reason)
	req.Restore = strings.TrimSpace(req.Restore)
	var next Mark
	if !remove {
		if !validLevel(req.Level) || req.Reason == "" || !validNote(req.Reason, 200) || !validNote(req.Restore, 250) || req.Level == "rebuildable" && req.Restore == "" {
			return nil, errors.New("Укажите важность, причину и способ восстановления для пересоздаваемых данных")
		}
		spaces, warmingUp := m.markSpaces(p)
		s, _, err := verifiedPath(spaces, p)
		if err != nil && warmingUp {
			return nil, errors.New("Метка не записана. Дождитесь появления проекта в учёте Pulse")
		}
		if err != nil || !markable(s, p, m.dir) || !canonicalMark(p) {
			return nil, errors.New("Нужен существующий файл или каталог учтённого проекта без ссылок. При необходимости обновите учёт")
		}
		next = Mark{Path: p, Level: req.Level, Reason: req.Reason, Restore: req.Restore, Project: s.Name, At: time.Now().Unix(), Source: "Pulse"}
		if s.Owner != "" {
			next.Project = base(s.Owner)
		}
		next.Source = source
		if source == "Обмен" && (!inShare(p) || !strings.EqualFold(s.Path, sharedRoot) || p == sharedRoot) {
			return nil, badPath
		}
	}
	st := &m.marks
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.problem != "" {
		return nil, errors.New(st.problem)
	}
	if req.Expected != nil && *req.Expected != st.rev {
		return nil, errors.New("Метки изменились. Откройте карточку заново")
	}
	list := make([]Mark, 0, len(st.marks)+1)
	for _, old := range st.marks {
		if !strings.EqualFold(old.Path, p) {
			// A producer's explicit label subsumes tentative file notes.
			// Never remove explicit labels on nested paths.
			if !remove && old.Source == "Авто" && inside(lower(old.Path), lower(p)) {
				continue
			}
			if source == "Авто" && inside(lower(p), lower(old.Path)) {
				return nil, nil
			}
			list = append(list, old)
			continue
		}
		if viaMCP && old.Source == source && old.Level == req.Level && old.Reason == req.Reason && old.Restore == req.Restore {
			return obj{"ok": true, "level": req.Level, "sampleUnix": time.Now().Unix(), "marked": true, "filesRemoved": 0}, nil
		}
		if source == "Авто" || source == "Обмен" && old.Source == "MCP" || viaMCP && old.Source != "Авто" && (old.Source == "Pulse" || old.Level == "keep" && next.Level != "keep" || old.Level == "review" && next.Level != "keep" && next.Level != "review" || old.Level == "rebuildable" && next.Level == "temporary") {
			return nil, errors.New("Метка защищена. Измените важность в Pulse")
		}
	}
	if !remove {
		if source == "Обмен" && markCount(list, source) >= 300 {
			return nil, errors.New("Лимит меток общей папки")
		}
		if source == "Авто" && (markCount(list, source) >= 500 || len(list) >= 1600) {
			return nil, errors.New("Лимит автоматических меток")
		}
		list = append(list, next)
	}
	if len(list) > 2000 {
		return nil, fmt.Errorf("Достигнут лимит в 2000 меток")
	}
	if b, e := json.Marshal(list); e != nil || len(b) > 8<<20 {
		return nil, errors.New("Превышен размер списка меток")
	}
	if err := atomicFile(st.file, list); err != nil {
		return nil, errors.New("Не удалось сохранить важность")
	}
	st.marks = list
	st.rev++
	if source != "Авто" {
		m.files.token = ""
	}
	for _, selected := range m.files.checked {
		if markBlocks([]Mark{next}, selected.Path, true) {
			m.files.token = ""
			break
		}
	}
	return obj{"ok": true, "level": req.Level, "sampleUnix": time.Now().Unix(), "marked": !remove, "filesRemoved": 0}, nil
}
