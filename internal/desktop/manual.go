package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"
)

type manualResult struct {
	accountID                uint64
	message                  string
	revive, month, mail, bag *queryResult
}

// A click authorizes the saved account and options shown in this window.
// A schedule need not be enabled. Never change its attempt count or time.
func (m Manager) checkManual(s Settings, login os.FileInfo) error {
	current, err := m.settings()
	if err != nil || current != s {
		return errors.New("设置已变化，请核对后再执行")
	}
	info, err := os.Stat(filepath.Join(m.Dir, "desktop-login"))
	if err != nil || !sameLogin(login, info) {
		return errors.New("登录信息已变化，请先刷新账户")
	}
	return nil
}

func (q *readSession) runNow(parent context.Context, s Settings, login os.FileInfo, accountID uint64) (result manualResult, err error) {
	defer func() { err = q.m.recordRun("手动 · ", result.message, err) }()
	unlock, err := q.m.acquire()
	if err != nil {
		return result, err
	}
	defer unlock()
	ctx, cancel := context.WithTimeout(parent, rewardTimeout)
	defer cancel()
	check := func() error {
		if err := ctx.Err(); err != nil {
			return gameError(err)
		}
		return q.m.checkManual(s, login)
	}
	if err = check(); err != nil {
		return result, err
	}
	if _, err = q.open(ctx, manualRead); err != nil {
		return result, err
	}
	defer q.park()
	if !sameLogin(login, q.identity) || (accountID != 0 && q.account.accountID != accountID) {
		return result, errors.New("登录账户已变化，请先刷新账户")
	}

	plan := q.m.rewards(s, check, func(a Snapshot) error {
		q.account, q.profileAt = a, time.Now()
		result.accountID = a.accountID
		result.revive = &queryResult{Tool: keyRevive, Checked: q.profileAt, Data: a.coins()}
		return q.m.saveAccountView(a.view(q.profileAt))
	})
	plan.observeTicket = func(t ticketInfo) {
		result.month = &queryResult{Tool: keyMonth, Checked: time.Now(), Data: t}
	}
	plan.observeMail = func(box mailSummary) {
		result.mail = &queryResult{Tool: keyMail, Checked: time.Now(), Data: box}
	}
	plan.observeBag = func(bag bagInfo) {
		result.bag = &queryResult{Tool: keyBag, Checked: time.Now(), Data: bag}
	}
	result.message, err = plan.runFresh(ctx, q.client, q.account)
	return result, err
}

// Unlike the scheduler's fresh login, a parked connection may have a
// stale balance, game state or claim. Never rely on a cached tool result.
func (p rewardPlan) runFresh(ctx context.Context, c rewardClient, previous Snapshot) (string, error) {
	s, err := fetchOwnAccount(ctx, c, previous)
	if err != nil {
		return "", err
	}
	s, err = fetchRewardState(ctx, c, s)
	if err != nil {
		if s.accountID != 0 {
			return "", errors.Join(err, p.observe(s))
		}
		return "", err
	}
	if err := p.observe(s); err != nil {
		return "", err
	}
	return p.run(ctx, c, s)
}
