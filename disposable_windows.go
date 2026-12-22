package main

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math/bits"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A recommendation for a complete, verified directory. Allocated estimates
// the file data only, after the user later empties the Windows Recycle Bin.
type CacheCheck struct {
	Bytes, Allocated, Files, Updated int64
	Reason                           string
}

var errCacheUnknown = errors.New("Не удалось подтвердить, что кэш можно восстановить по исходным файлам")

func disposableName(name string) bool { return name == "__pycache__" || name == ".pytest_cache" }

func cacheCandidatePath(s Space, path string) bool {
	if !disposableName(base(path)) || len(s.Path) <= 3 || catalogPath(s.Path) != s.Path || catalogPath(path) != path || !strings.HasPrefix(lower(path), lower(s.Path)+"\\") {
		return false
	}
	if s.Kind != "project" && s.Kind != "external" {
		return false
	}
	if s.Kind == "external" {
		allowed := false
		for _, rel := range location(s.Path).Caches {
			if strings.EqualFold(filepath.Join(s.Path, rel), path) {
				allowed = true
				break
			}
		}
		if !allowed {
			return false
		}
	}
	for _, part := range strings.Split(lower(filepath.Dir(path)), "\\") {
		if diskFolder(part) != "" || strings.HasPrefix(part, ".env") {
			return false
		}
		switch part {
		case "env", "venvs", "envs", ".tox", ".nox", "conda", "site-packages", "dist-packages", "__pypackages__", "pip", "backup", "backups", "releases", "archive", "archives", ".git", ".ssh", ".codex", ".agents", "_npx", "pulsemcpruntime", "pulsecodex":
			return false
		}
	}
	return diskLocalDir(path)
}

// FILE_STREAM_INFO has a variable-length UTF-16 stream name. A single
// unnamed data stream is the only acceptable result for a regular file.
// A plain NTFS directory has no data stream at all.
func cacheNoExtraStreams(h windows.Handle, dir bool) bool {
	var info struct {
		Next, Length     uint32
		Bytes, Allocated int64
		Name             [264]uint16
	}
	err := windows.GetFileInformationByHandleEx(h, windows.FileStreamInfo, (*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	if dir {
		return err == windows.ERROR_HANDLE_EOF
	}
	return err == nil && info.Next == 0 && info.Length == 14 && windows.UTF16ToString(info.Name[:7]) == "::$DATA"
}

type cacheObject struct {
	*os.File
	size, allocated int64
	modified        time.Time
}

// Inspect one handle throughout. Don't read streams or contents until the
// handle matches its canonical path, contains no reparse point and is local.
func inspectCacheObject(path string, dir, source bool) (cacheObject, error) {
	var empty cacheObject
	name, err := windows.UTF16FromString(path)
	if err != nil || len(name) > windows.MAX_PATH {
		return empty, errCacheUnknown
	}
	share := uint32(0)
	if dir || source {
		share = windows.FILE_SHARE_READ
	}
	h, err := windows.CreateFile(&name[0], windows.GENERIC_READ, share, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_NO_RECALL, 0)
	if err != nil {
		return empty, errCacheUnknown
	}
	accepted := false
	defer func() {
		if !accepted {
			windows.CloseHandle(h)
		}
	}()
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &info) != nil || (info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0) != dir ||
		info.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_SYSTEM|windows.FILE_ATTRIBUTE_ENCRYPTED|windows.FILE_ATTRIBUTE_OFFLINE|windows.FILE_ATTRIBUTE_SPARSE_FILE) != 0 ||
		!source && info.FileAttributes&windows.FILE_ATTRIBUTE_READONLY != 0 || !dir && info.NumberOfLinks != 1 {
		return empty, errCacheUnknown
	}
	var real [1024]uint16
	n, err := windows.GetFinalPathNameByHandle(h, &real[0], uint32(len(real)), 0)
	if err != nil || n >= uint32(len(real)) || !strings.EqualFold(strings.TrimPrefix(windows.UTF16ToString(real[:n]), "\\\\?\\"), path) || !cacheNoExtraStreams(h, dir) {
		return empty, errCacheUnknown
	}
	obj := cacheObject{size: int64(info.FileSizeHigh)<<32 | int64(info.FileSizeLow), modified: time.Unix(0, info.LastWriteTime.Nanoseconds())}
	// Copying an old cache can preserve the original last-write timestamp.
	// Apply the age threshold to creation as well, but keep the precise
	// source mtime for timestamp-based CPython headers.
	if created := time.Unix(0, info.CreationTime.Nanoseconds()); !source && created.After(obj.modified) {
		obj.modified = created
	}
	if !dir && !source {
		var standard struct {
			Allocated, Bytes  int64
			Links             uint32
			Delete, Directory uint8
		}
		if windows.GetFileInformationByHandleEx(h, windows.FileStandardInfo, (*byte)(unsafe.Pointer(&standard)), uint32(unsafe.Sizeof(standard))) != nil || standard.Delete != 0 || standard.Bytes != obj.size {
			return empty, errCacheUnknown
		}
		obj.allocated = standard.Allocated
		if info.FileAttributes&windows.FILE_ATTRIBUTE_COMPRESSED != 0 {
			var compressed [2]uint64
			if windows.GetFileInformationByHandleEx(h, windows.FileCompressionInfo, (*byte)(unsafe.Pointer(&compressed[0])), uint32(unsafe.Sizeof(compressed))) != nil {
				return empty, errCacheUnknown
			}
			obj.allocated = int64(compressed[0])
		}
		if obj.allocated < 0 || obj.allocated > 64<<20 {
			return empty, errCacheUnknown
		}
	}
	obj.File = os.NewFile(uintptr(h), path)
	accepted = obj.File != nil
	if !accepted {
		return empty, errCacheUnknown
	}
	return obj, nil
}

