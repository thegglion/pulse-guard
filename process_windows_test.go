package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestScriptHint(t *testing.T) {
	tests := []struct {
		host string
		args []string
		want string
	}{
		{"python", []string{"-u", "feed.py", "--private", "unused"}, `C:\Dev\feed.py`},
		{"pythonw", []string{"-m", "data.collector", "unused"}, "data.collector"},
		{"python", []string{"-c", "feed.py"}, ""},
		{"python", []string{"-m", "not.valid=value"}, ""},
		{"python", []string{"https://example.test/a.py"}, ""},
		{"node", []string{`D:\Code folder\api.mjs`, "extra.js"}, `D:\Code folder\api.mjs`},
		{"node", []string{"--eval", "hidden.js"}, ""},
		{"node", []string{"--token=hide.js"}, ""},
		{"node", []string{"./npx-cli.js", "-y", "@playwright/mcp@latest", "--token", "extra.js"}, "@playwright/mcp"},
		{"node", []string{`D:\npm\node_modules\@modelcontextprotocol\server-filesystem\dist\index.js`}, "@modelcontextprotocol/server-filesystem"},
		{"node", []string{`D:\npm\node_modules\@playwright\mcp\cli.js`}, "@playwright/mcp"},
		{"pwsh", []string{"-NoProfile", "-File", "demo.ps1"}, `C:\Dev\demo.ps1`},
		{"powershell", []string{"-Command", "sensitive.ps1"}, ""},
		{"java", []string{"-jar", "job.jar"}, `C:\Dev\job.jar`},
		{"dotnet", []string{"build", "example.dll"}, ""},
	}
	for i, tc := range tests {
		if got := scriptHint(tc.host, `C:\Dev`, tc.args); got != tc.want {
			t.Errorf("case %d: unexpected hint", i)
		}
	}
}

func TestSampleWindows(t *testing.T) {
	started := time.Now()
	s, err := sampleWindows()
	if err != nil {
		t.Fatal(err)
	}
	if s.Total < 256<<20 || s.Available > s.Total || len(s.Procs) == 0 {
		t.Fatal("invalid memory totals or empty process list")
	}
	var self RawProc
	var runtimes, cwd, hints, mcp int
	for _, p := range s.Procs {
		if p.PID == os.Getpid() {
			self = p
		}
		switch strings.ToLower(p.Name) {
		case "node.exe", "python.exe", "pythonw.exe", "pwsh.exe":
			runtimes++
			if p.Cwd != "" {
				cwd++
			}
			if p.Hint != "" {
				hints++
			}
			if mcpPackage.MatchString(p.Hint) {
				mcp++
			}
		}
	}
	if self.Born <= 0 || self.RAM == 0 || self.Name == "" || self.Exe == "" {
		t.Fatal("missing counters, name or executable for test process")
	}
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(workingDirectory(procIdentity{self.PID, self.Born}), filepath.Clean(here)) {
		t.Fatal("could not resolve working directory for test process")
	}
	if workingDirectory(procIdentity{self.PID, self.Born - 1}) != "" {
		t.Fatal("must not use a directory for a reused PID")
	}
	t.Logf("%d processes, %d developer runtimes, %d directories, %d hints, %d recognized MCP runtimes, first sample %v",
		len(s.Procs), runtimes, cwd, hints, mcp, time.Since(started))
	started = time.Now()
	next, err := sampleWindows()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("warm sample %v", time.Since(started))
	for _, p := range next.Procs {
		if p.PID == self.PID {
			if p.Born != self.Born || p.CPU < self.CPU || p.Write < self.Write || p.Read < self.Read {
				t.Fatal("process identity or counters changed unexpectedly")
			}
			return
		}
	}
	t.Fatal("missing test process from second sample")
}
