package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func shareNoteFixture(name string) []byte {
	body, _ := json.Marshal(map[string]string{"target": name, "level": "keep", "reason": "Единственный оригинал"})
	return body
}

func shareWriteTest(t *testing.T, path string, body []byte) {
	t.Helper()
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestShareDecode(t *testing.T) {
	ok := shareNoteFixture("Архив 2026.parquet")
	withBOM := append([]byte{0xef, 0xbb, 0xbf}, ok...)
	got, err := decodeShareNote(withBOM)
	if err != nil || got.Path != "Архив 2026.parquet" || got.Level != "keep" || got.Reason != "Единственный оригинал" || got.Expected != nil {
		t.Fatalf("%#v %v", got, err)
	}
	for _, s := range []string{"", ".", "..", "..\\other", "data\\a", "data/a", "a:stream", "data.", "data ", ".env.local", "data.lnk", "con.txt", "nul", "config.toml", "another.pulse.json", "\\\\server\\share", "D:\\Data", "a\u202eb"} {
		if _, err := decodeShareNote(shareNoteFixture(s)); err == nil {
			t.Errorf("accepted target %q", s)
		}
	}
	s := string(ok)
	for _, bad := range []string{
		"", "[]", "{}", s + s, "\xff" + s, s + strings.Repeat(" ", shareMaxBytes),
		"{\"target\":\"other\"," + s[1:],
		"{\"path\":\"other\"," + s[1:],
		"{\"source\":\"MCP\"," + s[1:],
		"{\"restore\":null," + s[1:],
		strings.Replace(s, "keep", "remove", 1),
		strings.Replace(s, "keep", "rebuildable", 1),
		strings.Replace(s, "Единственный оригинал", "\\n!", 1),
		strings.Replace(s, "Единственный оригинал", strings.Repeat("я", 201), 1),
	} {
		if _, err := decodeShareNote([]byte(bad)); err == nil {
			t.Errorf("accepted invalid note %.100q", bad)
		}
	}
	rebuilt := "{\"restore\":\"Восстановить из снимка\"," + strings.Replace(s[1:], "keep", "rebuildable", 1)
	if r, err := decodeShareNote([]byte(rebuilt)); err != nil || r.Restore == "" {
		t.Fatal("failed valid restore note", err)
	}
}

func TestShareFileBoundaries(t *testing.T) {
	for _, kind := range []string{"file", "directory", "target-hardlink", "note-hardlink", "junction", "busy", "oversize", "stream", "outside", "non-note", "missing"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			inbox := filepath.Join(root, "inbox")
			if err := os.Mkdir(inbox, 0700); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(inbox, "Данные")
			note := filepath.Join(inbox, "meta.pulse.json")
			if kind == "directory" {
				if err := os.Mkdir(target, 0700); err != nil {
					t.Fatal(err)
				}
			} else if kind != "missing" {
				shareWriteTest(t, target, []byte("immutable test source"))
			}
			shareWriteTest(t, note, shareNoteFixture(filepath.Base(target)))
			switch kind {
			case "target-hardlink", "note-hardlink":
				p := target
				if kind == "note-hardlink" {
					p = note
				}
				if err := os.Link(p, p+".link"); err != nil {
					t.Skip("no hardlinks")
				}
			case "junction":
				if err := os.Rename(inbox, inbox+".old"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(inbox+".old", inbox); err != nil {
					cmd := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), "/d", "/c", "mklink", "/J", "inbox", "inbox.old")
					cmd.Dir = root
					cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
					if err := cmd.Run(); err != nil {
						t.Skip("no junctions")
					}
				}
			case "busy":
				f, err := os.OpenFile(note, os.O_WRONLY, 0)
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
			case "oversize":
				shareWriteTest(t, note, append(shareNoteFixture("Данные"), []byte(strings.Repeat(" ", shareMaxBytes))...))
			case "stream":
				if err := os.WriteFile(note+":extra", []byte("other"), 0600); err != nil {
					t.Skip("no alternate stream support")
				}
			case "outside":
				root = t.TempDir()
			case "non-note":
				note = filepath.Join(inbox, "data.json")
				shareWriteTest(t, note, shareNoteFixture("Данные"))
			}
			r, _, err := readShareNote(root, note)
			if kind == "file" || kind == "directory" {
				if err != nil || r.Path != target {
					t.Fatalf("expected valid target, got %#v %v", r, err)
				}
			} else if err == nil {
				t.Fatal("unsafe request accepted")
			}
		})
	}
}

