// Package support handles tickets with threaded replies and internal notes, for staff and the
// client portal.
package support

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/mail"
	"slices"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/routing"
	"go.laravel.com/schedule"
	"go.laravel.com/schema"

	"tradehall/core"
	"tradehall/core/dashboard"
	"tradehall/core/fields"
	"tradehall/core/models"
	"tradehall/core/notify"
	"tradehall/core/signals"
	"tradehall/core/tools"
)

const (
	viewTickets   = "support.tickets.view"
	manageTickets = "support.tickets.manage"
	manageTexting = "support.texts.manage"
	portalTickets = "support.portal.tickets"
)

//go:embed resources/views
var views embed.FS

type Support struct {
	core.Defaults

	// notifyAddress is where client activity on unassigned tickets is emailed. Empty sends nothing.
	notifyAddress string
	inbound       InboundConfig
	// twilio is the account the environment sets, which wins over Settings > Integrations.
	twilio TextSettings
	demo   bool
}

func servicesOf(ctx context.Context) *Support {
	return laravel.ServicesOf[*Support](ctx)
}

func New() *Support {
	return &Support{}
}

func (s *Support) Register(app *laravel.Registrar) error {
	env := app.Env()
	s.notifyAddress = env.String("SUPPORT_NOTIFY_ADDRESS", "")
	s.inbound = InboundConfig{
		Address:              strings.ToLower(strings.TrimSpace(env.String("SUPPORT_INBOUND_ADDRESS", ""))),
		Token:                env.String("SUPPORT_INBOUND_TOKEN", ""),
		RequireAuthenticated: env.Bool("SUPPORT_INBOUND_REQUIRE_AUTH", true),
		IMAP: IMAPConfig{
			Host:     env.String("SUPPORT_IMAP_HOST", ""),
			Port:     env.Int("SUPPORT_IMAP_PORT", 993),
			Username: env.String("SUPPORT_IMAP_USERNAME", ""),
			Password: env.String("SUPPORT_IMAP_PASSWORD", ""),
			Mailbox:  env.String("SUPPORT_IMAP_MAILBOX", "INBOX"),
			TLS:      env.Bool("SUPPORT_IMAP_TLS", true),
		},
	}
	s.twilio = TextSettings{
		AccountSID:          strings.TrimSpace(env.String("TWILIO_ACCOUNT_SID", "")),
		AuthToken:           strings.TrimSpace(env.String("TWILIO_AUTH_TOKEN", "")),
		From:                strings.TrimSpace(env.String("TWILIO_FROM", "")),
		MessagingServiceSID: strings.TrimSpace(env.String("TWILIO_MESSAGING_SERVICE_SID", "")),
	}
	if from := s.twilio.From; from != "" {
		number, ok := models.PhoneNumber(from)
		if !ok {
			return fmt.Errorf("support: TWILIO_FROM %q must be a phone number such as +16165550100", from)
		}
		s.twilio.From = number
	}
	if s.twilio.AccountSID != "" && !s.twilio.Ready() {
		return errors.New("support: TWILIO_ACCOUNT_SID needs TWILIO_AUTH_TOKEN and TWILIO_FROM or TWILIO_MESSAGING_SERVICE_SID")
	}
	s.demo = env.Bool("TRADEHALL_DEMO", false)
	if address := s.inbound.Address; address != "" {
		if _, err := mail.ParseAddress(address); err != nil || strings.Contains(address, "+") {
			return fmt.Errorf("support: SUPPORT_INBOUND_ADDRESS %q must be a plain address such as support@example.com", address)
		}
	}
	if s.inbound.IMAP.enabled() && s.inbound.Address == "" {
		return errors.New("support: SUPPORT_IMAP_HOST needs SUPPORT_INBOUND_ADDRESS, the address that mailbox receives")
	}
	app.Services(s)

	files, err := fs.Sub(views, "resources/views")
	if err != nil {
		return err
	}
	app.Views("support", files)

	app.Migrations(
		db.Migration{Name: "2026_12_02_200000_create_support_tables", Run: createSupportTables},
		db.Migration{Name: "2026_12_06_100000_create_inbound_emails_table", Run: createInboundEmailsTable},
		db.Migration{Name: "2026_12_06_210000_create_ticket_attachments_table", Run: createTicketAttachmentsTable},
		db.Migration{Name: "2026_12_08_600000_create_text_messages_tables", Run: createTextTables},
		db.Migration{Name: "2026_12_08_800001_copy_text_opt_outs_to_delivery_statuses", Run: copyOptOuts},
		db.Migration{Name: "2026_12_09_000001_add_channel_to_tickets", Run: addTicketChannels},
		db.Migration{Name: "2026_12_10_100000_create_phone_calls_tables", Run: createCallTables},
		db.Migration{Name: "2026_12_25_100000_create_email_threads_tables", Run: createEmailThreadTables},
	)
	app.Jobs(SendText{}, ScreenText{})

	app.Commands(&fetchMailCommand{})
	if s.inbound.IMAP.enabled() {
		app.Schedule(func(ctx context.Context, s *schedule.Schedule) {
			s.Command("support:fetch-mail").EveryMinute().WithoutOverlapping()
		})
	}
	app.Bare(func(route *routing.Router, _ *config.Config) {
		route.Post("/support/inbound-email", storeInbound)
		route.Post(textWebhookPath, storeText)
		route.Post(textStatusPath, storeTextStatus)
		route.Post(callWebhookPath, storeCall)
		route.Post(callStatusPath, storeCallStatus)
		route.Post(callTurnPath, storeCallTurn)
		route.Post(callWhisperPath, storeCallWhisper)
		route.Post(callAcceptPath, storeCallAccept)
		route.Post(callDialedPath, storeCallDialed)
		route.Post(callBridgePath, storeCallBridge)
	})
	app.Listeners(
		laravel.Listen(recordOpened),
		laravel.Listen(emailStaffOnOpen),
		laravel.Listen(signalOpened),
		laravel.Listen(recordReply),
		laravel.Listen(emailStaffOnReply),
		laravel.Listen(replyToClient),
		laravel.Listen(noticeAskOnOpen),
		laravel.Listen(noticeAskOnReply),
		laravel.Listen(signalClientReply),
		laravel.Listen(publishOpened),
		laravel.Listen(publishReplied),
		laravel.Listen(ticketCreated),
		laravel.Listen(ticketUpdated),
		laravel.Listen(replyCreated),
		laravel.Listen(textCreated),
		laravel.Listen(textUpdated),
		laravel.Listen(callCreated),
		laravel.Listen(callUpdated),
	)

	app.Web(func(route *routing.Router, _ *config.Config) {
		route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
			route.Get("/tickets", index)
			route.Get("/tickets/create", create)
			route.Post("/tickets", store)
			route.Get("/tickets/{ticket}", show)
			route.Patch("/tickets/{ticket}", update)
			route.Put("/tickets/{ticket}/channel", updateChannel)
			route.Post("/tickets/{ticket}/replies", storeReply)
			route.Get("/tickets/{ticket}/attachments/{attachment}", showAttachment)
			route.Get("/tickets/{ticket}/attachments/{attachment}/preview", previewAttachment)
			route.Get("/tickets/{ticket}/attachments/{attachment}/thumbnail", thumbnailAttachment)

			route.Get("/clients/{client}/tickets", clientIndex)
			route.Get("/support/inbound-email", inboundIndex)
			route.Get("/support/texts", textsIndex)
			route.Post("/support/texts", storeInboxText)
			route.Post("/support/texts/{text}/assignment", assignText)
			route.Post("/support/texts/{text}/dismissal", dismissText)
			route.Get("/settings/texts", editTextSettings)
			route.Get("/clients/{client}/messages", clientMessagesIndex)
			route.Post("/clients/{client}/messages", storeClientMessage)
			route.Post("/clients/{client}/messages/{thread}/replies", storeThreadReply)
			route.Post("/clients/{client}/messages/{thread}/ticket", storeTicketFromThread)
			route.Get("/clients/{client}/texts", clientTextsRedirect)
			route.Post("/clients/{client}/texts", storeClientText)
			route.Post("/clients/{client}/texts/{text}/ticket", storeTicketFromText)

			route.Get("/support/calls", callsIndex)
			route.Post("/support/calls", storeCallback)
			route.Post("/support/calls/{call}/assignment", assignCall)
			route.Post("/support/calls/{call}/dismissal", dismissCall)
			route.Post("/support/blocked-numbers", storeBlock)
			route.Delete("/support/blocked-numbers/{block}", destroyBlock)
			route.Get("/settings/calls", editCallSettings)
			route.Put("/settings/calls", updateCallSettings)

			route.Get("/portal/tickets", portalIndex)
			route.Get("/portal/tickets/create", portalCreate)
			route.Post("/portal/tickets", portalStore)
			route.Get("/portal/tickets/{ticket}", portalShow)
			route.Post("/portal/tickets/{ticket}/replies", portalReply)
			route.Put("/portal/tickets/{ticket}/channel", portalUpdateChannel)
			route.Get("/portal/tickets/{ticket}/attachments/{attachment}", portalAttachment)
			route.Get("/portal/tickets/{ticket}/attachments/{attachment}/preview", portalPreviewAttachment)
			route.Get("/portal/tickets/{ticket}/attachments/{attachment}/thumbnail", portalThumbnailAttachment)
		})
	})

	return nil
}

