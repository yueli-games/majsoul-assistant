package desktop

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const origin = "https://game.maj-soul.com"
const version = "0.16.299"
const pkg = "4.0.51"
const shopHash = "db7d7b835fdaffb53a1f456f41364312e81209b2"
const amount = 18000
const price = 15000

var webVersion = regexp.MustCompile("^[0-9]+\\.[0-9]+\\.[0-9]+\\.w$")
var pinnedPkg = regexp.MustCompile("productVersion\\s*:\\s*[\"']4\\.0\\.51[\"']")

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
	if b := f.buf(tag); b != nil {
		e, err := decode(b)
		if err != nil {
			return err
		}
		if n := e.num(1); n != 0 {
			return &serverRejection{method: name, code: n}
		}
	}
	return nil
}
func trusted(raw, scheme string) (*url.URL, error) {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != scheme || u.User != nil || u.Fragment != "" || (u.Port() != "" && u.Port() != "443") || !(u.Hostname() == "maj-soul.com" || strings.HasSuffix(u.Hostname(), ".maj-soul.com")) {
		return nil, errors.New("未识别的雀魂服务地址")
	}
	return u, nil
}

var web = &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type publicHTTPError struct{ status int }

func (e *publicHTTPError) Error() string {
	return fmt.Sprintf("公开配置返回 HTTP %d", e.status)
}

func public(ctx context.Context, raw string) ([]byte, error) {
	u, e := trusted(raw, "https")
	if e != nil {
		return nil, e
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if e != nil {
		return nil, e
	}
	res, e := web.Do(req)
	if e != nil {
		return nil, fmt.Errorf("读取雀魂公开配置失败: %w", e)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, &publicHTTPError{status: res.StatusCode}
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, (16<<20)+1))
	if e != nil {
		return nil, e
	}
	if len(b) > 16<<20 {
		return nil, errors.New("公开配置太大")
	}
	return b, nil
}
func publicJSON(ctx context.Context, raw string, v any) error {
	b, e := public(ctx, raw)
	if e != nil {
		return e
	}
	return json.Unmarshal(b, v)
}

type route struct {
	ID            string
	SSL           bool
	State, Domain string
}

type gatewayConfig struct{ version, url string }
type discoveryCache struct {
	mu      sync.Mutex
	value   gatewayConfig
	expires time.Time
	running chan struct{}
}

const configFreshness = 5 * time.Minute

// The persistent cache contains only a public version and HTTPS gateway.
type storedGateway struct {
	Version, URL, Package string
	Checked               time.Time
}

func gatewayCacheFile() string {
	root, e := os.UserCacheDir()
	if e != nil {
		return ""
	}
	return filepath.Join(root, "majsoul-assistant", "gateway-v1.json")
}
func readCachedGateway(path string, now time.Time) (gatewayConfig, bool) {
	if path == "" {
		return gatewayConfig{}, false
	}
	f, e := os.Open(path)
	if e != nil {
		return gatewayConfig{}, false
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 4097))
	if e != nil || len(b) > 4096 {
		return gatewayConfig{}, false
	}
	var v storedGateway
	if e = json.Unmarshal(b, &v); e != nil || v.Package != pkg || !webVersion.MatchString(v.Version) || v.Checked.After(now) || v.Checked.IsZero() {
		return gatewayConfig{}, false
	}
	if _, e = trusted(v.URL, "https"); e != nil {
		return gatewayConfig{}, false
	}
	return gatewayConfig{version: v.Version, url: v.URL}, true
}
func saveCachedGateway(path string, v gatewayConfig, now time.Time) {
	if path == "" {
		return
	}
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return
	}
	_ = jsonSave(path, storedGateway{Version: v.version, URL: v.url, Package: pkg, Checked: now})
}
func publicConfigForLogin(ctx context.Context) (gatewayConfig, error) {
	file := gatewayCacheFile()
	if v, ok := readCachedGateway(file, time.Now()); ok {
		return v, nil
	}
	return downloadGatewayConfig(ctx)
}

func downloadGatewayConfig(ctx context.Context) (gatewayConfig, error) {
	v, e := readGatewayConfig(ctx, true)
	if e == nil {
		saveCachedGateway(gatewayCacheFile(), v, time.Now())
	}
	return v, e
}

