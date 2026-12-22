package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func safeFolder(root, home string) bool {
	return diskLocalDir(root) && diskProjectAllowed(root, home)
}

type change struct {
	root, path string
	action     uint32
}
type fileWatch struct {
	stop windows.Handle
	done chan struct{}
}

func beginWatch(root string, out chan<- change, lost chan<- string) *fileWatch {
	name, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return nil
	}
	h, err := windows.CreateFile(name, windows.FILE_LIST_DIRECTORY, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return nil
	}
	stop, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		windows.CloseHandle(h)
		return nil
	}
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		windows.CloseHandle(stop)
		windows.CloseHandle(h)
		return nil
	}
	w := &fileWatch{stop, make(chan struct{})}
	go func() {
		defer close(w.done)
		defer windows.CloseHandle(h)
		defer windows.CloseHandle(event)
		buf := make([]byte, 32<<10)
		// ReadDirectoryChanges keeps both pointers after it returns. Keep them
		// stable until completion, including cancellation during shutdown.
		var ov windows.Overlapped
		var pins runtime.Pinner
		pins.Pin(&buf[0])
		pins.Pin(&ov)
		defer pins.Unpin()
		mask := uint32(windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_LAST_WRITE | windows.FILE_NOTIFY_CHANGE_SIZE)
		if strings.EqualFold(root, sharedRoot) || strings.EqualFold(filepath.Base(root), "Extensions") {
			mask |= windows.FILE_NOTIFY_CHANGE_DIR_NAME
		}
		for {
			ov = windows.Overlapped{HEvent: event}
			windows.ResetEvent(event)
			err := windows.ReadDirectoryChanges(h, &buf[0], uint32(len(buf)), true, mask, nil, &ov, 0)
			if err != nil && err != windows.ERROR_IO_PENDING {
				break
			}
			var n uint32
			state, err := windows.WaitForMultipleObjects([]windows.Handle{stop, event}, false, windows.INFINITE)
			if err != nil || state != windows.WAIT_OBJECT_0+1 {
				windows.CancelIoEx(h, &ov)
				windows.GetOverlappedResult(h, &ov, &n, true)
				return
			}
			if windows.GetOverlappedResult(h, &ov, &n, true) != nil {
				break
			}
			if n == 0 {
				select {
				case lost <- root:
				default:
				}
				continue
			}
			for at := uint32(0); at+12 <= n; {
				p := (*windows.FileNotifyInformation)(unsafe.Pointer(&buf[at]))
				if p.FileNameLength > n-at-12 {
					break
				}
				rel := windows.UTF16ToString(unsafe.Slice(&p.FileName, p.FileNameLength/2))
				key := "\\" + lower(rel)
				ignore := false
				for _, part := range []string{"\\.git\\", "\\node_modules\\", "\\.venv\\", "\\__pycache__\\", "\\target\\debug\\", "\\target\\release\\", "\\.env"} {
					if strings.Contains(key, part) {
						ignore = true
						break
					}
				}
				if !ignore {
					select {
					case out <- change{root, rel, p.Action}:
					default:
						select {
						case lost <- root:
						default:
						}
					}
				}
				if p.NextEntryOffset < 12 || p.NextEntryOffset >= n-at {
					break
				}
				at += p.NextEntryOffset
			}
		}
		select {
		case lost <- root:
		default:
		}
	}()
	return w
}
func (w *fileWatch) close() { windows.SetEvent(w.stop); <-w.done; windows.CloseHandle(w.stop) }
func (m *Monitor) watchLoop() {
	out := make(chan change, 2048)
	lost := make(chan string, 8)
	active := map[string]*fileWatch{}
	tick := time.NewTicker(6 * time.Second)
	defer tick.Stop()
	changes := map[string]map[string]uint32{}
	errors := map[string]bool{}
	for {
		select {
		case roots := <-m.watches:
			if len(roots) > 32 {
				m.auto.report("Охвачено 32 корня. Для остальных проектов доступны явные метки MCP")
				roots = roots[:32]
			}
			for r, w := range active {
				dead := false
				select {
				case <-w.done:
					dead = true
				default:
				}
				if dead || !includes(roots, r) {
					w.close()
					delete(active, r)
				}
			}
			m.mu.RLock()
			parents := watchParents(m.home, m.index.Roots...)
			m.mu.RUnlock()
			for _, r := range roots {
				if active[r] == nil && (safeFolder(r, m.home) || includes(parents, r) && diskLocalDir(r)) {
					if w := beginWatch(r, out, lost); w != nil {
						active[r] = w
					} else {
						errors[r] = true
					}
				}
			}
			m.mu.Lock()
			m.live.Status.Watch = len(active)
			m.mu.Unlock()
		case r := <-lost:
			errors[r] = true
			m.auto.report("Есть пропуски событий файлов. Проверьте последние метки")
		case c := <-out:
			if c.action == 1 || c.action == 5 {
				if filepath.IsLocal(c.path) {
					m.queueAuto(filepath.Join(c.root, c.path))
				}
			} else if c.action == 3 && filepath.IsLocal(c.path) {
				m.touchAuto(filepath.Join(c.root, c.path))
			}
			if changes[c.root] == nil {
				changes[c.root] = map[string]uint32{}
			}
			if len(changes[c.root]) < 500 {
				changes[c.root][c.path] = c.action
			} else if _, known := changes[c.root][c.path]; !known {
				errors[c.root] = true
			}
		case <-tick.C:
			m.mu.Lock()
			for r, files := range changes {
				shown := 0
				for path, action := range files {
					name := map[uint32]string{1: "Создан", 2: "Удалён", 3: "Изменён", 4: "Старое имя", 5: "Новое имя"}[action]
					m.event(Event{Kind: "file", Name: path, Group: projectTitle(r), Detail: name})
					shown++
					if shown >= 4 {
						break
					}
				}
				if len(files) > shown {
					count := fmt.Sprintf("Ещё %d изменений", len(files)-shown)
					if errors[r] {
						count = fmt.Sprintf("Ещё не менее %d изменений", len(files)-shown)
					}
					m.event(Event{Kind: "file", Name: count, Group: projectTitle(r), Detail: "Сводка за 6 с"})
				}
			}
			for r := range errors {
				m.event(Event{Kind: "system", Name: "Возможны пропуски в истории файлов", Group: projectTitle(r)})
			}
			m.mu.Unlock()
			errors = map[string]bool{}
			changes = map[string]map[string]uint32{}
		}
	}
}
