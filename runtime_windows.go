package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/wailsapp/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

const runtimeLink = "https://go.microsoft.com/fwlink/p/?LinkId=2124703"

func ensureWebView() error {
	if v, e := webviewloader.GetAvailableCoreWebView2BrowserVersionString(""); e == nil && v != "" {
		return nil
	}
	failure := errors.New("Для окна нужен Microsoft Edge WebView2 Runtime. Установите его с сайта Microsoft и откройте Pulse снова.")
	if os.Getenv("PULSE_TEST_DIR") != "" {
		return failure
	}
	answer, _ := windows.MessageBox(0, windows.StringToUTF16Ptr("Для интерфейса нужен Microsoft Edge WebView2 Runtime. Скачать установщик Microsoft, проверить подпись и установить для текущего пользователя?"), windows.StringToUTF16Ptr("Pulse"), windows.MB_YESNO|windows.MB_ICONQUESTION)
	if answer != 6 {
		return failure
	}
	tmp, e := os.MkdirTemp("", "Pulse-WebView2-")
	if e != nil {
		return failure
	}
	defer os.Remove(tmp)
	path := filepath.Join(tmp, "MicrosoftEdgeWebview2Setup.exe")
	client := http.Client{Timeout: 90 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" || len(via) > 6 {
			return failure
		}
		return nil
	}}
	res, e := client.Get(runtimeLink)
	if e != nil {
		return failure
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return failure
	}
	file, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return failure
	}
	defer os.Remove(path)
	const maxDownload = 10 << 20
	n, e := io.Copy(file, io.LimitReader(res.Body, maxDownload+1))
	if file.Close() != nil || e != nil || n < 1 || n > maxDownload {
		return failure
	}
	lock, e := windows.CreateFile(windows.StringToUTF16Ptr(path), windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if e != nil {
		return failure
	}
	defer windows.CloseHandle(lock)
	shell, e := systemShell()
	if e != nil {
		return failure
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-NoProfile", "-NonInteractive", "-Command", `$ErrorActionPreference='Stop'
 $sig=Get-AuthenticodeSignature -LiteralPath $env:PULSE_BOOTSTRAPPER
 if($sig.Status -ne 'Valid' -or $sig.SignerCertificate.GetNameInfo('SimpleName',$false) -ne 'Microsoft Corporation' -or [Diagnostics.FileVersionInfo]::GetVersionInfo($env:PULSE_BOOTSTRAPPER).OriginalFilename -ne 'MicrosoftEdgeUpdateSetup.exe'){exit 1}`)
	cmd.Env = append(os.Environ(), "PULSE_BOOTSTRAPPER="+path)
	cmd.Dir = filepath.Dir(shell)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if cmd.Run() != nil {
		return failure
	}
	setup := exec.Command(path, "/install")
	setup.Dir = tmp
	if setup.Run() != nil {
		return failure
	}
	return nil
}
