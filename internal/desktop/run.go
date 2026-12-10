package desktop

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"
)

func Run() {
	arg := ""
	if len(os.Args) > 1 {
		arg = os.Args[1]
	}
	if arg == "--probe-timing" {
		ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		defer cancel()
		measured := time.Now()
		warmGatewayConfig(ctx)
		cold := time.Since(measured)
		measured = time.Now()
		c, e := connect(ctx, true, false)
		if e != nil {
			log.Fatal(e)
		}
		c.close()
		fmt.Printf("public_config_ms=%d warm_gateway_ms=%d (no account login)\n", cold.Milliseconds(), time.Since(measured).Milliseconds())
		return
	}
	if arg == "--probe" {
		ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		defer cancel()
		c, e := connect(ctx, false, false)
		if e != nil {
			log.Fatal(e)
		}
		c.close()
		fmt.Println("Go 客户端无账号握手通过")
		return
	}
	m, e := newManager()
	if e != nil {
		log.Fatal(e)
	}
	switch arg {
	case "--tick", "--status":
		mode := "tick"
		if arg == "--status" {
			mode = "query"
		}
		v, e := m.run(mode)
		if e != nil {
			log.Fatal(e)
		}
		if v != "" {
			fmt.Println(v)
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
			warmGatewayConfig(ctx)
		}()
		desktop(m, false)
	default:
		log.Fatal("未知参数")
	}
}
