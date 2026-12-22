package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// IFileOperation, IShellItem and IFileOperationProgressSink follow the
// shobjidl_core.h vtables. All methods below run in the calling STA.
const (
	recycleOnDelete     = 0x00080000               // FOFX_RECYCLEONDELETE
	recycleUndo         = 0x20000000               // FOFX_ADDUNDORECORD
	recycleEarlyFailure = 0x00100000               // FOFX_EARLYFAILURE
	recycleNoConnected  = 0x2000                   // FOF_NO_CONNECTED_ELEMENTS
	recycleQuiet        = 0x0004 | 0x0010 | 0x0400 // FOF_SILENT | FOF_NOCONFIRMATION | FOF_NOERRORUI
	recycleTransfer     = 0x80                     // TSF_DELETE_RECYCLE_IF_POSSIBLE
	recycleAbort        = 0x80004004               // E_ABORT
	recycleNoInterface  = 0x80004002
	recycleBadPointer   = 0x80004003
)

var (
	recycleCreate      = windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")
	recycleParse       = windows.NewLazySystemDLL("shell32.dll").NewProc("SHCreateItemFromParsingName")
	recycleClass       = recycleGUID("{3ad05575-8857-4850-9277-11b85bdb8e09}")
	recycleOperationID = recycleGUID("{947aab5f-0a5c-4c13-b4d6-4bf7836fc9f8}")
	recycleShellItemID = recycleGUID("{43826d1e-e718-42ee-bc55-a1e261c37bfe}")
	recycleSinkID      = recycleGUID("{04b0f1a7-9490-44bc-96e1-4296a31252e2}")
	recycleUnknownID   = recycleGUID("{00000000-0000-0000-c000-000000000046}")
)

func recycleGUID(s string) windows.GUID {
	id, err := windows.GUIDFromString(s)
	if err != nil {
		panic(err)
	}
	return id
}

type recycleObject struct{ vt *[23]uintptr }

func (o *recycleObject) release() {
	syscall.SyscallN(o.vt[2], uintptr(unsafe.Pointer(o)))
}
func (item *recycleObject) path() string {
	const fileSystemPath = 0x80058000 // SIGDN_FILESYSPATH
	var s *uint16
	hr, _, _ := syscall.SyscallN(item.vt[5], uintptr(unsafe.Pointer(item)), fileSystemPath, uintptr(unsafe.Pointer(&s)))
	if s == nil {
		return ""
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(s))
	if int32(hr) < 0 {
		return ""
	}
	return windows.UTF16PtrToString(s)
}

// Each selected item gets its own progress sink. The path and identity are
// captured before any mutation, then checked against the actual Shell item.
type recycleSink struct {
	vt                         *[19]uintptr
	refs                       atomic.Uint32
	started, confirmed, denied atomic.Bool
	failure                    atomic.Uint32
	path                       [windows.MAX_PATH]uint16
	id                         recycleIdentity
	deadline                   int64
}
type recycleIdentity struct {
	volume, high, low, sizeHigh, sizeLow, links uint32
	modified                                    windows.Filetime
}

func recycleIdentify(path *uint16) (recycleIdentity, error) {
	// OPEN_REPARSE_POINT covers only the leaf. Recheck each parent from the
	// drive downward because an intervening directory may have been replaced.
	name := windows.UTF16PtrToString(path)
	for i := 3; i < len(name); i++ {
		if name[i] != '\\' {
			continue
		}
		component, err := windows.UTF16PtrFromString(name[:i])
		if err != nil {
			return recycleIdentity{}, err
		}
		attributes, err := windows.GetFileAttributes(component)
		if err != nil || attributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DIRECTORY) != windows.FILE_ATTRIBUTE_DIRECTORY {
			return recycleIdentity{}, errors.New("Родительская папка недоступна или является ссылкой")
		}
	}
	h, err := windows.CreateFile(path, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return recycleIdentity{}, err
	}
	defer windows.CloseHandle(h)
	return recycleHandleIdentity(h)
}

func recycleHandleIdentity(h windows.Handle) (recycleIdentity, error) {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return recycleIdentity{}, err
	}
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_SYSTEM) != 0 || info.FileIndexHigh|info.FileIndexLow == 0 {
		return recycleIdentity{}, errors.New("Системные объекты и ссылки защищены")
	}
	return recycleIdentity{info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow, info.FileSizeHigh, info.FileSizeLow, info.NumberOfLinks, info.LastWriteTime}, nil
}

func (s *recycleSink) query(iid *windows.GUID, out **recycleSink) uintptr {
	if out == nil || iid == nil {
		return recycleBadPointer
	}
	*out = nil
	if *iid != recycleUnknownID && *iid != recycleSinkID {
		return recycleNoInterface
	}
	s.refs.Add(1)
	*out = s
	return 0
}

