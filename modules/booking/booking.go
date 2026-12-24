// Package booking lets people book time, such as a Tech Checkup, from a public page. Each booking
// files under a lead, gets a confirmation with a calendar invite and a reminder the day before,
// and shows on a calendar feed staff subscribe to. Busy times on staff's own calendars, read from
// their secret iCal addresses, and blocked dates stay off the page.
package booking

import (
	"context"
	"embed"
	"fmt"
	"io/fs"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/head"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/schedule"

	"tradehall/core"
	"tradehall/core/catalog"
	"tradehall/core/dashboard"
	"tradehall/core/integrations"
	"tradehall/core/signals"
	"tradehall/core/tools"
)

const (
	viewAppointments = "booking.appointments.view"
	manageBooking    = "booking.appointments.manage"
)

//go:embed resources/views
var views embed.FS

type Booking struct {
	core.Defaults
}

func New() *Booking {
	return &Booking{}
}

func (*Booking) Register(app *laravel.Registrar) error {
	files, err := fs.Sub(views, "resources/views")
	if err != nil {
		return err
	}
	app.Views("booking", files)

	app.Migrations(
		db.Migration{Name: "2026_12_08_200000_create_booking_tables", Run: createBookingTables},
		db.Migration{Name: "2026_12_08_200100_add_the_tech_checkup_service", Run: seedTechCheckup},
		db.Migration{Name: "2026_12_09_210000_create_booking_calendar_tables", Run: createCalendarTables},
	)
	app.Listeners(
		laravel.Listen(emailBooked),
		laravel.Listen(emailCancelled),
		laravel.Listen(publishBooked),
		laravel.Listen(publishCancelled),
		laravel.Listen(signalBooked),
	)
	app.Commands(&remindCommand{}, &syncCommand{})
	app.Schedule(func(_ context.Context, s *schedule.Schedule) {
		s.Command("booking:remind").Cron("10 * * * *").WithoutOverlapping()
		s.Command("booking:sync-calendars").Cron("*/15 * * * *").WithoutOverlapping()
	})

	app.Bare(func(route *routing.Router, _ *config.Config) {
		route.Get("/book/feed/{token}", feed).Middleware(middleware.ThrottlePerMinute(30))
	})
	app.Web(func(route *routing.Router, _ *config.Config) {
		route.Get("/book", publicIndex)
		route.Get("/book/{service}", publicShow)
		route.Post("/book/{service}", publicStore).Middleware(middleware.ThrottlePerMinute(10))
		route.Get("/book/manage/{token}", manageShow).WithHead(head.Head{Robots: "noindex, nofollow"})
		route.Put("/book/manage/{token}", manageUpdate).Middleware(middleware.ThrottlePerMinute(10))
		route.Delete("/book/manage/{token}", manageDestroy).Middleware(middleware.ThrottlePerMinute(10))

		route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
			route.Get("/appointments", index)
			route.Delete("/appointments/{appointment}", destroy)

			route.Get("/settings/booking", editSettings)
			route.Put("/settings/booking", updateSettings)
			route.Post("/settings/booking/services", storeService)
			route.Put("/settings/booking/services/{service}", updateService)

			route.Get("/settings/calendars", calendarsIndex)
			route.Post("/settings/calendars", calendarsStore)
			route.Put("/settings/calendars/{calendar}", calendarsUpdate)
			route.Delete("/settings/calendars/{calendar}", calendarsDestroy)
			route.Post("/settings/calendars/syncs", calendarSyncsStore)
		})
	})

	return nil
}

func (*Booking) Manifest() core.Manifest {
	return core.Manifest{
		ID:          "booking",
		Name:        "Booking",
		Version:     "0.1.0",
		Description: "A public page to book time, with invites, reminders, and a calendar feed. Bookings become leads.",
	}
}

func (*Booking) Permissions() []core.Permission {
	return []core.Permission{
		{Key: viewAppointments, Label: "View bookings"},
		{Key: manageBooking, Label: "Cancel bookings and set up booking"},
	}
}

