package main

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var utilization = regexp.MustCompile(`"Device Utilization %"\s*=\s*([0-9]+)`)
var idlePattern = regexp.MustCompile(`"HIDIdleTime"\s*=\s*([0-9]+)`)
var cpuIdle = regexp.MustCompile(`([0-9.]+)% idle`)

func metrics(r *Report, step int) {
	r.CPU = -1
	matches := cpuIdle.FindAllStringSubmatch(cmd("/usr/bin/top", "-l", "2", "-s", "1", "-n", "0"), -1)
	if len(matches) > 0 {
		v, e := strconv.ParseFloat(matches[len(matches)-1][1], 64)
		if e == nil {
			r.CPU = percent(100 - v)
		}
	}
	total := number(cmd("/usr/sbin/sysctl", "-n", "hw.memsize"))
	stat := strings.Split(cmd("/usr/bin/vm_stat"), "\n")
	var size, avail uint64
	for _, s := range strings.Fields(stat[0]) {
		if n := number(s); n >= 4096 {
			size = n
		}
	}
	for _, line := range stat {
		key, v, _ := strings.Cut(line, ":")
		switch key {
		case "Pages free", "Pages inactive", "Pages speculative":
			avail += number(strings.TrimSuffix(strings.TrimSpace(v), "."))
		}
	}
	r.Total = 0
	r.RAM = 0
	if size > 0 && avail*size <= total {
		r.Total = total
		r.RAM = total - avail*size
	}
	r.Idle = -1
	if m := idlePattern.FindStringSubmatch(cmd("/usr/sbin/ioreg", "-r", "-c", "IOHIDSystem", "-d", "1")); len(m) > 0 {
		r.Idle = int64(number(m[1]) / 1000000000)
	}
	if step%3 == 0 {
		r.GPU = -1
		for _, m := range utilization.FindAllStringSubmatch(cmd("/usr/sbin/ioreg", "-r", "-c", "IOAccelerator", "-d", "1"), -1) {
			r.GPU = max(r.GPU, percent(float64(number(m[1]))))
		}
	}
	if step%2 == 0 {
		r.Disks = nil
		if d, ok := disk("/System/Volumes/Data", "/"); ok {
			r.Disks = append(r.Disks, d)
		} else if d, ok := disk("/", "/"); ok {
			r.Disks = append(r.Disks, d)
		}
		for _, line := range strings.Split(cmd("/sbin/mount"), "\n") {
			src, s, _ := strings.Cut(line, " on ")
			p, _, _ := strings.Cut(s, " (")
			if strings.HasPrefix(src, "/dev/") && strings.HasPrefix(p, "/Volumes/") {
				if d, ok := disk(p, filepath.Base(p)); ok {
					r.Disks = append(r.Disks, d)
				}
			}
		}
	}
}
func processes() []Process {
	var out []Process
	for _, line := range strings.Split(cmd("/bin/ps", "-axo", "pid=,ppid=,rss=,comm="), "\n") {
		a := strings.Fields(line)
		if len(a) >= 4 {
			out = append(out, Process{PID: int(number(a[0])), parent: int(number(a[1])), RAM: number(a[2]) * 1024, exe: strings.Join(a[3:], " "), Name: filepath.Base(strings.Join(a[3:], " "))})
		}
	}
	return out
}
