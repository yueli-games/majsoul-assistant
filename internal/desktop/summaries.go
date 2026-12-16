package desktop

import (
	"cmp"
	"context"
	"slices"
)

// Deliberately retain no body, subject, friend name, account id or game UUID.
type mailSummary struct {
	Count   int              `json:"count"`
	Pending []attachmentInfo `json:"pending"`
}
type attachmentInfo struct {
	Created uint64 `json:"created_unix"`
	Expires uint64 `json:"expires_unix"`
	Slots   int    `json:"slots"`
}

func readMail(ctx context.Context, r *reader) (any, error) {
	box, err := r.client.Mailbox(ctx)
	if err != nil {
		return nil, err
	}
	out := mailSummary{Count: box.Total, Pending: []attachmentInfo{}}
	for _, row := range box.Pending {
		out.Pending = append(out.Pending, attachmentInfo{Created: unixSeconds(row.CreatedAt), Expires: unixSeconds(row.ExpiresAt), Slots: row.Slots})
	}
	slices.SortStableFunc(out.Pending, func(a, b attachmentInfo) int {
		if a.Expires == 0 && b.Expires != 0 {
			return 1
		}
		if b.Expires == 0 && a.Expires != 0 {
			return -1
		}
		return cmp.Compare(a.Expires, b.Expires)
	})
	return out, nil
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