func (s *recycleSink) pre(flags uintptr, item *recycleObject) uintptr {
	// The Shell can propose permanent removal for a full or disabled bin.
	// E_ABORT here cancels this transfer as well as the remaining queue.
	if flags&recycleTransfer != 0 && item != nil && !s.denied.Load() && strings.EqualFold(item.path(), windows.UTF16ToString(s.path[:])) {
		id, err := recycleIdentify(&s.path[0])
		if err == nil && id == s.id && (s.deadline == 0 || time.Now().UnixNano() < s.deadline) && !s.denied.Load() && s.started.CompareAndSwap(false, true) {
			return 0
		}
	}
	s.denied.Store(true)
	return recycleAbort
}
func (s *recycleSink) post(_ uintptr, _ *recycleObject, hr uintptr, binItem *recycleObject) uintptr {
	// Successful Shell operations may return nonzero success HRESULTs.
	// PostDeleteItem supplies a new IShellItem only for a recycled item.
	if int32(hr) < 0 || binItem == nil || !s.started.Load() || s.denied.Load() {
		s.failure.Store(uint32(hr))
		return recycleAbort
	}
	s.confirmed.Store(true)
	return 0
}

// Construct callback trampolines once. No process-global selection is shared
// by concurrent operations. Other mutation methods fail closed.
var recycleTable = [19]uintptr{
	windows.NewCallback((*recycleSink).query),
	windows.NewCallback(func(s *recycleSink) uintptr { return uintptr(s.refs.Add(1)) }),
	windows.NewCallback(func(s *recycleSink) uintptr { return uintptr(s.refs.Add(^uint32(0))) }),
	windows.NewCallback(func(uintptr) uintptr { return 0 }),                                       // StartOperations
	windows.NewCallback(func(uintptr, uintptr) uintptr { return 0 }),                              // FinishOperations
	windows.NewCallback(func(uintptr, uintptr, uintptr, uintptr) uintptr { return recycleAbort }), // PreRenameItem
	windows.NewCallback(func(uintptr, uintptr, uintptr, uintptr, uintptr, uintptr) uintptr { return recycleAbort }),
	windows.NewCallback(func(uintptr, uintptr, uintptr, uintptr, uintptr) uintptr { return recycleAbort }), // PreMoveItem
	windows.NewCallback(func(uintptr, uintptr, uintptr, uintptr, uintptr, uintptr, uintptr) uintptr { return recycleAbort }),
	windows.NewCallback(func(uintptr, uintptr, uintptr, uintptr, uintptr) uintptr { return recycleAbort }), // PreCopyItem
	windows.NewCallback(func(uintptr, uintptr, uintptr, uintptr, uintptr, uintptr, uintptr) uintptr { return recycleAbort }),
	windows.NewCallback((*recycleSink).pre),
	windows.NewCallback((*recycleSink).post),
	windows.NewCallback(func(uintptr, uintptr, uintptr, uintptr) uintptr { return recycleAbort }), // PreNewItem
	windows.NewCallback(func(uintptr, uintptr, uintptr, uintptr, uintptr, uintptr, uintptr, uintptr) uintptr {
		return recycleAbort
	}),
	windows.NewCallback(func(uintptr, uintptr, uintptr) uintptr { return 0 }), // UpdateProgress
	windows.NewCallback(func(uintptr) uintptr { return 0 }),                   // ResetTimer
	windows.NewCallback(func(uintptr) uintptr { return 0 }),                   // PauseTimer
	windows.NewCallback(func(uintptr) uintptr { return 0 }),                   // ResumeTimer
}

func prepareRecycle(path string) (*recycleSink, error) {
	invalid := errors.New("Для корзины нужен прямой путь к объекту на локальном диске")
	if len(path) <= 3 || !filepath.IsAbs(path) || len(filepath.VolumeName(path)) != 2 || filepath.Clean(path) != path || strings.ContainsAny(path[3:], ":*?") || !filepath.IsLocal(path[3:]) {
		return nil, invalid
	}
	for _, part := range strings.Split(path[3:], "\\") {
		if strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") || strings.EqualFold(part, "$Recycle.Bin") {
			return nil, invalid
		}
	}
	chars, err := windows.UTF16FromString(path)
	if err != nil || len(chars) > windows.MAX_PATH {
		return nil, invalid
	}
	volume := [4]uint16{chars[0], ':', '\\', 0}
	if windows.GetDriveType(&volume[0]) != windows.DRIVE_FIXED {
		return nil, invalid
	}
	s := &recycleSink{vt: &recycleTable}
	s.refs.Store(1)
	copy(s.path[:], chars)
	s.id, err = recycleIdentify(&s.path[0])
	if err != nil {
		return nil, fmt.Errorf("Не удалось проверить объект для корзины. %w", err)
	}
	return s, nil
}