var versionedConfig discoveryCache

func renewGatewayConfig(ctx context.Context) (gatewayConfig, error) {
	versionedConfig.clear()
	if file := gatewayCacheFile(); file != "" {
		_ = os.Remove(file)
	}
	return versionedConfig.get(ctx, downloadGatewayConfig)
}

func (c *discoveryCache) get(ctx context.Context, load func(context.Context) (gatewayConfig, error)) (gatewayConfig, error) {
	for {
		c.mu.Lock()
		if time.Now().Before(c.expires) {
			v := c.value
			c.mu.Unlock()
			return v, nil
		}
		if pending := c.running; pending != nil {
			c.mu.Unlock()
			select {
			case <-pending:
			case <-ctx.Done():
				return gatewayConfig{}, ctx.Err()
			}
			continue
		}
		pending := make(chan struct{})
		c.running = pending
		c.mu.Unlock()
		v, e := load(ctx)
		c.mu.Lock()
		if e == nil {
			c.value = v
			c.expires = time.Now().Add(configFreshness)
		}
		c.running = nil
		close(pending)
		c.mu.Unlock()
		return v, e
	}
}
func (c *discoveryCache) clear() {
	c.mu.Lock()
	c.expires = time.Time{}
	c.mu.Unlock()
}

func readGatewayConfig(ctx context.Context, checkPackage bool) (gatewayConfig, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	pkgCheck := make(chan error, 1)
	if checkPackage {
		go func() {
			b, e := public(ctx, origin+"/1/index.html")
			if e == nil && !pinnedPkg.Match(b) {
				e = errors.New("官方客户端版本已变化，未登录")
			}
			pkgCheck <- e
		}()
	}
	var v struct{ Version string }
	if e := publicJSON(ctx, origin+"/1/version.json", &v); e != nil {
		return gatewayConfig{}, e
	}
	if !webVersion.MatchString(v.Version) {
		return gatewayConfig{}, errors.New("未知网关版本")
	}
	var manifest struct {
		Res map[string]struct{ Prefix string }
	}
	if e := publicJSON(ctx, origin+"/1/resversion"+v.Version+".json", &manifest); e != nil {
		return gatewayConfig{}, e
	}
	pref := manifest.Res["config.json"].Prefix
	if len(pref) < 2 || pref[0] != 'v' || !webVersion.MatchString(pref[1:]) {
		return gatewayConfig{}, errors.New("未识别的配置版本")
	}
	var cfg struct {
		IP []struct {
			Name     string
			Gateways []struct{ URL string }
		}
	}
	if e := publicJSON(ctx, origin+"/1/"+pref+"/config.json", &cfg); e != nil {
		return gatewayConfig{}, e
	}
	for _, group := range cfg.IP {
		if group.Name != "player" || len(group.Gateways) == 0 {
			continue
		}
		g, e := trusted(group.Gateways[0].URL, "https")
		if e != nil {
			return gatewayConfig{}, e
		}
		if checkPackage {
			select {
			case e = <-pkgCheck:
				if e != nil {
					return gatewayConfig{}, e
				}
			case <-ctx.Done():
				return gatewayConfig{}, ctx.Err()
			}
		}
		return gatewayConfig{version: v.Version, url: g.String()}, nil
	}
	return gatewayConfig{}, errors.New("未找到官方网关配置")
}

func warmGatewayConfig(ctx context.Context) {
	_, _ = versionedConfig.get(ctx, publicConfigForLogin)
}
func findRoute(ctx context.Context, live bool) (route, error) {
	var config gatewayConfig
	var e error
	if live {
		config, e = versionedConfig.get(ctx, publicConfigForLogin)
	} else {
		config, e = readGatewayConfig(ctx, false)
	}
	if e != nil {
		return route{}, e
	}
	if !live {
		return fetchRoute(ctx, config)
	}
	return routeWithRecovery(ctx, config, fetchRoute, renewGatewayConfig)
}

