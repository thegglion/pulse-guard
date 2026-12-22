package shield

import (
	"bytes"
	_ "embed"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
)

type browser struct {
	name                string
	windows, mac, linux string
}

var browsers = []browser{
	{"Chrome", "Google/Chrome/Application/chrome.exe", "Google Chrome", "google-chrome"},
	{"Edge", "Microsoft/Edge/Application/msedge.exe", "Microsoft Edge", "microsoft-edge"},
	{"Brave", "BraveSoftware/Brave-Browser/Application/brave.exe", "Brave Browser", "brave-browser"},
	{"Chromium", "Chromium/Application/chrome.exe", "Chromium", "chromium"},
}

// Only use standard installation locations and a verified, self-contained guide.
// A non-standard installation can still load the verified directory manually.
func (b browser) executable() string {
	paths := []string{}
	switch runtime.GOOS {
	case "windows":
		for _, root := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")} {
			if filepath.IsAbs(root) {
				paths = append(paths, filepath.Join(root, b.windows))
			}
		}
	case "darwin":
		paths = append(paths, filepath.Join("/Applications", b.mac+".app/Contents/MacOS", b.mac))
	case "linux":
		paths = append(paths, filepath.Join("/usr/bin", b.linux))
	}
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

func supportedBrowsers() []string {
	var names []string
	for _, b := range browsers {
		if b.executable() != "" {
			names = append(names, b.name)
		}
	}
	return names
}

//go:embed setup.html
var guide []byte

// No profile path or token is written into the guide. It resolves the sibling
// package locally. A managed browser can still decline to open local files.
func setupURL(dir, name string) string {
	if !filepath.IsAbs(dir) {
		return ""
	}
	path := filepath.Join(dir, "Pulse Guard Setup 1.6.1.html")
	data := bytes.ReplaceAll(bytes.ReplaceAll(guide, []byte("\r\n"), []byte("\n")), []byte("__PACKAGE__"), []byte(extensionFolder))
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		_, err = file.Write(data)
		if e := file.Close(); err != nil || e != nil {
			return ""
		}
	} else if !os.IsExist(err) {
		return ""
	}
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() != int64(len(data)) {
		return ""
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, data) {
		return ""
	}
	path = filepath.ToSlash(path)
	if runtime.GOOS == "windows" {
		if len(path) < 3 || path[1] != ':' {
			return ""
		}
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path, Fragment: name}).String()
}

func showGuide(dir, name string) bool {
	for _, b := range browsers {
		if b.name == name {
			path := b.executable()
			if path == "" {
				return false
			}
			target := setupURL(dir, name)
			return target != "" && openGuide(path, target)
		}
	}
	return false
}