// Match CPython's checked-source PEP 552 header. The hash is SipHash-1-3
// keyed by the four-byte pyc magic and zero. Never import or execute a pyc.
func pycSourceHash(magic uint32, src []byte) uint64 {
	a, b := uint64(0x736f6d6570736575)^uint64(magic), uint64(0x646f72616e646f6d)
	c, d := uint64(0x6c7967656e657261)^uint64(magic), uint64(0x7465646279746573)
	round := func() {
		a += b
		c += d
		b = bits.RotateLeft64(b, 13) ^ a
		d = bits.RotateLeft64(d, 16) ^ c
		a = bits.RotateLeft64(a, 32)
		a += d
		c += b
		b = bits.RotateLeft64(b, 17) ^ c
		d = bits.RotateLeft64(d, 21) ^ a
		c = bits.RotateLeft64(c, 32)
	}
	absorb := func(word uint64) {
		d ^= word
		round()
		a ^= word
	}
	tail := uint64(len(src)) << 56
	for len(src) >= 8 {
		absorb(binary.LittleEndian.Uint64(src))
		src = src[8:]
	}
	for i, v := range src {
		tail |= uint64(v) << (8 * i)
	}
	absorb(tail)
	c ^= 0xff
	round()
	round()
	round()
	return a ^ b ^ c ^ d
}

var pycFile = regexp.MustCompile("^([A-Za-z_][A-Za-z0-9_]*)\\.cpython-(31[1-4])(?:\\.opt-[12]|-pytest-[0-9]+\\.[0-9]+\\.[0-9]+)?\\.pyc$")
var pycMagic = map[string]uint16{"311": 3495, "312": 3531, "313": 3571, "314": 3627}

func verifyBytecode(parent, name string, pyc cacheObject, budget *int64) bool {
	match := pycFile.FindStringSubmatch(name)
	var header [17]byte
	le := binary.LittleEndian
	if match == nil || pyc.size < 64 || pyc.size > 8<<20 {
		return false
	}
	if _, err := io.ReadFull(pyc.File, header[:]); err != nil || le.Uint16(header[:]) != pycMagic[match[2]] || header[2] != 13 || header[3] != 10 || header[16]&0x7f != 'c' {
		return false
	}
	source, err := inspectCacheObject(filepath.Join(parent, match[1]+".py"), false, true)
	if err != nil {
		return false
	}
	defer source.Close()
	if source.size < 0 || source.size > 2<<20 {
		return false
	}
	switch le.Uint32(header[4:]) {
	case 0:
		return le.Uint32(header[8:]) == uint32(source.modified.Unix()) && le.Uint32(header[12:]) == uint32(source.size)
	case 3:
		*budget -= source.size
		if *budget < 0 {
			return false
		}
		data, err := io.ReadAll(io.LimitReader(source.File, source.size+1))
		return err == nil && int64(len(data)) == source.size && pycSourceHash(le.Uint32(header[:]), data) == le.Uint64(header[8:])
	}
	return false
}

// Only the unmodified stock pytest markers, the list of collected tests
// and empty failure state. Custom cache keys may hold unique user data.
var pytestMarkerHashes = map[string]string{
	"CACHEDIR.TAG": "37dc88ef9a0abeddbe81053a6dd8fdfb13afb613045ea1eb4a5c815a74a3bde4",
	".gitignore":   "3ed731b65d06150c138e2dadb0be0697550888a6b47eb8c45ecc9adba8b8e9bd",
	"README.md":    "73fd6fccdd802c419a6b2d983d6c3173b7da97558ac4b589edec2dfe443db9ad",
}

