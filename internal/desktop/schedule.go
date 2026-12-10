package desktop

import (
	"context"
	"errors"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const nativeLabel = "com.yueli.majsoul-revive.desktop"
const windowsName = "MajsoulReviveDesktop"
const linuxUnit = "majsoul-revive-desktop"

func winTool(parts ...string) string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = "C:\\Windows"
	}
	return filepath.Join(append([]string{root, "System32"}, parts...)...)
}
func command(name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 17*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, name, args...)
	b, e := c.CombinedOutput()
	if e != nil {
		msg := strings.TrimSpace(string(b))
		if len(msg) > 320 {
			msg = msg[:320]
		}
		return fmt.Errorf("%s 失败：%v %s", filepath.Base(name), e, msg)
	}
	return nil
}
func launchConfig(exe string) string {
	return "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n<plist version=\"1.0\"><dict><key>Label</key><string>" + nativeLabel + "</string><key>ProgramArguments</key><array><string>" + html.EscapeString(exe) + "</string><string>--tick</string></array><key>StartInterval</key><integer>60</integer></dict></plist>\n"
}
func unitConfig(exe string) (string, string) {
	q := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "%", "%%").Replace(exe)
	return "[Unit]\nDescription=Majsoul desktop scheduling check\n[Service]\nType=oneshot\nUMask=0077\nNoNewPrivileges=yes\nTimeoutStartSec=130\nExecStart=:\"" + q + "\" --tick\n",
		"[Unit]\nDescription=Check Majsoul once a minute (no network unless due)\n[Timer]\nOnCalendar=*-*-* *:*:00\nAccuracySec=1s\nPersistent=false\n[Install]\nWantedBy=timers.target\n"
}
func nativePaths() (domain, base string, err error) {
	home, e := os.UserHomeDir()
	if e != nil {
		return "", "", e
	}
	if runtime.GOOS == "darwin" {
		return "gui/" + strconv.Itoa(os.Getuid()), filepath.Join(home, "Library", "LaunchAgents", nativeLabel+".plist"), nil
	}
	config, e := os.UserConfigDir()
	if e != nil {
		return "", "", e
	}
	return "", filepath.Join(config, "systemd", "user", linuxUnit), nil
}
func guardLegacy() error {
	switch runtime.GOOS {
	case "darwin":
		home, e := os.UserHomeDir()
		if e != nil {
			return e
		}
		if _, e = os.Stat(filepath.Join(home, "Library", "LaunchAgents", "com.yueli.majsoul-revive.plist")); e == nil {
			return errors.New("检测到旧版定时任务，请先停用再启用桌面版")
		} else if !errors.Is(e, os.ErrNotExist) {
			return e
		}
	case "linux":
		conf, e := os.UserConfigDir()
		if e != nil {
			return e
		}
		if _, e = os.Stat(filepath.Join(conf, "systemd", "user", "majsoul-revive.timer")); e == nil {
			return errors.New("检测到旧版定时任务，请先停用再启用桌面版")
		} else if !errors.Is(e, os.ErrNotExist) {
			return e
		}
	case "windows":
		if exec.Command(winTool("schtasks.exe"), "/Query", "/TN", "MajsoulRevive").Run() == nil {
			return errors.New("检测到旧版定时任务，请先停用再启用桌面版")
		}
	}
	return nil
}
func register() error {
	if e := guardLegacy(); e != nil {
		return e
	}

	exe, e := os.Executable()
	if e != nil {
		return e
	}
	exe, e = filepath.Abs(exe)
	if e != nil {
		return e
	}
	if strings.ContainsAny(exe, "\n\r\"") {
		return errors.New("请将软件移到路径不含引号或换行的目录")
	}
	switch runtime.GOOS {
	case "darwin":
		domain, path, e := nativePaths()
		if e != nil {
			return e
		}
		if _, e = os.Stat(path); e == nil {
			return errors.New("已存在桌面版系统任务，请先停用")
		} else if !errors.Is(e, os.ErrNotExist) {
			return e
		}
		if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			return e
		}
		if e = atomic(path, []byte(launchConfig(exe))); e != nil {
			return e
		}
		if e = command("/bin/launchctl", "bootstrap", domain, path); e != nil {
			_ = os.Remove(path)
			return e
		}
		return nil
	case "linux":
		_, p, e := nativePaths()
		if e != nil {
			return e
		}
		for _, suffix := range []string{".timer", ".service"} {
			if _, e = os.Stat(p + suffix); e == nil {
				return errors.New("已存在桌面版系统任务，请先停用")
			} else if !errors.Is(e, os.ErrNotExist) {
				return e
			}
		}
		if e = os.MkdirAll(filepath.Dir(p), 0700); e != nil {
			return e
		}
		service, timer := unitConfig(exe)
		if e = atomic(p+".service", []byte(service)); e != nil {
			return e
		}
		if e = atomic(p+".timer", []byte(timer)); e != nil {
			_ = os.Remove(p + ".service")
			return e
		}
		if e = command("systemctl", "--user", "daemon-reload"); e == nil {
			e = command("systemctl", "--user", "enable", "--now", linuxUnit+".timer")
		}
		if e != nil {
			_ = command("systemctl", "--user", "disable", "--now", linuxUnit+".timer")
			_ = os.Remove(p + ".timer")
			_ = os.Remove(p + ".service")
			_ = command("systemctl", "--user", "daemon-reload")
		}
		return e
	case "windows":
		tool := winTool("schtasks.exe")
		if exec.Command(tool, "/Query", "/TN", windowsName).Run() == nil {
			return errors.New("已存在桌面版系统任务，请先停用")
		}
		return command(tool, "/Create", "/TN", windowsName, "/TR", "\""+exe+"\" --tick", "/SC", "MINUTE", "/MO", "1", "/IT", "/RL", "LIMITED")
	default:
		return errors.New("不支持此平台的定时服务")
	}
}
func unregister() error {
	switch runtime.GOOS {
	case "darwin":
		domain, path, e := nativePaths()
		if e != nil {
			return e
		}
		if _, e = os.Stat(path); errors.Is(e, os.ErrNotExist) {
			return nil
		}
		if e = command("/bin/launchctl", "bootout", domain+"/"+nativeLabel); e != nil && exec.Command("/bin/launchctl", "print", domain+"/"+nativeLabel).Run() == nil {
			return e
		}
		return os.Remove(path)
	case "linux":
		_, p, e := nativePaths()
		if e != nil {
			return e
		}
		if _, e = os.Stat(p + ".timer"); errors.Is(e, os.ErrNotExist) {
			return nil
		}
		if e = command("systemctl", "--user", "disable", "--now", linuxUnit+".timer"); e != nil {
			return e
		}
		if e = os.Remove(p + ".timer"); e != nil {
			return e
		}
		if e = os.Remove(p + ".service"); e != nil && !errors.Is(e, os.ErrNotExist) {
			return e
		}
		return command("systemctl", "--user", "daemon-reload")
	case "windows":
		tool := winTool("schtasks.exe")
		if exec.Command(tool, "/Query", "/TN", windowsName).Run() != nil {
			return nil
		}
		return command(tool, "/Delete", "/TN", windowsName, "/F")
	}
	return errors.New("不支持此平台")
}
