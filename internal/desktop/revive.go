package desktop

import (
	"context"
	"errors"
	"fmt"
)

type coinInfo struct {
	Balance               int    `json:"balance"`
	BalanceKnown          bool   `json:"balance_known"`
	Four                  Level  `json:"four"`
	Three                 Level  `json:"three"`
	Claimed               bool   `json:"claimed"`
	Playing               bool   `json:"playing"`
	GameKnown             bool   `json:"game_known"`
	EligibleWithoutBuying bool   `json:"eligible_without_buying"`
	Status                string `json:"status"`
	allowance             giftAllowance
}

// A read-only estimate never reserves funds or assumes stock. Only the
// transaction holds the account lock from the first check to the last order.
type giftAllowance struct {
	remaining int
	known     bool
	blocked   error
}

func readCoins(ctx context.Context, r *reader) (any, error) {
	s, err := fetchRewardState(ctx, r.client, r.account)
	if s.accountID == 0 {
		return nil, err
	}
	// A read may adopt a newer wallet. A write plan, by contrast, must stop.
	s.wallet = r.client.Wallet()
	r.account = s
	if r.publishRevive != nil {
		err = errors.Join(err, r.publishRevive(s))
	}
	if err != nil {
		return nil, err
	}
	v := s.coins()
	if r.manager.Dir != "" && v.canPlan() && v.Balance >= greenPrice {
		settings, e := r.manager.settings()
		if e != nil {
			v.allowance.blocked = errors.New("设置未读取，请检查本机存储后刷新")
		} else if settings.AutoBuyGifts {
			if now, e := r.client.ServerTime(ctx); e == nil {
				v.allowance = r.manager.allowance(s.accountID, now)
			}
		}
	}
	return v, nil
}

func (a Snapshot) coins() coinInfo {
	return a.viewData().coins()
}

func (a AccountView) coins() coinInfo {
	v := coinInfo{
		Claimed: a.Claimed, Playing: a.Playing, GameKnown: a.GameKnown,
		Balance: a.Balance, BalanceKnown: a.BalanceKnown, Four: a.Four, Three: a.Three,
	}
	state := v.describe()
	v.Status, v.EligibleWithoutBuying = state.detail, state.eligible
	return v
}

const rewardClaimed = "已领取"

type reviveStatus struct {
	brief, detail string
	eligible      bool
}

func (v coinInfo) canPlan() bool {
	return !v.Claimed && v.GameKnown && !v.Playing && v.BalanceKnown && verifiedRank(v.Four, v.Three) == 4
}

// All surfaces interpret missing information in the same way. Zero is
// meaningful only with an authoritative wallet value.
func (v coinInfo) describe() reviveStatus {
	rank := verifiedRank(v.Four, v.Three)
	switch {
	case v.Claimed:
		return reviveStatus{brief: rewardClaimed, detail: rewardClaimed}
	case !v.GameKnown:
		return reviveStatus{brief: "待核实", detail: "对局状态待核实"}
	case v.Playing:
		return reviveStatus{brief: "对局中", detail: "对局未结束"}
	case rank == 0:
		return reviveStatus{brief: "待核实", detail: "段位资料不完整"}
	case rank != 4:
		return reviveStatus{brief: "段位不符", detail: "当前段位不支持自动领取"}
	case !v.BalanceKnown:
		return reviveStatus{brief: "待核实", detail: "铜币余额待核实"}
	case v.Balance >= amount:
		return reviveStatus{brief: "待领", detail: fmt.Sprintf("还需减少 %s 铜币", formatCoins(v.Balance-amount+1))}
	default:
		return reviveStatus{brief: "待领", detail: "可直接领取", eligible: true}
	}
}

// The absolute cap also rules out an order when today's ledger is unknown.
func (v coinInfo) purchasePreview() (int, error) {
	if _, err := giftSpend(v.Balance, giftDailyLimit); err != nil {
		return 0, err
	}
	if v.allowance.blocked != nil {
		return 0, v.allowance.blocked
	}
	if !v.allowance.known {
		return 0, errAllowanceUnknown
	}
	return giftSpend(v.Balance, v.allowance.remaining)
}

var errAllowanceUnknown = errors.New("今日剩余额度待核实")
