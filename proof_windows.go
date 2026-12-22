package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Pairs come exclusively from the current user's explicit local rules.
type probePair struct {
	copy, original string
	size           int64
	sha            string
}

func configuredPairs(root string) []probePair {
	var result []probePair
	for _, rule := range location(root).Copies {
		result = append(result, probePair{rule.Copy, rule.Original, rule.Size, lower(rule.SHA)})
	}
	return result
}
func probeCopies(root string) map[string]string {
	paths := map[string]string{}
	for _, pair := range configuredPairs(root) {
		paths[filepath.Join(root, pair.copy)] = filepath.Join(root, pair.original)
	}
	return paths
}

var errProbeProof = errors.New("Не подтверждена безопасная копия. Проверьте файл и оригинал заново")

// Reuse a previous SHA result only during periodic discovery, for the
// same two file IDs, sizes, write times and NTFS change timestamps.
// Preview, user-triggered checks and commit always hash both files.
type pairFingerprint struct {
	src, tmp             recycleIdentity
	srcChange, tmpChange int64
}

func changeTime(f *os.File) int64 {
	var basic struct {
		Creation, Access, Write, Change int64
		Attributes, Pad                 uint32
	}
	if windows.GetFileInformationByHandleEx(windows.Handle(f.Fd()), windows.FileBasicInfo, (*byte)(unsafe.Pointer(&basic)), uint32(unsafe.Sizeof(basic))) != nil {
		return 0
	}
	return basic.Change
}
func (p pairFingerprint) matches(old pairFingerprint) bool {
	return p.srcChange > 0 && p.tmpChange > 0 && p == old
}

// A successful proof keeps the canonical file open without write or
// delete sharing. A commit must retain this proof through the Shell call.
type CopyCheck struct {
	proof                     pairFingerprint
	Bytes, Allocated, Updated int64
	Original, SHA             string
	id                        recycleIdentity
	keep                      *os.File
}

func (c CopyCheck) Close() {
	if c.keep != nil {
		_ = c.keep.Close()
	}
}

func checkCopy(ctx context.Context, root, path string) (CopyCheck, error) {
	return checkKnownCopy(ctx, root, path, pairFingerprint{})
}
func checkKnownCopy(ctx context.Context, root, path string, prior pairFingerprint) (CopyCheck, error) {
	for _, pair := range configuredPairs(root) {
		if path == filepath.Join(root, pair.copy) {
			return verifyKnownProbe(ctx, root, pair, time.Now(), prior)
		}
	}
	return CopyCheck{}, errProbeProof
}

