package main

import (
	"encoding/binary"
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"
)

// Second attempt when an ACL allows listing but denies SYNCHRONIZE.
// The handle is asynchronous. Keep the Go memory pinned through completion.
func minimalDirectory(parent windows.Handle, name string) (windows.Handle, error) {
	if !leafName(name) {
		return 0, errFixedVolume
	}
	n, e := windows.NewNTUnicodeString(name)
	if e != nil {
		return 0, e
	}
	a := windows.OBJECT_ATTRIBUTES{RootDirectory: parent, ObjectName: n, Attributes: windows.OBJ_DONT_REPARSE}
	a.Length = uint32(unsafe.Sizeof(a))
	var io windows.IO_STATUS_BLOCK
	var h windows.Handle
	e = windows.NtCreateFile(&h, windows.FILE_LIST_DIRECTORY, &a, &io, nil, 0, volumeShare, windows.FILE_OPEN, windows.FILE_DIRECTORY_FILE, 0, 0)
	return h, e
}

var queryDirectory = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtQueryDirectoryFile")

func (w *volumeWalk) readDirectory(h windows.Handle, b []byte) (int, error) {
	if w.audit == nil || !w.audit.reduced[h] {
		return len(b), windows.GetFileInformationByHandleEx(h, windows.FileIdBothDirectoryInfo, &b[0], uint32(len(b)))
	}
	event, e := windows.CreateEvent(nil, 1, 0, nil)
	if e != nil {
		return 0, e
	}
	defer windows.CloseHandle(event)
	io := new(windows.IO_STATUS_BLOCK)
	var pin runtime.Pinner
	pin.Pin(io)
	pin.Pin(&b[0])
	defer pin.Unpin()
	ret, _, _ := queryDirectory.Call(uintptr(h), uintptr(event), 0, 0, uintptr(unsafe.Pointer(io)), uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 37, 0, 0, 0) // FileIdBothDirectoryInformation
	status := uint32(ret)
	if status == 0x103 {
		if _, e := windows.WaitForSingleObject(event, windows.INFINITE); e != nil {
			return 0, e
		}
		status = uint32(io.Status)
	}
	if status == 0x80000006 {
		return 0, windows.ERROR_NO_MORE_FILES
	}
	if status != 0 {
		return 0, windows.NTStatus(status)
	}
	if io.Information == 0 || io.Information > uintptr(len(b)) {
		return 0, windows.ERROR_INVALID_DATA
	}
	return int(io.Information), nil
}
func leafName(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, "\\/:\x00")
}
func (a *driveAudit) problem(path, kind string, err error) {
	if a == nil {
		return
	}
	labels := map[string]string{"open": "Не удалось открыть каталог", "read": "Чтение каталога прервано", "record": "Неполная запись Windows", "depth": "Достигнут предел вложенности", "limit": "Достигнут предел обхода"}
	row := coverageRow{Path: path, Kind: "other", Detail: labels[kind]}
	if err != nil {
		if err == windows.NTStatus(0xc000050b) {
			row.Detail = "Windows перенаправила путь. Переход не выполнялся"
		}
		if err == windows.STATUS_ACCESS_DENIED || err == windows.ERROR_ACCESS_DENIED {
			row.Kind = "denied"
			row.Detail = "Windows запретила перечисление файлов"
		}
		if n, ok := err.(windows.NTStatus); ok {
			row.Detail += fmt.Sprintf(" · NT %08X", uint32(n))
		} else {
			row.Detail += " · " + err.Error()
		}
	}
	a.add(row)
}

// Resolve only unambiguous drive paths. UNC/device namespaces, reparse
// chains, ADS and unknown mount points must never trigger I/O via a link.
func directTarget(from, to string, relative bool) string {
	if relative {
		if strings.HasPrefix(to, "\\") || strings.HasPrefix(to, "/") || strings.Contains(to, ":") || to == "" {
			return ""
		}
		to = filepath.Join(filepath.Dir(from), to)
	} else {
		to = strings.TrimPrefix(to, "\\??\\")
	}
	if len(to) < 3 || !filepath.IsAbs(to) || strings.ContainsAny(to, "/\x00") {
		return ""
	}
	if _, e := volumeRoot(to[:3]); e != nil {
		return ""
	}
	if len(to) > 3 {
		for _, part := range strings.Split(strings.TrimSuffix(to[3:], "\\"), "\\") {
			if !leafName(part) || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
				return ""
			}
		}
	}
	return filepath.Clean(to)
}

