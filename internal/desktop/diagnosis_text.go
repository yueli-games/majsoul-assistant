package desktop

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/yueli-games/majsoul-go"
)

func (r networkReport) pathLabel() string {
	if r.Mode == r.Path {
		return r.Mode
	}
	return r.Mode + "→" + r.Path
}

// The share format is human-readable and round-trips through plain text.
// No freeform messages, proxy strings, file paths or account data belong here.
func (r networkReport) text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "雀魂助手 %s | SDK %s | %s\n", r.App, r.SDK, r.Go)
	fmt.Fprintf(&b, "设备 %s %s %s %d核\n", r.Platform, r.OS, r.Arch, r.Cores)
	fmt.Fprintf(&b, "游戏 %s | Web %s | 资源 %s\n", r.Package, r.Web, r.Resource)
	fmt.Fprintf(&b, "网络 %s | 缓存 %s | %dms\n", r.pathLabel(), r.Cache, r.MS)
	fmt.Fprintf(&b, "DNS %s | TCP %s | TLS %s\n", r.DNS, r.TCP, r.TLS)
	result := "未通过"
	if r.switched() {
		result = "切换线路后通过"
	} else if r.passed() {
		result = "通过"
	}
	fmt.Fprintf(&b, "免登录检测 %s", result)
	for _, s := range r.Steps {
		fmt.Fprintf(&b, "\n%s %dms %s", stageNames[s.Stage], s.MS, stepOutcome(s.Problem, s.Status))
	}
	return b.String()
}

var (
	errPasteReport = errors.New("未识别到完整报告，请在助手里点「复制报告」后再粘贴")
	osPattern      = regexp.MustCompile(`^(-|[0-9]{1,6}(\.[0-9]{1,6}){1,2})$`)
	goPattern      = regexp.MustCompile(`^(-|go[0-9]{1,2}\.[0-9]{1,2}(\.[0-9]{1,3})?)$`)
	sdkPattern     = regexp.MustCompile(`^(本地|v[0-9]{1,5}\.[0-9]{1,5}\.[0-9]{1,5}(-[0-9]{14}-[a-f0-9]{12})?)$`)
	appPattern     = regexp.MustCompile(`^(开发版|v[0-9]{1,9}\.[0-9]{1,9}\.[0-9]{1,9})$`)
	gamePattern    = regexp.MustCompile(`^(-|[0-9]{1,5}\.[0-9]{1,5}\.[0-9]{1,5})$`)
	webPattern     = regexp.MustCompile(`^(-|[0-9]{1,5}\.[0-9]{1,5}\.[0-9]{1,5}\.w)$`)
)

func named[T ~string](m map[T]string, label string) (T, bool) {
	for k, v := range m {
		if v == label {
			return k, true
		}
	}
	return "", false
}

func parseReport(raw string) (*networkReport, error) {
	if len(raw) > 4096 {
		return nil, errPasteReport
	}
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\r\n", "\n"))
	lines := strings.Split(raw, "\n")
	if len(lines) < 7 || len(lines) > 48 {
		return nil, errPasteReport
	}
	var r networkReport
	var path string
	scan := func(i int, format string, fields ...any) bool {
		n, e := fmt.Sscanf(lines[i], format, fields...)
		return n == len(fields) && e == nil
	}
	if !scan(0, "雀魂助手 %s | SDK %s | %s", &r.App, &r.SDK, &r.Go) ||
		!scan(1, "设备 %s %s %s %d核", &r.Platform, &r.OS, &r.Arch, &r.Cores) ||
		!scan(2, "游戏 %s | Web %s | 资源 %s", &r.Package, &r.Web, &r.Resource) ||
		!scan(3, "网络 %s | 缓存 %s | %dms", &path, &r.Cache, &r.MS) ||
		!scan(4, "DNS %s | TCP %s | TLS %s", &r.DNS, &r.TCP, &r.TLS) {
		return nil, errPasteReport
	}
	r.Mode, r.Path, _ = strings.Cut(path, "→")
	if r.Path == "" {
		r.Path = r.Mode
	}
	_, modeOK := named(networkModes, r.Mode)
	if !modeOK || !appPattern.MatchString(r.App) || !sdkPattern.MatchString(r.SDK) || !goPattern.MatchString(r.Go) ||
		!slices.Contains([]string{"macOS", "Windows", "Linux"}, r.Platform) || !osPattern.MatchString(r.OS) ||
		!slices.Contains([]string{"arm64", "amd64", "386", "arm"}, r.Arch) || r.Cores < 1 || r.Cores > 4096 ||
		!gamePattern.MatchString(r.Package) || !gamePattern.MatchString(r.Resource) || !webPattern.MatchString(r.Web) ||
		!slices.Contains([]string{"直连", "未连接", "HTTP", "SOCKS5", "混合"}, r.Path) ||
		!slices.Contains([]string{"命中", "未命中", "更新", "未核对"}, r.Cache) || r.MS < 0 || r.MS > 3600000 {
		return nil, errPasteReport
	}
	for _, link := range []string{r.DNS, r.TCP, r.TLS} {
		if !slices.Contains([]string{"未观测", "通过", "失败", "部分失败"}, link) {
			return nil, errPasteReport
		}
	}
	for i := 6; i < len(lines); i++ {
		var s networkStep
		var label, problem string
		if !scan(i, "%s %dms %s", &label, &s.MS, &problem) || s.MS < 0 || s.MS > r.MS {
			return nil, errPasteReport
		}
		var ok bool
		if s.Stage, ok = named(stageNames, label); !ok {
			return nil, errPasteReport
		}
		if s.Problem, ok = named(problemNames, problem); !ok {
			return nil, errPasteReport
		}
		if s.Problem == majsoul.ProblemHTTP {
			if !scan(i, "%s %dms HTTP %d", &label, &s.MS, &s.Status) || s.Status < 100 || s.Status > 599 {
				return nil, errPasteReport
			}
			if s.Status == 407 {
				s.Problem = majsoul.ProblemProxy
			}
		}
		r.Steps = append(r.Steps, s)
	}
	// Reject partial copies, unexpected fields and embedded text. A pasted
	// report is displayed as such and is never used as live device state.
	if r.text() != raw || !r.passed() && r.last().Problem == "" {
		return nil, errPasteReport
	}
	return &r, nil
}
