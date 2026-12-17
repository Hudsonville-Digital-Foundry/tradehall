package websites

import (
	"context"

	"go.laravel.com/broadcast"
	"go.laravel.com/event"
	"go.laravel.com/model"

	"tradehall/core/live"
	"tradehall/core/models"
)

var websitesChannel = broadcast.Private("websites")

// WebsitesChanged is broadcast when a site goes down or comes back, or a change request moves, so
// the sidebar badges and the Down and Open tabs count what needs staff.
type WebsitesChanged struct{}

func (WebsitesChanged) BroadcastOn() []broadcast.Channel {
	return []broadcast.Channel{websitesChannel}
}

func (WebsitesChanged) BroadcastNow() bool { return true }

func (*Websites) LiveChannels() []live.Channel {
	return []live.Channel{{Pattern: "websites", Allow: func(ctx context.Context, user *models.User, _ map[string]string) (bool, error) {
		if !user.IsStaff() {
			return false, nil
		}

		return user.Can(ctx, ViewPermission)
	}}}
}

// LiveNavigation keeps the Websites and Website changes badges current: checks run on their own,
// and clients ask for changes from the portal.
func (*Websites) LiveNavigation(user *models.User) []live.Follow {
	if !user.IsStaff() {
		return nil
	}

	return []live.Follow{{Channel: websitesChannel, Event: WebsitesChanged{}}}
}

func liveDown(ctx context.Context, _ WebsiteDown) error {
	return event.Dispatch(ctx, WebsitesChanged{})
}

func liveUp(ctx context.Context, _ WebsiteUp) error { return event.Dispatch(ctx, WebsitesChanged{}) }

func liveWebsiteUpdated(ctx context.Context, _ model.Updated[Website]) error {
	return event.Dispatch(ctx, WebsitesChanged{})
}

func liveChangeCreated(ctx context.Context, _ model.Created[ChangeRequest]) error {
	return event.Dispatch(ctx, WebsitesChanged{})
}

func liveChangeUpdated(ctx context.Context, _ model.Updated[ChangeRequest]) error {
	return event.Dispatch(ctx, WebsitesChanged{})
}
