package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

const gib = 1 << 30

type DiskReserve struct {
	Drive       string
	Free, Total uint64
	Limit, Rate float64
	Seconds     int64
}
type WidgetStyle struct {
	Scale, Opacity             int
	Theme                      string
	Horizontal, NoBars, Locked bool
	Order, Hidden              []string
}

func (s WidgetStyle) valid() bool {
	if (s.Scale != 0 && (s.Scale < 75 || s.Scale > 175)) || (s.Opacity != 0 && (s.Opacity < 40 || s.Opacity > 100)) || (s.Theme != "" && s.Theme != "mint" && s.Theme != "mono") {
		return false
	}
	for _, keys := range [][]string{s.Order, s.Hidden} {
		if len(keys) > 29 {
			return false
		}
		seen := map[string]bool{}
		for _, k := range keys {
			if seen[k] || !(k == "CPU" || k == "RAM" || k == "GPU" || len(k) == 2 && k[0] >= 'A' && k[0] <= 'Z' && k[1] == ':') {
				return false
			}
			seen[k] = true
		}
	}
	return true
}

type WidgetData struct {
	Style              WidgetStyle
	CPU, GPU           float64
	CPUReady, GPUReady bool
	Visible            bool
	RAMFree, RAMTotal  uint64
	Disks              []DiskReserve
	Severity           int
	Message            string
	At                 int64
}
type HealthSettings struct {
	Style                 WidgetStyle
	Visible, Alerts, Auto bool
	RAM                   float64
	Limits                map[string]float64
}
type Monitoring struct {
	StartPending bool
	Settings     HealthSettings
	Data         WidgetData
	Share        ShareStatus
	AutoCount    int
	AutoError    string
	ProfileIssue string
	StartOnLogin bool
	StartError   string
}
type healthTracker struct {
	mu        sync.RWMutex
	automatic atomic.Bool
	state     Monitoring
	path      string
}

func (h *healthTracker) load(dir string) {
	h.path = filepath.Join(dir, "monitoring.json")
	s := HealthSettings{Visible: true, Alerts: true, Auto: true, RAM: 2, Limits: map[string]float64{}}
	if data, e := os.ReadFile(h.path); e == nil {
		var stored HealthSettings
		if decodeHealth(data, &stored) && stored.valid() {
			s = stored
		} else {
			h.state.StartError = "Не удалось прочитать настройки. Применены стандартные пороги"
		}
	}
	h.state.Settings = s
	h.state.Data = WidgetData{Style: s.Style, Visible: s.Visible, Message: "Получаю показатели Windows", At: time.Now().Unix()}
	h.automatic.Store(s.Auto)
}
func (s HealthSettings) valid() bool {
	if !s.Style.valid() || s.RAM < 0.25 || s.RAM > 1024 || s.Limits == nil {
		return false
	}
	for k, v := range s.Limits {
		if len(k) != 2 || k[0] < 'A' || k[0] > 'Z' || k[1] != ':' || v < 0.1 || v > 5000 {
			return false
		}
	}
	return true
}
func decodeHealth(data []byte, s *HealthSettings) bool {
	if json.Unmarshal(data, s) != nil {
		return false
	}
	if s.Limits != nil {
		return true
	}
	// Migrate old per-letter settings on read, without changing user choices.
	var values map[string]json.RawMessage
	if json.Unmarshal(data, &values) != nil {
		return false
	}
	s.Limits = map[string]float64{}
	for k, raw := range values {
		if len(k) == 5 && k[:4] == "Disk" {
			var v float64
			if json.Unmarshal(raw, &v) != nil {
				return false
			}
			s.Limits[k[4:]+":"] = v
		}
	}
	return len(s.Limits) > 0
}
func (s HealthSettings) limit(key string, total uint64) float64 {
	if n, ok := s.Limits[key]; ok {
		return n
	}
	return max(.1, min(50, math.Round(float64(total)/gib*.5)/10))
}