func (*Booking) Navigation() []core.NavItem {
	return []core.NavItem{{Label: "Bookings", Href: "/appointments", Group: core.NavSales, Icon: "calendar", Order: 7, Permission: viewAppointments}}
}

func (*Booking) Settings() []core.SettingsSection {
	return []core.SettingsSection{{
		Label:       "Booking",
		Href:        "/settings/booking",
		Description: "The public booking page: what can be booked, your hours, and the calendar feed.",
		Group:       core.Services,
		Permission:  manageBooking,
		Keywords:    []string{"appointments", "hours", "calendar", "ics", "holidays", "blocked dates", "days off"},
	}, {
		Label:       "Calendars",
		Href:        "/settings/calendars",
		Description: "Your own calendars, such as Google or Outlook, whose busy times the booking page keeps free.",
		Group:       core.Services,
		Parent:      "/settings/booking",
		Permission:  manageBooking,
		Keywords:    []string{"google calendar", "outlook", "ical", "busy", "availability", "free busy", "booking"},
	}}
}

func (*Booking) EncryptedColumns() []core.EncryptedColumn {
	return []core.EncryptedColumn{{Table: "booking_calendars", Column: "url"}}
}

func (*Booking) Integrations() []integrations.Integration {
	return []integrations.Integration{{
		Key:         "calendars",
		Name:        "Calendars",
		Summary:     "Keep the booking page off times you're busy on Google Calendar, Outlook, or any calendar with an iCal address.",
		Icon:        "calendar",
		Permission:  manageBooking,
		ManageHref:  "/settings/calendars",
		ManageLabel: "Manage calendars",
		Guide: []string{
			"In Google Calendar, open the calendar's Settings and copy Secret address in iCal format. In Outlook, publish the calendar under Settings › Calendar › Shared calendars and copy the ICS link.",
			"Add it on Settings > Booking > Calendars. Add one for each calendar, such as personal and work.",
		},
		DocsURL: "https://hudsonville-digital-foundry.github.io/tradehall/docs/booking/",
		Status:  calendarStatus,
		Test:    testCalendars,
	}}
}

func (*Booking) Signals() []signals.Kind {
	return []signals.Kind{{Key: "booking.appointment_booked", Label: "Someone books time on the booking page", Path: "/appointments", Permission: viewAppointments}}
}

func (*Booking) Events() []catalog.Kind {
	return catalogKinds()
}

func (*Booking) Dashboard() []dashboard.Source {
	return []dashboard.Source{{Order: 14, Permission: viewAppointments, Load: loadDashboard}}
}

func (*Booking) Tools() []tools.Tool {
	return allTools()
}

func (*Booking) Tour() []core.TourStep {
	return []core.TourStep{{
		Key:   "booking.appointments",
		Title: "Bookings",
		Body:  "Times people booked on your public booking page, such as Tech Checkups. Each booking becomes a lead, and the person gets an invite and a reminder the day before.",
		Try:   "Open Settings > Booking to set your hours and copy the calendar feed into Google Calendar.",
		Href:  "/appointments",
	}}
}

type syncCommand struct{}

func (*syncCommand) Name() string { return "booking:sync-calendars" }
func (*syncCommand) Description() string {
	return "Read each connected calendar's busy times, so the booking page keeps them free"
}

func (*syncCommand) Run(ctx context.Context, out *console.Console) error {
	read, failed, err := SyncCalendars(ctx)
	if err != nil {
		return err
	}
	out.Info(fmt.Sprintf("Read %d calendars; %d failed.", read, failed))

	return nil
}

type remindCommand struct{}

func (*remindCommand) Name() string { return "booking:remind" }
func (*remindCommand) Description() string {
	return "Email a reminder to everyone whose booking starts within a day"
}

func (*remindCommand) Run(ctx context.Context, out *console.Console) error {
	sent, err := Remind(ctx)
	if err != nil {
		return err
	}
	out.Info(fmt.Sprintf("Sent %d booking reminders.", sent))

	return nil
}