func TestShareBoundedReconcile(t *testing.T) {
	root := t.TempDir()
	shareWriteTest(t, filepath.Join(root, "target.dat"), []byte("x"))
	for i := 0; i <= sharePending; i++ {
		shareWriteTest(t, filepath.Join(root, fmt.Sprintf("sidecar-%d.pulse.json", i)), shareNoteFixture("target.dat"))
	}
	result := scanShare(t.Context(), root, time.Now().Add(-time.Hour))
	if !result.partial || len(result.notes) != sharePending || len(result.files) != 1 {
		t.Fatalf("unexpected limits: partial %t notes %d files %d", result.partial, len(result.notes), len(result.files))
	}
	startup := scanShare(t.Context(), root, time.Time{})
	if len(startup.files) != 0 || len(startup.notes) != sharePending {
		t.Fatal("startup must only queue explicit sidecars")
	}
	c, cancel := context.WithCancel(t.Context())
	cancel()
	if !scanShare(c, root, time.Now()).partial {
		t.Fatal("lost cancelled scan status")
	}
}

func TestShareWatchAndRetry(t *testing.T) {
	root := t.TempDir()
	inbox := filepath.Join(root, "Папка")
	if err := os.Mkdir(inbox, 0700); err != nil {
		t.Fatal(err)
	}
	current := filepath.Join(inbox, "до запуска.bin")
	arriving := filepath.Join(inbox, "с ноутбука.parquet")
	shareWriteTest(t, current, []byte("before"))
	shareWriteTest(t, filepath.Join(inbox, "before.pulse.json"), shareNoteFixture(filepath.Base(current)))
	ctx, cancel := context.WithCancel(t.Context())
	var tracker shareTracker
	auto := make(chan string, 8)
	saved := make(chan MarkRequest, 8)
	done := make(chan struct{})
	go func() {
		defer close(done)
		failed := false
		tracker.run(ctx, root, func(p string) { auto <- p }, func(req MarkRequest) error {
			if req.Path == arriving && !failed {
				failed = true
				return errors.New("busy")
			}
			saved <- req
			return nil
		})
	}()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(4 * time.Second):
			t.Error("could not shut down watcher")
		}
	}()
	wait := func(target string) {
		t.Helper()
		select {
		case r := <-saved:
			if r.Path != target || r.Level != "keep" {
				t.Fatalf("incorrect import %#v", r)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("missing import for %q, status %#v", target, tracker.snapshot())
		}
	}
	wait(current)
	shareWriteTest(t, arriving, []byte("after"))
	temp := filepath.Join(inbox, "incoming.tmp")
	final := filepath.Join(inbox, "accepted.pulse.json")
	shareWriteTest(t, temp, shareNoteFixture(filepath.Base(arriving)))
	if err := os.Rename(temp, final); err != nil {
		t.Fatal(err)
	}
	wait(arriving)
	select {
	case p := <-auto:
		if p != arriving {
			t.Fatalf("unexpected provisional file %q", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("missing provisional label")
	}
	until := time.Now().Add(2 * time.Second)
	for tracker.snapshot().Imported < 2 && time.Now().Before(until) {
		time.Sleep(10 * time.Millisecond)
	}
	status := tracker.snapshot()
	if !status.Watching || status.Last <= 0 || status.Imported != 2 || status.Error != "" {
		t.Fatalf("bad status %#v", status)
	}
	if raw, err := os.ReadFile(arriving); err != nil || string(raw) != "after" {
		t.Fatal("source file changed")
	}
}
