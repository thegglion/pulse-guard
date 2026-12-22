package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestActiveReviewExternalData(t *testing.T) {
	const researchHome = "R:\\SharedData"
	useProfile(t, localProfile{Locations: []dataLocation{{Path: researchHome, ScriptNames: []string{"job_task.py"}}}})
	const desktop = "C:\\Projects\\Demo"
	c := Candidate{root: researchHome, Path: researchHome + "\\tmp\\example.zip", Project: "Demo"}
	for _, tt := range []struct {
		name string
		proc RawProc
		want bool
	}{
		{"external script", RawProc{Hint: "R:\\SharedData\\src\\reproduce.py"}, true},
		{"normalized", RawProc{Hint: "r:/SHAREDdata/tmp/../src/r.py"}, true},
		{"other project script, research cwd", RawProc{Hint: desktop + "\\job.py", Cwd: researchHome}, true},
		{"research script, other project cwd", RawProc{Hint: researchHome + "\\run.py", Cwd: desktop}, true},
		{"research venv", RawProc{Exe: "\\\\?\\R:\\SharedData\\.venv\\Scripts\\python.exe"}, true},
		{"relative probe, unknown cwd", RawProc{Hint: "job_task.py"}, true},
		{"unrelated probe", RawProc{Hint: desktop + "\\job_task.py"}, false},
		{"sibling", RawProc{Cwd: researchHome + "-old"}, false},
		{"unrelated process", RawProc{Hint: desktop + "\\collector.py", Cwd: "D:\\Demo-Cross"}, false},
		{"MCP inherited cwd", RawProc{Hint: "@playwright/mcp", Cwd: researchHome}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := tt.proc
			p.Name, p.PID = "python.exe", 1
			f := categorize(RawSystem{Procs: []RawProc{p}}, []string{desktop}, nil, nil, nil, time.Now(), 1)
			if got := activeReview(c, f.Procs); got != tt.want {
				t.Fatalf("activeReview = %t, want %t", got, tt.want)
			}
			b, err := json.Marshal(f)
			if err != nil || strings.Contains(strings.ToLower(string(b)), "shareddata") {
				t.Fatal("external activity signal must not expose raw paths")
			}
		})
	}
	if !activeReview(c, []Proc{{Kind: "project", Root: researchHome + "\\src"}}) {
		t.Error("nested project attribution lost")
	}
	if !activeReview(Candidate{Path: desktop + "\\tests\\__pycache__"}, []Proc{{Kind: "project", Root: desktop}}) {
		t.Error("ordinary project check bypassed")
	}
}
