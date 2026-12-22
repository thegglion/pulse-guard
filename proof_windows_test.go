package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProbeManifestBoundary(t *testing.T) {
	probeRoot, pair, _ := probeFixture(t)
	useProfile(t, localProfile{Locations: []dataLocation{{Path: probeRoot, Copies: []copyRule{{pair.copy, pair.original, pair.sha, pair.size}}}}})
	paths := probeCopies(probeRoot)
	if len(paths) != 1 || len(probeCopies("D:\\unrelated")) != 0 {
		t.Fatal("unexpected manifest")
	}
	var total int64
	for _, p := range configuredPairs(probeRoot) {
		cp := filepath.Join(probeRoot, p.copy)
		hash, err := hex.DecodeString(p.sha)
		if err != nil || len(hash) != sha256.Size || !strings.HasPrefix(p.copy, "tmp\\") || strings.HasPrefix(p.original, "tmp\\") || paths[cp] != filepath.Join(probeRoot, p.original) {
			t.Fatal("invalid audited pair")
		}
		if _, err := checkCopy(t.Context(), probeRoot, paths[cp]); err == nil {
			t.Fatal("accepted canonical file")
		}
		total += p.size
	}
	if total != pair.size {
		t.Fatalf("manifest has %d bytes", total)
	}
	for _, bad := range []string{"tmp\\other.zip", "tmp\\example.zip:secret", "tmp\\subdir\\..\\example.zip", "tmp\\probes\\profiles\\EXTRA.parquet"} {
		if _, err := checkCopy(t.Context(), probeRoot, probeRoot+"\\"+bad); err == nil {
			t.Fatal("accepted unlisted path")
		}
	}
}

