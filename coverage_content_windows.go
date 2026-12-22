package main

import (
	"fmt"
	"golang.org/x/sys/windows"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"
)

var (
	guardKernel = windows.NewLazySystemDLL("kernel32.dll")
	powerState  = guardKernel.NewProc("GetSystemPowerStatus")
	systemTimes = guardKernel.NewProc("GetSystemTimes")
	amsi        = windows.NewLazySystemDLL("amsi.dll")
	amsiStart   = amsi.NewProc("AmsiInitialize")
	amsiScan    = amsi.NewProc("AmsiScanBuffer")
	amsiEnd     = amsi.NewProc("AmsiUninitialize")
)

func onAC() bool {
	var power [12]byte
	ok, _, _ := powerState.Call(uintptr(unsafe.Pointer(&power[0])))
	return ok != 0 && power[0] == 1
}

type systemSample struct{ idle, kernel, user uint64 }

func cpuReading() systemSample {
	var s systemSample
	ok, _, _ := systemTimes.Call(uintptr(unsafe.Pointer(&s.idle)), uintptr(unsafe.Pointer(&s.kernel)), uintptr(unsafe.Pointer(&s.user)))
	if ok == 0 {
		return systemSample{}
	}
	return s
}
func highLoad(old, s systemSample) bool {
	if old.kernel == 0 || s.kernel <= old.kernel || s.user < old.user || s.idle < old.idle {
		return true
	}
	total := s.kernel - old.kernel + s.user - old.user
	return s.idle-old.idle < total*75/100
}
func contentStage(paused, ac, busy bool, idle int64) string {
	switch {
	case paused:
		return "Автопроверки приостановлены"
	case !ac:
		return "Жду питания от сети"
	case idle < awayAfter:
		return "Жду 5 минут без ввода"
	case busy:
		return "Жду снижения нагрузки"
	default:
		return ""
	}
}

type bufferScanner struct {
	handle uintptr
	size   int64
}

func (s *bufferScanner) close() {
	if s.handle != 0 {
		amsiEnd.Call(s.handle)
		s.handle = 0
	}
}
func (s *bufferScanner) check(path string, data []byte) (string, bool) {
	if len(data) == 0 {
		return "Пустой файл", false
	}
	if s.handle == 0 {
		if amsiStart.Find() != nil || amsiScan.Find() != nil || amsiEnd.Find() != nil {
			return "AMSI недоступен", false
		}
		name := windows.StringToUTF16Ptr("Pulse Guard")
		hr, _, _ := amsiStart.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&s.handle)))
		if int32(hr) < 0 || s.handle == 0 {
			s.handle = 0
			return "AMSI не запустился", false
		}
	}
	var result uint32
	label := windows.StringToUTF16Ptr(path)
	hr, _, _ := amsiScan.Call(s.handle, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), uintptr(unsafe.Pointer(label)), 0, uintptr(unsafe.Pointer(&result)))
	runtime.KeepAlive(data)
	if int32(hr) < 0 {
		s.close()
		return "Провайдер AMSI не ответил", false
	}
	switch {
	case result >= 32768:
		return "AMSI сообщил об угрозе", true
	case result >= 16384 && result <= 20479:
		return "Ограничение политики AMSI", true
	}
	return "", false
}

const maxBuffer = 4 << 20

func (s *bufferScanner) inspect(job fileJob) (string, bool) {
	s.size = 0
	h, err := directOpen(job.drive, job.path, true)
	if err != nil {
		return "Нет доступа или файл перемещён", false
	}
	f := os.NewFile(uintptr(h), job.path)
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() < 1 {
		return "Недоступный или пустой файл", false
	}
	if info.Size() > maxBuffer {
		return "Более 4 МиБ · нужна проверка Defender", false
	}
	s.size = info.Size()
	buf := make([]byte, info.Size())
	defer clear(buf)
	if _, err = io.ReadFull(f, buf); err != nil {
		return "Чтение прервано", false
	}
	after, err := f.Stat()
	if err != nil || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
		return "Файл изменился при чтении", false
	}
	return s.check(job.path, buf)
}
func (g *coverageGuard) contentLoop() {
	var scanner bufferScanner
	defer scanner.close()
	previous := cpuReading()
	last := time.Now()
	delay := time.Second
	for {
		time.Sleep(delay)
		delay = time.Second
		if time.Since(last) >= 5*time.Second {
			cur := cpuReading()
			g.guard.mu.Lock()
			gpuBusy := g.guard.view.GPU && g.guard.view.GPUUse > 45 && time.Now().Unix()-g.guard.view.GPUAt <= 25
			g.guard.mu.Unlock()
			busy := time.Since(last) > 15*time.Second || highLoad(previous, cur) || gpuBusy
			g.busy.Store(busy)
			previous = cur
			last = time.Now()
		}
		idle, ac := inputIdle(), onAC()
		g.mu.Lock()
		stage := contentStage(g.view.Paused, ac, g.busy.Load(), idle)
		if stage == "" && len(g.jobs) == 0 && len(g.urgent) == 0 {
			stage = "Нет заданий в очереди"
		}
		if stage == "" && g.view.AV.Running {
			stage = "Работает Defender"
		}
		if stage != "" {
			g.view.Stage = stage
			g.mu.Unlock()
			continue
		}
		queue := &g.jobs
		if len(g.urgent) > 0 {
			queue = &g.urgent
		}
		job := (*queue)[0]
		(*queue)[0] = fileJob{}
		*queue = (*queue)[1:]
		g.view.Stage = "Проверяю изменения через AMSI"
		g.mu.Unlock()
		report, alert := scanner.inspect(job)
		if scanner.size <= 256<<10 {
			delay = 250 * time.Millisecond
		}
		g.mu.Lock()
		if len(g.done) >= 2*maxFileQueue {
			clear(g.done)
		}
		g.view.LastAt = time.Now().Unix()
		g.view.LastFile = report
		row := coverageRow{Kind: "content", Path: job.path, Detail: report}
		if report == "" {
			row.Detail = "AMSI не сообщил об угрозе"
		} else if !alert {
			row.Kind = "failed"
		}
		if len(g.recent) >= 2048 {
			g.recent = g.recent[1:]
		}
		g.recent = append(g.recent, row)
		if report == "" || alert {
			g.done[job.key] = true
			g.view.Analyzed++
			if alert {
				g.view.Detected++
			}
		} else {
			g.view.Failed++
		}
		g.mu.Unlock()
		if alert {
			g.event(2, "content", report, "Откройте журнал защиты Windows. Изменять файл вручную не рекомендуется.", &behavior{path: job.path, name: filepath.Base(job.path)})
		}
		if strings.HasPrefix(report, "AMSI") && !alert || strings.Contains(report, "не ответил") {
			g.event(0, "content", "Проверка содержимого отложена", report, nil)
			time.Sleep(2 * time.Minute)
		}
	}
}

