package backoffice

import (
	"context"

	"go.laravel.com/broadcast"
	"go.laravel.com/event"

	"tradehall/core/live"
	"tradehall/core/models"
)

var bankChannel = broadcast.Private("backoffice.bank")

// BankChanged is broadcast when a sync brings in transactions or someone sorts them, so the
// sidebar badge and the Bank tab count what's still waiting.
type BankChanged struct{}

func (BankChanged) BroadcastOn() []broadcast.Channel {
	return []broadcast.Channel{bankChannel}
}

func (BankChanged) BroadcastNow() bool { return true }

func (*Backoffice) LiveChannels() []live.Channel {
	return []live.Channel{{Pattern: "backoffice.bank", Allow: func(ctx context.Context, user *models.User, _ map[string]string) (bool, error) {
		if !user.IsStaff() {
			return false, nil
		}

		return user.Can(ctx, ViewPermission)
	}}}
}

// LiveNavigation keeps the Back office badge current: bank syncs run on their own.
func (*Backoffice) LiveNavigation(user *models.User) []live.Follow {
	if !user.IsStaff() {
		return nil
	}

	return []live.Follow{{Channel: bankChannel, Event: BankChanged{}}}
}

// bankChanged announces the change. Transactions are written with query updates, which run no
// model events, so their callers dispatch it by hand.
func bankChanged(ctx context.Context) error {
	return event.Dispatch(ctx, BankChanged{})
}
