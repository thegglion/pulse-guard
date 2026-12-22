package main

import (
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

type RawProc struct {
	Launcher             bool
	PID, Parent          int
	Name, Exe, Cwd, Hint string
	Born                 int64  // Windows FILETIME
	RAM, Write, Read     uint64 // private resident bytes, cumulative I/O bytes
	CPU                  uint64 // kernel + user, in 100 ns units
}

type RawSystem struct {
	Total, Available uint64
	Procs            []RawProc
}

type procIdentity struct {
	pid  int
	born int64
}

type procPaths struct {
	exe, cwd, hint string
	launcher       bool
}

// Keep metadata only for the previous sample. PID reuse must invalidate it.
var winSampler struct {
	sync.Mutex
	buffer []byte
	paths  map[procIdentity]procPaths
}

var globalMemoryStatus = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

func sampleWindows() (RawSystem, error) {
	winSampler.Lock()
	defer winSampler.Unlock()
	var mem struct {
		size, load       uint32
		total, available uint64
		_                [5]uint64
	}
	mem.size = uint32(unsafe.Sizeof(mem))
	if ok, _, err := globalMemoryStatus.Call(uintptr(unsafe.Pointer(&mem))); ok == 0 {
		return RawSystem{}, err
	}
	if winSampler.buffer == nil {
		winSampler.buffer = make([]byte, 1<<20)
	}
	var used uint32
	for {
		b := winSampler.buffer
		err := windows.NtQuerySystemInformation(windows.SystemProcessInformation, unsafe.Pointer(&b[0]), uint32(len(b)), &used)
		if err == nil {
			break
		}
		nextSize := max(2*len(b), int(used)+65536)
		if err != windows.STATUS_INFO_LENGTH_MISMATCH || nextSize > 128<<20 {
			return RawSystem{}, err
		}
		winSampler.buffer = make([]byte, nextSize)
	}
	result := RawSystem{Total: mem.total, Available: mem.available, Procs: make([]RawProc, 0, len(winSampler.paths)+32)}
	user, _ := windows.GetCurrentProcessToken().GetTokenUser()
	next := make(map[procIdentity]procPaths, len(winSampler.paths)+32)
	const header = uint32(unsafe.Sizeof(windows.SYSTEM_PROCESS_INFORMATION{}))
	for offset := uint32(0); ; {
		if used > uint32(len(winSampler.buffer)) || used-offset < header {
			return RawSystem{}, errors.New("invalid Windows process snapshot")
		}
		row := (*windows.SYSTEM_PROCESS_INFORMATION)(unsafe.Pointer(&winSampler.buffer[offset]))
		if row.UniqueProcessID != 0 { // skip the idle pseudo-process
			id := procIdentity{int(row.UniqueProcessID), row.CreateTime}
			name := row.ImageName.String()
			paths, found := winSampler.paths[id]
			if !found && user != nil {
				paths = inspectProcessPaths(id, name, user.User.Sid)
			}
			next[id] = paths
			result.Procs = append(result.Procs, RawProc{
				PID: id.pid, Parent: int(row.InheritedFromUniqueProcessID), Born: id.born,
				Name: name, Exe: paths.exe, Cwd: paths.cwd, Hint: paths.hint, Launcher: paths.launcher,
				RAM:   uint64(max(0, row.WorkingSetPrivateSize)),
				Write: uint64(row.WriteTransferCount), Read: uint64(row.ReadTransferCount),
				CPU: uint64(row.UserTime + row.KernelTime),
			})
		}
		if row.NextEntryOffset == 0 {
			break
		}
		if row.NextEntryOffset < header || row.NextEntryOffset > used-offset {
			return RawSystem{}, errors.New("invalid Windows process offset")
		}
		offset += row.NextEntryOffset
	}
	winSampler.paths = next
	return result, nil
}

func sameProcessBirth(h windows.Handle, born int64) bool {
	var created, ended, kernel, user windows.Filetime
	return windows.GetProcessTimes(h, &created, &ended, &kernel, &user) == nil &&
		int64(created.HighDateTime)<<32|int64(created.LowDateTime) == born
}

func inspectProcessPaths(id procIdentity, name string, owner *windows.SID) procPaths {
	var paths procPaths
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(id.pid))
	if err != nil {
		return paths
	}
	defer windows.CloseHandle(h)

	if !sameProcessBirth(h, id.born) {
		return paths
	}
	var token windows.Token
	if windows.OpenProcessToken(h, windows.TOKEN_QUERY, &token) != nil {
		return paths
	}
	u, err := token.GetTokenUser()
	token.Close()
	if err != nil || !owner.Equals(u.User.Sid) {
		return paths
	}
	var image [1024]uint16
	n := uint32(len(image))
	if windows.QueryFullProcessImageName(h, 0, &image[0], &n) == nil {
		paths.exe = windows.UTF16ToString(image[:n])
	}

	host := strings.TrimSuffix(strings.ToLower(name), ".exe")
	switch host {
	case "node", "python", "pythonw", "python3", "py", "pwsh", "powershell", "bun", "deno", "dotnet", "java", "javaw":
		paths.cwd = workingDirectory(id)
		paths.hint = readScriptHint(h, host, paths.cwd)
		paths.hint, paths.launcher = strings.CutPrefix(paths.hint, "npx:")
	case "cmd", "go", "cargo", "uv", "bash", "ruby", "php":
		paths.cwd = workingDirectory(id)
	}
	return paths
}

