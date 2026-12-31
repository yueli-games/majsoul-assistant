package desktop

import (
	"context"
	"strings"

	"golang.org/x/sys/unix"
)

func systemVersion() string {
	var info unix.Utsname
	if unix.Uname(&info) != nil {
		return ""
	}
	version, _, _ := strings.Cut(unix.ByteSliceToString(info.Release[:]), "-")
	return version
}

// HTTPS_PROXY / ALL_PROXY and NO_PROXY are read in networkPreferences.proxy.
func platformProxy(context.Context) (string, string, error) { return "", "", nil }
