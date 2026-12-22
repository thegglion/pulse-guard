package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var before, beforeIdle uint64

func metrics(r *Report, step int) {
	r.CPU = -1
	b, _ := os.ReadFile("/proc/stat")
	f := strings.Fields(strings.SplitN(string(b), "\n", 2)[0])
	if len(f) >= 9 {
		var sum uint64
		for _, v := range f[1:9] {
			sum += number(v)
		}
		idle := number(f[4]) + number(f[5])
		if before > 0 && sum > before && idle >= beforeIdle {
			r.CPU = percent(100 - 100*float64(idle-beforeIdle)/float64(sum-before))
		}
		before, beforeIdle = sum, idle
	}
	b, _ = os.ReadFile("/proc/meminfo")
	mem := map[string]uint64{}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) > 1 {
			mem[f[0]] = number(f[1]) * 1024
		}
	}
	r.Total = mem["MemTotal:"]
	avail, ok := mem["MemAvailable:"]
	if !ok {
		avail = mem["MemFree:"] + mem["Cached:"] + mem["Buffers:"]
	}
	r.RAM = r.Total - min(avail, r.Total)
	r.Idle = -1
	if os.Getenv("DISPLAY") != "" && os.Getenv("XDG_SESSION_TYPE") != "wayland" {
		if v, e := strconv.ParseInt(strings.TrimSpace(cmd("/usr/bin/xprintidle")), 10, 64); e == nil {
			r.Idle = v / 1000
		}
	}
	if r.Idle < 0 && os.Getenv("XDG_SESSION_ID") != "" {
		s := cmd("/usr/bin/loginctl", "show-session", "self", "-p", "IdleHint", "-p", "IdleSinceHint")
		if strings.Contains(s, "IdleHint=yes") {
			for _, line := range strings.Fields(s) {
				if value, ok := strings.CutPrefix(line, "IdleSinceHint="); ok && number(value) > 0 {
					r.Idle = max(0, time.Now().Unix()-int64(number(value)/1000000))
				}
			}
		} else if strings.Contains(s, "IdleHint=no") {
			r.Idle = 0
		}
	}
	if step%3 == 0 {
		r.GPU = -1
		paths, _ := filepath.Glob("/sys/class/drm/card*/device/gpu_busy_percent")
		for _, p := range paths {
			v, e := os.ReadFile(p)
			if e == nil {
				r.GPU = max(r.GPU, percent(float64(number(string(v)))))
			}
		}
		if r.GPU < 0 {
			for _, v := range strings.Fields(cmd("/usr/bin/nvidia-smi", "--query-gpu=utilization.gpu", "--format=csv,noheader,nounits")) {
				if n, e := strconv.Atoi(v); e == nil {
					r.GPU = max(r.GPU, percent(float64(n)))
				}
			}
		}
	}
	if step%2 == 0 {
		r.Disks = mounts()
	}
}
func mounts() []Disk {
	var out []Disk
	if d, ok := disk("/", "/"); ok {
		out = append(out, d)
	}
	b, _ := os.ReadFile("/proc/self/mountinfo")
	lines := strings.Split(string(b), "\n")
	seen := map[string]bool{}
	for _, line := range lines {
		a := strings.Fields(line)
		if len(a) > 4 && a[4] == "/" {
			seen[a[2]] = true
		}
	}
	for _, line := range lines {
		left, right, _ := strings.Cut(line, " - ")
		a := strings.Fields(left)
		src := strings.Fields(right)
		if len(a) < 5 || len(src) < 2 || !strings.HasPrefix(src[1], "/dev/") || seen[a[2]] || strings.HasPrefix(a[4], "/snap/") || strings.HasPrefix(src[1], "/dev/loop") {
			continue
		}
		p := strings.NewReplacer("\\040", " ", "\\011", "\t", "\\134", "\\").Replace(a[4])
		if d, ok := disk(p, filepath.Base(p)); ok {
			out = append(out, d)
			seen[a[2]] = true
		}
	}
	return out
}
func processes() []Process {
	var out []Process
	paths, _ := filepath.Glob("/proc/[0-9]*/status")
	for _, p := range paths {
		b, e := os.ReadFile(p)
		if e != nil {
			continue
		}
		proc := Process{PID: int(number(filepath.Base(filepath.Dir(p))))}
		for _, line := range strings.Split(string(b), "\n") {
			if s, ok := strings.CutPrefix(line, "Name:"); ok {
				proc.Name = strings.TrimSpace(s)
			}
			if s, ok := strings.CutPrefix(line, "PPid:"); ok {
				proc.parent = int(number(strings.TrimSpace(s)))
			}
			if s, ok := strings.CutPrefix(line, "VmRSS:"); ok {
				v := strings.Fields(s)
				if len(v) > 0 {
					proc.RAM = number(v[0]) * 1024
				}
				break
			}
		}
		if proc.Name != "" {
			out = append(out, proc)
		}
	}
	return out
}
