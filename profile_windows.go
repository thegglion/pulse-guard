package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// This optional, local-only file is never embedded or imported from a project.
// It is read once before starting workers. Missing locations remain read-only
// even if a chat later opens one of their subdirectories.
type localProfile struct {
	SharedFolder     string
	WatchExtensions  map[string]string
	WalletExtensions []string
	BrowserRoots     []string
	Locations        []dataLocation
}
type dataLocation struct {
	Path, Owner         string
	CacheAsData         bool
	Caches, ScriptNames []string
	Copies              []copyRule
}
type copyRule struct {
	Copy, Original, SHA string
	Size                int64
}

var personal localProfile
var sharedRoot string
var profileWarning string
var invalidProfile = errors.New("Проверьте profile.json в папке Pulse. До исправления профиля работа с файлами ограничена")

func readProfile(dir, home string) (localProfile, error) {
	var p localProfile
	path := filepath.Join(dir, "profile.json")
	st, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return p, nil
	}
	if err != nil || !st.Mode().IsRegular() || diskReparse(st) || st.Size() > 1<<20 {
		return p, invalidProfile
	}
	f, err := os.Open(path)
	if err != nil {
		return p, invalidProfile
	}
	defer f.Close()
	dec := json.NewDecoder(io.LimitReader(f, 1<<20))
	dec.DisallowUnknownFields()
	if dec.Decode(&p) != nil || dec.Decode(new(any)) != io.EOF || !p.valid(home, dir) {
		return localProfile{}, invalidProfile
	}
	return p, nil
}
func (p localProfile) valid(home, dir string) bool {
	allowed := func(path string) bool {
		return diskProjectAllowed(path, home) && !strings.Contains(path, "~") && !inside(lower(path), lower(dir)) && !inside(lower(dir), lower(path))
	}
	if len(p.Locations) > 256 || p.SharedFolder != "" && !allowed(p.SharedFolder) {
		return false
	}
	if len(p.WatchExtensions) > 256 || len(p.WalletExtensions) > 128 || len(p.BrowserRoots) > 16 {
		return false
	}
	for id, label := range p.WatchExtensions {
		if !extensionID.MatchString(id) || len(label) > 120 || strings.TrimSpace(label) == "" || strings.ContainsAny(label, "\r\n\x00") {
			return false
		}
	}
	for _, id := range p.WalletExtensions {
		if !extensionID.MatchString(id) {
			return false
		}
	}
	for _, root := range p.BrowserRoots {
		if len(root) <= 3 || catalogPath(root) != root || inside(lower(home), lower(root)) {
			return false
		}
	}
	seen := map[string]bool{}
	copies := map[string]bool{}
	originals := map[string]bool{}
	for _, loc := range p.Locations {
		key := lower(loc.Path)
		if !allowed(loc.Path) || seen[key] || loc.Owner != "" && !allowed(loc.Owner) || p.SharedFolder != "" && (inside(key, lower(p.SharedFolder)) || inside(lower(p.SharedFolder), key)) {
			return false
		}
		seen[key] = true
		if len(loc.Copies) > 128 || len(loc.Caches) > 128 || len(loc.ScriptNames) > 128 {
			return false
		}
		for _, s := range loc.ScriptNames {
			if !filepath.IsLocal(s) || base(s) != s {
				return false
			}
		}
		for _, s := range loc.Caches {
			if !validRelative(s) || !disposableName(base(s)) {
				return false
			}
		}
		for _, rule := range loc.Copies {
			if !validRelative(rule.Copy) || !validRelative(rule.Original) || rule.Size <= 0 || rule.Size > 32<<20 || len(rule.SHA) != 64 {
				return false
			}
			if _, err := hex.DecodeString(rule.SHA); err != nil {
				return false
			}
			dst, src := lower(filepath.Join(key, rule.Copy)), lower(filepath.Join(key, rule.Original))
			if copies[dst] || originals[dst] || copies[src] || src == dst {
				return false
			}
			copies[dst], originals[src] = true, true
		}
	}
	return true
}
func validRelative(s string) bool {
	return filepath.IsLocal(s) && s != "." && filepath.Clean(s) == s && !strings.ContainsAny(s, ":*?\"<>|~\x00")
}
func location(path string) dataLocation {
	for _, loc := range personal.Locations {
		if strings.EqualFold(loc.Path, path) {
			return loc
		}
	}
	return dataLocation{}
}
func reviewable(s Space) bool {
	if s.Kind == "project" {
		return true
	}
	if s.Kind != "external" {
		return false
	}
	loc := location(s.Path)
	return len(loc.Copies) > 0 || len(loc.Caches) > 0
}
func externalLocation(path string) bool {
	for _, loc := range personal.Locations {
		if inside(lower(path), lower(loc.Path)) {
			return true
		}
	}
	return false
}
func codexHome(home string) string {
	if p := catalogPath(os.Getenv("CODEX_HOME")); len(p) > 3 && !inside(lower(home), lower(p)) && diskLocalDir(p) {
		return p
	}
	return filepath.Join(home, ".codex")
}
func isCodexPrivate(home, path string) bool {
	for _, root := range []string{lower(filepath.Join(home, ".codex")), lower(codexHome(home))} {
		if inside(lower(path), root) && !strings.HasPrefix(lower(path), root+"\\worktrees\\") {
			return true
		}
	}
	return false
}

// Locate a workspace container only from actual chat/project paths.
func workspaceBase(path string) string {
	if len(catalogPath(path)) <= 3 {
		return ""
	}
	for p := filepath.Dir(path); len(p) > 3; p = filepath.Dir(p) {
		if (strings.EqualFold(base(p), "Chats") || strings.EqualFold(base(p), "Projects")) && strings.EqualFold(base(filepath.Dir(p)), "Codex") {
			return filepath.Dir(p)
		}
	}
	return ""
}
