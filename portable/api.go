//go:build darwin || linux

package main

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

func loginEntry() (string, string) {
	p, e := os.Executable()
	if e != nil || !note(p, 4096) || !filepath.IsAbs(p) {
		return "", ""
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(homeDir, "Library/LaunchAgents/com.github.thegglion.pulse-guard.plist"), `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>Label</key><string>com.github.thegglion.pulse-guard</string><key>ProgramArguments</key><array><string>` + html.EscapeString(p) + `</string><string>--background</string></array><key>RunAtLoad</key><true/></dict></plist>`
	}
	if strings.ContainsAny(p, "%$`\\\"") {
		return "", ""
	}
	return filepath.Join(filepath.Dir(baseDir), "autostart/pulse-guard.desktop"), "[Desktop Entry]\nType=Application\nName=Pulse Guard\nExec=\"" + p + "\" --background\nTerminal=false\n"
}
func atLogin() bool {
	p, data := loginEntry()
	if p == "" {
		return false
	}
	if s, e := os.Lstat(p); e != nil || !s.Mode().IsRegular() || s.Size() > 8192 {
		return false
	}
	b, e := os.ReadFile(p)
	return e == nil && string(b) == data
}
func changeLogin(on bool) error {
	p, data := loginEntry()
	if p == "" {
		return denied
	}
	if !on {
		if !atLogin() {
			return denied
		}
		return os.Remove(p)
	}
	if atLogin() {
		return nil
	}
	if os.MkdirAll(filepath.Dir(p), 0700) != nil {
		return unavailable
	}
	f, e := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if e != nil {
		return denied
	}
	_, e = f.WriteString(data)
	ec := f.Close()
	if e != nil || ec != nil {
		return unavailable
	}
	return nil
}

type Request struct {
	Path, Query, Name string
	Options           Options
	Mark              Mark
	On, Confirm       bool
}

func service(path string, q Request) (any, error) {
	switch path {
	case "/browse":
		return browse(q.Path, q.Query)
	case "/inspect":
		return inspect(q.Name, q.Query)
	case "/files":
		list, active := snapshot()
		var roots []Analysis
		var selected Analysis
		for _, a := range list {
			if a.Root == q.Path || q.Path == "" && selected.Root == "" {
				selected = a
			}
			a.Gaps = nil
			a.Folders = nil
			a.Large = nil
			a.Pairs = nil
			a.Recent = nil
			roots = append(roots, a)
		}
		return obj{"Roots": roots, "Active": active, "Data": selected}, nil
	case "/dashboard":
		view, events := protection()
		exe, _ := os.Executable()
		b, _ := json.Marshal(exe)
		state.Lock()
		ps := state.r.All
		state.Unlock()
		store.Lock()
		labels := make([]Mark, 0, len(store.labels))
		for _, m := range store.labels {
			labels = append(labels, m)
		}
		invalid := store.invalid
		store.Unlock()
		sort.Slice(labels, func(i, j int) bool { return labels[i].At > labels[j].At })
		return obj{"Guard": view, "Events": events, "Options": options(), "Labels": labels, "Invalid": invalid, "Login": atLogin(), "Processes": ps, "Projects": projects(), "Home": homeDir, "Config": baseDir, "MCP": fmt.Sprintf("[mcp_servers.pulse]\ncommand = %s\nargs = [\"--mcp\"]", b)}, nil
	case "/mark":
		return true, setMark(q.Mark, "Pulse")
	case "/options":
		return true, setOptions(q.Options)
	case "/login":
		return true, changeLogin(q.On)
	case "/stop-scan":
		cancelScan()
		return true, nil
	case "/stop-av":
		stopAV()
		return true, nil
	case "/compare":
		return true, pairAction(q.Path, false)
	case "/trash":
		if !q.Confirm {
			return nil, denied
		}
		return true, pairAction(q.Path, true)
	case "/scan", "/av":
		roots := disksAndProjects()
		if q.Path != "" {
			if !validRoot(q.Path) {
				return nil, denied
			}
			roots = []string{q.Path}
		}
		if path == "/av" {
			return true, startAV(roots, false)
		}
		return true, startScan(roots, false)
	case "/refresh":
		go collectCodex(homeDir)
		return true, nil
	}
	return nil, denied
}
func extra(w http.ResponseWriter, r *http.Request) bool {
	path := r.URL.Path
	if path == "/dashboard" && r.Method == "GET" {
		v, _ := service(path, Request{})
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
		return true
	}
	if r.Method != "POST" || path == "/settings" || path == "/stop" {
		return false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
	d.DisallowUnknownFields()
	w.Header().Set("Content-Type", "application/json")
	if path == "/mcp-mark" {
		var m Mark
		if d.Decode(&m) != nil || setMark(m, "MCP") != nil {
			http.Error(w, "Rejected", 400)
			return true
		}
		json.NewEncoder(w).Encode(obj{"ok": true, "sampleUnix": time.Now().Unix()})
		return true
	}
	var q Request
	if d.Decode(&q) != nil {
		http.Error(w, "Invalid input", 400)
		return true
	}
	v, e := service(path, q)
	if e != nil {
		http.Error(w, e.Error(), 400)
		return true
	}
	json.NewEncoder(w).Encode(v)
	return true
}
