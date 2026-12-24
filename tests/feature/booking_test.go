package feature_test

import (
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/eventtest"
	"go.laravel.com/laraveltest"
	lmail "go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"

	"tradehall/core/catalog"
	"tradehall/modules/booking"
	"tradehall/modules/leads"
	"tradehall/tests"
)

// A Monday morning in Michigan. With the default 24 hours' notice, Tuesday 9:00 AM Eastern
// (14:00 UTC) is the first open time.
var bookingMonday = time.Date(2026, 12, 7, 13, 20, 0, 0, time.UTC)

const firstSlot = "2026-12-08T14:00:00Z"

func openBooking(t *testing.T, c *laraveltest.Client, change func(*booking.Options)) {
	t.Helper()
	c.TravelTo(bookingMonday)
	options, err := booking.CurrentOptions(c.Context())
	if err != nil {
		t.Fatal(err)
	}
	options.Enabled = true
	options.Timezone = "America/Detroit"
	if change != nil {
		change(&options)
	}
	if err := booking.SaveOptions(c.Context(), options); err != nil {
		t.Fatal(err)
	}
}

func bookCheckup(c *laraveltest.Client, start, email string) {
	c.PostJSON("/book/tech-checkup", map[string]any{
		"name": "Dana Whitfield", "company": "Lakeshore Insurance Group", "email": email,
		"phone": "616-555-0142", "notes": "Eight computers and a printer that never works.", "start": start,
	})
}

func appointmentFor(t *testing.T, c *laraveltest.Client, email string) booking.Appointment {
	t.Helper()
	appointment, err := model.Query[booking.Appointment]().WhereEq("email", email).OrderByDesc("id").First(c.Context())
	if err != nil {
		t.Fatal(err)
	}

	return appointment
}

func TestBookingIsOffUntilTheOwnerTurnsItOn(t *testing.T) {
	c := tests.New(t)
	c.TravelTo(bookingMonday)

	c.Get("/book").AssertNotFound()
	c.Get("/book/tech-checkup").AssertNotFound()
	c.ActingAs(tests.StaffWith(c, "booking.appointments.view")).Get("/settings/booking").AssertForbidden()

	hours := make([]map[string]string, 7)
	for day := range hours {
		hours[day] = map[string]string{"start": "", "end": ""}
	}
	hours[2] = map[string]string{"start": "17:00", "end": "09:00"}
	settings := map[string]any{
		"enabled": true, "timezone": "America/Detroit", "hours": hours, "buffer_minutes": 30,
		"notice_hours": 24, "window_days": 30, "notify_email": "",
	}
	c.ActingAs(tests.Owner(c)).From("/settings/booking").PutJSON("/settings/booking", settings).AssertRedirectBackWithErrors("hours")
	hours[2] = map[string]string{"start": "09:00", "end": "17:00"}
	settings["timezone"] = "Mars/Olympus"
	c.ActingAs(tests.Owner(c)).From("/settings/booking").PutJSON("/settings/booking", settings).AssertRedirectBackWithErrors("timezone")
	settings["timezone"] = "America/Detroit"
	c.ActingAs(tests.Owner(c)).PutJSON("/settings/booking", settings).AssertRedirect("/settings/booking")

	c.Get("/book").AssertRedirect("/book/tech-checkup")
	res := tests.Page(c.Get("/book/tech-checkup"), "Booking/Public/Book")
	days := res.Prop[[]booking.Day]("days")
	if len(days) == 0 {
		t.Fatal("no open days")
	}
	for _, day := range days {
		if day.Date.Weekday() != time.Tuesday {
			t.Fatalf("only Tuesdays are open, got %s", day.Date)
		}
	}
	if got := days[0].Slots[0].Format(time.RFC3339); got != firstSlot {
		t.Fatalf("first slot = %s, want %s", got, firstSlot)
	}
	// Two hours long, so the last start is 3:00 PM.
	if got := days[0].Slots[len(days[0].Slots)-1].Format(time.RFC3339); got != "2026-12-08T20:00:00Z" {
		t.Fatalf("last slot = %s", got)
	}
}

