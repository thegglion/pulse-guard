//go:build darwin || linux

package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// Detect combinations, not isolated words or an application's filename.
// Never retain source text or credentials in the event stream.
func indicators(code string) string {
	has := func(keys ...string) bool {
		for _, k := range keys {
			if strings.Contains(code, k) {
				return true
			}
		}
		return false
	}
	send := has("requests.post(", "axios.post(", "fetch(", "curl -", "sendbeacon(", "webhook", "uploadfile(")
	if send && has("login data", "local extension settings", "keychain-db", "wallet.dat", "key4.db", "logins.json") {
		return "Файлы браузеров или кошельков и отправка данных"
	}
	if has("pbpaste", "xclip -o", "wl-paste", "clipboard.readtext") && has("pbcopy", "xclip -i", "wl-copy", "clipboard.writetext") && has("bitcoin", "ethereum", "0x[a-f", "bc1", "wallet") {
		return "Чтение и запись адресов в буфер обмена"
	}
	if has("curl ", "wget ") && has("| sh", "|sh", "| bash", "|bash", "| zsh", "|zsh") {
		return "Загрузка с передачей в командный интерпретатор"
	}
	return ""
}
func inspectScript(p string) string {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".js", ".py", ".sh", ".zsh", ".command", ".desktop", ".mjs", ".plist", ".bash", ".service":
	default:
		return ""
	}
	if private(p) || !canonical(p) || !localPath(p) {
		return ""
	}
	f, e := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return ""
	}
	defer f.Close()
	i, e := f.Stat()
	if e != nil || !i.Mode().IsRegular() {
		return ""
	}
	b, e := io.ReadAll(io.LimitReader(f, 256<<10))
	if e != nil {
		return ""
	}
	return indicators(strings.ToLower(string(b)))
}
func reviewIdle() {
	seen := map[string]bool{}
	for {
		time.Sleep(3 * time.Second)
		if !canWork() {
			continue
		}
		all, _ := snapshot()
		for _, a := range all {
			for _, item := range a.Recent {
				key := fmt.Sprintf("%d:%s", item.Modified, item.Path)
				if seen[key] {
					continue
				}
				if !canWork() {
					break
				}
				if len(seen) >= 32768 {
					seen = map[string]bool{}
				}
				seen[key] = true
				if hit := inspectScript(item.Path); hit != "" {
					record("script", hit+" · "+item.Path, 1)
				}
				time.Sleep(200 * time.Millisecond)
			}
		}
	}
}
func addProfiles(files map[string]string, home string) {
	for _, name := range []string{".profile", ".bashrc", ".zshrc", ".bash_profile", ".zprofile", ".config/fish/config.fish"} {
		p := filepath.Join(home, name)
		if !canonical(p) {
			continue
		}
		f, e := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if e != nil {
			continue
		}
		if i, e := f.Stat(); e == nil && i.Mode().IsRegular() {
			h := sha256.New()
			if _, e := io.Copy(h, io.LimitReader(f, 1<<20)); e == nil {
				files[p] = fmt.Sprintf("%x", h.Sum(nil))
			}
		}
		f.Close()
	}
}
func launchRisk(p Process, away bool) {
	var path string
	if runtime.GOOS == "linux" {
		path, _ = os.Readlink(fmt.Sprintf("/proc/%d/exe", p.PID))
		if strings.HasSuffix(path, " (deleted)") || strings.HasPrefix(path, "/memfd:") {
			record("launch", fmt.Sprintf("Запуск без доступного файла · %s · PID %d", p.Name, p.PID), 1)
			return
		}
	} else {
		path = p.exe
	}
	if path == "" || !filepath.IsAbs(path) {
		return
	}
	title := fmt.Sprintf("%s · PID %d", p.Name, p.PID)
	if under(path, "/tmp") || under(path, "/var/tmp") || under(path, "/private/tmp") || under(path, "/dev/shm") || away && under(path, filepath.Join(homeDir, "Downloads")) {
		record("launch", "Запуск из временной папки или загрузок · "+title, 1)
		if runtime.GOOS == "darwin" && canonical(path) && localPath(path) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--strict", path).Run() != nil {
				record("signature", "Подпись не подтверждена · "+title, 1)
			}
		}
	}
}
