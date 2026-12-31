package desktop

import (
	"context"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

func systemVersion() string {
	v, _ := unix.Sysctl("kern.osproductversion")
	return v
}

func platformProxy(ctx context.Context) (string, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, "/usr/sbin/scutil", "--proxy").Output()
	if err != nil {
		return "", "", errSystemProxy
	}
	return scutilProxy(string(b))
}

func scutilProxy(text string) (string, string, error) {
	values := map[string]string{}
	var bypass []string
	inList := false
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "}" {
			inList = false
		}
		k, v, ok := strings.Cut(line, " : ")
		if !ok {
			continue
		}
		if k == "ExceptionsList" {
			inList = true
			continue
		}
		if _, err := strconv.Atoi(k); inList && err == nil {
			bypass = append(bypass, v)
			continue
		}
		values[k] = v
	}
	if values["ProxyAutoConfigEnable"] == "1" || values["ProxyAutoDiscoveryEnable"] == "1" {
		return "", "", errAutoProxy
	}
	for _, key := range []string{"HTTPS", "SOCKS"} {
		if values[key+"Enable"] != "1" {
			continue
		}
		scheme := "http://"
		if key == "SOCKS" {
			scheme = "socks5://"
		}
		host, port := values[key+"Proxy"], values[key+"Port"]
		if host == "" || port == "" {
			return "", "", errSystemProxy
		}
		return scheme + net.JoinHostPort(strings.Trim(host, "[]"), port), strings.Join(bypass, ","), nil
	}
	return "", "", nil
}
