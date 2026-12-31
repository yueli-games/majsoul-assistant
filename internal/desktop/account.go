package desktop

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/yueli-games/majsoul-go"
	"github.com/yueli-games/majsoul-go/catalog"
)

type Level struct {
	ID    uint64 `json:"id"`
	Score uint64 `json:"score"`
	Stale bool   `json:"stale,omitempty"`
}

func (v Level) tier() int { return int(v.ID % 10000 / 100) }

type Snapshot struct {
	accountID   uint64
	Nickname    string
	AvatarID    uint64
	wallet      majsoul.Wallet
	Game        majsoul.GameState
	Claimed     bool
	Four, Three Level
}

func (s Snapshot) balance() int { return int(s.wallet.Copper) }

// Do not infer the highest rank from a single ladder. An old level can be
// shown as such, but can never qualify a purchase or a claim.
func verifiedRank(four, three Level) int {
	if four.Stale || three.Stale || four.ID/10000 != 1 || three.ID/10000 != 2 ||
		levelNames[four.ID] == "" || levelNames[three.ID] == "" {
		return 0
	}
	return max(four.tier(), three.tier())
}

func fromProfile(p majsoul.Profile, game majsoul.GameState, w majsoul.Wallet) Snapshot {
	return Snapshot{
		accountID: uint64(p.AccountID), Nickname: p.Nickname, AvatarID: uint64(p.AvatarID),
		wallet: w, Game: game,
		Four:  Level{ID: uint64(p.FourPlayer.ID), Score: uint64(p.FourPlayer.Score)},
		Three: Level{ID: uint64(p.ThreePlayer.ID), Score: uint64(p.ThreePlayer.Score)},
	}
}

// Game times are optional. Keep omitted values at zero in the CLI.
func unixSeconds(v time.Time) uint64 {
	if v.IsZero() {
		return 0
	}
	return uint64(v.Unix())
}

var errOtherLogin = errors.New("游戏会话已在其他设备登录或退出。请先结束对局，再点刷新重新连接")

func gameError(err error) error {
	if err == nil {
		return nil
	}
	var rpc *majsoul.RPCError
	var problem *majsoul.NetworkError
	switch {
	case errors.As(err, &problem):
		return networkProblem(problem)
	case errors.As(err, &rpc):
		return fmt.Errorf("%s 被服务器拒绝（%d）", rpc.Method, rpc.Code)
	case errors.Is(err, majsoul.ErrSignedOut):
		return errOtherLogin
	case errors.Is(err, majsoul.ErrMaintenance):
		return errors.New("雀魂维护中，请在维护结束后刷新")
	case errors.Is(err, majsoul.ErrVersion):
		return errors.New("无法确认雀魂版本，请稍后刷新。若仍失败，请更新助手")
	case errors.Is(err, majsoul.ErrWriteVersion):
		return errors.New("游戏协议有变化，已暂停领取和购买，请更新助手")
	case errors.Is(err, majsoul.ErrShop):
		return errors.New("无法核对商品，已暂停购买，请更新助手")
	case errors.Is(err, majsoul.ErrWalletChanged):
		return errBalanceChanged
	case errors.Is(err, majsoul.ErrGateway):
		return errors.New("无法连接雀魂官方网关，请检查网络后刷新")
	case errors.Is(err, majsoul.ErrAccount):
		return errors.New("无法核实当前账户，已断开连接")
	case errors.Is(err, majsoul.ErrCredentials):
		return errors.New("本机登录信息格式不正确，请重新验证账户")
	case errors.Is(err, majsoul.ErrProtocol):
		return errors.New("无法核实服务器返回的数据，请检查助手版本")
	case errors.Is(err, majsoul.ErrActionDenied):
		return errors.New("此操作未获授权")
	case errors.Is(err, majsoul.ErrClosed), errors.Is(err, majsoul.ErrDisconnected):
		return errors.New("与雀魂的连接已中断")
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("连接或请求超时")
	case errors.Is(err, context.Canceled):
		return errors.New("操作已取消")
	}
	return err
}

