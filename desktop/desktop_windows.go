package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"
)

func hide(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
func engine() string {
	exe, _ := os.Executable()
	base := filepath.Dir(exe)
	for _, x := range []string{filepath.Join(base, "media", "ffmpeg.exe"), filepath.Join(base, "ffmpeg.exe")} {
		if s, e := os.Stat(x); e == nil && !s.IsDir() {
			return x
		}
	}
	return ""
}
func message(s string) {
	f := syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")
	title, _ := syscall.UTF16PtrFromString("SatLink Desktop")
	data, _ := syscall.UTF16PtrFromString(s)
	f.Call(0, uintptr(unsafe.Pointer(data)), uintptr(unsafe.Pointer(title)), 0x40|0x00100000)
}
func openWindow(address string) error {
	for _, app := range []string{"Microsoft/Edge/Application/msedge.exe", "Google/Chrome/Application/chrome.exe"} {
		for _, k := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
			root := os.Getenv(k)
			if root == "" {
				continue
			}
			browser := filepath.Join(root, filepath.FromSlash(app))
			if _, e := os.Stat(browser); e != nil {
				continue
			}
			cmd := exec.Command(browser, "--app="+address, "--window-size=1330,865", "--no-first-run")
			if cmd.Start() == nil {
				go cmd.Wait()
				return nil
			}
		}
	}
	cmd := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "rundll32.exe"), "url.dll,FileProtocolHandler", address)
	if e := cmd.Start(); e != nil {
		return e
	}
	go cmd.Wait()
	return nil
}
