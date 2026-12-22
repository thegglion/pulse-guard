package shield

import "golang.org/x/sys/windows"

func openFolder(path string) error {
	folder, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, folder, nil, nil, windows.SW_SHOWNORMAL)
}

func openGuide(path, target string) bool {
	if windows.GetCurrentProcessToken().IsElevated() {
		return false
	}
	return windows.ShellExecute(0, nil, windows.StringToUTF16Ptr(path), windows.StringToUTF16Ptr(target), nil, windows.SW_SHOWNORMAL) == nil
}