// Windows does not expose a process's working directory in the process list.
// For same-user development runtimes read only the current directory fields,
// never the environment block. Skip inaccessible and WOW64 targets.
func workingDirectory(id procIdentity) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION|windows.PROCESS_VM_READ, false, uint32(id.pid))
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	var wow bool
	if !sameProcessBirth(h, id.born) || windows.IsWow64Process(h, &wow) != nil || wow {
		return ""
	}
	var basic windows.PROCESS_BASIC_INFORMATION
	if windows.NtQueryInformationProcess(h, windows.ProcessBasicInformation, unsafe.Pointer(&basic), uint32(unsafe.Sizeof(basic)), nil) != nil || basic.PebBaseAddress == nil {
		return ""
	}
	var params uintptr
	addr := uintptr(unsafe.Pointer(basic.PebBaseAddress)) + unsafe.Offsetof(windows.PEB{}.ProcessParameters)
	if windows.ReadProcessMemory(h, addr, (*byte)(unsafe.Pointer(&params)), unsafe.Sizeof(params), nil) != nil || params == 0 {
		return ""
	}
	var dir struct {
		length, maxLength uint16
		buf               uintptr
	}
	addr = params + unsafe.Offsetof(windows.RTL_USER_PROCESS_PARAMETERS{}.CurrentDirectory)
	if windows.ReadProcessMemory(h, addr, (*byte)(unsafe.Pointer(&dir)), unsafe.Sizeof(dir), nil) != nil ||
		dir.length == 0 || dir.length > dir.maxLength || dir.length%2 != 0 || dir.buf == 0 {
		return ""
	}
	buf := make([]uint16, dir.length/2)
	if windows.ReadProcessMemory(h, dir.buf, (*byte)(unsafe.Pointer(&buf[0])), uintptr(dir.length), nil) != nil {
		return ""
	}
	path := windows.UTF16ToString(buf)
	if !filepath.IsAbs(path) {
		return ""
	}
	return filepath.Clean(path)
}

// Parse only a bounded command line in memory. Neither argv nor flags enter
// the snapshot. Never search arbitrary arguments for script-like substrings.
func readScriptHint(h windows.Handle, host, cwd string) string {
	var buf [1024]uint64
	var n uint32
	if windows.NtQueryInformationProcess(h, windows.ProcessCommandLineInformation, unsafe.Pointer(&buf[0]), uint32(unsafe.Sizeof(buf)), &n) != nil ||
		n < uint32(unsafe.Sizeof(windows.NTUnicodeString{})) || n > uint32(unsafe.Sizeof(buf)) {
		return ""
	}
	cmd := (*windows.NTUnicodeString)(unsafe.Pointer(&buf[0]))
	args, err := windows.DecomposeCommandLine(cmd.String())
	clear(buf[:])
	if err != nil || len(args) < 2 {
		return ""
	}
	hint := scriptHint(host, cwd, args[1:])
	if host == "node" && strings.EqualFold(filepath.Base(args[1]), "npx-cli.js") && mcpPackage.MatchString(hint) {
		return "npx:" + hint
	}
	return hint
}

