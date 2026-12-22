package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Elevated Windows PowerShell only runs these compile-time constants. Neither
// a file in the release directory nor a string from the API is interpolated.
// The task has no triggers, no arguments supplied by the caller and runs
// only the Defender tool in the protected, machine-wide Program Files folder.
const taskBase = `
$ErrorActionPreference='Stop'
$name='Pulse Guard - Defender Full Scan v1'
$tag='Pulse.Guard.FixedDefender.v1'
$exe=[Environment]::GetFolderPath('ProgramFiles')+'\Windows Defender\MpCmdRun.exe'
$argsFixed='-Scan -ScanType 2 -CpuThrottling'
$svc=[Activator]::CreateInstance([type]::GetTypeFromProgID('Schedule.Service'))
$svc.Connect()
$root=$svc.GetFolder('\')
$t=$null
try{$t=$root.GetTask($name)}catch{if($_.Exception.HResult -ne -2147024894){throw}}
$valid=$false
if($null -ne $t){
 $def=$t.Definition
 $account=$def.Principal.UserId
 if($account -ne 'S-1-5-18'){$account=([Security.Principal.NTAccount]$account).Translate([Security.Principal.SecurityIdentifier]).Value}
 $valid=$account -eq 'S-1-5-18' -and $def.Principal.LogonType -eq 5 -and $def.RegistrationInfo.Description -ceq $tag -and $def.Actions.Count -eq 1 -and $def.Triggers.Count -eq 0 -and $def.Actions.Item(1).Type -eq 0 -and $def.Actions.Item(1).Path -eq $exe -and $def.Actions.Item(1).Arguments -ceq $argsFixed -and $def.Actions.Item(1).WorkingDirectory -eq [Environment]::SystemDirectory -and $def.Settings.DisallowStartIfOnBatteries -and $def.Settings.StopIfGoingOnBatteries -and !$def.Settings.Hidden
}
`
const installAction = `
if(![IO.File]::Exists($exe)){exit 2}
if($null -ne $t){if($valid -and $t.Enabled){exit 0};exit 3}
$d=$svc.NewTask(0)
$d.RegistrationInfo.Description=$tag
$d.Principal.UserId='S-1-5-18'
$d.Principal.LogonType=5
$d.Settings.DisallowStartIfOnBatteries=$true
$d.Settings.StopIfGoingOnBatteries=$true
$d.Settings.WakeToRun=$false
$d.Settings.AllowDemandStart=$true
$d.Settings.Hidden=$false
$d.Settings.Enabled=$true
$d.Settings.MultipleInstances=2
$d.Settings.Priority=7
$d.Settings.ExecutionTimeLimit='PT24H'
$a=$d.Actions.Create(0)
$a.Path=$exe
$a.Arguments=$argsFixed
$a.WorkingDirectory=[Environment]::SystemDirectory
[void]$root.RegisterTaskDefinition($name,$d,2,'S-1-5-18',$null,5,'D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GRGX;;;AU)')
`
const removeAction = `
if($null -eq $t){exit 0}
if(!$valid){exit 3}
$root.DeleteTask($name,0)
`
const readAV = `
function Epoch($v){if($null -eq $v -or $v.Year -lt 2000){return 0};return ([DateTimeOffset]$v).ToUnixTimeSeconds()}
$r=@{Installed=$false;Conflict=$false;Running=$false;Active=$false;Realtime=$false;Available=$false;LastFull=0;LastQuick=0;LastTask=0;Result=0;StatusOK=$false;Signature=0}
try{
 $s=Get-CimInstance -Namespace root\Microsoft\Windows\Defender -ClassName MSFT_MpComputerStatus -OperationTimeoutSec 6
 $r.Available=$null -ne $s
 $r.Active=$s.AntivirusEnabled -and $s.AMServiceEnabled -and $s.AMRunningMode -eq 'Normal'
 $r.Realtime=[bool]$s.RealTimeProtectionEnabled
 $r.LastFull=Epoch $s.FullScanEndTime
 $r.LastQuick=Epoch $s.QuickScanEndTime
 $r.Signature=Epoch $s.AntivirusSignatureLastUpdated
}catch{}
`
const taskResult = `
 $r.StatusOK=$true
 $r.Installed=$valid -and $t.Enabled
 $r.Conflict=$null -ne $t -and !$r.Installed
 if($valid){
  $r.Running=($t.State -eq 4 -or $t.State -eq 2)
  $r.LastTask=Epoch $t.LastRunTime
  $r.Result=[int64]$t.LastTaskResult
 }
}catch{}
[Console]::WriteLine(($r|ConvertTo-Json -Compress))
`
const inspectScript = "$ErrorActionPreference='Stop'\n" + readAV + "\ntry{\n" + taskBase + taskResult
const startScript = taskBase + `
if(!$valid -or !$t.Enabled -or $t.State -ne 3){exit 4}
$s=Get-CimInstance -Namespace root\Microsoft\Windows\Defender -ClassName MSFT_MpComputerStatus -OperationTimeoutSec 6
if(!$s.AntivirusEnabled -or !$s.AMServiceEnabled -or $s.AMRunningMode -ne 'Normal'){exit 5}
if($null -ne $t.LastRunTime -and $t.LastRunTime -gt [DateTime]::Now.AddHours(-24)){exit 6}
[void]$t.Run($null)
`

