package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// A window owns one read-only stream. All operations run in its serial worker.
// The idle timer only closes the exact socket it was created for. It never
// accesses mutable session state or holds the scheduler's account lock.
const idleReadTimeout = 2 * time.Minute

type readSession struct {
	m         Manager
	client    *Client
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
		q.client.close()
		<-q.client.done
		if q.client.readErr != nil {
			q.blocked = q.client.readErr
		}
	}
	q.client = nil
	q.identity = nil
	q.account = Snapshot{}
	q.profileAt = time.Time{}
}

func (q *readSession) park() {
	if q.client.broken {
		q.close()
		return
	}
	q.idle = time.AfterFunc(idleReadTimeout, q.client.close)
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
		case <-q.client.done:
			active = false
		default:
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
	cred, err := q.m.credential()
	if err != nil {
		return false, err
	}
	defer clear(cred)
	c, a, err := login(ctx, cred, false, nil)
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
	r := reader{call: q.client.rpc, checkShop: verifyShop}
	refresh := reused && needBalance && (mode != automaticRead || !q.freshProfile(q.m.accountView(), time.Now()))
	if refresh {
		q.profileAt = time.Time{}
		fresh, e := fetchOwnAccount(ctx, q.client.rpc, q.account)
		r.balanceErr = e
		if e == nil {
			q.account = fresh
		}
	}
	if (!reused || refresh) && r.balanceErr == nil {
		q.profileAt = time.Now()
		r.balanceErr = q.m.cacheProfile(q.account, q.profileAt)
	}
	if use == nil {
		return r.balanceErr
	}
	r.account = q.account
	use(ctx, &r)
	return nil
}

// Only a verified response for this login can replace its balance.
func fetchOwnAccount(ctx context.Context, rpc lobbyCall, current Snapshot) (Snapshot, error) {
	f, err := rpc(ctx, "Lobby.fetchAccountInfo", vv(1, current.accountID))
	if err != nil {
		return Snapshot{}, err
	}
	data, err := f.nested(2)
	if err != nil || current.accountID == 0 || data.num(1) != current.accountID {
		return Snapshot{}, errors.New("无法核实当前账户余额")
	}
	snapshot, err := snapshotFromAccount(data, current.accountID, current.Playing)
	if err != nil {
		return Snapshot{}, err
	}
	snapshot.Claimed = current.Claimed
	return snapshot, nil
}
