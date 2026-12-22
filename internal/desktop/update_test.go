package desktop

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestChecksums(t *testing.T) {
	hash := strings.Repeat("a", 64)
	line := hash + "  Pulse.exe\n"
	if checksum(line, "Pulse.exe") != hash || checksum(line+line, "Pulse.exe") != "" || checksum(line, "Pulse") != "" || checksum("invalid  Pulse.exe", "Pulse.exe") != "" {
		t.Fatal("untrusted checksums")
	}
}
func TestVerifiedPayload(t *testing.T) {
	data := "pulse"
	hash := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(data)))
	for i, payload := range []string{"puls", "Pulse", "pulseX", "pulse"} {
		dst := filepath.Join(t.TempDir(), "package")
		e := receive(dst, strings.NewReader(payload), 5, hash, func(string) {})
		if (e == nil) != (i == 3) {
			t.Fatal(i, e)
		}
	}
	for _, raw := range []string{"https://example.net/test", "https://github.com.invalid/", "http://github.com/file", "https://a@github.com", "https://release-assets.githubusercontent.com/package"} {
		req, e := http.NewRequest("GET", raw, nil)
		if e != nil || (redirects(req, nil) == nil) != strings.HasSuffix(raw, "/package") {
			t.Fatal(raw)
		}
	}
}

func TestArchiveBoundaries(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "asset")
	out := filepath.Join(dir, "staged")
	for _, name := range []string{"../outside", "/tmp/Pulse", "Pulse"} {
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		tarWriter := tar.NewWriter(gz)
		for i := 0; i < 2; i++ {
			if e := tarWriter.WriteHeader(&tar.Header{Name: name, Size: 2, Mode: 0755}); e != nil {
				t.Fatal(e)
			}
			tarWriter.Write([]byte("ok"))
		}
		tarWriter.Close()
		gz.Close()
		if e := os.WriteFile(file, buf.Bytes(), 0600); e != nil {
			t.Fatal(e)
		}
		if unpackLinux(file, out) == nil {
			t.Fatal(name)
		}
	}
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	entry, _ := w.Create("Pulse.app/../outside")
	entry.Write([]byte("bad"))
	w.Close()
	if e := os.WriteFile(file, buf.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
	if unpackMac(file, filepath.Join(dir, "app")) == nil {
		t.Fatal("untrusted zip")
	}
	if _, e := os.Stat(filepath.Join(dir, "outside")); !os.IsNotExist(e) {
		t.Fatal("left staging folder")
	}
}

func TestRollbackAfterUnbootablePackage(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "Pulse.exe")
	next := filepath.Join(dir, "candidate.exe")
	if runtime.GOOS == "darwin" {
		old += ".app"
		next += ".app"
	}
	for path, body := range map[string]string{old: "old", next: "invalid"} {
		if e := os.MkdirAll(filepath.Dir(executable(path)), 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(executable(path), []byte(body), 0600); e != nil {
			t.Fatal(e)
		}
	}
	tx := &change{folder: dir, target: old, oldHash: digest(executable(old)), newHash: digest(executable(next))}
	if e := swap(tx, next); e != nil {
		t.Fatal(e)
	}
	if digest(executable(old)) != tx.newHash {
		t.Fatal("replacement")
	}
	m := Manager{tx: tx, headless: true}
	m.Finish()
	if digest(executable(old)) != tx.oldHash {
		t.Fatal("rollback")
	}
}
func TestUpdateGates(t *testing.T) {
	m := Manager{quit: func() {}}
	for _, u := range []Update{{}, {Latest: Version, URL: "test"}, {Latest: "99.1.1", URL: "test", Checking: true}, {Latest: "99.1.1", URL: "test", Phase: "installing"}} {
		m.update = u
		if m.install() == nil {
			t.Fatal("unsafe or concurrent update accepted")
		}
	}
	if ShouldOffer([]byte(`{"Version":"99.2.0"}`)) || !ShouldOffer([]byte(`{"Version":"1.0.0"}`)) {
		t.Fatal("version gate")
	}
}
