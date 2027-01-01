package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"time"

	"github.com/yueli-games/majsoul-go"
)

func Run() {
	arg := ""
	if len(os.Args) > 1 {
		arg = os.Args[1]
	}
	if arg == "--tools" || arg == "--query" {
		if err := queryCLI(os.Args[1:], os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) > 2 {
		log.Fatal("此命令不接受额外参数，请用 --help 查看说明")
	}
	if arg == "--help" {
		fmt.Println(`雀魂助手  ·  国际中文服
直接运行                 打开桌面窗口
--tools                  离线列出只读工具和查询名称
--cache-art              缓存物品与礼物图标，不读取账号或登录
--query records,tasks    一次登录查询指定项目，输出 JSON
--query all              一次登录查询全部工具，输出 JSON
--status                 查询铜币和复活币状态
--probe                  检查公开配置与网关握手，不登录
--probe-timing           检查公开配置和握手耗时，不登录
--diagnose               输出可复制的网络检测报告，不登录

查询需要先在窗口中验证账户。登录可能使游戏下线，请避开对局。`)
		return
	}
	if arg == "--cache-art" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		if err := cacheGallery(ctx, func(done, total int) {
			if done%10 == 0 || done == total {
				fmt.Printf("图标缓存  %d / %d\n", done, total)
			}
		}); err != nil {
			log.Fatal(err)
		}
		return
	}
	m, e := newManager()
	if e != nil {
		log.Fatal(e)
	}
	if arg == "--diagnose" {
		p, e := m.networkSettings()
		if e != nil {
			log.Fatal(e)
		}
		report := diagnose(context.Background(), p)
		fmt.Println(report.text())
		if !report.passed() {
			os.Exit(1)
		}
		return
	}
	if arg == "--probe" || arg == "--probe-timing" {
		ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		defer cancel()
		n, err := m.gameNetwork(ctx)
		if err != nil {
			log.Fatal(err)
		}
		defer n.CloseIdleConnections()
		if arg == "--probe" {
			v, err := n.Probe(ctx, nil)
			if err != nil {
				log.Fatal(gameError(err))
			}
			fmt.Printf("Go 客户端无账号握手通过  WebGL %s  资源 %s\n", v.Package, v.Resource)
			return
		}
		measured := time.Now()
		cfg, err := n.publicConfigForLogin(ctx)
		if err != nil {
			log.Fatal(gameError(err))
		}
		cold := time.Since(measured)
		measured = time.Now()
		_, e := routeWithRecovery(ctx, cfg, func(ctx context.Context, gateway majsoul.Gateway) (majsoul.Gateway, error) {
			return n.Probe(ctx, &gateway)
		}, n.renew)
		if e != nil {
			log.Fatal(gameError(e))
		}
		fmt.Printf("public_config_ms=%d warm_gateway_ms=%d (no account login)\n", cold.Milliseconds(), time.Since(measured).Milliseconds())
		return
	}
	switch arg {
	case "--tick", "--status":
		mode := "tick"
		if arg == "--status" {
			mode = "query"
		}
		v, e := m.run(mode)
		if v != "" {
			fmt.Println(v)
		}
		if e != nil {
			log.Fatal(e)
		}
	case "--window-smoke":
		d, e := os.MkdirTemp("", "majsoul-window-*")
		if e != nil {
			log.Fatal(e)
		}
		defer os.RemoveAll(d)
		desktop(Manager{d}, true)
	case "":
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
			defer cancel()
			m.warmGatewayConfig(ctx)
		}()
		desktop(m, false)
	default:
		log.Fatal("未知参数")
	}
}

func queryCLI(args []string, output io.Writer) error {
	enc := json.NewEncoder(output)
	enc.SetIndent("", "  ")
	if len(args) == 1 && args[0] == "--tools" {
		return enc.Encode(toolCatalog)
	}
	if len(args) != 2 || args[0] != "--query" {
		return errors.New("用法：--tools 或 --query records,tasks,bag（全部为 all）")
	}
	plan, err := selectTools(args[1])
	if err != nil {
		return err
	}
	m, err := newManager()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	session := readSession{m: m}
	defer session.close()
	report, err := session.query(ctx, plan, false, nil)
	if err != nil {
		return err
	}
	if err = enc.Encode(report); err != nil {
		return err
	}
	for _, result := range report.Results {
		if result.Error != "" {
			return errors.New("部分查询未完成，详见各项 error 字段")
		}
	}
	return nil
}
