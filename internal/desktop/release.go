package desktop

import (
	"encoding/hex"
	"io"
	"net/http"
	"runtime"
	"strings"
	"time"
)

// Public release pages and checksums remain available to users sharing
// an exhausted anonymous API quota. Pin every request to the same tag.
func publishedRelease() (Release, error) {
	client := http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	page, e := client.Get(repo + "latest")
	if e != nil {
		return Release{}, failedDownload
	}
	page.Body.Close()
	location := page.Header.Get("Location")
	tag, ok := strings.CutPrefix(location, repo+"tag/")
	name := assetName(runtime.GOOS, runtime.GOARCH)
	if page.StatusCode != 302 || !ok || !versionPattern.MatchString(tag) || name == "" {
		return Release{}, badPackage
	}
	prefix := repo + "download/" + tag + "/"
	client.CheckRedirect = redirects
	sums, e := client.Get(prefix + "SHA256SUMS.txt")
	if e != nil {
		return Release{}, failedDownload
	}
	defer sums.Body.Close()
	b, e := io.ReadAll(io.LimitReader(sums.Body, 8193))
	if sums.StatusCode != 200 || e != nil || len(b) > 8192 {
		return Release{}, failedDownload
	}
	hash := checksum(string(b), name)
	if hash == "" {
		return Release{}, badPackage
	}
	header, e := client.Head(prefix + name)
	if e != nil {
		return Release{}, failedDownload
	}
	header.Body.Close()
	if header.StatusCode != 200 || header.ContentLength <= 0 || header.ContentLength > maxPackage {
		return Release{}, failedDownload
	}
	return Release{Tag: tag, Assets: []releaseAsset{{Name: name, URL: prefix + name, Size: header.ContentLength, Digest: "sha256:" + hash}}}, nil
}

func checksum(text, name string) string {
	var hash string
	for _, line := range strings.Split(text, "\n") {
		s, n, ok := strings.Cut(strings.TrimSuffix(line, "\r"), "  ")
		if !ok || n != name {
			continue
		}
		if _, e := hex.DecodeString(s); e != nil || len(s) != 64 || hash != "" {
			return ""
		}
		hash = s
	}
	return hash
}
