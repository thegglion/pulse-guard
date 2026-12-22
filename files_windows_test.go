package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Only the opt-in Shell smoke test uses paths directly. The production API
// always receives the identity of each item from a confirmed preview.
func recyclePaths(paths []string) error {
	items := make([]selection, 0, len(paths))
	for _, path := range paths {
		sink, err := prepareRecycle(path)
		if err != nil {
			return err
		}
		items = append(items, selection{fileRow: fileRow{Path: path}, id: sink.id})
	}
	return recycleSelections(context.Background(), items)
}

func testProject(t *testing.T) ([]Space, string, string) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "выбор.txt")
	if err := os.WriteFile(path, []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	return []Space{{Kind: "project", Path: root}}, filepath.Join(root, "settings"), path
}

func TestPreviewRejectsReplacementBeforeShellQueue(t *testing.T) {
	spaces, storage, path := testProject(t)
	var fm fileManager
	if _, err := fm.preview(t.Context(), spaces, storage, []string{path}); err != nil {
		t.Fatal(err)
	}
	original, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	ticket := fm.token
	called := false
	err = fm.commit(t.Context(), spaces, storage, ticket, func(ctx context.Context, items []selection) error {
		called = true
		if len(items) != 1 || items[0].Path != path {
			t.Fatalf("unexpected batch: %+v", items)
		}
		sink, err := prepareSelection(ctx, items[0])
		if err != nil || sink.deadline != fm.until.UnixNano() {
			t.Fatalf("valid item or deadline mismatch: %v", err)
		}
		// Hold the old file under another name so its file ID cannot be reused.
		if err := os.Rename(path, path+".old"); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("other"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, original.ModTime(), original.ModTime()); err != nil {
			t.Fatal(err)
		}
		current, err := prepareRecycle(path)
		if err != nil || current.id.modified != sink.id.modified || current.id == sink.id {
			t.Fatalf("fixture must change only the ID: %v", err)
		}
		_, err = prepareSelection(ctx, items[0])
		return err
	})
	if !called || err == nil || fm.token != "" {
		t.Fatalf("replaced item or reusable ticket accepted: %v", err)
	}
}

func TestPreviewCancellationAndDeadline(t *testing.T) {
	spaces, storage, path := testProject(t)
	for _, tc := range []struct {
		name string
		want error
	}{
		{"cancelled", context.Canceled},
		{"timeout", context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if tc.want == context.DeadlineExceeded {
				var release context.CancelFunc
				ctx, release = context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
				defer release()
			}
			var fm fileManager
			if _, err := fm.preview(ctx, spaces, storage, []string{path}); !errors.Is(err, tc.want) || fm.token != "" {
				t.Fatalf("invalid preview: %v", err)
			}
			if _, err := fm.preview(t.Context(), spaces, storage, []string{path}); err != nil {
				t.Fatal(err)
			}
			if _, err := prepareSelection(ctx, fm.list[0]); !errors.Is(err, tc.want) {
				t.Fatalf("cancelled queue preparation accepted: %v", err)
			}
			err := fm.commit(ctx, spaces, storage, fm.token, func(context.Context, []selection) error {
				t.Fatal("sent cancelled batch")
				return nil
			})
			if !errors.Is(err, tc.want) || fm.token != "" {
				t.Fatalf("cancelled commit or reusable ticket: %v", err)
			}
		})
	}
}

func TestPreviewRejectsOverlapsAndMCP(t *testing.T) {
	spaces, storage, path := testProject(t)
	root := spaces[0].Path
	dir := filepath.Join(root, "Nested")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	spaces = append(spaces, Space{Kind: "project", Path: strings.ToUpper(filepath.Join(dir, "Project"))})
	if s, ok := enclosingSpace(spaces, filepath.Join(dir, "project", "x")); !ok || s.Path != spaces[1].Path {
		t.Fatal("missed enclosing project with different case")
	}
	if blocked(spaces[0], strings.ToUpper(root), storage) == "" {
		t.Fatal("project root not protected")
	}
	var fm fileManager
	for _, paths := range [][]string{{dir}, {path, strings.ToUpper(path)}} {
		if _, err := fm.preview(t.Context(), spaces, storage, paths); err == nil || fm.token != "" {
			t.Fatalf("overlapping selection accepted: %q", paths)
		}
	}
	for _, protected := range []string{"PulseMCPRuntime", "restore-launchers.json", "memory.jsonl", "memory.json", "_npx", "npm-cache"} {
		if blocked(spaces[0], filepath.Join(dir, protected), storage) == "" {
			t.Errorf("missing protection for %q", protected)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "memory.jsonl"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := fm.preview(t.Context(), spaces[:1], storage, []string{dir}); !errors.Is(err, lockedPath) {
		t.Fatalf("folder containing MCP data accepted: %v", err)
	}
}