type scanState struct {
	Installed, Conflict, Running, Active, Realtime, Available, StatusOK bool
	LastFull, LastQuick, LastTask, Signature, Result, At                int64
}

func systemShell() (string, error) {
	dir, e := windows.GetSystemDirectory()
	if e != nil {
		return "", e
	}
	return filepath.Join(dir, "WindowsPowerShell", "v1.0", "powershell.exe"), nil
}
func runSystemQuery(script string) ([]byte, error) {
	shell, e := systemShell()
	if e != nil {
		return nil, e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 22*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Dir = filepath.Dir(shell)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW | windows.BELOW_NORMAL_PRIORITY_CLASS}
	return cmd.Output()
}
func readScanState() scanState {
	b, e := runSystemQuery(inspectScript)
	var s scanState
	if e != nil || len(b) > 8192 || json.Unmarshal(b, &s) != nil {
		return scanState{}
	}
	s.At = time.Now().Unix()
	return s
}

// ShellExecuteEx returns a waitable handle, so accepting the Windows prompt
// alone is never reported as a successful installation.
type shellRunInfo struct {
	Size, Mask                        uint32
	Window                            uintptr
	Verb, File, Params, Dir           *uint16
	Show                              int32
	Instance, IDList, Class, ClassKey uintptr
	Hotkey                            uint32
	Icon                              uintptr
	Process                           windows.Handle
}

func requestSetup(remove bool) string {
	if os.Getenv("PULSE_TEST_DIR") != "" {
		return "В тестовом профиле повышение прав отключено"
	}
	shell, e := systemShell()
	if e != nil {
		return "Windows PowerShell недоступен"
	}
	action := installAction
	if remove {
		action = removeAction
	}
	cmd := "-NoProfile -NonInteractive -Command " + syscall.EscapeArg(taskBase+action)
	param, err := windows.UTF16PtrFromString(cmd)
	if err != nil {
		return "Ошибка параметров Windows"
	}
	info := shellRunInfo{Mask: 0x40 | 0x100 | 0x400, Verb: windows.StringToUTF16Ptr("runas"), File: windows.StringToUTF16Ptr(shell), Params: param, Dir: windows.StringToUTF16Ptr(filepath.Dir(shell)), Show: windows.SW_HIDE}
	info.Size = uint32(unsafe.Sizeof(info))
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	co := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	if co == nil || co == syscall.Errno(1) {
		defer windows.CoUninitialize()
	}
	ok, _, runErr := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW").Call(uintptr(unsafe.Pointer(&info)))
	if ok == 0 || info.Process == 0 {
		if runErr == windows.ERROR_CANCELLED {
			return "Запрос отменён. Наблюдение продолжается без изменения задания."
		}
		return "Windows не разрешила настройку"
	}
	defer windows.CloseHandle(info.Process)
	if result, e := windows.WaitForSingleObject(info.Process, 90000); e != nil || result != windows.WAIT_OBJECT_0 {
		return "Нет подтверждения Windows. Проверьте состояние задания."
	}
	var code uint32
	if windows.GetExitCodeProcess(info.Process, &code) != nil || code != 0 {
		return "Windows не подтвердила настройку. Проверьте политики и доступность Defender."
	}
	return ""
}

