package shield

import (
	"archive/zip"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var localeCode = regexp.MustCompile(`^[A-Za-z]{2,3}([_-][a-zA-Z0-9]{2,8}){0,2}$`)

// A translated name is optional. Failure must not skip the ID, hash or permission checks.
func (s *scanner) resolveName(root *os.Root, dir string, archive *zip.Reader, m *manifest) {
	key, ok := strings.CutSuffix(strings.TrimPrefix(m.Name, "__MSG_"), "__")
	if !ok || key == "" || len(key) > 128 || !localeCode.MatchString(m.Locale) || !filepath.IsLocal(m.Locale) {
		return
	}
	path := "_locales/" + m.Locale + "/messages.json"
	limit := min(int64(1<<20), s.left)
	if limit <= 0 {
		return
	}
	var reader fs.File
	if archive != nil {
		f, err := archive.Open(path)
		if err != nil {
			return
		}
		reader = f
	} else {
		folder, err := root.OpenRoot(dir)
		if err != nil {
			return
		}
		defer folder.Close()
		info, err := folder.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
			return
		}
		f, err := folder.Open(path)
		if err != nil {
			return
		}
		reader = f
	}
	defer reader.Close()
	info, err := reader.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > limit {
		return
	}
	b, err := io.ReadAll(io.LimitReader(reader, min(limit, info.Size()+1)))
	s.left -= int64(len(b))
	if err != nil || int64(len(b)) != info.Size() {
		return
	}
	var messages map[string]struct{ Message string }
	if json.Unmarshal(b, &messages) != nil {
		return
	}
	if label := messages[key].Message; label != "" {
		m.Name = label
		return
	}
	for name, entry := range messages {
		if strings.EqualFold(name, key) && entry.Message != "" {
			m.Name = entry.Message
			return
		}
	}
}