// Resolve by volume GUID and handle relative names, not through the DOS
// device namespace. Reject a reparse anywhere in the path. Do not recall
// offline files. Never permit a network mount or read a directory as data.
func directOpen(d fixedVolume, path string, read bool) (windows.Handle, error) {
	if len(path) < 3 || !strings.EqualFold(path[:3], d.path) || directTarget("", path, false) != path {
		return 0, errFixedVolume
	}
	root, err := windows.CreateFile(windows.StringToUTF16Ptr(d.mount), windows.FILE_TRAVERSE, volumeShare, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return 0, err
	}
	if len(path) == 3 && !read {
		return root, nil
	}
	defer windows.CloseHandle(root)
	n, err := windows.NewNTUnicodeString(path[3:])
	if err != nil {
		return 0, err
	}
	a := windows.OBJECT_ATTRIBUTES{RootDirectory: root, ObjectName: n, Attributes: windows.OBJ_DONT_REPARSE | windows.OBJ_CASE_INSENSITIVE}
	a.Length = uint32(unsafe.Sizeof(a))
	var io windows.IO_STATUS_BLOCK
	var h windows.Handle
	mode, access := uint32(windows.FILE_SYNCHRONOUS_IO_NONALERT|windows.FILE_OPEN_NO_RECALL), uint32(windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE)
	if read {
		mode |= windows.FILE_NON_DIRECTORY_FILE
		access |= windows.FILE_READ_DATA
	}
	err = windows.NtCreateFile(&h, access, &a, &io, nil, 0, volumeShare, windows.FILE_OPEN, mode, 0, 0)
	if err != nil {
		return 0, err
	}
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &info) != nil || info.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_OFFLINE|0x40000|0x400000) != 0 {
		windows.CloseHandle(h)
		return 0, os.ErrPermission
	}
	return h, nil
}
func decodeRedirect(raw []byte) (string, bool) {
	if len(raw) < 16 {
		return "", false
	}
	le := binary.LittleEndian
	tag := le.Uint32(raw)
	end := 8 + int(le.Uint16(raw[4:]))
	base := 16
	relative := false
	switch tag {
	case 0xa0000003:
	case 0xa000000c:
		base = 20
		if len(raw) < 20 {
			return "", false
		}
		relative = le.Uint32(raw[16:])&1 != 0
	default:
		return "", false
	}
	offset := base + int(le.Uint16(raw[8:]))
	length := int(le.Uint16(raw[10:]))
	if offset%2 != 0 || length < 2 || length%2 != 0 || end > len(raw) || offset+length > end {
		return "", false
	}
	u := make([]uint16, length/2)
	for i := range u {
		u[i] = le.Uint16(raw[offset+2*i:])
		if u[i] == 0 {
			return "", false
		}
	}
	return string(utf16.Decode(u)), relative
}

func linkMetadata(parent windows.Handle, r volumeRecord) (uint32, string, bool) {
	name := r.name()
	if !leafName(name) {
		return 0, "", false
	}
	n, e := windows.NewNTUnicodeString(name)
	if e != nil {
		return 0, "", false
	}
	a := windows.OBJECT_ATTRIBUTES{RootDirectory: parent, ObjectName: n}
	a.Length = uint32(unsafe.Sizeof(a))
	var h windows.Handle
	var io windows.IO_STATUS_BLOCK
	e = windows.NtCreateFile(&h, windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE, &a, &io, nil, 0, volumeShare, windows.FILE_OPEN, windows.FILE_OPEN_REPARSE_POINT|windows.FILE_OPEN_NO_RECALL|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0)
	if e != nil {
		return r.tag, "", false
	}
	defer windows.CloseHandle(h)
	var raw [16384]byte
	var count uint32
	e = windows.DeviceIoControl(h, windows.FSCTL_GET_REPARSE_POINT, nil, 0, &raw[0], uint32(len(raw)), &count, nil)
	if e != nil || count < 8 || count > uint32(len(raw)) {
		return r.tag, "", false
	}
	dest, rel := decodeRedirect(raw[:count])
	return binary.LittleEndian.Uint32(raw[:]), dest, rel
}

func (a *driveAudit) link(h windows.Handle, dir string, r volumeRecord) {
	path := filepath.Join(dir, r.name())
	row := coverageRow{Path: path, Kind: "special"}
	if r.attr&windows.FILE_ATTRIBUTE_OFFLINE != 0 {
		row.Detail = "Файл вне устройства. Загрузка не запрашивалась"
		a.add(row)
		return
	}
	if !a.room(len(path)) {
		a.omit()
		return
	}
	tag, dest, rel := linkMetadata(h, r)
	row.Target = dest
	switch {
	case tag == 0xa0000003 || tag == 0xa000000c:
		row.Kind = "unknown"
		row.Detail = "Цель не подтверждена. Переход по ссылке запрещён"
		target := directTarget(path, dest, rel)
		if target != "" {
			row.Target = target
			d, ok := a.mounts[strings.ToUpper(target[:3])]
			if ok {
				valid, seen := a.targets[target]
				if !seen && len(a.targets) < 8192 {
					sub, e := directOpen(d, target, false)
					if e == nil {
						windows.CloseHandle(sub)
						valid = true
					}
					a.targets[target] = valid
				}
				if valid {
					row.Kind = "direct"
					row.Detail = "Цель доступна напрямую. Повторный обход не выполнялся"
				}
			}
		}
		if dest != "" {
			a.linkChange(&row, fmt.Sprintf("%08x:%t:%s", tag, rel, dest))
		}
	case tag == 0x8000001b:
		row.Detail = "Псевдоним запуска Windows"
	case tag == 0x80000023:
		row.Detail = "Локальный сокет приложения"
	case tag&0xffff0fff == 0x9000001a:
		row.Detail = "Облачный объект. Загрузка не запрашивалась"
	default:
		row.Kind = "unknown"
		row.Detail = fmt.Sprintf("Неизвестный или недоступный объект · %08X", tag)
	}
	a.add(row)
}

func (a *driveAudit) pace(visited uint64) {
	if visited%16384 == 0 || visited == 1024 {
		a.slow = inputIdle() < awayAfter || !onAC() || a.busy()
	}
	if a.slow {
		time.Sleep(14 * time.Millisecond)
	} else {
		time.Sleep(4 * time.Millisecond)
	}
}
