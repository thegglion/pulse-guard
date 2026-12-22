package shield

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWalletLocale(t *testing.T) {
	dir := t.TempDir()
	const data = `{"version":"1","name":"__MSG_appName__","default_locale":"en_US"}`
	const name = `{"appName":{"message":"MetaMask"}}`
	const resource = "_locales/en_US/messages.json"
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Dir(filepath.Join(dir, resource)), 0700))
	must(os.WriteFile(filepath.Join(dir, resource), []byte(name), 0600))
	must(os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(data), 0600))
	f, err := os.Create(filepath.Join(dir, "demo.xpi"))
	must(err)
	z := zip.NewWriter(f)
	for path, body := range map[string]string{"manifest.json": data, resource: name} {
		w, e := z.Create(path)
		must(e)
		_, e = w.Write([]byte(body))
		must(e)
	}
	must(z.Close())
	must(f.Close())
	for _, path := range []string{"manifest.json", "demo.xpi"} {
		s := scanner{left: 1 << 20}
		m, _, ok := s.load(dir, path, path == "demo.xpi")
		item := Item{ID: strings.Repeat("a", 32)}
		classify(&item, m, "")
		if !ok || item.Name != "MetaMask" || item.Level != 1 {
			t.Errorf("%s: %+v", path, item)
		}
	}
	for _, locale := range []string{"../_locales/en_US", "en_US", "CON"} {
		manifest := strings.Replace(data, "en_US", locale, 1)
		must(os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0600))
		s := scanner{left: int64(len(manifest)) + 1}
		if locale != "en_US" {
			s.left = 1 << 20
		}
		m, _, ok := s.load(dir, "manifest.json", false)
		if !ok || m.Name == "MetaMask" || s.left < 0 {
			t.Error(locale)
		}
	}
}
