package desktop

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/yueli-games/majsoul-go"
)

type Settings struct {
	Mode, Start, End, Seed                      string
	Enabled, Buy, BuyBlue, CatchUp, MonthTicket bool
	CleanupPending                              bool
	ChangedDate                                 string
	EarliestToday                               int
}
type Day struct {
	Date      string
	Attempted bool
	Probes    int
	NextProbe int64
}
type Entry struct {
	Time, Text string
	OK         bool
}
type Manager struct{ Dir string }

func newManager() (Manager, error) {
	d, e := os.UserConfigDir()
	if e != nil {
		return Manager{}, e
	}
	d = filepath.Join(d, "majsoul-assistant")
	if e = os.MkdirAll(d, 0700); e != nil {
		return Manager{}, e
	}
	return Manager{d}, nil
}
func readJSON[T any](path string, def T) (T, error) {
	b, e := os.ReadFile(path)
	if errors.Is(e, os.ErrNotExist) {
		return def, nil
	}
	if e != nil {
		return def, e
	}
	var v T
	e = json.Unmarshal(b, &v)
	return v, e
}
func atomic(path string, b []byte) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".majsoul-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(f.Name(), path)
}
func jsonSave(path string, v any) error {
	b, e := json.MarshalIndent(v, "", "  ")
	if e != nil {
		return e
	}
	return atomic(path, b)
}
func (m Manager) settings() (Settings, error) {
	return readJSON(filepath.Join(m.Dir, "desktop-settings.json"), Settings{Mode: "fixed", Start: "10:00", End: "12:00", CatchUp: true})
}
func minute(s string) (int, error) {
	if len(s) != 5 || s[2] != ':' {
		return 0, errors.New("请输入 HH:MM（24 小时制）")
	}
	h, e := strconv.Atoi(s[:2])
	v, f := strconv.Atoi(s[3:])
	if e != nil || f != nil || h < 0 || h > 23 || v < 0 || v > 59 || fmt.Sprintf("%02d:%02d", h, v) != s {
		return 0, errors.New("请输入有效的 HH:MM")
	}
	return h*60 + v, nil
}
func window(s Settings) (int, int, error) {
	a, e := minute(s.Start)
	if e != nil {
		return 0, 0, e
	}
	if s.Mode == "fixed" {
		return a, min(a+4, 1439), nil
	}
	if s.Mode != "random" {
		return 0, 0, errors.New("请选择固定或随机")
	}
	b, e := minute(s.End)
	if e != nil {
		return 0, 0, e
	}
	if b < a {
		return 0, 0, errors.New("随机时段不能跨午夜，结束时间不能早于开始")
	}
	return a, b, nil
}

var errTodaySkipped = errors.New("今天的新时段已过")

func target(s Settings, date string) (int, int, error) {
	a, b, e := window(s)
	if e != nil {
		return 0, 0, e
	}
	if s.ChangedDate == date {
		if s.Mode == "fixed" && a < s.EarliestToday {
			return 0, 0, errTodaySkipped
		}
		a = max(a, s.EarliestToday)
		if a > b {
			return 0, 0, errTodaySkipped
		}
	}
	if s.Mode == "fixed" {
		return a, b, nil
	}
	if s.Seed == "" {
		return 0, 0, errors.New("尚未保存随机模式")
	}
	m := hmac.New(sha256.New, []byte(s.Seed))
	m.Write([]byte(date + "\x00" + s.Start + "\x00" + s.End))
	return a + int(binary.BigEndian.Uint64(m.Sum(nil))%uint64(b-a+1)), b, nil
}

// Catch-up never carries yesterday's run into today's local date.
const maxDailyProbes = 4

var probeBackoff = [...]time.Duration{3 * time.Minute, 10 * time.Minute, 30 * time.Minute, 30 * time.Minute}