// Only explicit endpoint retirement triggers a refresh before login.
// Maintenance, timeouts, rate limits and other failures do not invalidate it.
func routeWithRecovery(ctx context.Context, config gatewayConfig, fetch func(context.Context, gatewayConfig) (route, error), renew func(context.Context) (gatewayConfig, error)) (route, error) {
	r, err := fetch(ctx, config)
	var status *publicHTTPError
	if !errors.As(err, &status) || (status.status != http.StatusNotFound && status.status != http.StatusGone) {
		return r, err
	}
	updated, e := renew(ctx)
	if e != nil {
		return route{}, fmt.Errorf("线路已失效，更新公开配置失败：%w", e)
	}
	if updated == config {
		return route{}, err
	}
	return fetch(ctx, updated)
}

func fetchRoute(ctx context.Context, config gatewayConfig) (route, error) {
	g, e := trusted(config.url, "https")
	if e != nil {
		return route{}, e
	}
	g.Path = "/api/clientgate/routes"
	g.RawPath = ""
	g.RawQuery = url.Values{"platform": {"Web"}, "version": {config.version}, "lang": {"chst"}}.Encode()
	var answer struct {
		Data struct {
			Maintenance []json.RawMessage
			Routes      []route
		}
	}
	if e = publicJSON(ctx, g.String(), &answer); e != nil {
		return route{}, e
	}
	if len(answer.Data.Maintenance) > 0 {
		return route{}, errors.New("雀魂维护中，未登录")
	}
	for _, r := range answer.Data.Routes {
		if r.SSL && r.ID != "" && (r.State == "normal" || r.State == "idle") {
			return r, nil
		}
	}
	return route{}, errors.New("没有可用的官方线路")
}

type Client struct {
	ws    *websocket.Conn
	id    uint16
	write bool
}

