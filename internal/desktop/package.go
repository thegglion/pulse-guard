package desktop

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const maxPackage = 64 << 20

var releaseChanged = errors.New("Выпуск изменился. Проверь обновления ещё раз.")
var badPackage = errors.New("Не удалось проверить сборку. Установка отменена.")
var noWrite = errors.New("Pulse не может заменить файл в этой папке. Проверь права на запись и свободное место.")
var failedDownload = errors.New("Не удалось скачать обновление с GitHub. Проверь сеть и повтори попытку.")

func digest(path string) string {
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > maxPackage {
		return ""
	}
	f, e := os.Open(path)
	if e != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if n, e := io.Copy(h, io.LimitReader(f, maxPackage+1)); e != nil || n != info.Size() {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

func redirects(req *http.Request, via []*http.Request) error {
	u := req.URL
	if len(via) > 4 || u.Scheme != "https" || u.User != nil {
		return badPackage
	}
	switch u.Host {
	case "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
		return nil
	}
	return badPackage
}

func (m *Manager) download(ctx context.Context, dir, version string) (string, error) {
	r, e := readRelease()
	if e != nil {
		return "", e
	}
	tag, u, e := selectRelease(r, runtime.GOOS, runtime.GOARCH)
	if e != nil || tag != "v"+version {
		return "", releaseChanged
	}
	for _, a := range r.Assets {
		if a.URL != u || a.Size <= 0 || a.Size > maxPackage || !strings.HasPrefix(a.Digest, "sha256:") || len(a.Digest) != 71 {
			continue
		}
		req, e := http.NewRequestWithContext(ctx, "GET", u, nil)
		if e != nil {
			return "", badPackage
		}
		req.Header.Set("User-Agent", "Pulse-Updater")
		client := http.Client{Timeout: 3 * time.Minute, CheckRedirect: redirects}
		resp, e := client.Do(req)
		if e != nil {
			return "", failedDownload
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 || resp.ContentLength >= 0 && resp.ContentLength != a.Size {
			return "", failedDownload
		}
		p := filepath.Join(dir, "package")
		if e = receive(p, resp.Body, a.Size, a.Digest, m.progress); e != nil {
			return "", e
		}
		if "sha256:"+digest(p) != a.Digest {
			return "", badPackage
		}
		return p, nil
	}
	return "", badPackage
}

type meter struct {
	done, size int64
	report     func(string)
}

func (p *meter) Write(b []byte) (int, error) {
	p.done += int64(len(b))
	p.report(fmt.Sprintf("Загрузка · %d%%", 100*p.done/p.size))
	return len(b), nil
}
func receive(path string, r io.Reader, size int64, sum string, report func(string)) error {
	if size <= 0 || size > maxPackage {
		return badPackage
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return noWrite
	}
	h := sha256.New()
	n, e := io.Copy(io.MultiWriter(f, h, &meter{0, size, report}), io.LimitReader(r, size+1))
	ec := f.Close()
	if e != nil || ec != nil {
		return failedDownload
	}
	if n != size || sum != "sha256:"+hex.EncodeToString(h.Sum(nil)) {
		return badPackage
	}
	return nil
}

func putFile(path string, r io.Reader, size int64, mode os.FileMode) error {
	if size < 1 || size > maxPackage {
		return badPackage
	}
	if os.MkdirAll(filepath.Dir(path), 0700) != nil {
		return noWrite
	}
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if e != nil {
		return noWrite
	}
	n, e := io.Copy(f, io.LimitReader(r, size+1))
	syncErr := f.Sync()
	ec := f.Close()
	if e != nil || n != size {
		return badPackage
	}
	if syncErr != nil || ec != nil {
		return noWrite
	}
	return nil
}

// Only the executable is installed on Linux. No path from the archive is
// used as a destination. Bound both compressed and decompressed input.
func unpackLinux(p, out string) error {
	f, e := os.Open(p)
	if e != nil {
		return badPackage
	}
	defer f.Close()
	z, e := gzip.NewReader(f)
	if e != nil {
		return badPackage
	}
	defer z.Close()
	reader := tar.NewReader(io.LimitReader(z, maxPackage+1))
	found := false
	for {
		hdr, e := reader.Next()
		if e == io.EOF && found {
			return nil
		}
		if e != nil || hdr.Typeflag != tar.TypeReg {
			return badPackage
		}
		switch hdr.Name {
		case "Pulse":
			if found {
				return badPackage
			}
			if e = putFile(out, reader, hdr.Size, 0755); e != nil {
				return e
			}
			found = true
		case "licenses/go.txt", "licenses/go-toml.txt", "licenses/sys.txt":
		default:
			return badPackage
		}
	}
}

func unpackMac(p, out string) error {
	archive, e := zip.OpenReader(p)
	if e != nil {
		return badPackage
	}
	defer archive.Close()
	files := map[string]os.FileMode{
		"Contents/Info.plist": 0644, "Contents/MacOS/Pulse": 0755,
		"Contents/Resources/go.txt": 0644, "Contents/Resources/go-toml.txt": 0644, "Contents/Resources/sys.txt": 0644,
		"Contents/_CodeSignature/CodeResources": 0644,
	}
	left := uint64(maxPackage)
	for _, f := range archive.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := strings.TrimPrefix(f.Name, "Pulse.app/")
		mode, ok := files[name]
		if !ok || f.Name == name || !f.Mode().IsRegular() || f.UncompressedSize64 > left {
			return badPackage
		}
		delete(files, name)
		left -= f.UncompressedSize64
		src, e := f.Open()
		if e != nil {
			return badPackage
		}
		e = putFile(filepath.Join(out, filepath.FromSlash(name)), src, int64(f.UncompressedSize64), mode)
		src.Close()
		if e != nil {
			return e
		}
	}
	for _, name := range []string{"Contents/MacOS/Pulse", "Contents/Info.plist", "Contents/_CodeSignature/CodeResources"} {
		if files[name] != 0 {
			return badPackage
		}
	}
	return nil
}

func stage(ctx context.Context, p, dir, version string) (string, error) {
	out := filepath.Join(dir, "Pulse")
	var e error
	switch runtime.GOOS {
	case "windows":
		out += ".exe"
		e = os.Rename(p, out)
	case "linux":
		e = unpackLinux(p, out)
	case "darwin":
		out += ".app"
		e = unpackMac(p, out)
		if e == nil && exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--strict", out).Run() != nil {
			return "", badPackage
		}
	default:
		return "", badPackage
	}
	if e != nil {
		return "", e
	}
	if e = probe(ctx, executable(out), version); e != nil {
		return "", e
	}
	return out, nil
}
func probe(ctx context.Context, path, v string) error {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--pulse-version")
	hide(cmd)
	b, e := cmd.Output()
	if e != nil || strings.TrimSpace(string(b)) != identity(v) {
		return badPackage
	}
	return nil
}
func identity(v string) string { return "pulse/" + v + " " + runtime.GOOS + "/" + runtime.GOARCH }
func executable(target string) string {
	if runtime.GOOS == "darwin" {
		return filepath.Join(target, "Contents", "MacOS", "Pulse")
	}
	return target
}