func probeFixture(t *testing.T) (string, probePair, time.Time) {
	t.Helper()
	root := t.TempDir()
	body := bytes.Repeat([]byte("probe"), 40000)
	sum := sha256.Sum256(body)
	pair := probePair{copy: "tmp\\test.zip", original: "historical\\source.zip", size: int64(len(body)), sha: hex.EncodeToString(sum[:])}
	for _, p := range []string{pair.copy, pair.original} {
		name := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root, pair, time.Now().Add(48 * time.Hour)
}

func TestProbeHoldsOriginal(t *testing.T) {
	root, pair, now := probeFixture(t)
	proof, err := verifyProbe(t.Context(), root, pair, now)
	if err != nil {
		t.Fatal(err)
	}
	defer proof.Close()
	if proof.Bytes != pair.size || proof.Allocated < proof.Bytes || proof.Updated <= 0 || proof.Original != filepath.Join(root, pair.original) || proof.SHA != pair.sha || proof.id.links != 1 {
		t.Fatal("incorrect proof")
	}
	if f, err := os.OpenFile(proof.Original, os.O_WRONLY, 0); err == nil {
		f.Close()
		t.Fatal("canonical file writable while committing")
	}
	if err := os.Rename(proof.Original, proof.Original+".other"); err == nil {
		t.Fatal("canonical file could be moved")
	}
	proof.Close()
	if f, err := os.OpenFile(proof.Original, os.O_WRONLY, 0); err != nil {
		t.Fatal(err)
	} else {
		f.Close()
	}
}

func TestProbeSameLengthUpdateInvalidatesFingerprint(t *testing.T) {
	for _, original := range []bool{false, true} {
		root, pair, now := probeFixture(t)
		initial, err := verifyProbe(t.Context(), root, pair, now)
		if err != nil {
			t.Fatal(err)
		}
		initial.Close()
		if (pairFingerprint{}).matches(initial.proof) {
			t.Fatal("empty proof accepted")
		}
		path := filepath.Join(root, pair.copy)
		if original {
			path = initial.Original
		}
		stat, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(25 * time.Millisecond)
		if err := os.WriteFile(path, bytes.Repeat([]byte("X"), int(pair.size)), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, stat.ModTime(), stat.ModTime()); err != nil {
			t.Fatal(err)
		}
		got, err := verifyKnownProbe(t.Context(), root, pair, now, initial.proof)
		got.Close()
		if err == nil {
			t.Fatal("reused a stale fingerprint with restored mtime")
		}
	}
}

func TestProbeRejectsChanges(t *testing.T) {
	for _, key := range []string{"missing", "replaced", "both", "ads", "original-ads", "link", "writer", "fresh", "cancel", "reparse"} {
		t.Run(key, func(t *testing.T) {
			root, pair, now := probeFixture(t)
			original := filepath.Join(root, pair.original)
			tmp := filepath.Join(root, pair.copy)
			ctx := t.Context()
			switch key {
			case "missing":
				if err := os.Rename(original, original+".moved"); err != nil {
					t.Fatal(err)
				}
			case "replaced", "both":
				change := bytes.Repeat([]byte("other"), 40000)
				if err := os.WriteFile(tmp, change, 0600); err != nil {
					t.Fatal(err)
				}
				if key == "both" {
					if err := os.WriteFile(original, change, 0600); err != nil {
						t.Fatal(err)
					}
				}
			case "ads", "original-ads":
				target := tmp
				if key == "original-ads" {
					target = original
				}
				if err := os.WriteFile(target+":extra", []byte("unmatched"), 0600); err != nil {
					t.Skip("alternate streams not supported")
				}
			case "link":
				if err := os.Link(tmp, tmp+".second"); err != nil {
					t.Skip("no hard links")
				}
			case "writer":
				f, err := os.OpenFile(tmp, os.O_WRONLY, 0)
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
			case "fresh":
				now = time.Now()
			case "cancel":
				next, cancel := context.WithCancel(ctx)
				cancel()
				ctx = next
			case "reparse":
				dir := filepath.Dir(tmp)
				if err := os.Rename(dir, dir+".old"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(dir+".old", dir); err != nil {
					// Directory junctions work on Windows without Developer Mode.
					junction := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), "/d", "/c", "mklink", "/J", "tmp", "tmp.old")
					junction.Dir = root
					if err := junction.Run(); err != nil {
						t.Skip("neither symlink nor junction available")
					}
				}
			}
			proof, err := verifyProbe(ctx, root, pair, now)
			defer proof.Close()
			if err == nil {
				t.Fatal("accepted unsafe pair")
			}
			if key == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatal("cancellation lost")
			}
			if key != "missing" {
				f, e := os.OpenFile(original, os.O_WRONLY, 0)
				if e != nil {
					t.Fatal("canonical handle leaked", e)
				}
				f.Close()
			}
		})
	}
}

func TestUserDeclaredCopies(t *testing.T) {
	root, pair, _ := probeFixture(t)
	if len(probeCopies(root)) != 0 {
		t.Fatal("unconfigured files should never be nominated")
	}
	useProfile(t, localProfile{Locations: []dataLocation{{Path: root, Copies: []copyRule{{pair.copy, pair.original, pair.sha, pair.size}}}}})
	for _, path := range []string{pair.copy, pair.original} {
		ageTestFile(t, filepath.Join(root, path))
	}
	items, partial := scanRecommendations(t.Context(), []Space{{Path: root, Kind: "external"}}, t.TempDir())
	if partial || len(items) != 1 || items[0].Original != filepath.Join(root, pair.original) || items[0].Bytes != pair.size {
		t.Fatalf("expected one verified pair: %+v", items)
	}
}
func ageTestFile(t *testing.T, path string) {
	t.Helper()
	then := time.Now().Add(-48 * time.Hour)
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	stamp := windows.NsecToFiletime(then.UnixNano())
	err = windows.SetFileTime(windows.Handle(file.Fd()), &stamp, &stamp, &stamp)
	file.Close()
	if err != nil {
		t.Fatal(err)
	}
}
