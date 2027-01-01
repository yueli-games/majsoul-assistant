package desktop

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/yueli-games/majsoul-go"
	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/lobby"
)

// SHA-256 of the reviewed zhp_goods.lua asset alone (24 goods, 0.16.306).
const shopHash = "27289fd5a0fcdb5c1afe2e2a48c9190bce9870b15525e9f0ffad2bc08059bd10"
const amount = 18000
const rewardTimeout = 110 * time.Second

func (c *sdkConnection) verifyShop(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	hash, err := c.DXTShopHash(ctx)
	if err != nil {
		return gameError(err)
	}
	if hash != shopHash {
		return gameError(majsoul.ErrShop)
	}
	return nil
}

type rewardClient interface {
	CheckWriteVersion(context.Context) error
	profileReader
	ticketReader
	mailReader
	rewardReader
	verifyShop(context.Context) error
	Shop(context.Context) (majsoul.Shop, error)
	Actions(...string) (lobby.Actions, error)
}

type rewardReader interface {
	ReviveCoin(context.Context) (majsoul.ReviveCoin, error)
	Queries() lobby.Queries
	Wallet() majsoul.Wallet
}

var (
	errBalanceUnknown = errors.New("铜币余额未核实，已停止，请刷新后再执行")
	errBalanceChanged = errors.New("铜币余额已变化，本笔未发送，请刷新后再执行")
	errReviveRefused  = errors.New("游戏提示余额过高，复活币未领，请刷新核对")
)

// After a write the balance notification may follow its receipt. Check the
// claim and game first, then read the latest balance on this same connection.
// Never retry the transaction or infer a debit from the requested price.
func verifyAfterWrite(ctx context.Context, c rewardClient, previous Snapshot) (Snapshot, error) {
	s, err := fetchRewardState(ctx, c, previous)
	if err != nil {
		return Snapshot{}, err
	}
	return fetchOwnAccount(ctx, c, s)
}

func fetchRewardState(ctx context.Context, c rewardReader, s Snapshot) (Snapshot, error) {
	revive, err := c.ReviveCoin(ctx)
	if err != nil {
		return Snapshot{}, gameError(err)
	}
	s.Claimed = revive.Claimed
	return fetchGameState(ctx, c, s)
}

func fetchGameState(ctx context.Context, c rewardReader, s Snapshot) (Snapshot, error) {
	s.Game = majsoul.GameUncertain
	state, err := c.Queries().Server.FetchGamingInfo(ctx)
	if err != nil {
		return s, gameError(err)
	}
	if state == nil {
		return s, gameError(majsoul.ErrProtocol)
	}
	s.Game = majsoul.GameStateOf(state.GetGameInfo())
	return s, nil
}

func (s Snapshot) checkIdle() error {
	switch s.Game {
	case majsoul.GameIdle:
		return nil
	case majsoul.GamePlaying:
		return errors.New("账号有未结束的对局，已停止操作")
	default:
		return errors.New("对局状态未核实，请确认对局结束后刷新")
	}
}

func rewardStatus(s Snapshot) string {
	state := "未领取"
	if s.Claimed {
		state = "已领取"
	}
	if !s.wallet.Known {
		return "余额待核实 · 今天" + state
	}
	return "余额 " + formatCoins(s.balance()) + " 铜币 · 今天" + state
}

type rewardPlan struct {
	manager          Manager
	buy, month, mail bool
	observeMail      func(mailSummary)
	observeBag       func(bagInfo)
	observeTicket    func(ticketInfo)
	beforeWrite      func() error
	observe          func(Snapshot) error
}

func (m Manager) rewards(s Settings, beforeWrite func() error, observe func(Snapshot) error) rewardPlan {
	return rewardPlan{manager: m, buy: s.AutoBuyGifts, month: s.MonthTicket, mail: s.MailAttachments,
		beforeWrite: beforeWrite, observe: observe}
}

// Version checks may perform I/O. Read the user's latest settings only
// after that work has completed and as close as possible to dispatch.
func (p rewardPlan) authorize(ctx context.Context, c rewardClient) error {
	if err := c.CheckWriteVersion(ctx); err != nil {
		return gameError(err)
	}
	return p.beforeWrite()
}

