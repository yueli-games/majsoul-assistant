package desktop

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

type Field struct {
	n    uint64
	b    []byte
	wire byte
}
type Fields map[int][]Field

func vv(tag int, v uint64) []byte {
	return binary.AppendUvarint(binary.AppendUvarint(nil, uint64(tag)<<3), v)
}
func bb(tag int, p []byte) []byte {
	return append(binary.AppendUvarint(binary.AppendUvarint(nil, uint64(tag)<<3|2), uint64(len(p))), p...)
}
func ss(tag int, s string) []byte      { return bb(tag, []byte(s)) }
func joinBytes(items ...[]byte) []byte { return bytes.Join(items, nil) }
func decode(p []byte) (Fields, error) {
	m := Fields{}
	for len(p) > 0 {
		key, i := binary.Uvarint(p)
		if i <= 0 || key>>3 == 0 || key>>3 > (1<<29)-1 {
			return nil, errors.New("协议字段编号无效")
		}
		p = p[i:]
		f := Field{wire: byte(key & 7)}
		switch f.wire {
		case 0:
			v, n := binary.Uvarint(p)
			if n <= 0 {
				return nil, io.ErrUnexpectedEOF
			}
			f.n = v
			p = p[n:]
		case 2:
			v, n := binary.Uvarint(p)
			if n <= 0 || v > uint64(len(p)-n) {
				return nil, io.ErrUnexpectedEOF
			}
			p = p[n:]
			f.b = p[:int(v)]
			p = p[int(v):]
		case 1:
			if len(p) < 8 {
				return nil, io.ErrUnexpectedEOF
			}
			p = p[8:]
		case 5:
			if len(p) < 4 {
				return nil, io.ErrUnexpectedEOF
			}
			p = p[4:]
		default:
			return nil, errors.New("未知协议字段格式")
		}
		id := int(key >> 3)
		m[id] = append(m[id], f)
	}
	return m, nil
}
func (f Fields) num(i int) uint64 {
	a := f[i]
	if len(a) > 0 {
		return a[0].n
	}
	return 0
}
func (f Fields) buf(i int) []byte {
	a := f[i]
	if len(a) > 0 {
		return a[0].b
	}
	return nil
}

type serverRejection struct {
	method string
	code   uint64
}

func (e *serverRejection) Error() string {
	return fmt.Sprintf("%s 被服务器拒绝（%d）", e.method, e.code)
}

func rpcError(f Fields, name string) error {
	tag := 1
	if name == "Lobby.fetchMonthTicketInfo" || name == "Lobby.fetchServerTime" {
		tag = 2
	}
	if len(f[tag]) > 1 || len(f[tag]) == 1 && f[tag][0].wire != 2 {
		return errors.New("错误回执格式无效")
	}
	if b := f.buf(tag); b != nil {
		e, err := decode(b)
		if err != nil {
			return err
		}
		if err = e.numbers(1); err != nil {
			return errors.New("服务器错误码格式无效")
		}
		if n := e.num(1); n != 0 {
			return &serverRejection{method: name, code: n}
		}
	}
	return nil
}

type Client struct {
	ws            *websocket.Conn
	id            uint16
	write         bool
	broken        bool
	replies       chan []byte
	walletChanges chan struct{}
	done          chan struct{}
	readErr       error // Published by the socket reader before closing replies and done.
}

var errOtherLogin = errors.New("游戏会话已在其他设备登录或退出。请先结束对局，再点刷新重新连接")

func newClient(ws *websocket.Conn, write bool) *Client {
	c := &Client{ws: ws, write: write, replies: make(chan []byte, 1), done: make(chan struct{}), walletChanges: make(chan struct{}, 1)}
	go c.readFrames()
	return c
}

const copperID = 100002

// A numerical update is an invalidation, never an instruction to spend or
// to log in. Coalesce consecutive changes and re-read the signed-in account.
func (c *Client) accountChanged(f Fields) {
	if c.write {
		return
	}
	notice, err := f.nested(2)
	if err != nil {
		return
	}
	update, err := notice.nested(1)
	if err != nil {
		return
	}
	copper := false
	err = update.each(1, func(row Fields) error {
		if err := row.numbers(1, 3); err != nil {
			return err
		}
		copper = copper || row.num(1) == copperID
		return nil
	})
	if err == nil && copper {
		select {
		case c.walletChanges <- struct{}{}:
		default:
		}
	}
}

// Only this goroutine reads the WebSocket, even between tab changes.
func (c *Client) readFrames() {
	defer close(c.done)
	defer close(c.replies)
	defer c.close()
	for {
		kind, b, err := c.ws.ReadMessage()
		if err != nil {
			return
		}
		if kind != websocket.BinaryMessage || len(b) < 1 {
			continue
		}
		switch b[0] {
		case 1:
			f, err := decode(b[1:])
			if err != nil {
				continue
			}
			switch string(f.buf(1)) {
			case ".lq.NotifyAccountUpdate":
				c.accountChanged(f)
			case ".lq.NotifyAnotherLogin", ".lq.NotifyAccountLogout":
				c.readErr = errOtherLogin
				return
			case ".lq.NotifyConnectionShutdown":
				return
			}
		case 3:
			if len(b) < 3 {
				return
			}
			select {
			case c.replies <- b:
			default:
				// There is at most one request in flight.
				return
			}
		}
	}
}