func TestABookingFilesALeadAndSendsTheInvite(t *testing.T) {
	c := tests.New(t)
	sent := mailtest.New(c)
	events := eventtest.New(c, eventtest.Only(catalog.Event{}))
	openBooking(t, c, func(o *booking.Options) { o.NotifyEmail = "mike@hudsonvilledigital.example" })

	bookCheckup(c, firstSlot, "Dana@Lakeshore.example")

	appointment := appointmentFor(t, c, "dana@lakeshore.example")
	if appointment.StartsAt.Format(time.RFC3339) != firstSlot || appointment.EndsAt.Sub(appointment.StartsAt) != 2*time.Hour {
		t.Fatalf("booked %s to %s", appointment.StartsAt, appointment.EndsAt)
	}
	lead, err := model.Query[leads.Lead]().WhereEq("email", "dana@lakeshore.example").First(c.Context())
	if err != nil {
		t.Fatal(err)
	}
	if lead.Stage != leads.CheckupBooked || lead.Source != leads.Website || lead.Company != "Lakeshore Insurance Group" {
		t.Fatalf("lead = %+v", lead)
	}
	if appointment.LeadID == nil || *appointment.LeadID != lead.ID {
		t.Fatal("the booking isn't filed under the lead")
	}

	sent.AssertQueued(func(m booking.ConfirmationMail, queued lmail.QueuedEmail) bool {
		return !m.Cancelled && strings.Contains(m.Calendar, "BEGIN:VEVENT") &&
			strings.Contains(m.When, "Tuesday, December 8 at 9:00 AM") &&
			strings.HasSuffix(m.ManageURL, "/book/manage/"+appointment.Token)
	})
	sent.AssertQueued(func(m booking.StaffMail, _ lmail.QueuedEmail) bool {
		return m.Name == "Dana Whitfield" && !m.Cancelled
	})
	events.AssertDispatched(func(e catalog.Event) bool { return e.Key == "booking.appointment_booked" })

	// The same time can't be booked twice, even by someone else.
	bookCheckup(c, firstSlot, "pat@kowalski.example")
	c.AssertDatabaseCount("appointments", 1)

	res := tests.Page(c.Get("/book/tech-checkup"), "Booking/Public/Book")
	for _, slot := range res.Prop[[]booking.Day]("days")[0].Slots {
		// 9:00 to 11:00, plus 30 minutes either side.
		if slot.Before(time.Date(2026, 12, 8, 16, 30, 0, 0, time.UTC)) && slot.After(time.Date(2026, 12, 8, 12, 30, 0, 0, time.UTC)) {
			t.Fatalf("%s overlaps the booking", slot)
		}
	}
}

func TestABookingMatchesAnOpenLeadByEmail(t *testing.T) {
	c := tests.New(t)
	openBooking(t, c, nil)
	lead := leadFor(t, c, "Lakeshore Insurance Group", nil)

	bookCheckup(c, firstSlot, "DANA@lakeshore.example")

	c.AssertDatabaseCount("leads", 1)
	c.AssertDatabaseHas("leads", db.Values{"id": lead.ID, "stage": "checkup_booked"})
	c.AssertDatabaseHas("appointments", db.Values{"lead_id": lead.ID})
}

func TestBotsThatFillTheHiddenFieldBookNothing(t *testing.T) {
	c := tests.New(t)
	openBooking(t, c, nil)

	c.PostJSON("/book/tech-checkup", map[string]any{
		"name": "Buy Now", "email": "spam@example.com", "start": firstSlot, "website": "https://spam.example",
	})

	c.AssertDatabaseCount("appointments", 0)
	c.AssertDatabaseCount("leads", 0)
}

func TestPeopleMoveAndCancelTheirOwnBooking(t *testing.T) {
	c := tests.New(t)
	sent := mailtest.New(c)
	openBooking(t, c, nil)
	bookCheckup(c, firstSlot, "dana@lakeshore.example")
	appointment := appointmentFor(t, c, "dana@lakeshore.example")
	manage := "/book/manage/" + appointment.Token

	res := tests.Page(c.Get(manage+"?booked=1"), "Booking/Public/Manage")
	if !res.Prop[bool]("open") || !res.Prop[bool]("booked") {
		t.Fatal("the booking should be open and just booked")
	}
	c.Get("/book/manage/not-a-token").AssertNotFound()

	c.PutJSON(manage, map[string]any{"start": "2026-12-09T15:00:00Z"}).AssertRedirect(manage)
	c.AssertDatabaseHas("appointments", db.Values{"id": appointment.ID, "starts_at": time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)})
	sent.AssertQueued(func(m booking.ConfirmationMail, _ lmail.QueuedEmail) bool {
		return m.Moved && strings.Contains(m.When, "Wednesday, December 9 at 10:00 AM")
	})

	c.DeleteJSON(manage, nil).AssertRedirect(manage)
	c.AssertDatabaseHas("appointments", db.Values{"id": appointment.ID, "status": "cancelled"})
	sent.AssertQueued(func(m booking.ConfirmationMail, _ lmail.QueuedEmail) bool { return m.Cancelled })
	if !strings.Contains(tests.Page(c.Get("/book/tech-checkup"), "Booking/Public/Book").Body, firstSlot) {
		t.Fatal("the cancelled time should be open again")
	}

	c.From(manage).PutJSON(manage, map[string]any{"start": firstSlot}).AssertRedirectBackWithErrors("start")
}