func prepareSelection(ctx context.Context, item selection) (*recycleSink, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s, err := prepareRecycle(item.Path)
	if err != nil {
		return nil, err
	}
	// Never accept a new target at the old name after an earlier item in
	// the batch has been validated. PreDeleteItem checks this ID again.
	if s.id != item.id {
		return nil, errors.New("Объект изменился после подтверждения. Повторите выбор")
	}
	if until, ok := ctx.Deadline(); ok {
		s.deadline = until.UnixNano()
	}
	return s, nil
}

func queueRecycle(op *recycleObject, s *recycleSink) error {
	var item *recycleObject
	hr, _, _ := recycleParse.Call(uintptr(unsafe.Pointer(&s.path[0])), 0, uintptr(unsafe.Pointer(&recycleShellItemID)), uintptr(unsafe.Pointer(&item)))
	if int32(hr) < 0 || item == nil {
		return fmt.Errorf("Windows не распознала объект (0x%08X)", uint32(hr))
	}
	defer item.release()
	hr, _, _ = syscall.SyscallN(op.vt[18], uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(item)), uintptr(unsafe.Pointer(s))) // DeleteItem queues only
	if int32(hr) < 0 {
		return fmt.Errorf("Windows не приняла объект в очередь (0x%08X)", uint32(hr))
	}
	return nil
}

// recycleSelections handles already authorized, absolute selections. It never
// retries by removing an item directly. A batch can partially succeed.
func recycleSelections(ctx context.Context, items []selection) error {
	if len(items) == 0 {
		return errors.New("Объекты не выбраны")
	}
	sinks := make([]*recycleSink, 0, len(items))
	var pins runtime.Pinner
	defer pins.Unpin()
	seen := map[string]bool{}
	for _, item := range items {
		path := strings.ToLower(item.Path)
		if seen[path] {
			return errors.New("Объект выбран дважды")
		}
		seen[path] = true
		s, err := prepareSelection(ctx, item)
		if err != nil {
			return err
		}
		pins.Pin(s)
		sinks = append(sinks, s)
	}
	return performRecycle(ctx, sinks)
}

func performRecycle(ctx context.Context, sinks []*recycleSink) error {
	// The pinned COM sinks contain no references to a Go request. Mark queued
	// entries as denied on cancellation, including during PerformOperations.
	stop := context.AfterFunc(ctx, func() {
		for _, s := range sinks {
			if !s.started.Load() {
				s.denied.Store(true)
			}
		}
	})
	defer stop()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE)
	if err != nil && err != syscall.Errno(1) {
		return fmt.Errorf("Не удалось подключиться к оболочке Windows. %w", err)
	}
	defer windows.CoUninitialize()
	var op *recycleObject
	hr, _, _ := recycleCreate.Call(uintptr(unsafe.Pointer(&recycleClass)), 0, windows.CLSCTX_INPROC_SERVER, uintptr(unsafe.Pointer(&recycleOperationID)), uintptr(unsafe.Pointer(&op)))
	if int32(hr) < 0 || op == nil {
		return fmt.Errorf("Корзина Windows недоступна (0x%08X)", uint32(hr))
	}
	defer op.release()
	const flags = recycleOnDelete | recycleUndo | recycleEarlyFailure | recycleNoConnected | recycleQuiet
	hr, _, _ = syscall.SyscallN(op.vt[5], uintptr(unsafe.Pointer(op)), flags) // SetOperationFlags
	if int32(hr) < 0 {
		return fmt.Errorf("Windows не приняла условия переноса (0x%08X)", uint32(hr))
	}
	for _, s := range sinks {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := queueRecycle(op, s); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	hr, _, _ = syscall.SyscallN(op.vt[21], uintptr(unsafe.Pointer(op))) // PerformOperations
	var aborted int32
	check, _, _ := syscall.SyscallN(op.vt[22], uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(&aborted))) // GetAnyOperationsAborted
	return recycleResult(sinks, hr, check, aborted)
}

func recycleResult(sinks []*recycleSink, hr, check uintptr, aborted int32) error {
	done := 0
	code := uint32(hr)
	reason := "Windows не подтвердила перенос в корзину"
	for _, s := range sinks {
		if s.confirmed.Load() {
			done++
		}
		if s.denied.Load() {
			reason = "Объект изменился или корзина недоступна"
		}
		if n := s.failure.Load(); int32(n) < 0 {
			code = n
			if code == 0x80270027 || code == 0x80070020 {
				reason = "Объект занят другой программой"
			}
		}
	}
	if int32(hr) < 0 || int32(check) < 0 || aborted != 0 || done != len(sinks) {
		if int32(check) < 0 {
			code = uint32(check)
		}
		return fmt.Errorf("%s. Перенесено %d из %d (0x%08X)", reason, done, len(sinks), code)
	}
	return nil
}