func (c *Client) close() { _ = c.ws.Close() }
func (c *Client) rpc(ctx context.Context, name string, p []byte) (Fields, error) {
	switch name {
	case "Route.requestConnection", "Lobby.login", "Lobby.fetchReviveCoinInfo", "Lobby.fetchShopInfo", "Lobby.fetchMonthTicketInfo", "Lobby.fetchServerTime",
		"Lobby.fetchGameRecordList", "Lobby.fetchDailyTask", "Lobby.fetchBagInfo", "Lobby.fetchCharacterInfo",
		"Lobby.fetchAchievement", "Lobby.fetchMailInfo", "Lobby.fetchFriendList",
		"Lobby.fetchAccountStatisticInfo", "Lobby.fetchCollectedGameRecordList", "Lobby.fetchAccountInfo":
	case "Lobby.gainReviveCoin", "Lobby.buyFromZHP", "Lobby.payMonthTicket":
		if !c.write {
			return nil, errors.New("只读操作不允许写入")
		}
	default:
		return nil, errors.New("未知请求")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// A failed exchange invalidates this socket. Never send the next request
	// on a stream that might still contain an outstanding reply.
	if c.broken {
		return nil, errors.New("与雀魂的连接已中断")
	}
	c.broken = true
	stop := context.AfterFunc(ctx, c.close)
	defer stop()
	c.id++
	body := joinBytes([]byte{2, byte(c.id), byte(c.id >> 8)}, ss(1, ".lq."+name), bb(2, p))
	defer clear(body)
	d := time.Now().Add(10 * time.Second)
	if limit, ok := ctx.Deadline(); ok && limit.Before(d) {
		d = limit
	}
	_ = c.ws.SetWriteDeadline(d)
	if e := c.ws.WriteMessage(websocket.BinaryMessage, body); e != nil {
		return nil, fmt.Errorf("%s 发送失败", name)
	}
	timeout := time.NewTimer(time.Until(d))
	defer timeout.Stop()
	for {
		var b []byte
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timeout.C:
			c.close()
			return nil, fmt.Errorf("%s 未收到确认，停止", name)
		case reply, ok := <-c.replies:
			if !ok {
				if c.readErr != nil {
					return nil, c.readErr
				}
				return nil, fmt.Errorf("%s 未收到确认，停止", name)
			}
			b = reply
		}
		if binary.LittleEndian.Uint16(b[1:3]) != c.id {
			continue
		}
		f, e := decode(b[3:])
		if e != nil {
			return nil, e
		}
		if len(f[1]) > 1 || len(f[1]) == 1 && f[1][0].wire != 2 {
			return nil, errors.New("回执方法名格式无效")
		}
		if n := f.buf(1); len(n) > 0 && string(n) != ".lq."+name {
			return nil, errors.New("回执与请求不匹配")
		}
		if len(f[2]) > 1 || len(f[2]) == 1 && f[2][0].wire != 2 {
			return nil, errors.New("回执数据格式无效")
		}
		result, e := decode(f.buf(2))
		if e != nil {
			return nil, e
		}
		if name != "Route.requestConnection" {
			if e = rpcError(result, name); e != nil {
				var rejected *serverRejection
				c.broken = !errors.As(e, &rejected)
				return nil, e
			}
		}
		c.broken = false
		return result, nil
	}
}
func connect(ctx context.Context, live, write bool) (*Client, error) {
	r, e := findRoute(ctx, live)
	if e != nil {
		return nil, e
	}
	u, e := trusted("wss://"+r.Domain+"/gateway", "wss")
	if e != nil {
		return nil, e
	}
	if u.Path != "/gateway" || u.RawQuery != "" {
		return nil, errors.New("网关路径无效")
	}
	dl := websocket.Dialer{HandshakeTimeout: 9 * time.Second, Proxy: http.ProxyFromEnvironment}
	ws, _, e := dl.DialContext(ctx, u.String(), http.Header{"Origin": {origin}})
	if e != nil {
		return nil, fmt.Errorf("WebSocket 连接失败：%w", e)
	}
	ws.SetReadLimit(4 << 20)
	c := newClient(ws, write)
	f, e := c.rpc(ctx, "Route.requestConnection", joinBytes(vv(2, 1), ss(3, r.ID), vv(4, uint64(time.Now().UnixMilli())), ss(6, "Web")))
	if e != nil || f.num(3) != 1 {
		c.close()
		if e != nil {
			return nil, e
		}
		return nil, errors.New("官方网关未接受握手")
	}
	return c, nil
}
func hashLogin(mail, pass string) []byte {
	h := hmac.New(sha256.New, []byte("lailai"))
	h.Write([]byte(pass))
	return []byte(strings.TrimSpace(mail) + "\n" + hex.EncodeToString(h.Sum(nil)))
}
func loginPacket(record []byte) ([]byte, error) {
	e, h, ok := bytes.Cut(record, []byte{'\n'})
	if !ok || len(e) < 3 || len(e) > 254 || !bytes.Contains(e, []byte{'@'}) || len(h) != 64 {
		return nil, errors.New("本机登录信息格式不正确")
	}
	if _, err := hex.DecodeString(string(h)); err != nil {
		return nil, errors.New("本机登录信息格式不正确")
	}
	id := make([]byte, 16)
	_, _ = rand.Read(id)
	id[6] = id[6]&15 | 64
	id[8] = id[8]&63 | 128
	key := fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
	osName, osVersion := runtime.GOOS, runtime.GOOS
	if runtime.GOOS == "darwin" {
		osName = "mac"
		osVersion = "macOS"
	}
	device := joinBytes(ss(1, "pc"), ss(2, "pc"), ss(3, osName), ss(4, osVersion), vv(5, 1), ss(7, "web"))
	return joinBytes(bb(1, e), bb(2, h), bb(4, device), ss(5, key), bb(6, joinBytes(ss(1, version), ss(2, pkg))), ss(11, "WebGL_2022-"+version), ss(12, "cn")), nil
}