func (g *coverageGuard) configure(op string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.view.Busy {
		return errors.New("Дождитесь окончания настройки")
	}
	p := g.view.Prefs
	switch op {
	case "pause", "resume":
		g.view.Paused = op == "pause"
		if op == "resume" {
			select {
			case g.avRefresh <- true:
			default:
			}
		}
		return nil
	case "next":
		if !p.Enabled {
			return errors.New("Сначала включите проверку Defender")
		}
		p.NextIdle = !p.NextIdle
	case "decline":
		p.Asked = true
	case "enable", "disable":
		p.Asked = true
		if op == "disable" {
			p.Enabled = false
			p.NextIdle = false
		}
	case "refresh":
		select {
		case g.avRefresh <- true:
		default:
		}
		return nil
	default:
		return errors.New("Неизвестный режим")
	}
	if !g.save("options.json", p) {
		return errors.New("Не удалось сохранить выбор")
	}
	g.view.Prefs = p
	if op == "next" {
		select {
		case g.avRefresh <- true:
		default:
		}
		return nil
	}
	if op == "decline" {
		return nil
	}
	g.view.Busy = true
	g.view.Message = "Ожидаю подтверждения Windows"
	go g.setup(op == "disable")
	return nil
}
func (g *coverageGuard) setup(remove bool) {
	s := readScanState()
	msg := ""
	switch {
	case !s.StatusOK:
		msg = "Не удалось проверить планировщик Windows"
	case s.Conflict:
		msg = "Обнаружено другое или отключённое задание с этим именем. Оно оставлено без изменений."
	case !remove && !s.Active:
		msg = "Защитник Microsoft не активен или его состояние недоступно"
	case remove == s.Installed:
		msg = requestSetup(remove)
		s = readScanState()
	}
	if msg == "" && (!s.StatusOK || s.Installed == remove) {
		msg = "Не удалось подтвердить результат в планировщике"
	}
	g.mu.Lock()
	if msg == "" {
		p := g.view.Prefs
		p.Enabled = !remove
		if g.save("options.json", p) {
			g.view.Prefs = p
			if remove {
				msg = "Задание Defender удалено"
			} else {
				msg = "Автопроверка в простое включена"
			}
		} else {
			msg = "Не удалось сохранить режим. Проверьте задание Windows."
		}
	}
	g.view.AV = s
	g.view.Message = msg
	g.view.Busy = false
	select {
	case g.avRefresh <- true:
	default:
	}
	g.mu.Unlock()
	g.event(0, "defender", "Настройка проверки Defender", msg, nil)
}

const fullInterval = 14 * 86400

func shouldRequestFull(v coverageReport, now, idle int64, ac, low bool) bool {
	s := v.AV
	return v.Prefs.Enabled && !v.Busy && !v.Paused && s.Active && s.StatusOK && s.Installed && !s.Running &&
		idle >= 1800 && ac && low && now >= s.At && now-s.At <= 120 && now-max(s.LastTask, v.Prefs.LastRequest) >= 86400 && (v.Prefs.NextIdle || now-s.LastFull >= fullInterval)
}
func (g *coverageGuard) scanLoop() {
	wait := time.Duration(0)
	var prior scanState
	for {
		select {
		case <-time.After(wait):
		case <-g.avRefresh:
		}
		wait = 20 * time.Minute
		s := readScanState()
		g.mu.Lock()
		if !g.view.Busy {
			g.view.AV = s
		}
		g.view.Checking = false
		snapshot := g.view
		g.mu.Unlock()
		if s.Running {
			wait = time.Minute
		}
		if prior.Available && s.Available && s.LastFull > prior.LastFull {
			g.event(0, "defender", "Defender завершил полную проверку", "Результаты доступны в журнале защиты Windows", nil)
		}
		if prior.Running && s.StatusOK && !s.Running && s.Result != 0 {
			g.event(1, "defender", "Проверьте результат задания Defender", "Возможна остановка или обнаружение угрозы. Откройте защиту Windows.", nil)
		}
		prior = s
		now := time.Now().Unix()
		if !snapshot.Prefs.Enabled || !s.Installed || s.Running || !s.Active || !snapshot.Prefs.NextIdle && now-s.LastFull < fullInterval || now-max(snapshot.Prefs.LastRequest, s.LastTask) < 86400 {
			continue
		}
		// Do not start a shell on every idle tick. Wait for 30 continuous
		// minutes of inactivity, then recheck Defender and load before dispatch.
		if !shouldRequestFull(snapshot, now, inputIdle(), onAC(), !g.busy.Load()) {
			for i := 0; i < 60; i++ {
				select {
				case <-time.After(20 * time.Second):
				case <-g.avRefresh:
					i = 60
				}
				g.mu.Lock()
				paused := g.view.Paused || g.view.Busy
				g.mu.Unlock()
				if !paused && inputIdle() >= 1800 && onAC() && !g.busy.Load() {
					break
				}
			}
			wait = 0
			continue
		}
		g.mu.Lock()
		if !shouldRequestFull(g.view, time.Now().Unix(), inputIdle(), onAC(), !g.busy.Load()) || os.Getenv("PULSE_TEST_DIR") != "" {
			g.mu.Unlock()
			continue
		}
		p := g.view.Prefs
		p.LastRequest = now
		p.NextIdle = false
		if !g.save("options.json", p) {
			g.view.Message = "Нет записи о запуске. Задание отложено."
			g.mu.Unlock()
			continue
		}
		g.view.Prefs = p
		g.mu.Unlock()
		_, err := runSystemQuery(startScript)
		msg, level := "Полная проверка передана Defender", 0
		if err != nil {
			msg = "Defender не подтвердил запуск. Следующая попытка не раньше чем через сутки."
			level = 1
		}
		g.mu.Lock()
		g.view.Message = msg
		g.mu.Unlock()
		g.event(level, "defender", msg, "Проверяйте окончание по времени полной проверки в Windows", nil)
		wait = 15 * time.Second
	}
}
