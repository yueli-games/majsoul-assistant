package desktop

import (
	"context"
	"time"

	"github.com/yueli-games/majsoul-go"
)

// Deliberately retain no body, subject, friend name, account id or game UUID.
type mailSummary struct {
	// The badge uses positive server evidence, never an empty inbox alone.
	taken, uncertain bool
	Count            int              `json:"count"`
	Pending          []attachmentInfo `json:"pending"`
}
type attachmentInfo struct {
	Created uint64 `json:"created_unix"`
	Expires uint64 `json:"expires_unix"`
	Slots   int    `json:"slots"`
}

// Time here is only for display. The write path checks server time again.
func (v mailSummary) availableAt(now time.Time) []attachmentInfo {
	at := unixSeconds(now)
	var rows []attachmentInfo
	for _, row := range v.Pending {
		if row.Slots > 0 && row.Created <= at && (row.Expires == 0 || at < row.Expires) {
			rows = append(rows, row)
		}
	}
	return rows
}

func readMail(ctx context.Context, r *reader) (any, error) {
	box, err := r.client.Mailbox(ctx)
	if err != nil {
		return nil, err
	}
	summary := summarizeMail(box)
	if r.manager.Dir != "" && r.account.accountID != 0 {
		guard, e := r.manager.mailGuard(r.account.accountID)
		summary.uncertain = e != nil || guard.unresolved(r.account.accountID, box)
	}
	return summary, nil
}

func summarizeMail(box majsoul.Mailbox) mailSummary {
	out := mailSummary{taken: len(box.TakenIDs) > 0, Count: box.Total, Pending: []attachmentInfo{}}
	for _, row := range box.PendingByExpiry() {
		out.Pending = append(out.Pending, attachmentInfo{Created: unixSeconds(row.CreatedAt), Expires: unixSeconds(row.ExpiresAt), Slots: row.Slots})
	}
	return out
}

type friendsInfo struct {
	Total   int    `json:"total"`
	Limit   uint64 `json:"limit"`
	Known   int    `json:"known"`
	Online  int    `json:"online"`
	Playing int    `json:"playing"`
}

func readFriends(ctx context.Context, r *reader) (any, error) {
	friends, err := r.client.Friends(ctx)
	if err != nil {
		return nil, err
	}
	return friendsInfo{Limit: uint64(friends.Limit), Total: friends.Total, Known: friends.Known,
		Online: friends.Online, Playing: friends.Playing}, nil
}
