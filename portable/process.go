//go:build darwin || linux

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"pulse/internal/shield"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

func processInfo(procs []Process, network bool) (int, bool) {
	cwd := map[int]string{}
	sock := map[string]bool{}
	conns := map[int]int{}
	ok := false
	if runtime.GOOS == "darwin" {
		parse := func(out string, net bool) {
			pid := 0
			for _, line := range strings.Split(out, "\n") {
				if len(line) < 2 {
					continue
				}
				switch line[0] {
				case 'p':
					pid = int(number(line[1:]))
				case 'n':
					if net {
						conns[pid]++
					} else {
						cwd[pid] = line[1:]
					}
				}
			}
		}
		parse(cmd("/usr/sbin/lsof", "-nP", "-a", "-u", strconv.Itoa(os.Getuid()), "-d", "cwd", "-Fpn"), false)
		if network {
			out := cmd("/usr/sbin/lsof", "-nP", "-iTCP", "-sTCP:ESTABLISHED", "-Fpn")
			parse(out, true)
			ok = out != ""
		}
	} else if network {
		for _, file := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
			b, e := os.ReadFile(file)
			if e != nil {
				continue
			}
			ok = true
			for _, line := range strings.Split(string(b), "\n") {
				a := strings.Fields(line)
				if len(a) > 9 && a[3] == "01" {
					sock["socket:["+a[9]+"]"] = true
				}
			}
		}
	}
	roots := projects()
	count := 0
	for i := range procs {
		p := &procs[i]
		if runtime.GOOS == "linux" {
			dir := "/proc/" + strconv.Itoa(p.PID)
			cwd[p.PID], _ = os.Readlink(dir + "/cwd")
			if b, e := os.ReadFile(dir + "/io"); e == nil {
				for _, line := range strings.Split(string(b), "\n") {
					if s, yes := strings.CutPrefix(line, "write_bytes:"); yes {
						p.Write = number(s)
					}
				}
			}
			if network && len(sock) > 0 {
				f, e := os.Open(dir + "/fd")
				if e == nil {
					entries, _ := f.Readdirnames(1024)
					f.Close()
					for _, fd := range entries {
						target, _ := os.Readlink(dir + "/fd/" + fd)
						if sock[target] {
							conns[p.PID]++
						}
					}
				}
			}
		}
		p.TCP = conns[p.PID]
		count += p.TCP
		name := strings.ToLower(p.Name)
		if strings.Contains(name, "codex") {
			p.Group = "Codex"
		} else if strings.Contains(name, "mcp") {
			p.Group = "MCP"
		}
		if p.PID == os.Getpid() {
			p.Group = "Pulse"
		}
		best := 0
		for _, root := range roots {
			if len(root) > best && under(cwd[p.PID], root) {
				best = len(root)
				p.Group = filepath.Base(root)
			}
		}
	}
	return count, ok
}
func sample(home string) {
	last := map[int]Process{}
	wasAway := false
	high := 0
	prior := int64(0)
	alert := false
	var r Report
	r.GPU = -1
	r.CPU = -1
	r.Idle = -1
	for step := 0; ; step++ {
		metrics(&r, step)
		o := options()
		procs := processes()
		network := step%3 == 0 && !o.Paused
		total, seen := processInfo(procs, network)
		if network {
			guard.Lock()
			if !seen {
				total = -1
			}
			guard.view.Connections = total
			guard.Unlock()
		}
		r.At = time.Now().Unix()
		r.Count = len(procs)
		r.Codex = 0
		next := map[int]Process{}
		away := r.Idle >= 300
		state.Lock()
		state.r.Idle = r.Idle
		state.Unlock()
		if away != wasAway {
			if away {
				record("away", "Начало простоя", 0)
			} else if r.Idle >= 0 {
				record("away", "Возврат к компьютеру", 0)
			}
		}
		added := 0
		for i := range procs {
			p := &procs[i]
			prev, exists := last[p.PID]
			if strings.Contains(strings.ToLower(p.Name), "codex") {
				r.Codex++
			}
			same := exists && prev.Name == p.Name
			if same {
				p.Peak = max(prev.Peak, p.RAM)
				if p.Write > prev.Write {
					p.Rate = (p.Write - prev.Write) / uint64(max(1, r.At-prior))
				}
				if !network {
					p.TCP = prev.TCP
				}
			} else {
				p.Peak = p.RAM
			}
			if !o.Paused && step > 0 && added < 24 {
				if !same {
					if parent, ok := last[p.parent]; ok && shield.BrowserChild(parent.Name, p.Name) {
						record("browser", "Браузер запустил командный процесс · "+parent.Name+" → "+p.Name, 1)
					}
					launchRisk(*p, away)
				}
				if !same && (away || p.Group != "") {
					record("launch", fmt.Sprintf("Запуск · %s · PID %d", p.Name, p.PID), 0)
					added++
				}
				if network && p.TCP > prev.TCP && (away || p.TCP-prev.TCP >= 10) {
					level := 0
					if away && p.TCP-prev.TCP >= 8 {
						level = 1
					}
					record("network", fmt.Sprintf("TCP · %s · PID %d · %d соединений", p.Name, p.PID, p.TCP), level)
					added++
				}
			}
			next[p.PID] = *p
		}
		if !o.Paused {
			for pid, p := range last {
				if _, ok := next[pid]; !ok && (wasAway || p.Group != "") && added < 24 {
					record("exit", fmt.Sprintf("Завершение · %s · PID %d", p.Name, pid), 0)
					added++
				}
			}
			if away && (r.CPU >= 60 || r.GPU >= 70) {
				high++
				if high == 3 {
					record("load", fmt.Sprintf("Высокая нагрузка в простое · CPU %.0f%% · GPU %.0f%%", r.CPU, r.GPU), 1)
				}
			} else {
				if high >= 3 && !away && r.Idle >= 0 && r.CPU >= 0 && r.CPU < 60 && r.GPU < 70 {
					record("load", "Нагрузка снизилась при возвращении", 1)
				}
				high = 0
			}
		}
		low := r.Total > 0 && (r.Total-r.RAM)*100/r.Total < uint64(o.RAMFree)
		for _, d := range r.Disks {
			if d.Total > 0 && 100*(1-float64(d.Used)/float64(d.Total)) < float64(o.DiskFree) {
				low = true
			}
		}
		if low && !alert {
			record("reserve", "Мало свободной памяти или места на диске", 1)
		}
		alert = low
		if step%360 == 0 {
			go collectCodex(home)
		}
		wasAway = away
		last = next
		prior = r.At
		sort.Slice(procs, func(i, j int) bool { return procs[i].RAM > procs[j].RAM })
		r.Top = procs[:min(len(procs), 20)]
		r.All = procs
		state.Lock()
		old := state.r
		r.Platform = runtime.GOOS
		r.Projects = old.Projects
		r.Files = old.Files
		r.Size = old.Size
		r.Sessions = old.Sessions
		r.Skipped = old.Skipped
		state.r = r
		state.Unlock()
		time.Sleep(5 * time.Second)
	}
}