func dueEnd(s Settings, normalEnd int) int {
	if !s.CatchUp {
		return normalEnd
	}
	return 23*60 + 59
}
func reserveProbe(d Day, now time.Time) Day {
	date := now.Format("2006-01-02")
	if d.Date != date {
		d = Day{Date: date}
	}
	if d.Probes < 0 {
		d.Probes = 0
	}
	if d.Probes >= maxDailyProbes {
		return d
	}
	d.NextProbe = now.Add(probeBackoff[d.Probes]).Unix()
	d.Probes++
	return d
}
func due(s Settings, d Day, now time.Time) (bool, error) {
	date := now.Format("2006-01-02")
	if !s.Enabled || d.Date > date || d.Date == date && (d.Attempted || d.Probes >= maxDailyProbes || d.NextProbe > now.Unix()) {
		return false, nil
	}
	t, end, e := target(s, date)
	n := now.Hour()*60 + now.Minute()
	if errors.Is(e, errTodaySkipped) {
		return false, nil
	}
	return e == nil && n >= t && n <= dueEnd(s, end), e
}
func markChanged(s *Settings, now time.Time) {
	s.ChangedDate = now.Format("2006-01-02")
	s.EarliestToday = now.Hour()*60 + now.Minute() + 1
}
func replaceSettings(prev, next Settings, now time.Time) (Settings, error) {
	if _, _, e := window(next); e != nil {
		return prev, e
	}
	next.Seed = prev.Seed
	next.Enabled = prev.Enabled
	next.CleanupPending = prev.CleanupPending
	next.ChangedDate = prev.ChangedDate
	next.EarliestToday = prev.EarliestToday
	if next.Seed == "" {
		r := make([]byte, 16)
		_, _ = rand.Read(r)
		next.Seed = base64.RawURLEncoding.EncodeToString(r)
	}
	if prev.Seed == "" || prev.Mode != next.Mode || prev.Start != next.Start || (next.Mode == "random" && prev.End != next.End) {
		markChanged(&next, now)
	}
	return next, nil
}
func (m Manager) save(s Settings) error {
	gate, e := m.scheduleLock()
	if e != nil {
		return e
	}
	defer gate()
	unlock, e := m.acquire()
	if e != nil {
		return e
	}
	defer unlock()
	p, e := m.settings()
	if e != nil {
		return e
	}
	s, e = replaceSettings(p, s, time.Now())
	if e != nil {
		return e
	}
	return jsonSave(filepath.Join(m.Dir, "desktop-settings.json"), s)
}
func (m Manager) scheduleLock() (func(), error) {
	p := filepath.Join(m.Dir, "schedule-config.lock")
	if e := os.Mkdir(p, 0700); e != nil {
		return nil, errors.New("正在修改定时设置，请稍后再试")
	}
	return func() { _ = os.Remove(p) }, nil
}
func (m Manager) pause(remove func() error) (string, error) {
	unlock, e := m.scheduleLock()
	if e != nil {
		return "", e
	}
	defer unlock()
	s, e := m.settings()
	if e != nil {
		return "", e
	}
	s.Enabled = false
	s.CleanupPending = true
	path := filepath.Join(m.Dir, "desktop-settings.json")
	if e = jsonSave(path, s); e != nil {
		return "", e
	}
	exit, e := m.acquire()
	if e != nil {
		return "已停用定时。当前任务或旧锁仍在；能取得锁后可清理系统任务。", nil
	}
	defer exit()
	if e = remove(); e != nil {
		return "已停用定时，但系统任务未移除：" + e.Error(), nil
	}
	s.CleanupPending = false
	if e = jsonSave(path, s); e != nil {
		return "", e
	}
	return "定时已停用，系统任务已移除。", nil
}
func (m Manager) settingEnabled(v bool) error {
	if !v {
		_, e := m.pause(unregister)
		return e
	}
	gate, e := m.scheduleLock()
	if e != nil {
		return e
	}
	defer gate()
	unlock, e := m.acquire()
	if e != nil {
		return e
	}
	defer unlock()
	s, e := m.settings()
	if e != nil {
		return e
	}
	if _, _, e = window(s); e != nil {
		return e
	}
	if s.Enabled {
		return nil
	}
	if s.CleanupPending {
		return errors.New("先清理旧系统任务，再启用定时")
	}
	s, e = replaceSettings(s, s, time.Now())
	if e != nil {
		return e
	}
	markChanged(&s, time.Now())
	if _, e = m.gameCredentials(); e != nil {
		return e
	}
	if e = register(); e != nil {
		return e
	}
	s.Enabled = true
	if e = jsonSave(filepath.Join(m.Dir, "desktop-settings.json"), s); e != nil {
		_ = unregister()
		return e
	}
	return nil
}

type AccountView struct {
	Nickname      string
	AvatarID      uint64
	Balance       int
	Claimed       bool
	Updated       time.Time
	ReviveChecked time.Time
	Four, Three   Level
	Playing       bool
}

func (m Manager) accountView() AccountView {
	v, _ := readJSON(filepath.Join(m.Dir, "desktop-account-view.json"), AccountView{})
	return v
}

func (m Manager) saveAccountView(v AccountView) error {
	return jsonSave(filepath.Join(m.Dir, "desktop-account-view.json"), v)
}