func (m Manager) gameCredentials() (majsoul.Credentials, error) {
	raw, err := m.credential()
	if err != nil {
		return majsoul.Credentials{}, err
	}
	defer clear(raw)
	cred, err := majsoul.ParseLoginRecord(raw)
	return cred, gameError(err)
}

// The scheduler's check runs after the gateway handshake. A gateway error
// does not consume the day's login attempt.
func (m Manager) login(ctx context.Context, cred majsoul.Credentials, beforeLogin func() error) (gameConnection, Snapshot, error) {
	p, err := m.networkSettings()
	if err != nil {
		return nil, Snapshot{}, err
	}
	n, err := p.network(ctx)
	if err != nil {
		return nil, Snapshot{}, err
	}
	c, err := withGateway(ctx, n, func(ctx context.Context, cfg majsoul.Gateway) (*majsoul.Client, error) {
		client, e := n.Login(ctx, cred, majsoul.LoginOptions{Gateway: &cfg, BeforeLogin: beforeLogin})
		if e == nil {
			versionedConfig.replace(cfg, client.Gateway())
		}
		return client, e
	})
	if err != nil {
		defer n.CloseIdleConnections()
		return nil, Snapshot{}, loginFailure(ctx, err, n.renew)
	}
	return &sdkConnection{Client: c, network: n, prefs: p}, fromProfile(c.InitialProfile(), c.GameAtLogin(), c.Wallet()), nil
}

// Version rejection is a completed login attempt. Only refresh public
// configuration for a future attempt. Never repeat the submitted login.
func loginFailure(ctx context.Context, err error, renew func(context.Context) (majsoul.Gateway, error)) error {
	var rpc *majsoul.RPCError
	if !errors.As(err, &rpc) || rpc.Method != catalog.Login || rpc.Code != 151 {
		return gameError(err)
	}
	if _, refreshErr := renew(ctx); refreshErr != nil {
		return fmt.Errorf("雀魂拒绝当前客户端版本（151），更新公开配置失败：%w", gameError(refreshErr))
	}
	return errors.New("雀魂拒绝当前客户端版本（151）。已刷新公开配置，未重复登录。若再次出现，请更新助手")
}

// Only account setup and rewards require a successful revive query.
func (m Manager) sessionFirst(ctx context.Context, cred majsoul.Credentials, beforeLogin func() error) (gameConnection, Snapshot, error) {
	c, s, err := m.login(ctx, cred, beforeLogin)
	if err != nil {
		return nil, Snapshot{}, err
	}
	return initialStatus(ctx, c, s)
}

func initialStatus(ctx context.Context, c gameConnection, s Snapshot) (gameConnection, Snapshot, error) {
	revive, err := c.ReviveCoin(ctx)
	if err != nil {
		c.Close()
		return nil, Snapshot{}, gameError(err)
	}
	s.Claimed = revive.Claimed
	// A login may omit gold. Ask once on this same connection before
	// considering a coin action. A missing value is never a zero balance.
	if !s.wallet.Known {
		s, err = fetchOwnAccount(ctx, c, s)
		if err != nil {
			c.Close()
			return nil, Snapshot{}, err
		}
	}
	return c, s, nil
}

type profileReader interface {
	Profile(context.Context) (majsoul.Profile, error)
	Wallet() majsoul.Wallet
}

func fetchOwnAccount(ctx context.Context, c profileReader, previous Snapshot) (Snapshot, error) {
	p, err := c.Profile(ctx)
	if err != nil {
		return Snapshot{}, gameError(err)
	}
	if previous.accountID == 0 || uint64(p.AccountID) != previous.accountID {
		return Snapshot{}, errors.New("无法核实当前账户余额")
	}
	s := fromProfile(p, previous.Game, c.Wallet())
	if !p.FourPlayerPresent {
		s.Four = previous.Four
		s.Four.Stale = true
	}
	if !p.ThreePlayerPresent {
		s.Three = previous.Three
		s.Three.Stale = true
	}
	s.Claimed = previous.Claimed
	return s, nil
}