func (c *Client) close() { _ = c.ws.Close() }
func (c *Client) rpc(ctx context.Context, name string, p []byte) (Fields, error) {
	switch name {
	case "Route.requestConnection", "Lobby.login", "Lobby.fetchReviveCoinInfo", "Lobby.fetchShopInfo", "Lobby.fetchMonthTicketInfo", "Lobby.fetchServerTime":
	case "Lobby.gainReviveCoin", "Lobby.buyFromZHP", "Lobby.payMonthTicket":
		if !c.write {
			return nil, errors.New("只读操作不允许写入")
		}
	default:
		return nil, errors.New("未知请求")
	}
	c.id++
	body := joinBytes([]byte{2, byte(c.id), byte(c.id >> 8)}, ss(1, ".lq."+name), bb(2, p))
	defer clear(body)
	d := time.Now().Add(10 * time.Second)
	if limit, ok := ctx.Deadline(); ok && limit.Before(d) {
		d = limit
	}
	_ = c.ws.SetWriteDeadline(d)
	_ = c.ws.SetReadDeadline(d)
	if e := c.ws.WriteMessage(websocket.BinaryMessage, body); e != nil {
		return nil, fmt.Errorf("%s 发送失败", name)
	}
	for {
		m, b, e := c.ws.ReadMessage()
		if e != nil {
			return nil, fmt.Errorf("%s 未收到确认，停止", name)
		}
		if m != websocket.BinaryMessage || len(b) < 3 || b[0] != 3 || binary.LittleEndian.Uint16(b[1:3]) != c.id {
			continue
		}
		f, e := decode(b[3:])
		if e != nil {
			return nil, e
		}
		if n := f.buf(1); len(n) > 0 && string(n) != ".lq."+name {
			return nil, errors.New("回执与请求不匹配")
		}
		result, e := decode(f.buf(2))
		if e != nil {
			return nil, e
		}
		if name != "Route.requestConnection" {
			if e = rpcError(result, name); e != nil {
				return nil, e
			}
		}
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
	c := &Client{ws: ws, write: write}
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

type Snapshot struct {
	Nickname         string
	AvatarID         uint64
	Balance          int
	Claimed, Playing bool
	Rank             int
}

func session(ctx context.Context, cred []byte, write bool) (*Client, Snapshot, error) {
	return sessionFirst(ctx, cred, write, nil)
}
func sessionFirst(ctx context.Context, cred []byte, write bool, beforeLogin func() error) (*Client, Snapshot, error) {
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
	if a.num(2) == 0 || a.buf(3) == nil {
		return fail(errors.New("登录未返回账户明细"))
	}
	data, e := decode(a.buf(3))
	if e != nil {
		return fail(e)
	}
	s := Snapshot{Nickname: string(data.buf(2)), AvatarID: data.num(13), Balance: int(data.num(11)), Playing: len(a.buf(4)) > 0}
	for _, i := range []int{21, 22} {
		if b := data.buf(i); b != nil {
			f, e := decode(b)
			if e != nil {
				return fail(e)
			}
			tier := int(f.num(1) % 10000 / 100)
			if tier > s.Rank {
				s.Rank = tier
			}
		}
	}
	info, e := c.rpc(ctx, "Lobby.fetchReviveCoinInfo", nil)
	if e != nil {
		return fail(e)
	}
	if n := info.num(2); n <= 1 {
		s.Claimed = n == 1
	} else {
		return fail(errors.New("今日领取状态无法判断"))
	}
	return c, s, nil
}

type gift struct {
	ID   uint64
	Name string
}

var gifts = []gift{{4, "美味果酒"}, {2, "懷舊掌上型遊戲機"}, {6, "熊公仔"}, {8, "樸素的小裙子"}}

type stock struct {
	Gift gift
	Left int
}

func stockList(f Fields) ([]stock, error) {
	s, e := decode(f.buf(2))
	if e != nil {
		return nil, e
	}
	if s.buf(1) == nil {
		return nil, errors.New("未返回杂货屋")
	}
	z, e := decode(s.buf(1))
	if e != nil {
		return nil, e
	}
	shelf := map[uint64]bool{}
	counts := map[uint64]uint64{}
	for _, v := range z[1] {
		if v.wire == 0 {
			shelf[v.n] = true
			continue
		}
		if v.wire != 2 {
			return nil, errors.New("货架编号无效")
		}
		p := v.b
		for len(p) > 0 {
			id, n := binary.Uvarint(p)
			if n <= 0 || id > 4294967295 {
				return nil, errors.New("货架编号无效")
			}
			shelf[id] = true
			p = p[n:]
		}
	}
	for _, v := range z[2] {
		r, e := decode(v.b)
		if e != nil {
			return nil, e
		}
		id := r.num(1)
		if id == 0 {
			return nil, errors.New("库存表无法确认")
		}
		if _, ok := counts[id]; ok {
			return nil, errors.New("库存表重复")
		}
		counts[id] = r.num(2)
	}
	var found []stock
	for _, g := range gifts {
		if shelf[g.ID] && counts[g.ID] < 4 {
			found = append(found, stock{g, 4 - int(counts[g.ID])})
		}
	}
	return found, nil
}
func chooseGift(f Fields) (gift, error) {
	list, e := stockList(f)
	if e != nil {
		return gift{}, e
	}
	if len(list) == 0 {
		return gift{}, errors.New("没有已核对的绿色礼物库存")
	}
	return list[0].Gift, nil
}

// Leave less than the price of a green gift before claiming.
func plannedGifts(balance int, enabled bool) int {
	if !enabled || balance < price {
		return 0
	}
	return balance / price
}
func lowerBalance(start Snapshot, inventory func() ([]stock, error), buyOne func(gift) (Snapshot, error)) (Snapshot, int, error) {
	s := start
	bought := 0
	for remaining := plannedGifts(s.Balance, true); remaining > 0; remaining = plannedGifts(s.Balance, true) {
		if s.Claimed || s.Playing || s.Rank != 4 {
			return s, bought, errors.New("当前领取条件变化，不再购买")
		}
		items, e := inventory()
		if e != nil {
			return s, bought, e
		}
		total := 0
		var next gift
		for _, v := range items {
			if v.Left > 0 {
				if next.ID == 0 {
					next = v.Gift
				}
				total += v.Left
			}
		}
		if total < remaining {
			return s, bought, fmt.Errorf("至少需要 %d 件绿礼物，已核对库存 %d 件，不再购买", remaining, total)
		}
		after, e := buyOne(next)
		if e != nil {
			return s, bought, e
		}
		if after.Balance != s.Balance-price {
			return s, bought, errors.New("购买后余额与单件价格不符，停止")
		}
		bought++
		s = after
	}
	return s, bought, nil
}
func execute(ctx context.Context, cred []byte, claim, buy bool) (string, error) {
	return executeFirst(ctx, cred, claim, buy, nil)
}
func executeFirst(ctx context.Context, cred []byte, claim, buy bool, beforeLogin func() error) (string, error) {
	return executeObserved(ctx, cred, claim, buy, beforeLogin, nil, nil)
}
func executeObserved(ctx context.Context, cred []byte, claim, buy bool, beforeLogin, beforeWrite func() error, observe func(Snapshot)) (string, error) {
	return executeRewards(ctx, cred, claim, buy, false, beforeLogin, beforeWrite, observe)
}

func executeRewards(ctx context.Context, cred []byte, claim, buy, month bool, beforeLogin, beforeWrite func() error, observe func(Snapshot)) (text string, err error) {
	c, s, e := sessionFirst(ctx, cred, claim, beforeLogin)
	if e != nil {
		return "", e
	}
	defer func() {
		if c != nil {
			c.close()
		}
	}()
	if observe != nil {
		observe(s)
	}
	if !claim {
		text := "未领取"
		if s.Claimed {
			text = "已领取"
		}
		return "余额 " + strconv.Itoa(s.Balance) + " 铜币 · 今天" + text, nil
	}
	if s.Playing {
		return "", errors.New("账号有未结束的对局，未操作")
	}
	if month {
		monthText, monthErr := claimMonthTicket(ctx, c.rpc, beforeWrite)
		defer func() {
			if text == "" {
				text = monthText
			} else if monthText != "" {
				text = monthText + " · " + text
			}
			err = errors.Join(monthErr, err)
		}()
		// A write may have reached the server, or the socket may be unusable.
		// Do not send any more writes on this run after an uncertain result.
		if monthErr != nil {
			return "", nil
		}
	}
	if s.Claimed {
		return "复活币今天已领", nil
	}
	if s.Rank != 4 {
		return "", errors.New("当前不是雀豪，未操作")
	}
	before := s.Balance
	name := ""
	if !buy && before >= amount {
		return "余额达到门槛，未启用购买绿礼物", nil
	}
	if plannedGifts(before, buy) > 0 {
		h, e := public(ctx, origin+"/assetbundles/DXT/bundle_hash.txt")
		if e != nil {
			return "", e
		}
		if strings.TrimSpace(string(h)) != shopHash {
			return "", errors.New("商店配置有变化，未购买")
		}
		var qty int
		s, qty, e = lowerBalance(s, func() ([]stock, error) {
			r, e := c.rpc(ctx, "Lobby.fetchShopInfo", nil)
			if e != nil {
				return nil, e
			}
			return stockList(r)
		}, func(g gift) (Snapshot, error) {
			if beforeWrite != nil {
				if err := beforeWrite(); err != nil {
					return Snapshot{}, err
				}
			}
			if _, e = c.rpc(ctx, "Lobby.buyFromZHP", joinBytes(vv(1, g.ID), vv(2, 1))); e != nil {
				return Snapshot{}, fmt.Errorf("购买结果未确认，不重发：%w", e)
			}
			c.close()
			var next Snapshot
			c, next, e = session(ctx, cred, true)
			if e != nil {
				return Snapshot{}, fmt.Errorf("买礼物后未能查账，不再操作：%w", e)
			}
			if observe != nil {
				observe(next)
			}
			return next, nil
		})
		if e != nil {
			if qty > 0 {
				return "", fmt.Errorf("已核对买了 %d 件，未领取：%w", qty, e)
			}
			return "", e
		}
		name = fmt.Sprintf("（先购买 %d 件绿礼物）", qty)
	}
	if s.Balance >= amount || s.Claimed || s.Playing || s.Rank != 4 {
		return "", errors.New("当前状态不满足领取条件，未领取")
	}
	if beforeWrite != nil {
		if err := beforeWrite(); err != nil {
			return "", err
		}
	}
	if _, e = c.rpc(ctx, "Lobby.gainReviveCoin", nil); e != nil {
		return "", fmt.Errorf("领取未确认，不重发：%w", e)
	}
	c.close()
	c, after, e := session(ctx, cred, false)
	if e != nil {
		return "", fmt.Errorf("领取后未能查账，不重发：%w", e)
	}
	if observe != nil {
		observe(after)
	}
	if !after.Claimed || after.Balance-s.Balance != amount {
		return "", errors.New("领取后余额或状态不符，不重发")
	}
	return fmt.Sprintf("已领取 18,000 铜币%s，余额 %d → %d", name, before, after.Balance), nil
}