func (*Support) Manifest() core.Manifest {
	return core.Manifest{ID: "support", Name: "Support", Version: "0.1.0", Description: "Tickets, replies, and internal notes."}
}

func (*Support) Permissions() []core.Permission {
	return []core.Permission{
		{Key: viewTickets, Label: "View tickets", Resource: ticketResource.Type},
		{Key: manageTickets, Label: "Open, reply to, and update tickets", Resource: ticketResource.Type},
		{Key: manageTexting, Label: "Set up text messages and the phone attendant (Twilio)"},
	}
}

func (*Support) PortalPermissions() []core.Permission {
	return []core.Permission{{Key: portalTickets, Label: "See and open support tickets", Resource: ticketResource.Type}}
}

func (*Support) QuickActions() []core.QuickAction {
	return []core.QuickAction{{Key: "tickets.create", Label: "New ticket", Href: "/tickets/create", Icon: "life-buoy", Permission: manageTickets}}
}

func (*Support) Navigation() []core.NavItem {
	return []core.NavItem{
		{Label: "Tickets", Href: "/tickets", Group: core.NavWork, Icon: "life-buoy", Order: 20, Permission: viewTickets},
		{Label: "Texts", Href: "/support/texts", Group: core.NavWork, Icon: "message-square", Order: 25, Permission: manageTickets, Check: textsBadge},
		{Label: "Calls", Href: "/support/calls", Group: core.NavWork, Icon: "phone", Order: 26, Permission: manageTickets, Check: callsBadge},
	}
}

