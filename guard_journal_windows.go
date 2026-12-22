package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// Keep a bounded, append-only stream separate from the UI window. A batch
// is checkpointed by ID in history.json. Readers can deduplicate by ID
// and time after an unclean shutdown between the two writes.
func appendGuardJournal(dir string, events []defenseEvent, limit int64) error {
	if !diskLocalDir(dir) {
		return os.ErrPermission
	}
	path := filepath.Join(dir, "journal.jsonl")
	safeSize := func(name string) (int64, error) {
		info, err := os.Lstat(name)
		if os.IsNotExist(err) {
			return 0, nil
		}
		if err != nil || !info.Mode().IsRegular() || diskReparse(info) || linkCount(name) != 1 {
			return 0, os.ErrPermission
		}
		return info.Size(), nil
	}
	size, err := safeSize(path)
	if err != nil {
		return err
	}
	if size >= limit {
		prev := path + ".prev"
		if _, err := safeSize(prev); err != nil {
			return err
		}
		if err := os.Rename(path, prev); err != nil {
			return err
		}
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(name, windows.FILE_APPEND_DATA|windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ, nil, windows.OPEN_ALWAYS, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return err
	}
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &info) != nil || info.NumberOfLinks != 1 || info.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DIRECTORY) != 0 {
		windows.CloseHandle(h)
		return os.ErrPermission
	}
	f := os.NewFile(uintptr(h), path)
	out := bufio.NewWriterSize(f, 32<<10)
	encoder := json.NewEncoder(out)
	for _, event := range events {
		if err = encoder.Encode(event); err != nil {
			break
		}
	}
	if err == nil {
		err = out.Flush()
	}
	closed := f.Close()
	if err != nil {
		return err
	}
	return closed
}
