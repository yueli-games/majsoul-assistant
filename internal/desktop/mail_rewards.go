package desktop

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/yueli-games/majsoul-go"
	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/lobby"
	"github.com/yueli-games/majsoul-go/lq"
)

type mailReader interface {
	Mailbox(context.Context) (majsoul.Mailbox, error)
	Bag(context.Context) ([]majsoul.Item, error)
}

var (
	errMailUnconfirmed = errors.New("邮件附件领取未确认，不会重发，请在游戏邮箱核对")
	errMailStorage     = errors.New("无法保存邮件领取状态，已停止，请检查本机存储")
)

// The account lock covers both entry points. Keep only fingerprints of
// unresolved sends, never the account, letter, reward contents or receipt.
type mailGuard struct {
	path    string
	pending map[string]bool
}

func (m Manager) mailGuard(accountID uint64) (mailGuard, error) {
	if accountID == 0 || m.Dir == "" {
		return mailGuard{}, gameError(majsoul.ErrAccount)
	}
	hash := sha256.Sum256([]byte(fmt.Sprint(accountID)))
	path := filepath.Join(m.Dir, fmt.Sprintf("desktop-mail-%x.json", hash[:16]))
	pending, err := readJSON(path, map[string]bool{})
	if err != nil || pending == nil {
		return mailGuard{}, errors.New("无法核实上次邮件领取结果，请在游戏邮箱核对")
	}
	return mailGuard{path, pending}, nil
}

func mailKey(accountID uint64, id uint32) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d/%d", accountID, id))))
}

// Reading the mailbox may reconcile a previously lost receipt. The read-only
// view never changes the on-disk guard or retries a claim.
func (g mailGuard) unresolved(accountID uint64, box majsoul.Mailbox) bool {
	if len(g.pending) == 0 {
		return false
	}
	left := len(g.pending)
	for _, id := range box.TakenIDs {
		if g.pending[mailKey(accountID, id)] {
			left--
		}
	}
	return left > 0
}

func (g mailGuard) save() error {
	if jsonSave(g.path, g.pending) != nil {
		return errMailStorage
	}
	return nil
}

// Always start with a fresh mailbox. Each subsequent confirmation is also
// the source of truth for the next letter. Defer newly arrived mail.
func (p rewardPlan) claimMail(ctx context.Context, c rewardClient, actions lobby.MailboxActions, s Snapshot) (text string, err error) {
	box, e := c.Mailbox(ctx)
	if e != nil {
		return "", fmt.Errorf("邮件查询失败：%w", gameError(e))
	}
	guard, e := p.manager.mailGuard(s.accountID)
	if e != nil {
		return "", e
	}
	before := len(guard.pending)
	for _, id := range box.TakenIDs {
		delete(guard.pending, mailKey(s.accountID, id))
	}
	if len(guard.pending) != before {
		if e = guard.save(); e != nil {
			return "", e
		}
	}
	confirmed, blocked := 0, 0
	sent, fresh := false, true
	defer func() {
		if fresh && p.observeMail != nil {
			view := summarizeMail(box)
			view.uncertain = guard.unresolved(s.accountID, box)
			p.observeMail(view)
		}
		if confirmed > 0 {
			text = fmt.Sprintf("已领取 %d 封邮件的附件", confirmed)
		}
		if blocked > 0 {
			err = errors.Join(err, fmt.Errorf("跳过 %d 封上次未确认的邮件，请在游戏邮箱核对", blocked))
		}
		if err == nil && confirmed == 0 {
			text = "没有可领的邮件附件"
		}
		if sent {
			err = errors.Join(err, p.syncMailRewards(ctx, c, s))
		}
	}()

	if len(box.Pending) == 0 {
		return "", nil
	}
	started := time.Now()
	now, e := c.ServerTime(ctx)
	if e != nil {
		return "", gameError(e)
	}
	if now.IsZero() {
		return "", gameError(majsoul.ErrProtocol)
	}
	for _, letter := range box.PendingByExpiry() {
		if !letter.ClaimableAt(now) || !slices.Contains(box.Pending, letter) {
			continue
		}
		key := mailKey(s.accountID, letter.ID)
		if guard.pending[key] {
			blocked++
			continue
		}
		if e = c.CheckWriteVersion(ctx); e != nil {
			return "", gameError(e)
		}
		current, e := fetchGameState(ctx, c, s)
		if e != nil {
			return "", e
		}
		if e = current.checkIdle(); e != nil {
			return "", e
		}
		// Account for time spent on earlier letters, version checks and the
		// current round trip. Do not rely on the local wall clock.
		if !letter.ClaimableAt(now.Add(time.Since(started))) {
			continue
		}
		guard.pending[key] = true
		if e = guard.save(); e != nil {
			return "", e
		}
		if e = ctx.Err(); e == nil {
			e = p.beforeWrite()
		}
		if e != nil {
			delete(guard.pending, key)
			return "", errors.Join(gameError(e), guard.save())
		}
		sent, fresh = true, false
		receipt, sendErr := actions.TakeAttachmentFromMail(ctx, &lq.ReqTakeAttachment{MailId: letter.ID})
		var rpc *majsoul.RPCError
		if errors.As(sendErr, &rpc) && rpc.Method == catalog.TakeAttachmentFromMail {
			delete(guard.pending, key)
			return "", errors.Join(fmt.Errorf("邮件附件领取失败（%d），请在游戏邮箱查看", rpc.Code), guard.save())
		}
		box, e = c.Mailbox(ctx)
		fresh = e == nil
		if !fresh || !box.AttachmentTaken(letter.ID) {
			return "", errors.Join(errMailUnconfirmed, gameError(sendErr), gameError(e))
		}
		confirmed++
		delete(guard.pending, key)
		if e = guard.save(); e != nil {
			return "", e
		}
		if sendErr != nil || receipt == nil {
			return "", errors.New("邮件状态已确认，领取回执异常，停止处理其余邮件")
		}
	}
	return "", nil
}

func (p rewardPlan) syncMailRewards(ctx context.Context, c rewardClient, previous Snapshot) error {
	bag, bagErr := c.Bag(ctx)
	if bagErr == nil && p.observeBag != nil {
		p.observeBag(summarizeBag(bag))
	}
	current, err := verifyAfterWrite(ctx, c, previous)
	if err == nil {
		err = p.observe(current)
	}
	if e := errors.Join(gameError(bagErr), err); e != nil {
		return fmt.Errorf("邮件处理后未能同步仓库或余额，请刷新：%w", e)
	}
	return nil
}
