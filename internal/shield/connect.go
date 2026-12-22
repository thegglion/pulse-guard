package shield

import (
	"os"
	"path/filepath"
	"runtime"
)

type browser struct {
	name, manager       string
	windows, mac, linux string
}

var browsers = []browser{
	{"Chrome", "chrome://extensions/", "Google/Chrome/Application/chrome.exe", "Google Chrome", "google-chrome"},
	{"Edge", "edge://extensions/", "Microsoft/Edge/Application/msedge.exe", "Microsoft Edge", "microsoft-edge"},
	{"Brave", "brave://extensions/", "BraveSoftware/Brave-Browser/Application/brave.exe", "Brave Browser", "brave-browser"},
	{"Chromium", "chrome://extensions/", "Chromium/Application/chrome.exe", "Chromium", "chromium"},
}

// Only use standard installation locations and built-in manager URLs.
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

func showManager(name string) bool {
	for _, b := range browsers {
		if b.name == name {
			path := b.executable()
			return path != "" && openManager(path, b.manager)
		}
	}
	return false
}
