package shield

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// This is an observation of saved preferences, not a live tab handshake.
// Only extension registration fields are retained. Never write browser preferences.
type registration struct {
	Path     string
	Location int
	State    *int
	Disabled json.RawMessage `json:"disable_reasons"`
	Withheld *bool           `json:"withholding_permissions"`
	Rules    map[string]struct {
		Ignore   bool `json:"ignore_ruleset"`
		Checksum *int64
	} `json:"dnr_static_ruleset"`
}

type Connection struct {
	Browser, Profile, ID, State, Filter string
}

func (p registration) state() string {
	if p.State != nil {
		if *p.State == 0 {
			return "disabled"
		}
		if *p.State != 1 {
			return "unknown"
		}
	}
	if len(p.Disabled) > 0 {
		var reasons []int
		var flags int
		if string(p.Disabled) == "null" {
			return "unknown"
		}
		if json.Unmarshal(p.Disabled, &reasons) == nil {
			if len(reasons) > 0 {
				return "disabled"
			}
		} else if json.Unmarshal(p.Disabled, &flags) != nil {
			return "unknown"
		} else if flags != 0 {
			return "disabled"
		}
	} else if p.State == nil {
		return "unknown"
	}
	if p.Withheld != nil && *p.Withheld {
		return "limited"
	}
	return "enabled"
}

func (p registration) filter() string {
	if rule, ok := p.Rules["1"]; ok {
		if rule.Ignore {
			return "ignored"
		}
		if rule.Checksum != nil {
			return "indexed"
		}
	}
	return "unknown"
}

func readSettings(profile string, budget *int64) (map[string]registration, bool) {
	const maxSize = 8 << 20
	for _, name := range []string{"Secure Preferences", "Preferences"} {
		path := filepath.Join(profile, name)
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() || info.Size() < 2 || info.Size() > min(maxSize, *budget) {
			return nil, false
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, false
		}
		st, err := f.Stat()
		if err != nil || !os.SameFile(info, st) {
			f.Close()
			return nil, false
		}
		data, err := io.ReadAll(io.LimitReader(f, info.Size()+1))
		f.Close()
		*budget -= int64(len(data))
		var prefs struct {
			Extensions struct{ Settings map[string]registration }
		}
		if err != nil || int64(len(data)) != info.Size() || json.Unmarshal(data, &prefs) != nil {
			return nil, false
		}
		if prefs.Extensions.Settings != nil {
			return prefs.Extensions.Settings, true
		}
	}
	return nil, true
}

func samePackage(a, b string) bool {
	if !filepath.IsAbs(a) || !filepath.IsAbs(b) {
		return false
	}
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(strings.TrimPrefix(a, `\\?\`), strings.TrimPrefix(b, `\\?\`))
	}
	return a == b
}

// Never open a path from Preferences. Compare only with the known export path.
// Unpacked extensions live outside the Extensions subdirectory.
func profileStatus(roots []root, dir string, r *Report) {
	budget := int64(32 << 20)
	limit := 128
	type key struct{ browser, profile, id string }
	items := map[key][]int{}
	for j, i := range r.Items {
		k := key{i.Browser, i.Profile, i.ID}
		items[k] = append(items[k], j)
	}
	seen := map[string]bool{}
	for _, root := range roots {
		if root.Firefox || seen[root.Path] {
			continue
		}
		seen[root.Path] = true
		info, err := os.Lstat(root.Path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.IsDir() {
			r.StatusGaps++
			continue
		}
		base, err := os.Open(root.Path)
		if err != nil {
			r.StatusGaps++
			continue
		}
		entries, err := base.ReadDir(1025)
		base.Close()
		if err != nil && err != io.EOF || len(entries) > 1024 {
			r.StatusGaps++
			continue
		}
		profiles := []string{""}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			name := e.Name()
			if name == "Default" || strings.HasPrefix(name, "Profile ") {
				profiles = append(profiles, name)
				continue
			}
			if i, err := os.Lstat(filepath.Join(root.Path, name, "Extensions")); err == nil && i.IsDir() {
				profiles = append(profiles, name)
			}
		}
		for _, name := range profiles {
			if limit == 0 || budget <= 0 {
				r.StatusGaps++
				break
			}
			limit--
			settings, ok := readSettings(filepath.Join(root.Path, name), &budget)
			if !ok {
				r.StatusGaps++
				continue
			}
			profile := safe(name)
			if profile == "" {
				profile = "Extensions"
			}
			for id, p := range settings {
				if !chromeID.MatchString(id) {
					continue
				}
				state := p.state()
				indexes := items[key{root.Name, profile, id}]
				// Only classify older versions when the registered version is also present.
				// A changed manifest or unreadable current directory must not hide a warning.
				current := ""
				if p.Location != 4 && !filepath.IsAbs(p.Path) && p.Path != "" {
					version := strings.SplitN(filepath.Base(filepath.FromSlash(p.Path)), "_", 2)[0]
					if versionFolder.MatchString(version) {
						for _, j := range indexes {
							if r.Items[j].Version == version {
								current = version
								break
							}
						}
					}
				}
				for _, idx := range indexes {
					item := &r.Items[idx]
					item.State = state
					if current != "" && current != item.Version {
						item.State = "older"
					}
				}
				if p.Location != 4 {
					continue
				}
				if samePackage(p.Path, filepath.Join(dir, extensionFolder)) {
					if !r.PackageVerified {
						state = "damaged"
						r.PackageProblem = true
					}
				} else if strings.HasPrefix(filepath.Base(p.Path), "Pulse Guard Browser ") {
					state = "other"
				} else {
					continue
				}
				r.Connections = append(r.Connections, Connection{root.Name, profile, id, state, p.filter()})
			}
		}
	}
	for _, i := range r.Items {
		if i.Level == 1 && i.inactive() {
			r.Inactive++
			r.Review--
		}
	}
	sort.SliceStable(r.Items, func(i, j int) bool {
		a, b := r.Items[i], r.Items[j]
		if a.Level != b.Level {
			return a.Level > b.Level
		}
		return !a.inactive() && b.inactive()
	})
	sort.Slice(r.Connections, func(i, j int) bool {
		a, b := r.Connections[i], r.Connections[j]
		if a.Browser != b.Browser {
			return a.Browser < b.Browser
		}
		if a.Profile != b.Profile {
			return a.Profile < b.Profile
		}
		return a.ID < b.ID
	})
}
func (i Item) inactive() bool { return i.State == "disabled" || i.State == "older" }