func (*Support) PortalNavigation() []core.NavItem {
	return []core.NavItem{{Label: "Support", Href: "/portal/tickets", Icon: "life-buoy", Order: 10, Permission: portalTickets}}
}

func (*Support) ClientTabs() []core.ClientTab {
	return []core.ClientTab{
		{Label: "Tickets", Path: "/clients/{client}/tickets", Group: core.ClientSupport, Order: 10, Permission: viewTickets, Summary: ticketSummary},
		{Label: "Messages", Path: "/clients/{client}/messages", Group: core.ClientSupport, Order: 11, Permission: manageTickets, Summary: messagesSummary},
	}
}

func (*Support) Notifications() []notify.Kind {
	return []notify.Kind{{Key: messageReplyKind, Label: "A client answers an email you sent from Messages", Permission: manageTickets}}
}

func (*Support) CustomFields() []fields.Entity {
	return []fields.Entity{{
		Key: "ticket", Label: "Tickets", Module: "support", Table: "tickets",
		ViewPermission: viewTickets, EditPermission: manageTickets, Portal: true,
		Find: fields.FindModel(func(ticket Ticket) *int64 { return &ticket.ClientID }),
	}}
}

func (*Support) Tools() []tools.Tool {
	return slices.Concat(allTools(), textTools(), callTools(), messageTools())
}

func (*Support) Settings() []core.SettingsSection {
	return []core.SettingsSection{{
		Label:       "Phone calls",
		Href:        "/settings/calls",
		Description: "The virtual attendant that answers the Twilio number: who it rings, when, and how it sounds.",
		Group:       core.Connections,
		Parent:      "/settings/integrations",
		Permission:  manageTexting,
		Keywords:    []string{"attendant", "voice", "forward", "spam", "twilio", "receptionist"},
	}}
}

func (*Support) Dashboard() []dashboard.Source {
	return []dashboard.Source{{Order: 10, Permission: viewTickets, Load: loadDashboard}}
}

func (*Support) Signals() []signals.Kind {
	return []signals.Kind{
		{Key: "support.ticket_opened", Label: "A client opens a ticket", Path: "/tickets/{ticket_id}", Permission: viewTickets},
		{Key: "support.client_replied", Label: "A client replies to a ticket", Path: "/tickets/{ticket_id}", Permission: viewTickets},
	}
}

func createSupportTables(ctx context.Context) error {
	err := schema.Create(ctx, "tickets", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("client_id").Constrained().CascadeOnDelete()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.ForeignID("assignee_id").Nullable().References("users").NullOnDelete()
		table.String("subject")
		table.String("status").Default("open")
		table.String("priority").Default("normal")
		table.Timestamp("last_reply_at").Nullable()
		table.Timestamps()

		table.Index("status", "last_reply_at")
		table.Index("client_id", "status")
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "ticket_replies", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("ticket_id").Constrained().CascadeOnDelete()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.Text("body")
		table.Boolean("internal").Default(false)
		table.Timestamps()
	})
}
