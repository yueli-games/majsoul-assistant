package desktop

import (
	"errors"
	"fmt"

	"github.com/yueli-games/majsoul-go"
)

const stageProxy majsoul.NetworkStage = "proxy"
const problemAuto majsoul.NetworkProblem = "auto_proxy"

var stageNames = map[majsoul.NetworkStage]string{
	stageProxy: "代理设置", majsoul.StagePackage: "客户端版本", majsoul.StageWeb: "网页版本",
	majsoul.StageManifest: "资源索引", majsoul.StageConfig: "网关配置",
	majsoul.StageFingerprint: "资源指纹", majsoul.StageResources: "游戏资源",
	majsoul.StageRoutes: "可用线路", majsoul.StageWebSocket: "WebSocket", majsoul.StageHandshake: "网关握手",
}

var problemNames = map[majsoul.NetworkProblem]string{
	"": "通过", problemAuto: "自动代理脚本", majsoul.ProblemCanceled: "已取消", majsoul.ProblemTimeout: "超时",
	majsoul.ProblemDNS: "DNS解析失败", majsoul.ProblemTLS: "TLS校验失败", majsoul.ProblemProxy: "代理不可用",
	majsoul.ProblemRefused: "拒绝连接", majsoul.ProblemNetwork: "连接中断", majsoul.ProblemHTTP: "HTTP",
	majsoul.ProblemInvalid: "响应异常", majsoul.ProblemNoRoute: "无可用线路", majsoul.ProblemMaintenance: "维护中",
	majsoul.ProblemRejected: "服务器拒绝", majsoul.ProblemVersion: "版本异常",
}

func advice(problem majsoul.NetworkProblem, status int) string {
	switch problem {
	case problemAuto:
		return errAutoProxy.Error()
	case majsoul.ProblemCanceled:
		return "检测已取消。"
	case majsoul.ProblemTimeout, majsoul.ProblemNetwork, majsoul.ProblemRefused:
		return "检查网络和代理，或换手机热点再试。"
	case majsoul.ProblemDNS:
		return "检查 DNS 设置，或换个网络再试。"
	case majsoul.ProblemTLS:
		return "请核对系统时间，检查代理是否拦截了安全连接。"
	case majsoul.ProblemProxy:
		return "请确认代理已开启，地址和端口正确。"
	case majsoul.ProblemMaintenance:
		return "请在雀魂维护结束后刷新。"
	case majsoul.ProblemVersion:
		return "请稍后刷新，若仍失败，请检查助手更新。"
	case majsoul.ProblemHTTP:
		if status == 429 {
			return "请求过于频繁，请稍后再试。"
		}
		if status == 403 {
			return "访问被拒绝，请检查网络环境。"
		}
	}
	return "稍后再试。若仍失败，请复制检测报告反馈。"
}

func stepOutcome(problem majsoul.NetworkProblem, status int) string {
	if status != 0 {
		return fmt.Sprintf("HTTP %d", status)
	}
	return problemNames[problem]
}

func networkProblem(e *majsoul.NetworkError) error {
	if e.Problem == majsoul.ProblemCanceled {
		return errors.New("操作已取消")
	}
	stage := stageNames[e.Stage]
	if stage == "" {
		stage = "网络连接"
	}
	return connectionIssue{fmt.Sprintf("%s · %s。%s", stage, stepOutcome(e.Problem, e.HTTPStatus), advice(e.Problem, e.HTTPStatus))}
}

type connectionIssue struct{ text string }

func (e connectionIssue) Error() string { return e.text }

func (d *desk) connectionFailed(err error) {
	d.refreshError.Set(err.Error())
	var issue connectionIssue
	if d.page.Peek() == homePage && !d.editing.Peek() && (errors.As(err, &issue) ||
		errors.Is(err, errSystemProxy) || errors.Is(err, errAutoProxy) || errors.Is(err, errNetworkSettings)) {
		d.notice.Set(err.Error())
	}
}