type Level struct {
	ID    uint64 `json:"id"`
	Score uint64 `json:"score"`
}

func (v Level) tier() int { return int(v.ID % 10000 / 100) }

type Snapshot struct {
	accountID        uint64
	Nickname         string
	AvatarID         uint64
	Balance          int
	Claimed, Playing bool
	Rank             int
	Four, Three      Level
}

func session(ctx context.Context, cred []byte, write bool) (*Client, Snapshot, error) {
	return sessionFirst(ctx, cred, write, nil)
}
func sessionFirst(ctx context.Context, cred []byte, write bool, beforeLogin func() error) (*Client, Snapshot, error) {
	c, s, err := login(ctx, cred, write, beforeLogin)
	if err != nil {
		return nil, Snapshot{}, err
	}
	s.Claimed, err = readRevive(ctx, c.rpc)
	if err != nil {
		c.close()
		return nil, Snapshot{}, err
	}
	return c, s, nil
}

func readRevive(ctx context.Context, rpc lobbyCall) (bool, error) {
	info, err := rpc(ctx, "Lobby.fetchReviveCoinInfo", nil)
	if err != nil {
		return false, err
	}
	if info.flags(2) != nil {
		return false, errors.New("今日领取状态无法判断")
	}
	return info.num(2) == 1, nil
}

// Only the reward workflow needs the revive endpoint to be available.
func login(ctx context.Context, cred []byte, write bool, beforeLogin func() error) (*Client, Snapshot, error) {
	c, e := connect(ctx, true, write)
	if e != nil {
		return nil, Snapshot{}, e
	}
	fail := func(e error) (*Client, Snapshot, error) { c.close(); return nil, Snapshot{}, e }
	p, e := loginPacket(cred)
	if e != nil {
		return fail(e)
	}
	if beforeLogin != nil {
		if e = beforeLogin(); e != nil {
			clear(p)
			return fail(e)
		}
	}
	a, e := c.rpc(ctx, "Lobby.login", p)
	clear(p)
	if e != nil {
		var rejected *serverRejection
		if errors.As(e, &rejected) && rejected.code == 151 {
			c.close()
			if _, refreshErr := renewGatewayConfig(ctx); refreshErr != nil {
				return nil, Snapshot{}, fmt.Errorf("雀魂拒绝当前客户端版本（151），更新公开配置失败：%w", refreshErr)
			}
			return nil, Snapshot{}, errors.New("雀魂拒绝当前客户端版本（151）。已刷新公开配置，未重复登录；若再次出现，请更新本工具")
		}
		return fail(e)
	}
	if a.numbers(2) != nil || a.num(2) == 0 || len(a[4]) > 1 || len(a[4]) > 0 && a[4][0].wire != 2 {
		return fail(errors.New("登录未返回账户明细"))
	}
	data, e := a.nested(3)
	if e != nil {
		return fail(e)
	}
	s, e := snapshotFromAccount(data, a.num(2), len(a.buf(4)) > 0)
	if e != nil {
		return fail(e)
	}
	return c, s, nil
}

func snapshotFromAccount(data Fields, id uint64, playing bool) (Snapshot, error) {
	if data.numbers(1, 11, 13) != nil || data.num(1) != 0 && data.num(1) != id {
		return Snapshot{}, errors.New("账号明细与登录结果不符")
	}
	s := Snapshot{accountID: id, Nickname: string(data.buf(2)), AvatarID: data.num(13), Balance: int(data.num(11)), Playing: playing}
	for index, level := range []*Level{&s.Four, &s.Three} {
		i := 21 + index
		if len(data[i]) != 0 {
			f, e := data.nested(i)
			if e != nil {
				return Snapshot{}, e
			}
			if e = f.numbers(1, 2); e != nil {
				return Snapshot{}, e
			}
			*level = Level{ID: f.num(1), Score: f.num(2)}
			s.Rank = max(s.Rank, level.tier())
		}
	}
	return s, nil
}
