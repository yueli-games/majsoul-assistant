package desktop

import (
	"cmp"
	"context"
	"errors"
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
	f, err := r.call(ctx, "Lobby.fetchMailInfo", nil)
	if err != nil {
		return nil, err
	}
	out := mailSummary{Pending: []attachmentInfo{}}
	err = f.each(2, func(row Fields) error {
		if row.numbers(1, 7, 8) != nil || row.num(1) == 0 || row.flags(3) != nil {
			return errors.New("邮件摘要格式有变化")
		}
		out.Count++
		if row.num(3) == 0 && len(row[6]) > 0 {
			out.Pending = append(out.Pending, attachmentInfo{Created: row.num(7), Expires: row.num(8), Slots: len(row[6])})
		}
		return nil
	})
	if err != nil {
		return nil, err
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
	f, err := r.call(ctx, "Lobby.fetchFriendList", nil)
	if err != nil {
		return nil, err
	}
	if err = f.numbers(3, 4); err != nil {
		return nil, err
	}
	out := friendsInfo{Limit: f.num(3), Total: len(f[2])}
	err = f.each(2, func(row Fields) error {
		if len(row[2]) == 0 {
			return nil
		}
		state, err := row.nested(2)
		if err != nil {
			return err
		}
		if err = state.flags(4); err != nil {
			return err
		}
		out.Known++
		if state.num(4) == 1 {
			out.Online++
		}
		if len(state.buf(5)) > 0 {
			out.Playing++
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