func verifyProbe(ctx context.Context, root string, pair probePair, now time.Time) (CopyCheck, error) {
	return verifyKnownProbe(ctx, root, pair, now, pairFingerprint{})
}
func verifyKnownProbe(ctx context.Context, root string, pair probePair, now time.Time, prior pairFingerprint) (CopyCheck, error) {
	if err := ctx.Err(); err != nil {
		return CopyCheck{}, err
	}
	if pair.size <= 0 || pair.size > 32<<20 || !filepath.IsLocal(pair.copy) || !filepath.IsLocal(pair.original) {
		return CopyCheck{}, errProbeProof
	}
	original := filepath.Join(root, pair.original)
	cutoff := now.Add(-24 * time.Hour)
	src, srcID, _, err := probeOpen(original, pair.size, cutoff)
	if err != nil {
		return CopyCheck{}, err
	}
	success := false
	defer func() {
		if !success {
			src.Close()
		}
	}()
	tmp, id, alloc, err := probeOpen(filepath.Join(root, pair.copy), pair.size, cutoff)
	if err != nil {
		return CopyCheck{}, err
	}
	defer tmp.Close()
	if srcID.volume != id.volume || (srcID.high == id.high && srcID.low == id.low) {
		return CopyCheck{}, errProbeProof
	}
	proof := pairFingerprint{srcID, id, changeTime(src), changeTime(tmp)}
	if !proof.matches(prior) {
		buf := make([]byte, 128<<10)
		for _, f := range []*os.File{src, tmp} {
			h := sha256.New()
			var count int64
			for {
				if err := ctx.Err(); err != nil {
					return CopyCheck{}, err
				}
				n, e := f.Read(buf)
				count += int64(n)
				if count > pair.size {
					return CopyCheck{}, errProbeProof
				}
				h.Write(buf[:n])
				if e == io.EOF {
					break
				}
				if e != nil || n == 0 {
					return CopyCheck{}, errProbeProof
				}
			}
			if count != pair.size || hex.EncodeToString(h.Sum(nil)) != pair.sha {
				return CopyCheck{}, errProbeProof
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return CopyCheck{}, err
	}
	success = true
	return CopyCheck{proof: proof, Bytes: pair.size, Allocated: alloc, Updated: id.modified.Nanoseconds() / 1e9, Original: original, SHA: pair.sha, id: id, keep: src}, nil
}

// Open the entire drive-relative path without traversing any reparse
// points, then verify the resolved path and metadata on that same handle.
func probeOpen(path string, size int64, cutoff time.Time) (*os.File, recycleIdentity, int64, error) {
	var zero recycleIdentity
	if len(path) < 4 || len(filepath.VolumeName(path)) != 2 || !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.ContainsAny(path[3:], ":\x00") {
		return nil, zero, 0, errProbeProof
	}
	drive, err := windows.UTF16PtrFromString(path[:3])
	if err != nil || windows.GetDriveType(drive) != windows.DRIVE_FIXED {
		return nil, zero, 0, errProbeProof
	}
	root, err := windows.CreateFile(drive, windows.FILE_TRAVERSE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, zero, 0, errProbeProof
	}
	defer windows.CloseHandle(root)
	name, err := windows.NewNTUnicodeString(path[3:])
	if err != nil {
		return nil, zero, 0, errProbeProof
	}
	attr := windows.OBJECT_ATTRIBUTES{RootDirectory: root, ObjectName: name, Attributes: windows.OBJ_DONT_REPARSE}
	attr.Length = uint32(unsafe.Sizeof(attr))
	var h windows.Handle
	var status windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(&h, windows.FILE_READ_ATTRIBUTES|windows.FILE_READ_DATA|windows.SYNCHRONIZE, &attr, &status, nil, 0, windows.FILE_SHARE_READ, windows.FILE_OPEN, windows.FILE_OPEN_NO_RECALL|windows.FILE_NON_DIRECTORY_FILE|windows.FILE_SYNCHRONOUS_IO_NONALERT|windows.FILE_SEQUENTIAL_ONLY, 0, 0)
	if err != nil {
		return nil, zero, 0, errProbeProof
	}
	var final [1024]uint16
	n, err := windows.GetFinalPathNameByHandle(h, &final[0], uint32(len(final)), 0)
	if err != nil || n >= uint32(len(final)) || !strings.EqualFold(strings.TrimPrefix(windows.UTF16ToString(final[:n]), "\\\\?\\"), path) {
		windows.CloseHandle(h)
		return nil, zero, 0, errProbeProof
	}
	id, alloc, err := probeInfo(h, size, cutoff)
	if err != nil {
		windows.CloseHandle(h)
		return nil, zero, 0, err
	}
	return os.NewFile(uintptr(h), path), id, alloc, nil
}

func probeInfo(h windows.Handle, size int64, cutoff time.Time) (recycleIdentity, int64, error) {
	var zero recycleIdentity
	var meta windows.ByHandleFileInformation
	const rejected = windows.FILE_ATTRIBUTE_READONLY | windows.FILE_ATTRIBUTE_HIDDEN | windows.FILE_ATTRIBUTE_SYSTEM | windows.FILE_ATTRIBUTE_DIRECTORY | windows.FILE_ATTRIBUTE_REPARSE_POINT | windows.FILE_ATTRIBUTE_SPARSE_FILE | windows.FILE_ATTRIBUTE_OFFLINE | windows.FILE_ATTRIBUTE_COMPRESSED | windows.FILE_ATTRIBUTE_ENCRYPTED
	if windows.GetFileInformationByHandle(h, &meta) != nil || meta.FileAttributes&rejected != 0 || meta.CreationTime.Nanoseconds() > cutoff.UnixNano() || meta.LastWriteTime.Nanoseconds() > cutoff.UnixNano() {
		return zero, 0, errProbeProof
	}
	id, err := recycleHandleIdentity(h)
	if err != nil || id.links != 1 || id.sizeHigh != 0 || int64(id.sizeLow) != size {
		return zero, 0, errProbeProof
	}
	// FILE_STREAM_INFO: require exactly the unnamed data stream. A hash of
	// the primary stream cannot establish equivalence of extra streams.
	var stream struct {
		Next, NameLength uint32
		Size, Allocation int64
		Name             [40]uint16
	}
	if windows.GetFileInformationByHandleEx(h, windows.FileStreamInfo, (*byte)(unsafe.Pointer(&stream)), uint32(unsafe.Sizeof(stream))) != nil ||
		stream.Next != 0 || stream.NameLength != 14 || stream.Size != size || windows.UTF16ToString(stream.Name[:7]) != "::$DATA" {
		return zero, 0, errProbeProof
	}
	// Sparse and compressed files are excluded, so use AllocationSize.
	var standard struct {
		Allocation, Size         int64
		Links                    uint32
		DeletePending, Directory uint8
	}
	if windows.GetFileInformationByHandleEx(h, windows.FileStandardInfo, (*byte)(unsafe.Pointer(&standard)), uint32(unsafe.Sizeof(standard))) != nil ||
		standard.Size != size || standard.Links != 1 || standard.DeletePending != 0 || standard.Directory != 0 {
		return zero, 0, errProbeProof
	}
	alloc := standard.Allocation
	if alloc <= 0 || alloc > 64<<20 {
		return zero, 0, errProbeProof
	}
	return id, alloc, nil
}
