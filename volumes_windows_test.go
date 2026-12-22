package main

import (
	"encoding/binary"
	"os"
	"path/filepath"

	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestVolumeFolders(t *testing.T) {
	d := t.TempDir()
	f := filepath.Join(d, "тест")
	if err := os.Mkdir(f, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f, "sample.bin"), make([]byte, 136000), 0600); err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(d), windows.FILE_LIST_DIRECTORY, volumeShare, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	sub, err := volumeOpen(h, "тест", true)
	if err != nil {
		t.Fatalf("volumeOpen: %s (%#v)", err, err)
	}
	windows.CloseHandle(sub)
	var progress atomic.Uint64
	v := measureVolume(fixedVolume{path: d + "\\", mount: d}, &progress, nil)
	if v.Skipped > 0 || v.Files != 1 || v.Allocated == 0 || len(v.Items) != 1 || v.Items[0].Path != f || len(v.Items[0].Children) != 1 {
		t.Errorf("%+v", v)
	}
	if err := os.Link(filepath.Join(f, "sample.bin"), filepath.Join(d, "hard-link.bin")); err != nil {
		t.Skip("drive does not support hard links")
	}
	withLink := measureVolume(fixedVolume{path: d + "\\", mount: d}, &progress, nil)
	if withLink.Duplicates != 1 || withLink.Allocated != v.Allocated || withLink.Files != 1 {
		t.Errorf("hard link counted twice: %+v", withLink)
	}
}

func TestVolumeSparse(t *testing.T) {
	d := t.TempDir()
	f, err := os.Create(filepath.Join(d, "sparse.dat"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var returned uint32
	if err := windows.DeviceIoControl(windows.Handle(f.Fd()), windows.FSCTL_SET_SPARSE, nil, 0, nil, 0, &returned, nil); err != nil {
		t.Skip("sparse files unsupported")
	}
	const offset = 16 << 20
	if _, err := f.WriteAt([]byte("allocated"), offset); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	var progress atomic.Uint64
	v := measureVolume(fixedVolume{path: d + "\\", mount: d}, &progress, nil)
	if v.Skipped != 0 || v.Files != 1 || v.Allocated == 0 || v.Allocated >= offset {
		t.Fatalf("expected sparse allocation: %+v", v)
	}
}

func TestVolumePublication(t *testing.T) {
	m := VolumeMeter{completed: make(map[string]Volume)}
	d := fixedVolume{path: "Z:\\", mount: "TEST"}
	root := VolumeItem{}
	root.keep(VolumeItem{Bytes: 10, Children: []VolumeItem{{Bytes: 10}}}, 1)
	m.publish(d, "one", &root)
	first := m.completed[d.key()]
	root.keep(VolumeItem{Bytes: 100}, 1)
	m.publish(d, "two", &root)
	next := m.completed[d.key()]
	if !first.InProgress || !first.Partial || first.Items[0].Bytes != 10 || first.Items[0].Children[0].Bytes != 10 || next.Items[0].Bytes != 100 || m.current != "two" {
		t.Fatalf("published entries changed: %+v, %+v", first, next)
	}
	next.InProgress = false
	m.completed[d.key()] = next
	m.publish(d, "three", &VolumeItem{})
	if m.completed[d.key()].InProgress || m.current != "three" {
		t.Fatal("previous complete scan discarded")
	}
}

func TestVolumeRoots(t *testing.T) {
	for _, s := range []string{"d:", "D:\\"} {
		if got, err := volumeRoot(s); err != nil || got != "D:\\" {
			t.Errorf("%q => %q, %v", s, got, err)
		}
	}
	for _, s := range []string{"", "//host/", "X:/", "C:\\Users", "X:\\.", "D:\\\\", "0:", "x: ", "\\\\?\\D:\\", "C:\x00"} {
		if _, err := volumeRoot(s); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
}

func TestVolumeKeep(t *testing.T) {
	var v VolumeItem
	for _, n := range []uint64{5, 1, 7, 3, 6, 9, 8} {
		v.keep(VolumeItem{Bytes: n}, 3)
	}
	if v.More != 4 || len(v.Children) != 3 || v.Children[0].Bytes != 9 || v.Children[1].Bytes != 8 || v.Children[2].Bytes != 7 {
		t.Fatalf("bad list %+v", v)
	}
	var w volumeWalk
	w.add(0, &v, volumeRecord{size: 1024, attr: windows.FILE_ATTRIBUTE_REPARSE_POINT}, 0)
	w.add(0, &v, volumeRecord{size: 2048, attr: windows.FILE_ATTRIBUTE_OFFLINE}, 0)
	if v.Skipped != 2 || v.Bytes != 0 {
		t.Fatal("counted junction or offline file")
	}
}

func TestVolumeRecord(t *testing.T) {
	var b [224]byte
	put := binary.LittleEndian.PutUint32
	if _, _, ok := readVolumeRecord(nil); ok {
		t.Fatal("empty accepted")
	}
	put(b[:], 112)
	put(b[60:], 2)
	b[104] = 'a'
	put(b[48:], 4096)
	put(b[96:], 88)
	r, rest, ok := readVolumeRecord(b[:])
	if !ok || len(rest) != 112 || r.name() != "a" || r.size != 4096 || r.id != 88 {
		t.Fatalf("incorrect record %+v", r)
	}
	for _, x := range [][2]uint32{{0, 121}, {0, 122}, {0, 0}, {111, 8}, {112, 1}, {232, 2}, {121, 4}, {8, 4}} {
		put(b[:], x[0])
		put(b[60:], x[1])
		if _, _, ok := readVolumeRecord(b[:]); ok {
			t.Fatalf("accepted malformed record %v", x)
		}
	}
}

func TestVolumeLive(t *testing.T) {
	if os.Getenv("PULSE_VOLUME_LIVE") != "1" {
		t.Skip("set PULSE_VOLUME_LIVE=1 to measure the user drive")
	}
	var meter VolumeMeter
	start := time.Now()
	root := filepath.VolumeName(os.Getenv("USERPROFILE")) + "\\"
	if err := meter.Start(root); err != nil {
		t.Fatal(err)
	}
	prior := ""
	for time.Since(start) < 13*time.Minute {
		v := meter.Snapshot()
		if v.Error != "" {
			t.Fatal(v.Error)
		}
		if v.Scanning {
			if prior != v.Current {
				t.Logf("%v %s (%d entries)", time.Since(start), v.Current, v.Progress)
				prior = v.Current
			}
			time.Sleep(time.Second)
			continue
		}
		for _, d := range v.Disks {
			if d.Path != root {
				continue
			}
			t.Logf("duration %v entries %d files %d total %d free %d used %d estimated %d duplicates %d skipped %d more %d err %q", time.Since(start), v.Progress, d.Files, d.Total, d.Free, d.Used, d.Allocated, d.Duplicates, d.Skipped, d.More, d.Error)
			for _, i := range d.Items {
				t.Logf("%s %.3f GiB files %d skipped %d duplicates %d", i.Path, float64(i.Bytes)/(1<<30), i.Files, i.Skipped, i.Duplicates)
				if i.Dir {
					for _, child := range i.Children {
						if child.Bytes < 64<<20 {
							continue
						}
						t.Logf("  %s %.3f GiB", child.Path, float64(child.Bytes)/(1<<30))
					}
				}
			}
			if d.Allocated == 0 || d.Files < 1 || d.At == 0 || d.Used+d.Free != d.Total || d.Error != "" {
				t.Error("empty, failed or unexpected measurement")
			}
			return
		}
		t.Fatal("missing user drive")
	}
	t.Fatal("timeout")
}
