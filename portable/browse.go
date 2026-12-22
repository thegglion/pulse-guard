//go:build darwin || linux

package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
)

func browse(path, filter string) (obj, error) {
	if !validRoot(path) || private(path) || !note(filter, 200) {
		return nil, denied
	}
	f, e := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_DIRECTORY, 0)
	if e != nil {
		return nil, denied
	}
	defer f.Close()
	blocked := mountList()
	items := []Item{}
	skipped := 0
	partial := false
	for count := 0; count < 20000; {
		entries, err := f.ReadDir(256)
		for _, entry := range entries {
			count++
			p := filepath.Join(path, entry.Name())
			if !strings.Contains(strings.ToLower(entry.Name()), strings.ToLower(filter)) {
				continue
			}
			if entry.Type()&os.ModeSymlink != 0 || blocked[p] || private(p) {
				skipped++
				continue
			}
			i, e := entry.Info()
			if e != nil || (!i.IsDir() && !i.Mode().IsRegular()) {
				skipped++
				continue
			}
			kind := category(p)
			length := i.Size()
			if i.IsDir() {
				kind = "Папка"
				length = 0
			}
			items = append(items, Item{p, kind, length, allocation(i), i.ModTime().Unix()})
			if len(items) >= 500 {
				partial = true
				break
			}
		}
		if partial || err == io.EOF {
			break
		}
		if err != nil {
			return nil, errors.New("Не удалось прочитать папку полностью")
		}
		if count >= 20000 {
			partial = true
		}
	}
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if (a.Kind == "Папка") != (b.Kind == "Папка") {
			return a.Kind == "Папка"
		}
		if a.Bytes != b.Bytes {
			return a.Bytes > b.Bytes
		}
		return a.Path < b.Path
	})
	return obj{"Path": path, "Items": items, "Skipped": skipped, "Partial": partial}, nil
}
