package desktop

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/yueli-games/majsoul-go"
)

// Keys are shared by the desktop and the JSON CLI. A caller can choose tools,
// never an arbitrary RPC, account id or wire payload.
type toolKey string

const (
	keyRevive       toolKey = "revive"
	keyMonth        toolKey = "month"
	keyRecords      toolKey = "records"
	keyStats        toolKey = "stats"
	keyFavorites    toolKey = "favorites"
	keyTasks        toolKey = "tasks"
	keyBag          toolKey = "bag"
	keyShop         toolKey = "shop"
	keyCharacters   toolKey = "characters"
	keyAchievements toolKey = "achievements"
	keyMail         toolKey = "mail"
	keyFriends      toolKey = "friends"
)

type toolSpec struct {
	Key      toolKey `json:"key"`
	Title    string  `json:"title"`
	Detail   string  `json:"detail"`
	freshFor time.Duration
	read     func(context.Context, *reader) (any, error)
}

const profileLifetime = time.Minute

var toolCatalog = []toolSpec{
	{keyRevive, "复活币", "查看领取状态和当前条件", profileLifetime, readCoins},
	{keyMonth, "月卡", "查看开运御守到期时间和每日辉玉", time.Minute, readTicket},
	{keyRecords, "牌谱", "最近 30 场的顺位、点数和段位分变化", 2 * time.Minute, readRecords},
	{keyStats, "战绩", "按模式查看累计和月度段位场战绩", 2 * time.Minute, readStats},
	{keyFavorites, "收藏", "查找收藏牌谱，复制牌谱 ID", 5 * time.Minute, readFavorites},
	{keyTasks, "任务", "每日进度、奖励与领取状态", 2 * time.Minute, readTasks},
	{keyBag, "仓库", "按名称或编号查找物品和礼物", 2 * time.Minute, readBag},
	{keyShop, "杂货屋", "查看今日货架、单价和剩余库存", profileLifetime, readShop},
	{keyCharacters, "雀士", "查看雀士、羁绊、契约、装扮和喜好礼物", 5 * time.Minute, readCharacters},
	{keyAchievements, "成就", "按达成时间浏览已解锁的成就", 5 * time.Minute, readAchievements},
	{keyMail, "邮件", "查看附件数量和到期时间，不显示正文", time.Minute, readMail},
	{keyFriends, "友人", "查看在线、对局中和好友位数量", time.Minute, readFriends},
}

func selectTools(list string) ([]toolSpec, error) {
	if list == "all" {
		return slices.Clone(toolCatalog), nil
	}
	var plan []toolSpec
	for _, raw := range strings.Split(list, ",") {
		key := toolKey(strings.TrimSpace(raw))
		match := func(t toolSpec) bool { return t.Key == key }
		i := slices.IndexFunc(toolCatalog, match)
		if i < 0 {
			return nil, errors.New("工具名无效，请用 --tools 查看可用查询")
		}
		if slices.ContainsFunc(plan, match) {
			return nil, errors.New("同一工具只能指定一次")
		}
		plan = append(plan, toolCatalog[i])
	}
	return plan, nil
}

// A tool can only read the signed-in account. Neither actions nor arbitrary
// service calls are available through this interface.
type toolClient interface {
	ticketReader
	ReviveCoin(context.Context) (majsoul.ReviveCoin, error)
	Records(context.Context, uint32, uint32) (majsoul.Records, error)
	RankStats(context.Context) (majsoul.RankStats, error)
	Favorites(context.Context) (majsoul.Favorites, error)
	DailyTasks(context.Context) (majsoul.DailyTasks, error)
	Bag(context.Context) ([]majsoul.Item, error)
	Shop(context.Context) (majsoul.Shop, error)
	Characters(context.Context) (majsoul.Characters, error)
	Achievements(context.Context) (majsoul.Achievements, error)
	Mailbox(context.Context) (majsoul.Mailbox, error)
	Friends(context.Context) (majsoul.Friends, error)
}

type reader struct {
	account    Snapshot
	client     toolClient
	checkShop  func(context.Context) error
	balanceErr error
}

func ids64(values []uint32) []uint64 {
	var out []uint64
	for _, v := range values {
		out = append(out, uint64(v))
	}
	return out
}

type queryResult struct {
	Tool    toolKey   `json:"tool"`
	Checked time.Time `json:"checked"`
	Data    any       `json:"data,omitempty"`
	Error   string    `json:"error,omitempty"`
}

type queryReport struct {
	Balance int           `json:"balance"`
	Four    Level         `json:"four"`
	Three   Level         `json:"three"`
	Playing bool          `json:"playing"`
	Results []queryResult `json:"results"`
}