var moduleName = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*(\.[a-zA-Z_][a-zA-Z0-9_]*)*$`)
var mcpPackage = regexp.MustCompile(`^(@modelcontextprotocol/server-[a-z0-9-]+|@playwright/mcp|@upstash/context7-mcp|@anthropic-ai/mcp-server-[a-z0-9-]+|[a-z0-9-]+-mcp(?:-server)?)(?:@(?:latest|[0-9.]+))?$`)

func scriptHint(host, cwd string, args []string) string {
	var extensions string
	switch host {
	case "python", "pythonw", "python3", "py":
		extensions = "|.py|.pyw|.pyz|"
		for len(args) != 0 && strings.HasPrefix(args[0], "-") {
			switch args[0] {
			case "-u", "-B", "-O", "-OO", "-I", "-s", "-S", "-E", "-q", "-3":
				args = args[1:]
			case "-m":
				if len(args) > 1 && len(args[1]) <= 128 && moduleName.MatchString(args[1]) {
					return args[1]
				}
				return ""
			default:
				return ""
			}
		}
	case "node", "bun", "deno":
		extensions = "|.js|.cjs|.mjs|.ts|.tsx|.mts|.cts|"
		for len(args) > 0 && (strings.HasPrefix(args[0], "--env-file=") || args[0] == "--no-warnings" || args[0] == "--enable-source-maps" ||
			args[0] == "--experimental-strip-types" || (host != "node" && args[0] == "run")) {
			args = args[1:]
		}
	case "pwsh", "powershell":
		extensions = "|.ps1|"
	powershellFlags:
		for len(args) > 0 && strings.HasPrefix(args[0], "-") {
			switch strings.ToLower(args[0]) {
			case "-noprofile", "-nop", "-noninteractive", "-nologo", "-noexit":
				args = args[1:]
			case "-file", "-f":
				args = args[1:]
				break powershellFlags
			default:
				return ""
			}
		}
	case "dotnet":
		extensions = "|.dll|"
	case "java", "javaw":
		if len(args) == 0 || args[0] != "-jar" {
			return ""
		}
		args = args[1:]
		extensions = "|.jar|"
	default:
		return ""
	}
	if len(args) == 0 || strings.HasPrefix(args[0], "-") || len(args[0]) > 1024 ||
		!strings.Contains(extensions, "|"+strings.ToLower(filepath.Ext(args[0]))+"|") {
		return ""
	}
	path := filepath.Clean(args[0])
	if strings.HasPrefix(path, `\`) || strings.ContainsAny(strings.TrimPrefix(path, filepath.VolumeName(path)), ":?*|\"<>\r\n\t=") {
		return ""
	}
	if host == "node" {
		if strings.EqualFold(filepath.Base(path), "npx-cli.js") {
			tail := args[1:]
			if len(tail) > 0 && (tail[0] == "-y" || tail[0] == "--yes") {
				tail = tail[1:]
			}
			if len(tail) > 0 {
				if m := mcpPackage.FindStringSubmatch(tail[0]); m != nil {
					return m[1]
				}
			}
		}
		p := filepath.ToSlash(strings.ToLower(path))
		if i := strings.LastIndex(p, "/node_modules/"); i >= 0 {
			parts := strings.SplitN(p[i+len("/node_modules/"):], "/", 3)
			pkg := parts[0]
			if strings.HasPrefix(pkg, "@") && len(parts) > 1 {
				pkg += "/" + parts[1]
			}
			if m := mcpPackage.FindStringSubmatch(pkg); m != nil {
				return m[1]
			}
		}
	}
	if filepath.IsAbs(path) {
		return path
	}
	if cwd != "" && filepath.VolumeName(path) == "" {
		return filepath.Join(cwd, path)
	}
	return filepath.Base(path)
}