func (m Manager) cacheAccount(s Snapshot) {
	_ = m.saveAccountView(s.view(time.Now()))
}

// A profile response says nothing about today's revive reward. Only a
// verified revive response may advance its timestamp. The caller holds
// the account lock, and changing credentials writes a complete snapshot.
func (m Manager) cacheProfile(s Snapshot, checked time.Time) error {
	prev := m.accountView()
	v := s.view(checked)
	v.Claimed, v.ReviveChecked = prev.Claimed, prev.ReviveChecked
	return m.saveAccountView(v)
}

func (s Snapshot) view(at time.Time) AccountView {
	return AccountView{Nickname: s.Nickname, AvatarID: s.AvatarID, Balance: s.Balance, Claimed: s.Claimed, Updated: at, ReviveChecked: at, Four: s.Four, Three: s.Three, Playing: s.Playing}
}
func (m Manager) stillActive() error {
	s, e := m.settings()
	if e != nil {
		return e
	}
	if !s.Enabled {
		return errors.New("定时已停用，不再发送登录或交易请求")
	}
	return nil
}
func (m Manager) planText() string {
	s, e := m.settings()
	if e != nil {
		return "读取失败"
	}
	if !s.Enabled {
		if _, _, err := window(s); err != nil {
			return "时间无效"
		}
		if s.Mode == "random" {
			return s.Start + "–" + s.End
		}
		return s.Start
	}
	d, e := readJSON(filepath.Join(m.Dir, "desktop-day.json"), Day{})
	if e != nil {
		return "读取失败"
	}
	now := time.Now()
	for i := 0; i < 2; i++ {
		day := now.AddDate(0, 0, i).Format("2006-01-02")
		if d.Date > day || d.Date == day && (d.Attempted || d.Probes >= maxDailyProbes) {
			continue
		}
		targetMinute, end, e := target(s, day)
		if e != nil {
			continue
		}
		if i == 0 && now.Hour()*60+now.Minute() > dueEnd(s, end) {
			continue
		}
		description := fmt.Sprintf("%02d:%02d", targetMinute/60, targetMinute%60)
		if i == 0 && now.Hour()*60+now.Minute() > targetMinute {
			if s.CatchUp && now.Hour()*60+now.Minute() > end {
				return "等待补跑"
			}
			return "当前时段"
		}
		if i == 0 {
			return "今天 " + description
		}
		return "明天 " + description
	}
	return "暂无计划"
}
func (m Manager) history() ([]Entry, error) {
	return readJSON(filepath.Join(m.Dir, "desktop-log.json"), []Entry{})
}
func (m Manager) log(text string, ok bool) error {
	old, e := m.history()
	if e != nil {
		return e
	}
	old = append([]Entry{{Time: time.Now().Format("01-02 15:04"), Text: text, OK: ok}}, old...)
	if len(old) > 25 {
		old = old[:25]
	}
	return jsonSave(filepath.Join(m.Dir, "desktop-log.json"), old)
}
func (m Manager) credential() ([]byte, error) {
	p := filepath.Join(m.Dir, "desktop-login")
	b, e := os.ReadFile(p)
	if e == nil {
		if len(b) > 4096 {
			clear(b)
			return nil, errors.New("登录信息格式异常")
		}
		if runtime.GOOS == "windows" {
			defer clear(b)
			return windowsCrypt("Unprotect", b)
		}
		return b, nil
	}
	if !errors.Is(e, os.ErrNotExist) {
		return nil, errors.New("无法读取本机登录信息")
	}
	return nil, errors.New("尚未保存游戏账户")
}
func windowsCrypt(verb string, b []byte) ([]byte, error) {
	if verb != "Protect" && verb != "Unprotect" {
		return nil, errors.New("invalid DPAPI operation")
	}
	script := "$ErrorActionPreference='Stop'; Add-Type -AssemblyName System.Security; $b=[Convert]::FromBase64String([Console]::In.ReadToEnd()); $out=[Security.Cryptography.ProtectedData]::" + verb + "($b,$null,[Security.Cryptography.DataProtectionScope]::CurrentUser); [Console]::Write([Convert]::ToBase64String($out))"
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, winTool("WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", script)
	encoded := make([]byte, base64.StdEncoding.EncodedLen(len(b)))
	base64.StdEncoding.Encode(encoded, b)
	defer clear(encoded)
	c.Stdin = bytes.NewReader(encoded)
	out, e := c.Output()
	defer clear(out)
	if e != nil {
		return nil, errors.New("无法访问 Windows 用户凭据保护")
	}
	dec := make([]byte, base64.StdEncoding.DecodedLen(len(out)))
	n, e := base64.StdEncoding.Decode(dec, out)
	if e != nil {
		clear(dec)
		return nil, errors.New("无法解码 Windows 用户凭据")
	}
	return dec[:n], nil
}
func (q *readSession) remember(parent context.Context, mail, pass string) (string, error) {
	m := q.m
	const invalidInput = "请填写有效的游戏邮箱和密码"
	if len(pass) > 1024 {
		return "", errors.New(invalidInput)
	}
	password := []byte(pass)
	cred, e := majsoul.NewCredentials(mail, password)
	clear(password)
	if e != nil {
		return "", errors.New(invalidInput)
	}
	unlock, e := m.acquire()
	if e != nil {
		return "", e
	}
	defer unlock()
	ctx, cancel := context.WithTimeout(parent, 55*time.Second)
	defer cancel()
	q.close()
	client, account, e := sessionFirst(ctx, cred, nil)
	if e != nil {
		return "", e
	}
	defer func() {
		if q.client != client {
			client.Close()
		}
	}()
	record := cred.ExportLoginRecord()
	defer clear(record)
	save := record
	if runtime.GOOS == "windows" {
		save, e = windowsCrypt("Protect", record)
		if e != nil {
			return "", e
		}
		defer clear(save)
	}
	if e = ctx.Err(); e != nil {
		return "", e
	}
	path := filepath.Join(m.Dir, "desktop-login")
	if e = atomic(path, save); e != nil {
		return "", e
	}
	identity, e := os.Stat(path)
	if e != nil {
		return "", errors.New("无法确认已保存的账户")
	}
	q.profileAt = time.Now()
	_ = m.saveAccountView(account.view(q.profileAt))
	q.client, q.account, q.identity, q.blocked = client, account, identity, nil
	q.park()
	return "账户已验证并保存。", nil
}
func (m Manager) acquire() (func(), error) {
	p := filepath.Join(m.Dir, "claim.lock")
	if e := os.Mkdir(p, 0700); e != nil {
		return nil, errors.New("另一个任务正在运行，或上次异常退出留下锁")
	}
	return func() { _ = os.Remove(p) }, nil
}
func (m Manager) run(mode string) (text string, e error) {
	if mode != "query" && mode != "tick" {
		return "", errors.New("未知运行模式")
	}
	s, e := m.settings()
	if e != nil {
		return "", e
	}
	path := filepath.Join(m.Dir, "desktop-day.json")
	if mode == "tick" {
		d, e := readJSON(path, Day{})
		if e != nil {
			return "", e
		}
		ok, e := due(s, d, time.Now())
		if !ok || e != nil {
			return "", e
		}
	}
	unlock, e := m.acquire()
	if e != nil {
		return "", e
	}
	defer unlock()
	s, e = m.settings()
	if e != nil {
		return "", e
	}
	var beforeLogin func() error
	if mode == "tick" {
		d, e := readJSON(path, Day{})
		if e != nil {
			return "", e
		}
		now := time.Now()
		valid, e := due(s, d, now)
		if !valid || e != nil {
			return "", e
		}
		ticket := reserveProbe(d, now)
		if e = jsonSave(path, ticket); e != nil {
			return "", e
		}
		beforeLogin = func() error {
			if e := m.stillActive(); e != nil {
				return e
			}
			current := time.Now()
			// Even if the gateway was slow, do not begin after the allowed window or date.
			valid, e := due(s, d, current)
			if e != nil {
				return e
			}
			if !valid || current.Format("2006-01-02") != ticket.Date {
				return errors.New("已错过本次补跑窗口，未登录")
			}
			ticket.Attempted = true
			return jsonSave(path, ticket)
		}
	}
	defer func() {
		msg := text
		if e != nil {
			msg = e.Error()
			if text != "" {
				msg = text + " · " + msg
			}
		}
		if mode == "tick" && msg != "" {
			_ = m.log(msg, e == nil)
		}
	}()
	credential, e := m.gameCredentials()
	if e != nil {
		return "", e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 110*time.Second)
	defer cancel()
	c, account, e := sessionFirst(ctx, credential, beforeLogin)
	if e != nil {
		return "", e
	}
	defer c.Close()
	m.cacheAccount(account)
	if mode == "query" {
		return rewardStatus(account), nil
	}
	plan := rewardPlan{
		gifts: s.gifts(), month: s.MonthTicket,
		beforeWrite: m.stillActive, observe: m.cacheAccount, checkShop: verifyShop,
	}
	return plan.run(ctx, c, account)
}