// Evaluate a newly seen process against the latest inaccessible directory
// set outside the sampler lock. Certificate lookup is local-only.
func beneathDenied(path string, denied map[string]bool) bool {
	for parent := filepath.Dir(path); ; {
		if denied[lower(parent)] {
			return true
		}
		up := filepath.Dir(parent)
		if up == parent {
			return false
		}
		parent = up
	}
}

// A Store package can be signed as a whole. Report its registration
// separately, without treating it as proof of the executable's integrity.
func registeredPackage(path string) string {
	pos := strings.Index(lower(path), "\\windowsapps\\")
	if pos < 3 || directTarget("", path, false) != path {
		return ""
	}
	// Split the original string, also safe for names with non-ASCII case folds.
	for parent := filepath.Dir(path); ; parent = filepath.Dir(parent) {
		up := filepath.Dir(parent)
		if parent == up {
			return ""
		}
		if !strings.EqualFold(filepath.Base(up), "WindowsApps") {
			continue
		}
		name := filepath.Base(parent)
		call := guardKernel.NewProc("GetPackagePathByFullName")
		if call.Find() != nil || !leafName(name) {
			return ""
		}
		var buf [1024]uint16
		size := uint32(len(buf))
		id := windows.StringToUTF16Ptr(name)
		code, _, _ := call.Call(uintptr(unsafe.Pointer(id)), uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&buf[0])))
		if code == 0 && strings.EqualFold(parent, windows.UTF16ToString(buf[:])) {
			return name
		}
		return ""
	}
}
func trustedLaunch(d fixedVolume, path string) bool {
	h, e := directOpen(d, path, true)
	if e != nil {
		return false
	}
	defer windows.CloseHandle(h)
	file := windows.WinTrustFileInfo{FilePath: windows.StringToUTF16Ptr(path), File: h}
	file.Size = uint32(unsafe.Sizeof(file))
	data := windows.WinTrustData{UIChoice: windows.WTD_UI_NONE, UnionChoice: windows.WTD_CHOICE_FILE, FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&file), StateAction: windows.WTD_STATEACTION_VERIFY, ProvFlags: windows.WTD_CACHE_ONLY_URL_RETRIEVAL}
	data.Size = uint32(unsafe.Sizeof(data))
	err := windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &data)
	data.StateAction = windows.WTD_STATEACTION_CLOSE
	windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &data)
	runtime.KeepAlive(file)
	return err == nil
}
func (g *coverageGuard) inspectLaunch(b behavior) {
	if len(b.path) < 4 {
		return
	}
	g.mu.Lock()
	var denied map[string]bool
	for _, d := range g.disks {
		if strings.EqualFold(d.Path, b.path[:3]) {
			denied = d.denied
			break
		}
	}
	if denied == nil && len(g.initial) < 2048 {
		g.initial = append(g.initial, b)
	} else if denied == nil {
		g.view.Dropped++
	}
	g.mu.Unlock()
	if denied == nil {
		return
	}
	if !beneathDenied(b.path, denied) {
		return
	}
	volumes, _ := localVolumes()
	for _, d := range volumes {
		if !strings.EqualFold(b.path[:3], d.path) {
			continue
		}
		g.mu.Lock()
		current := g.disks[d.key()]
		g.mu.Unlock()
		if !beneathDenied(b.path, current.denied) {
			return
		}
		signed := trustedLaunch(d, b.path)
		title, level := "Запуск из закрытой папки", 1
		detail := "Не удалось подтвердить подпись локально. Проверьте происхождение программы."
		if signed {
			level = 0
			detail = "Локальная проверка подписи пройдена. Отзыв сертификата онлайн не проверялся."
		}
		if !signed {
			if pkg := registeredPackage(b.path); pkg != "" {
				title = "Файл из пакета Windows без подтверждённой подписи"
				detail = "Отдельная подпись файла не подтверждена. Папка принадлежит зарегистрированному пакету " + pkg + ". Подпись пакета и целостность файла требуют отдельной сверки."
			}
			g.mu.Lock()
			if len(g.urgent)+len(g.jobs) < maxFileQueue {
				job := fileJob{drive: d, path: b.path, key: fmt.Sprintf("launch:%d:%d", b.pid, b.started), priority: true}
				g.urgent = append(g.urgent, job)
			} else {
				g.view.Dropped++
			}
			g.mu.Unlock()
		}
		g.event(level, "restricted", title, detail, &b)
		return
	}
}
func (g *coverageGuard) launchLoop() {
	for b := range g.launches {
		g.inspectLaunch(b)
	}
}
