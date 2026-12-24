package main

import "golang.org/x/sys/windows"

// Ask Windows to open the URL with the registered HTTP handler.
func openDefaultBrowser(url string) error {
	target, err := windows.UTF16PtrFromString(url)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, target, nil, nil, windows.SW_SHOWNORMAL)
}