func TestStaffSeeAndCancelBookings(t *testing.T) {
	c := tests.New(t)
	sent := mailtest.New(c)
	openBooking(t, c, nil)
	bookCheckup(c, firstSlot, "dana@lakeshore.example")
	appointment := appointmentFor(t, c, "dana@lakeshore.example")

	c.Get("/appointments").AssertRedirect("/login")
	c.ActingAs(tests.StaffWith(c, "clients.view")).Get("/appointments").AssertForbidden()
	viewer := tests.StaffWith(c, "booking.appointments.view")
	res := tests.Page(c.ActingAs(viewer).Get("/appointments"), "Booking/Index")
	if list := res.Prop[[]map[string]any]("appointments"); len(list) != 1 || list[0]["name"] != "Dana Whitfield" {
		t.Fatalf("appointments = %v", list)
	}
	if _, leaked := res.Prop[[]map[string]any]("appointments")[0]["token"]; leaked {
		t.Fatal("the manage token reached the page")
	}
	c.ActingAs(viewer).DeleteJSON("/appointments/"+itoa(appointment.ID), nil).AssertForbidden()

	c.ActingAs(tests.Owner(c)).From("/appointments").DeleteJSON("/appointments/"+itoa(appointment.ID), nil).AssertRedirect("/appointments")
	c.AssertDatabaseHas("appointments", db.Values{"id": appointment.ID, "status": "cancelled"})
	sent.AssertQueued(func(m booking.ConfirmationMail, _ lmail.QueuedEmail) bool { return m.Cancelled })
	c.AssertDatabaseHas("lead_activities", db.Values{"lead_id": *appointment.LeadID, "body": "Cancelled the Tech Checkup."})
}

func TestARemindingEmailGoesOutTheDayBefore(t *testing.T) {
	c := tests.New(t)
	sent := mailtest.New(c)
	openBooking(t, c, nil)
	bookCheckup(c, "2026-12-10T14:00:00Z", "dana@lakeshore.example")

	if n, err := booking.Remind(c.Context()); err != nil || n != 0 {
		t.Fatalf("Remind = %d, %v; too early", n, err)
	}
	c.Travel(50 * time.Hour) // Wednesday 3:20 PM UTC, under a day before
	if n, err := booking.Remind(c.Context()); err != nil || n != 1 {
		t.Fatalf("Remind = %d, %v", n, err)
	}
	if n, err := booking.Remind(c.Context()); err != nil || n != 0 {
		t.Fatalf("Remind again = %d, %v", n, err)
	}
	sent.AssertQueuedTimes[booking.ConfirmationMail](2)
	sent.AssertQueued(func(m booking.ConfirmationMail, _ lmail.QueuedEmail) bool { return m.Reminder })
}

func TestTheCalendarFeedNeedsItsSecret(t *testing.T) {
	c := tests.New(t)
	openBooking(t, c, nil)
	bookCheckup(c, firstSlot, "dana@lakeshore.example")
	res := tests.Page(c.ActingAs(tests.Owner(c)).Get("/settings/booking"), "Booking/Settings")
	feed := res.Prop[string]("feed_url")
	path := feed[strings.Index(feed, "/book/feed/"):]

	c.Get("/book/feed/wrong.ics").AssertNotFound()
	body := c.Get(path).AssertOK().Body
	if !strings.Contains(body, "BEGIN:VCALENDAR") || !strings.Contains(body, "Tech Checkup") || !strings.Contains(body, "DTSTART:20261208T140000Z") {
		t.Fatalf("feed = %s", body)
	}
}

func TestOwnersAddServices(t *testing.T) {
	c := tests.New(t)
	openBooking(t, c, nil)
	owner := tests.Owner(c)

	c.ActingAs(owner).PostJSON("/settings/booking/services", map[string]any{
		"name": "Website review", "minutes": 60, "active": true,
	}).AssertRedirect("/settings/booking")
	c.AssertDatabaseHas("booking_services", db.Values{"slug": "website-review", "minutes": 60})

	res := tests.Page(c.Get("/book"), "Booking/Public/Index")
	if len(res.Prop[[]booking.Service]("services")) != 2 {
		t.Fatal("both services should be listed")
	}
	if out := runTool(t, c, owner, "booking_list_open_times", map[string]any{}); !strings.Contains(out, firstSlot) {
		t.Fatalf("open times = %s", out)
	}
}

func TestOneAddressCanTryToBookFiveTimesAnHour(t *testing.T) {
	c := tests.New(t)
	openBooking(t, c, nil)

	for range 5 {
		bookCheckup(c, firstSlot, "dana@lakeshore.example")
	}
	open := map[string]any{"name": "Dana", "email": "dana@lakeshore.example", "start": "2026-12-08T18:00:00Z"}
	res := c.PostJSON("/book/tech-checkup", open).AssertInvalid("start")
	if !strings.Contains(res.Body, "Too many bookings") {
		t.Errorf("the sixth try in an hour got %s", res.Body)
	}
	c.AssertDatabaseCount("appointments", 1)
}