// Hold the cross-process lock during requests only, never between tab clicks.
// Do not feed results to the scheduler, persist player records or log replies.
func (q *readSession) query(ctx context.Context, plan []toolSpec, automatic bool, onResult func(uint64, queryResult)) (*queryReport, error) {
	if len(plan) == 0 {
		return nil, errors.New("请选择至少一项查询")
	}
	mode := manualRead
	if automatic {
		mode = automaticRead
	}
	var report *queryReport
	needs := slices.ContainsFunc(plan, func(t toolSpec) bool { return needsBalance(t.Key) })
	err := q.read(ctx, mode, needs, func(ctx context.Context, r *reader) {
		report = r.collect(ctx, plan, func() bool { return q.client.Err() != nil }, func(v queryResult) {
			if coins, ok := v.Data.(coinInfo); ok {
				// A new revive reply does not renew the profile's age.
				q.account.Claimed = coins.Claimed
				view := q.account.view(q.profileAt)
				view.ReviveChecked = v.Checked
				_ = q.m.saveAccountView(view)
			}
			if onResult != nil {
				onResult(q.account.accountID, v)
			}
		})
	})
	return report, err
}

func (r *reader) collect(ctx context.Context, plan []toolSpec, broken func() bool, emit func(queryResult)) *queryReport {
	a := r.account
	out := &queryReport{Balance: a.Balance, Four: a.Four, Three: a.Three, Playing: a.Playing}
	for _, spec := range plan {
		result := queryResult{Tool: spec.Key}
		switch {
		case ctx.Err() != nil:
			result.Error = "查询已取消或超时"
		case needsBalance(spec.Key) && r.balanceErr != nil:
			result.Error = r.balanceErr.Error()
		case broken():
			result.Error = "连接已中断，未发送此项查询"
		default:
			data, err := spec.read(ctx, r)
			if err != nil {
				result.Error = gameError(err).Error()
			} else {
				result.Data = data
			}
		}
		result.Checked = time.Now()
		out.Results = append(out.Results, result)
		emit(result)
	}
	return out
}

type coinInfo struct {
	Balance               int    `json:"balance"`
	Four                  Level  `json:"four"`
	Three                 Level  `json:"three"`
	Claimed               bool   `json:"claimed"`
	EligibleWithoutBuying bool   `json:"eligible_without_buying"`
	Status                string `json:"status"`
	playing               bool
}

func readCoins(ctx context.Context, r *reader) (any, error) {
	revive, err := r.client.ReviveCoin(ctx)
	if err != nil {
		return nil, err
	}
	a := r.account
	a.Claimed = revive.Claimed
	return a.coins(), nil
}

func (a Snapshot) coins() coinInfo {
	state := describeRevive(a.Claimed, a.Playing, a.Rank, a.Balance)
	return coinInfo{Claimed: a.Claimed, playing: a.Playing, Balance: a.Balance, Four: a.Four, Three: a.Three,
		Status: state.detail, EligibleWithoutBuying: state.eligible}
}

const rewardClaimed = "已领取"

// Use the same eligibility rules on the home plaque and the read-only tool.
// A balance update can change the outcome without another revive query.
type reviveStatus struct {
	brief, detail string
	eligible      bool
}

func describeRevive(claimed, playing bool, rank, balance int) reviveStatus {
	switch {
	case claimed:
		return reviveStatus{brief: rewardClaimed, detail: rewardClaimed}
	case playing:
		return reviveStatus{brief: "对局中", detail: "对局未结束"}
	case rank != 4:
		return reviveStatus{brief: "段位不符", detail: "当前段位不支持自动领取"}
	case balance >= amount:
		return reviveStatus{brief: "待领", detail: fmt.Sprintf("还需减少 %s 铜币", formatCoins(balance-amount+1))}
	default:
		return reviveStatus{brief: "待领", detail: "可直接领取", eligible: true}
	}
}

type ticketInfo struct {
	Active     bool   `json:"active"`
	Claimed    bool   `json:"claimed"`
	Expires    uint64 `json:"expires_unix,omitempty"`
	ServerTime uint64 `json:"server_unix,omitempty"`
}

func readTicket(ctx context.Context, r *reader) (any, error) {
	t, now, err := fetchMonthTicket(ctx, r.client)
	if err != nil {
		return nil, err
	}
	return ticketStatus(t, now), nil
}

func ticketStatus(t majsoul.MonthTicket, now time.Time) ticketInfo {
	return ticketInfo{Active: t.ActiveAt(now), Claimed: t.ClaimedOn(now),
		Expires: unixSeconds(t.ExpiresAt), ServerTime: unixSeconds(now)}
}
