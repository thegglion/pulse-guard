package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecycleRejectsUnsafeTargets(t *testing.T) {
	for _, path := range []string{"", "x.txt", "C:\\", "C:\\Windows\\..\\x", "\\\\host\\share\\x", "\\\\?\\C:\\x", "C:\\file:stream", "C:\\$RECYCLE.BIN\\x", "C:\\bad.\\x", "C:\\test\\NUL", "C:\\" + strings.Repeat("x", 257)} {
		if _, err := prepareRecycle(path); err == nil {
			t.Fatalf("unsafe target %q accepted", path)
		}
	}
	if err := recyclePaths(nil); err == nil {
		t.Fatal("empty selection accepted")
	}
}
func TestRecycleSinkGuards(t *testing.T) {
	var sink recycleSink
	if sink.pre(0, &recycleObject{}) != recycleAbort || !sink.denied.Load() {
		t.Fatal("permanent deletion accepted")
	}
	if sink.pre(recycleTransfer, nil) != recycleAbort {
		t.Fatal("missing source accepted")
	}
	for _, tc := range []struct {
		hr     uintptr
		target *recycleObject
		ok     bool
	}{
		{0, nil, false}, {0x80004005, &recycleObject{}, false}, {0x00270008, &recycleObject{}, true},
	} {
		s := new(recycleSink)
		s.started.Store(true)
		got := s.post(recycleTransfer, nil, tc.hr, tc.target)
		if (got == 0) != tc.ok || s.confirmed.Load() != tc.ok {
			t.Fatal("incorrect handling of Shell result")
		}
	}
}

// Opt in only. The test owns a unique temporary directory inside the working
// tree. It never enumerates, restores or empties any existing bin entries.
func TestRecycleRealWindows(t *testing.T) {
	if os.Getenv("PULSE_RECYCLE_SMOKE") != "1" {
		t.Skip("opt in with PULSE_RECYCLE_SMOKE=1")
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	probe, err := os.MkdirTemp(cwd, "pulse-recycle-probe-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(probe) // only succeeds on an empty test directory
	file := filepath.Join(probe, "тест Pulse.txt")
	dir := filepath.Join(probe, "тестовая папка")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{file, filepath.Join(dir, "probe.txt")} {
		if err := os.WriteFile(path, []byte("Pulse test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if recyclePaths([]string{file, filepath.Join(probe, "missing.txt")}) == nil {
		t.Fatal("invalid batch accepted")
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("partial mutation during validation")
	}
	locked, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	recycleErr := recyclePaths([]string{file})
	locked.Close()
	if _, err := os.Stat(file); err != nil || recycleErr == nil {
		t.Fatalf("locked file was not protected: %v / %v", err, recycleErr)
	}
	if err := recyclePaths([]string{file, dir}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{file, dir} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("original still present or inaccessible: %v", err)
		}
	}
}
