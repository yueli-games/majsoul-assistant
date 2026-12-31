package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/yueli-games/majsoul-go"
)

// Keep the credential boundary separate from an already authenticated
// connection. Both entry points use the same typed services and shop checks.
type gameConnection interface {
	toolClient
	rewardClient
	Close() error
	Done() <-chan struct{}
	Err() error
	BalanceChanges() <-chan struct{}
}

type sdkConnection struct {
	*majsoul.Client
	network gatewayAccess
	prefs   networkPreferences
}

func (c *sdkConnection) Close() error {
	defer c.network.CloseIdleConnections()
	return c.Client.Close()
}

// The window serializes its queries and explicit reward execution on one socket.
// The idle timer only closes the exact socket it was created for. It never
// accesses mutable session state or holds the scheduler's account lock.
const idleReadTimeout = 2 * time.Minute

type readSession struct {
	m         Manager
	client    gameConnection
	account   Snapshot
	profileAt time.Time
	identity  os.FileInfo
	idle      *time.Timer
	blocked   error
}

func (q *readSession) close() {
	if q.idle != nil {
		q.idle.Stop()
		q.idle = nil
	}
	if q.client != nil {
		q.client.Close()
		if errors.Is(q.client.Err(), majsoul.ErrSignedOut) {
			q.blocked = errOtherLogin
		}
	}
	q.client = nil
	q.identity = nil
	q.account = Snapshot{}
	q.profileAt = time.Time{}
}

func (q *readSession) park() {
	if q.client.Err() != nil {
		q.close()
		return
	}
	c := q.client
	q.idle = time.AfterFunc(idleReadTimeout, func() { c.Close() })
}

type readMode uint8

const (
	manualRead readMode = iota
	automaticRead
	notificationRead // never establish a new connection for a push
)

// The same identity check protects both the socket and the window's results.
func sameLogin(a, b os.FileInfo) bool {
	return a != nil && b != nil && os.SameFile(a, b) && a.ModTime().Equal(b.ModTime()) && a.Size() == b.Size()
}

// Called under the account lock. Another instance may replace the login.
func (q *readSession) open(ctx context.Context, mode readMode) (bool, error) {
	info, err := os.Stat(filepath.Join(q.m.Dir, "desktop-login"))
	if err != nil {
		q.close()
		if errors.Is(err, os.ErrNotExist) {
			return false, errors.New("尚未保存游戏账户")
		}
		return false, errors.New("无法读取本机登录信息")
	}
	if q.client != nil {
		same := sameLogin(info, q.identity)
		active := q.idle.Stop()
		q.idle = nil
		select {
		case <-q.client.Done():
			active = false
		default:
		}
		if live, ok := q.client.(*sdkConnection); ok {
			prefs, e := q.m.networkSettings()
			if e != nil {
				q.close()
				return false, e
			}
			active = active && prefs == live.prefs
		}
		if active && same {
			return true, nil
		}
		q.close()
		if !same {
			q.blocked = nil
		}
	}
	// A sign-out notification or a failed login requires a deliberate refresh.
	// Never compete with another device or loop through multiple failed logins.
	if mode == notificationRead {
		return false, nil
	}
	if mode == automaticRead && q.blocked != nil {
		return false, q.blocked
	}
	q.blocked = nil
	cred, err := q.m.gameCredentials()
	if err != nil {
		return false, err
	}
	c, a, err := q.m.login(ctx, cred, nil)
	if err != nil {
		if ctx.Err() == nil {
			q.blocked = errors.New("上次连接未成功，请点刷新重新连接")
		}
		return false, err
	}
	q.client, q.account, q.identity = c, a, info
	return false, nil
}

func needsBalance(key toolKey) bool { return key == keyRevive || key == keyShop }

// The scheduler can publish a newer profile between two window reads.
func (q *readSession) freshProfile(v AccountView, now time.Time) bool {
	return q.profileAt.Equal(v.Updated) && freshAt(v.Updated, now, profileLifetime)
}

// Hold the same lock for a profile update, a server notice or a tool batch.
// Profile reads publish their own timestamp, independent of the revive RPC.
func (q *readSession) read(ctx context.Context, mode readMode, needBalance bool, use func(context.Context, *reader)) error {
	unlock, err := q.m.acquire()
	if err != nil {
		return err
	}
	defer unlock()
	ctx, cancel := context.WithTimeout(ctx, 75*time.Second)
	defer cancel()
	reused, err := q.open(ctx, mode)
	if err != nil || q.client == nil {
		return err
	}
	defer q.park()
	r := reader{client: q.client, manager: q.m}
	r.publishRevive = func(s Snapshot) error {
		// A new revive reply does not renew the profile's age.
		q.account = s
		view := s.view(q.profileAt)
		view.ReviveChecked = time.Now()
		return q.m.saveAccountView(view)
	}
	refresh := needBalance && (!q.account.wallet.Known || reused && (mode != automaticRead || !q.freshProfile(q.m.accountView(), time.Now())))
	if refresh {
		q.profileAt = time.Time{}
		fresh, e := fetchOwnAccount(ctx, q.client, q.account)
		r.balanceErr = e
		if e == nil {
			q.account = fresh
		}
	}
	if (!reused || refresh) && r.balanceErr == nil {
		q.profileAt = time.Now()
		if err := q.m.cacheProfile(q.account, q.profileAt); err != nil {
			q.profileAt = time.Time{}
			return err
		}
	}
	if use == nil {
		return r.balanceErr
	}
	r.account = q.account
	use(ctx, &r)
	return nil
}

// The SDK closes the notification stream on disconnect. A closed channel
// must never cause a wallet read or wake a parked login.
func (q *readSession) balanceChanged() bool {
	if q.client == nil {
		return false
	}
	select {
	case _, ok := <-q.client.BalanceChanges():
		return ok && q.client.Err() == nil
	default:
		return false
	}
}
