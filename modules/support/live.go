package support

import (
	"context"
	"fmt"
	"strconv"

	"go.laravel.com/broadcast"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/model"

	coreaccess "tradehall/core/access"
	"tradehall/core/live"
	"tradehall/core/models"
)

var (
	ticketsChannel = broadcast.Private("support.tickets")
	textsChannel   = broadcast.Private("support.texts")
	callsChannel   = broadcast.Private("support.calls")
)

// TicketChanged is broadcast when a ticket, its replies or its attachments change, so open ticket
// pages, lists and the client's portal reload. Internal changes stay off the portal's channels.
type TicketChanged struct {
	TicketID int64 `json:"ticket_id"`
	ClientID int64 `json:"-"`
	Internal bool  `json:"-"`
}

func (e TicketChanged) BroadcastOn() []broadcast.Channel {
	channels := []broadcast.Channel{
		ticketsChannel,
		broadcast.Private(fmt.Sprintf("support.tickets.%d", e.TicketID)),
	}
	if !e.Internal {
		channels = append(channels,
			broadcast.Private(fmt.Sprintf("support.portal.tickets.%d", e.TicketID)),
			broadcast.Private(fmt.Sprintf("support.portal.clients.%d", e.ClientID)),
		)
	}

	return channels
}

func (TicketChanged) BroadcastNow() bool { return true }

// TextsChanged is broadcast when a text comes in, goes out, changes status or is sorted, so the
// Texts inbox, a client's Messages tab and the sidebar badge reload.
type TextsChanged struct{}

func (TextsChanged) BroadcastOn() []broadcast.Channel {
	return []broadcast.Channel{textsChannel}
}

func (TextsChanged) BroadcastNow() bool { return true }

// CallsChanged is broadcast when a call comes in, moves along or is sorted, so the Calls page and
// the sidebar badge reload.
type CallsChanged struct{}

func (CallsChanged) BroadcastOn() []broadcast.Channel {
	return []broadcast.Channel{callsChannel}
}

func (CallsChanged) BroadcastNow() bool { return true }

func (*Support) LiveChannels() []live.Channel {
	return []live.Channel{
		{Pattern: "support.tickets", Allow: staffMay(viewTickets)},
		{Pattern: "support.tickets.{ticket}", Allow: ticketMay(true, viewTickets)},
		{Pattern: "support.portal.tickets.{ticket}", Allow: ticketMay(false, portalTickets)},
		{Pattern: "support.portal.clients.{client}", Allow: func(ctx context.Context, user *models.User, params map[string]string) (bool, error) {
			if user.IsStaff() || user.ClientID == nil || strconv.FormatInt(*user.ClientID, 10) != params["client"] {
				return false, nil
			}

			return coreaccess.MayUseForClient(ctx, user, portalTickets, *user.ClientID)
		}},
		{Pattern: "support.texts", Allow: staffMay(manageTickets)},
		{Pattern: "support.calls", Allow: staffMay(manageTickets)},
	}
}

func staffMay(permission string) func(context.Context, *models.User, map[string]string) (bool, error) {
	return func(ctx context.Context, user *models.User, _ map[string]string) (bool, error) {
		if !user.IsStaff() {
			return false, nil
		}

		return user.Can(ctx, permission)
	}
}

// ticketMay lets staff, or contacts, follow a ticket their grants reach with the permission.
func ticketMay(staff bool, permission string) func(context.Context, *models.User, map[string]string) (bool, error) {
	return func(ctx context.Context, user *models.User, params map[string]string) (bool, error) {
		id, err := strconv.ParseInt(params["ticket"], 10, 64)
		if err != nil || user.IsStaff() != staff {
			return false, nil
		}
		ticket, err := model.Find[Ticket](ctx, id)
		if err != nil {
			return false, ignoreNotFound(err)
		}

		return coreaccess.Allows(ctx, user, permission, ticketRecord(ticket))
	}
}

func ignoreNotFound(err error) error {
	if db.IsNotFound(err) {
		return nil
	}

	return err
}

func ticketCreated(ctx context.Context, e model.Created[Ticket]) error {
	return event.Dispatch(ctx, TicketChanged{TicketID: e.Model.ID, ClientID: e.Model.ClientID})
}

func ticketUpdated(ctx context.Context, e model.Updated[Ticket]) error {
	return event.Dispatch(ctx, TicketChanged{TicketID: e.Model.ID, ClientID: e.Model.ClientID})
}

func replyCreated(ctx context.Context, e model.Created[TicketReply]) error {
	return ticketChanged(ctx, e.Model.TicketID, e.Model.Internal)
}

// ticketChanged broadcasts a change to the ticket for writes that don't load it.
func ticketChanged(ctx context.Context, ticketID int64, internal bool) error {
	ticket, err := model.Find[Ticket](ctx, ticketID)
	if err != nil {
		return ignoreNotFound(err)
	}

	return event.Dispatch(ctx, TicketChanged{TicketID: ticket.ID, ClientID: ticket.ClientID, Internal: internal})
}

func textCreated(ctx context.Context, _ model.Created[TextMessage]) error {
	return event.Dispatch(ctx, TextsChanged{})
}

func textUpdated(ctx context.Context, _ model.Updated[TextMessage]) error {
	return event.Dispatch(ctx, TextsChanged{})
}

func callCreated(ctx context.Context, _ model.Created[PhoneCall]) error {
	return event.Dispatch(ctx, CallsChanged{})
}

func callUpdated(ctx context.Context, _ model.Updated[PhoneCall]) error {
	return event.Dispatch(ctx, CallsChanged{})
}

// LiveNavigation keeps the Texts and Calls badges current.
func (*Support) LiveNavigation(user *models.User) []live.Follow {
	if !user.IsStaff() {
		return nil
	}

	return []live.Follow{{Channel: textsChannel, Event: TextsChanged{}}, {Channel: callsChannel, Event: CallsChanged{}}}
}