func verifyPytest(ctx context.Context, parent, rel string, f cacheObject) bool {
	want, marker := pytestMarkerHashes[rel]
	if !marker && rel != "v\\cache\\lastfailed" && rel != "v\\cache\\nodeids" {
		return false
	}
	if f.size < 1 || f.size > 1<<20 {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(f.File, f.size+1))
	if err != nil || int64(len(data)) != f.size {
		return false
	}
	if marker {
		digest := sha256.Sum256(data)
		return hex.EncodeToString(digest[:]) == want
	}
	if rel == "v\\cache\\lastfailed" {
		return strings.TrimSpace(string(data)) == "{}"
	}
	var nodes []string
	if json.Unmarshal(data, &nodes) != nil || len(nodes) == 0 || len(nodes) > 10000 {
		return false
	}
	seen := map[string]bool{}
	for _, node := range nodes {
		if ctx.Err() != nil {
			return false
		}
		id, test, ok := strings.Cut(node, "::")
		if !ok || test == "" || strings.ContainsAny(id, "\\:\x00") || !strings.HasSuffix(id, ".py") || !filepath.IsLocal(id) || filepath.ToSlash(filepath.Clean(id)) != id {
			return false
		}
		if seen[id] {
			continue
		}
		path := filepath.Join(parent, id)
		if len(seen) >= 256 || !diskLocalDir(filepath.Dir(path)) {
			return false
		}
		source, err := inspectCacheObject(path, false, true)
		if err != nil {
			return false
		}
		source.Close()
		seen[id] = true
	}
	return true
}

func checkDisposable(ctx context.Context, s Space, path string, now time.Time) (CacheCheck, error) {
	var zero, result CacheCheck
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if !cacheCandidatePath(s, path) {
		return zero, errCacheUnknown
	}
	pytest := base(path) == ".pytest_cache"
	parent := filepath.Dir(path)
	budget := int64(16 << 20)
	limit := now.Add(-24 * time.Hour)
	verified := map[string]bool{}
	pending := []string{""}
	for len(pending) > 0 {
		rel := pending[0]
		pending = pending[1:]
		dir, err := inspectCacheObject(filepath.Join(path, rel), true, false)
		if err != nil {
			return zero, err
		}
		defer dir.Close() // at most three known directories
		if dir.modified.After(limit) {
			return zero, errCacheUnknown
		}
		result.Updated = max(result.Updated, dir.modified.Unix())
		entries, err := dir.ReadDir(257)
		if err != nil || len(entries) == 0 || len(entries) > 256 {
			return zero, errCacheUnknown
		}
		for _, e := range entries {
			if err := ctx.Err(); err != nil {
				return zero, err
			}
			leaf := filepath.Join(rel, e.Name())
			if e.IsDir() && pytest && (leaf == "v" || leaf == "v\\cache") {
				pending = append(pending, leaf)
				continue
			}
			if e.IsDir() || e.Type()&os.ModeSymlink != 0 || !filepath.IsLocal(e.Name()) || strings.ContainsAny(e.Name(), ":/\\") || strings.TrimRight(e.Name(), " .") != e.Name() {
				return zero, errCacheUnknown
			}
			f, err := inspectCacheObject(filepath.Join(path, leaf), false, false)
			if err != nil {
				return zero, err
			}
			ok := false
			if !f.modified.After(limit) && f.size >= 0 && f.size+result.Bytes <= 32<<20 {
				if pytest {
					ok = verifyPytest(ctx, parent, leaf, f)
				} else {
					ok = verifyBytecode(parent, leaf, f, &budget)
				}
			}
			f.Close()
			if !ok {
				return zero, errCacheUnknown
			}
			result.Files++
			result.Bytes += f.size
			result.Allocated += f.allocated
			result.Updated = max(result.Updated, f.modified.Unix())
			verified[leaf] = true
		}
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if result.Files == 0 {
		return zero, errCacheUnknown
	}
	result.Reason = "Байткод Python старше суток. Для каждого файла проверен исходник .py. Кэш создаётся заново при импорте."
	if pytest {
		for name := range pytestMarkerHashes {
			if !verified[name] {
				return zero, errCacheUnknown
			}
		}
		if !verified["v\\cache\\nodeids"] {
			return zero, errCacheUnknown
		}
		result.Reason = "Штатный кэш pytest старше суток. Файлы тестов на месте, список падений пуст. Список тестов обновится при следующем запуске."
	}
	return result, nil
}
