package desktop

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/yueli-games/majsoul-go"
)

// Both the scheduler and the window hold the account lock across the entire
// read/reserve/verify sequence. Schedule changes never reset this ledger.
type giftUsage struct {
	Checked time.Time
	Spent   int
	Pending int
}

type giftBudget struct {
	path string
	giftUsage
}

func (m Manager) allowance(id uint64, now time.Time) giftAllowance {
	b, err := m.giftBudget(id, now)
	if err != nil {
		return giftAllowance{blocked: err}
	}
	return giftAllowance{known: true, remaining: giftDailyLimit - b.Spent}
}

func (m Manager) giftBudget(accountID uint64, now time.Time) (*giftBudget, error) {
	if m.Dir == "" || accountID == 0 || now.IsZero() {
		return nil, errors.New("无法核实账户或服务器时间，未购买")
	}
	key := sha256.Sum256([]byte(strconv.FormatUint(accountID, 10)))
	path := filepath.Join(m.Dir, fmt.Sprintf("desktop-gifts-%x.json", key[:16]))
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &giftBudget{path, giftUsage{Checked: now}}, nil
	}
	var u giftUsage
	if err != nil || json.Unmarshal(data, &u) != nil || u.Checked.IsZero() || (u.Spent == 0 && u.Pending == 0) || u.Checked.After(now) || u.Spent < 0 ||
		u.Spent > giftDailyLimit || u.Spent%greenPrice != 0 ||
		(u.Pending != 0 && u.Pending != greenPrice && u.Pending != bluePrice) || u.Pending > giftDailyLimit-u.Spent {
		return nil, errors.New("无法核实今日礼物花费，未购买")
	}
	if !majsoul.SameGameDay(u.Checked, now) {
		u = giftUsage{Checked: now}
	}
	if u.Pending != 0 {
		return nil, errors.New("上次购买结果未确认，今天暂停买礼物，请到游戏内核对")
	}
	u.Checked = now
	return &giftBudget{path, u}, nil
}

// Record the possible debit before sending the RPC. A lost response or a
// process exit must not make the same allowance available a second time.
func (b *giftBudget) reserve(price int, now time.Time) error {
	if now.Before(b.Checked) || !majsoul.SameGameDay(b.Checked, now) {
		return errors.New("每日额度已重置或服务器时间异常，请刷新后再执行")
	}
	if b.Pending != 0 || (price != greenPrice && price != bluePrice) || price > giftDailyLimit-b.Spent {
		return errors.New("无法确认剩余购买额度，停止购买")
	}
	b.Checked, b.Pending = now, price
	if err := jsonSave(b.path, b.giftUsage); err != nil {
		return errors.New("无法记录礼物额度，未下单，请检查本机存储空间")
	}
	return nil
}

// Only a local veto before dispatch can release a reservation. A timeout,
// disconnect or missing receipt leaves Pending intact, including on restart.
func (b *giftBudget) cancelUnsent() error {
	if b.Pending == 0 {
		return errors.New("未找到本次预留的礼物额度")
	}
	cleared := b.giftUsage
	cleared.Pending = 0
	var err error
	if cleared.Spent == 0 {
		err = os.Remove(b.path)
	} else {
		err = jsonSave(b.path, cleared)
	}
	if err != nil {
		return errors.New("本笔未发送，预留额度未能解除，请检查本机存储")
	}
	b.giftUsage = cleared
	return nil
}

func (b *giftBudget) confirm(before, after int) error {
	if b.Pending == 0 || before-after != b.Pending {
		return errors.New("购买后余额与单件价格不符，请到游戏内核对")
	}
	b.Spent += b.Pending
	b.Pending = 0
	if err := jsonSave(b.path, b.giftUsage); err != nil {
		return errors.New("未能保存礼物花费，已停止购买，请检查本机存储空间")
	}
	return nil
}