// Only an explicit execution or a due scheduler task may acquire actions.
func (p rewardPlan) run(ctx context.Context, c rewardClient, s Snapshot) (string, error) {
	if err := s.checkIdle(); err != nil {
		return "", err
	}
	permissions := []string{catalog.GainReviveCoin}
	if p.buy {
		permissions = append(permissions, catalog.BuyFromZHP)
	}
	if p.month {
		permissions = append(permissions, catalog.PayMonthTicket)
	}
	if p.mail {
		permissions = append(permissions, catalog.TakeAttachmentFromMail)
	}
	actions, err := c.Actions(permissions...)
	if err != nil {
		return "", gameError(err)
	}
	var monthText string
	if p.month {
		var claim ticketClaim
		monthText, claim, err = claimMonthTicket(ctx, c, actions.Rewards.PayMonthTicket, func() error { return p.authorize(ctx, c) }, p.observeTicket)
		if err != nil {
			return "", err
		}
		if claim.paid {
			s, err = verifyAfterWrite(ctx, c, s)
			if err != nil {
				return monthText, fmt.Errorf("月卡已领，余额核对失败，停止后续操作：%w", err)
			}
			if err := p.observe(s); err != nil || claim.crossedReset {
				return monthText, err
			}
		}
	}
	coins, err := p.claimCoins(ctx, c, actions, s)
	text := rewardText(monthText, coins)
	if err != nil || !p.mail {
		return text, err
	}
	mail, err := p.claimMail(ctx, c, actions.Mailbox, s)
	return rewardText(text, mail), err
}

func rewardText(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + " · " + b
}

// First check before reserving funds. The SDK repeats the same condition
// under its request gate, including when a change arrives during disk I/O.
func (p rewardPlan) checkWallet(c rewardReader, s Snapshot) error {
	if latest := c.Wallet(); latest != s.wallet {
		s.wallet = latest
		return errors.Join(errBalanceChanged, p.observe(s))
	}
	if !s.wallet.Known {
		return errBalanceUnknown
	}
	return nil
}

func (p rewardPlan) changedBeforeDispatch(c rewardReader, s Snapshot) error {
	s.wallet = c.Wallet()
	return errors.Join(errBalanceChanged, p.observe(s))
}

func (p rewardPlan) claimCoins(ctx context.Context, c rewardClient, actions lobby.Actions, s Snapshot) (string, error) {
	if err := s.checkIdle(); err != nil {
		return "", err
	}
	if s.Claimed {
		return "复活币今天已领", nil
	}
	rank := verifiedRank(s.Four, s.Three)
	if rank == 0 {
		return "", errors.New("四麻或三麻段位未核实，未买礼物或领币，请刷新")
	}
	if rank != 4 {
		if p.mail {
			return "段位不适用，跳过复活币", nil
		}
		return "", errors.New("当前不是雀豪，未操作")
	}
	if err := p.checkWallet(c, s); err != nil {
		return "", err
	}
	before := s.balance()
	if !p.buy && before >= amount {
		return "余额需低于 18,000 铜币，可在设置中开启自动购买礼物", nil
	}
	if p.buy && before >= greenPrice {
		next, qty, err := p.buyGifts(ctx, c, actions.Inventory, s)
		if errors.Is(err, errGiftLimit) {
			return err.Error(), nil
		}
		if err != nil {
			if qty > 0 {
				return "", fmt.Errorf("礼物已花费 %s 铜币，未领取：%w", formatCoins(before-next.balance()), err)
			}
			return "", err
		}
		s = next
	}
	result, err := p.gainCoins(ctx, c, actions, s)
	if spent := before - s.balance(); spent > 0 {
		if result != "" {
			result += " · "
		}
		result += "礼物花费 " + formatCoins(spent) + " 铜币"
	}
	return result, err
}

func (p rewardPlan) gainCoins(ctx context.Context, c rewardClient, actions lobby.Actions, s Snapshot) (string, error) {
	if !s.coins().EligibleWithoutBuying {
		return "", errors.New("当前状态不满足领取条件，未领取")
	}
	if err := p.authorize(ctx, c); err != nil {
		return "", err
	}
	if err := p.checkWallet(c, s); err != nil {
		return "", err
	}
	if _, e := actions.Rewards.GainReviveCoin(majsoul.WithExpectedWallet(ctx, s.wallet)); e != nil {
		if errors.Is(e, majsoul.ErrWalletChanged) {
			return "", p.changedBeforeDispatch(c, s)
		}
		var rpc *majsoul.RPCError
		if errors.As(e, &rpc) && rpc.Method == catalog.GainReviveCoin {
			// These are definitive answers to gainReviveCoin, not lost receipts.
			switch rpc.Code {
			case 2001:
				s.Claimed = true
				s.wallet = c.Wallet()
				return "复活币今天已领", p.observe(s)
			case 2002:
				// Never publish the contradicted amount as eligible, even
				// if the connection has not supplied a new value.
				s.wallet = majsoul.Wallet{}
				return "", errors.Join(errReviveRefused, p.observe(s))
			}
			return "", fmt.Errorf("复活币领取失败（%d），请在游戏内查看", rpc.Code)
		}
		return "", fmt.Errorf("复活币领取结果未确认，请在游戏内核对：%w", gameError(e))
	}
	after, e := verifyAfterWrite(ctx, c, s)
	if e != nil {
		return "", fmt.Errorf("领取后未能查账，不重发：%w", e)
	}
	saved := p.observe(after)
	if !after.Claimed || !after.wallet.Known || after.balance()-s.balance() != amount {
		return "", errors.Join(errors.New("领取后余额或状态不符，不重发"), saved)
	}
	return "已领取 18,000 铜币", saved
}
