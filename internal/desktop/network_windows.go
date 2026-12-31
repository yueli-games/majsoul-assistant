package desktop

import (
	"context"
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func systemVersion() string {
	v := windows.RtlGetVersion()
	return fmt.Sprintf("%d.%d.%d", v.MajorVersion, v.MinorVersion, v.BuildNumber)
}

// Read the current user's static Internet Options. Do not execute an
// auto-configuration script or initiate WPAD discovery from a reward job.
func platformProxy(context.Context) (string, string, error) {
	var cfg struct {
		autoDetect            int32
		script, proxy, bypass *uint16
	}
	get := windows.NewLazySystemDLL("winhttp.dll").NewProc("WinHttpGetIEProxyConfigForCurrentUser")
	if get.Find() != nil {
		return "", "", errSystemProxy
	}
	ok, _, err := get.Call(uintptr(unsafe.Pointer(&cfg)))
	if ok == 0 {
		if err == windows.ERROR_FILE_NOT_FOUND {
			return "", "", nil
		}
		return "", "", errSystemProxy
	}
	free := windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalFree")
	for _, p := range []*uint16{cfg.script, cfg.proxy, cfg.bypass} {
		if p != nil {
			defer free.Call(uintptr(unsafe.Pointer(p)))
		}
	}
	if cfg.script != nil && windows.UTF16PtrToString(cfg.script) != "" {
		return "", "", errAutoProxy
	}
	addr := windows.UTF16PtrToString(cfg.proxy)
	bypass := strings.ReplaceAll(windows.UTF16PtrToString(cfg.bypass), ";", ",")
	if !strings.Contains(addr, "=") {
		return addr, bypass, nil
	}
	var socks string
	for _, item := range strings.Fields(strings.ReplaceAll(addr, ";", " ")) {
		k, v, _ := strings.Cut(item, "=")
		switch strings.ToLower(k) {
		case "https":
			return v, bypass, nil
		case "socks":
			socks = "socks5://" + v
		}
	}
	return socks, bypass, nil
}
