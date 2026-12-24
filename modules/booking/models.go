package booking

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/model"
	"go.laravel.com/schema"

	"tradehall/core/settings"
	"tradehall/modules/leads"
)

// Service is something people can book, such as a Tech Checkup.
type Service struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Slug        string  `json:"slug"`
	Description *string `json:"description"`
	// DescriptionHTML is Description rendered from Markdown for the booking pages. It isn't stored.
	DescriptionHTML template.HTML `json:"description_html,omitzero" db:"-"`
	Minutes         int           `json:"minutes"`
	Active          bool          `json:"active" db:",default"`
	CreatedAt       time.Time     `json:"created_at"`
	UpdatedAt       time.Time     `json:"updated_at"`
}

func (Service) TableName() string {
	return "booking_services"
}

type Status string

const (
	Booked    Status = "booked"
	Cancelled Status = "cancelled"
)

// Appointment is a booked time. Token lets the person who booked it see, move, or cancel it
// without an account.
type Appointment struct {
	ID          int64      `json:"id"`
	ServiceID   int64      `json:"service_id"`
	LeadID      *int64     `json:"lead_id"`
	Name        string     `json:"name"`
	Company     *string    `json:"company"`
	Email       string     `json:"email"`
	Phone       *string    `json:"phone"`
	Notes       *string    `json:"notes"`
	StartsAt    time.Time  `json:"starts_at"`
	EndsAt      time.Time  `json:"ends_at"`
	Status      Status     `json:"status" db:",default"`
	Token       string     `json:"-"`
	RemindedAt  *time.Time `json:"reminded_at"`
	CancelledAt *time.Time `json:"cancelled_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`

	Service *Service `json:"service,omitzero" model:"belongs_to"`
}

type AppointmentBooked struct {
	Appointment Appointment
	Service     Service
	// Moved is the earlier time when the booking replaced one, or nil for a new booking.
	Moved *time.Time
}

type AppointmentCancelled struct {
	Appointment Appointment
	Service     Service
	// ByStaff is true when staff cancelled it rather than the person who booked.
	ByStaff bool
}

var (
	ErrSlotTaken   = errors.New("that time is no longer free")
	ErrNotBookable = errors.New("that time can't be booked")
	ErrClosed      = errors.New("this appointment was cancelled or has passed")
)

func createBookingTables(ctx context.Context) error {
	err := schema.Create(ctx, "booking_services", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.String("slug").Unique()
		table.Text("description").Nullable()
		table.Integer("minutes")
		table.Boolean("active").Default(true)
		table.Timestamps()
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "appointments", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("service_id").References("booking_services").CascadeOnDelete()
		table.ForeignID("lead_id").Nullable().Constrained().NullOnDelete()
		table.String("name")
		table.String("company").Nullable()
		table.String("email")
		table.String("phone").Nullable()
		table.Text("notes").Nullable()
		table.Timestamp("starts_at")
		table.Timestamp("ends_at")
		table.String("status").Default("booked")
		table.String("token").Unique()
		table.Timestamp("reminded_at").Nullable()
		table.Timestamp("cancelled_at").Nullable()
		table.Timestamps()

		table.Index("status", "starts_at")
	})
}

// seedTechCheckup adds the service HDF books first, so a new install has something to offer.
func seedTechCheckup(ctx context.Context) error {
	description := "We visit, look over your network, computers, backups, and accounts, and walk you through what we find. Most take one to two hours."

	return model.Create(ctx, &Service{Name: "Tech Checkup", Slug: "tech-checkup", Description: &description, Minutes: 120, Active: true})
}

// Options are the owner's booking rules from Settings > Booking.
type Options struct {
	Enabled bool `json:"enabled"`
	// Timezone is where the business works, such as America/Detroit. Hours are in it.
	Timezone string `json:"timezone"`
	// Hours holds each weekday's open hours, Sunday first, as "09:00"-"17:00"; an empty Start
	// means closed.
	Hours         [7]Window `json:"hours"`
	BufferMinutes int       `json:"buffer_minutes"`
	NoticeHours   int       `json:"notice_hours"`
	WindowDays    int       `json:"window_days"`
	// NotifyEmail gets a copy of every booking and cancellation, when set.
	NotifyEmail string `json:"notify_email"`
	// FeedToken is the secret in the calendar feed's address.
	FeedToken string `json:"feed_token"`
	// BlockedDates are whole days nobody can book, such as holidays, in the business's time zone.
	BlockedDates []BlockedDate `json:"blocked_dates"`
}

// BlockedDate is a day off, as 2026-12-25, with an optional note such as "Christmas".
type BlockedDate struct {
	Date  string `json:"date"`
	Label string `json:"label"`
}

func (o Options) blocked(day date.Date) bool {
	return slices.ContainsFunc(o.BlockedDates, func(b BlockedDate) bool { return b.Date == day.String() })
}

type Window struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

const optionsKey = "booking.options"

func defaultOptions() Options {
	weekday := Window{Start: "09:00", End: "17:00"}

	return Options{
		Timezone:      "America/New_York",
		Hours:         [7]Window{{}, weekday, weekday, weekday, weekday, weekday, {}},
		BufferMinutes: 30,
		NoticeHours:   24,
		WindowDays:    30,
	}
}

func CurrentOptions(ctx context.Context) (Options, error) {
	stored, ok, err := settings.Get[Options](ctx, optionsKey)
	if err != nil || !ok {
		return defaultOptions(), err
	}

	return stored, nil
}

func SaveOptions(ctx context.Context, options Options) error {
	return settings.Put(ctx, optionsKey, options)
}

func (o Options) Location() *time.Location {
	if loc, err := time.LoadLocation(o.Timezone); err == nil {
		return loc
	}

	return time.UTC
}

// feedToken returns the calendar feed's token, making one the first time.
func feedToken(ctx context.Context) (string, error) {
	options, err := CurrentOptions(ctx)
	if err != nil {
		return "", err
	}
	if options.FeedToken != "" {
		return options.FeedToken, nil
	}
	options.FeedToken = randomToken()

	return options.FeedToken, SaveOptions(ctx, options)
}

func randomToken() string {
	b := make([]byte, 20)
	_, _ = rand.Read(b)

	return hex.EncodeToString(b)
}

// Day is one date's open start times.
type Day struct {
	Date  date.Date   `json:"date"`
	Slots []time.Time `json:"slots"`
}

const slotStep = 30 * time.Minute

// Slots lists the times service can start over the booking window, skipping blocked dates, times
// inside the notice period, and times that would overlap a booking or a busy time on a connected
// calendar (with the buffer either side). except is an appointment to ignore, such as the one
// being moved.
func Slots(ctx context.Context, options Options, service Service, except int64) ([]Day, error) {
	loc := options.Location()
	now := date.Now(ctx)
	earliest := now.Add(time.Duration(options.NoticeHours) * time.Hour)
	length := time.Duration(service.Minutes) * time.Minute
	buffer := time.Duration(options.BufferMinutes) * time.Minute

	taken, err := model.Query[Appointment]().WhereEq("status", Booked).Where("ends_at", ">", now.Add(-buffer)).Get(ctx)
	if err != nil {
		return nil, err
	}
	today := date.TodayIn(ctx, loc)
	busy, err := model.Query[BusyTime]().Where("ends_at", ">", now.Add(-buffer)).
		Where("starts_at", "<", today.AddDays(options.WindowDays+2).In(loc)).Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, b := range busy {
		taken = append(taken, Appointment{StartsAt: b.StartsAt, EndsAt: b.EndsAt})
	}

	days := []Day{}
	for offset := 0; offset <= options.WindowDays; offset++ {
		day := today.AddDays(offset)
		if options.blocked(day) {
			continue
		}
		window := options.Hours[day.Weekday()]
		open, close, ok := window.on(day, loc)
		if !ok {
			continue
		}
		slots := []time.Time{}
		for start := open; !start.Add(length).After(close); start = start.Add(slotStep) {
			if start.Before(earliest) || overlaps(taken, start.Add(-buffer), start.Add(length+buffer), except) {
				continue
			}
			slots = append(slots, start.UTC())
		}
		if len(slots) > 0 {
			days = append(days, Day{Date: day, Slots: slots})
		}
	}

	return days, nil
}

func (w Window) on(day date.Date, loc *time.Location) (time.Time, time.Time, bool) {
	if w.Start == "" || w.End == "" {
		return time.Time{}, time.Time{}, false
	}
	open, err1 := time.ParseInLocation("2006-01-02 15:04", day.String()+" "+w.Start, loc)
	closeAt, err2 := time.ParseInLocation("2006-01-02 15:04", day.String()+" "+w.End, loc)
	if err1 != nil || err2 != nil || !closeAt.After(open) {
		return time.Time{}, time.Time{}, false
	}

	return open, closeAt, true
}

func overlaps(taken []Appointment, from, to time.Time, except int64) bool {
	for _, appointment := range taken {
		if (except == 0 || appointment.ID != except) && appointment.StartsAt.Before(to) && appointment.EndsAt.After(from) {
			return true
		}
	}

	return false
}

func isOffered(days []Day, start time.Time) bool {
	for _, day := range days {
		for _, slot := range day.Slots {
			if slot.Equal(start) {
				return true
			}
		}
	}

	return false
}

// Request is what someone fills in to book.
type Request struct {
	Name    string
	Company *string
	Email   string
	Phone   *string
	Notes   *string
	Start   time.Time
}

// Book reserves a time and files the booking under a lead: the open lead with the same email,
// or a new one from the website.
func Book(ctx context.Context, service Service, request Request) (Appointment, error) {
	options, err := CurrentOptions(ctx)
	if err != nil {
		return Appointment{}, err
	}

	var appointment Appointment
	err = db.Transaction(ctx, func(ctx context.Context) error {
		days, err := Slots(ctx, options, service, 0)
		if err != nil {
			return err
		}
		if !isOffered(days, request.Start) {
			return ErrSlotTaken
		}
		lead, err := leadFor(ctx, request)
		if err != nil {
			return err
		}

		appointment = Appointment{
			ServiceID: service.ID, LeadID: &lead.ID, Name: request.Name, Company: request.Company,
			Email: strings.ToLower(request.Email), Phone: request.Phone, Notes: request.Notes,
			StartsAt: request.Start.UTC(), EndsAt: request.Start.UTC().Add(time.Duration(service.Minutes) * time.Minute),
			Status: Booked, Token: randomToken(),
		}
		if err := model.Create(ctx, &appointment); err != nil {
			return err
		}
		if err := noteOnLead(ctx, lead, fmt.Sprintf("Booked a %s for %s.", service.Name, when(appointment.StartsAt, options.Location()))); err != nil {
			return err
		}

		return event.Dispatch(ctx, AppointmentBooked{Appointment: appointment, Service: service})
	})

	return appointment, err
}

// Move puts an appointment at another free time.
func Move(ctx context.Context, appointment *Appointment, start time.Time) error {
	if !appointment.IsOpen(date.Now(ctx)) {
		return ErrClosed
	}
	options, err := CurrentOptions(ctx)
	if err != nil {
		return err
	}
	service, err := model.Find[Service](ctx, appointment.ServiceID)
	if err != nil {
		return err
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		days, err := Slots(ctx, options, service, appointment.ID)
		if err != nil {
			return err
		}
		if !isOffered(days, start) {
			return ErrSlotTaken
		}
		was := appointment.StartsAt
		if err := model.Update(ctx, appointment, db.Values{
			"starts_at": start.UTC(), "ends_at": start.UTC().Add(time.Duration(service.Minutes) * time.Minute), "reminded_at": nil,
		}); err != nil {
			return err
		}
		if lead, err := leadOf(ctx, *appointment); err != nil {
			return err
		} else if lead != nil {
			if err := noteOnLead(ctx, *lead, fmt.Sprintf("Moved the %s to %s.", service.Name, when(appointment.StartsAt, options.Location()))); err != nil {
				return err
			}
		}

		return event.Dispatch(ctx, AppointmentBooked{Appointment: *appointment, Service: service, Moved: &was})
	})
}

// Cancel frees an appointment's time.
func Cancel(ctx context.Context, appointment *Appointment, byStaff bool) error {
	if !appointment.IsOpen(date.Now(ctx)) {
		return ErrClosed
	}
	service, err := model.Find[Service](ctx, appointment.ServiceID)
	if err != nil {
		return err
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := model.Update(ctx, appointment, db.Values{"status": Cancelled, "cancelled_at": date.Now(ctx)}); err != nil {
			return err
		}
		if lead, err := leadOf(ctx, *appointment); err != nil {
			return err
		} else if lead != nil {
			if err := noteOnLead(ctx, *lead, "Cancelled the "+service.Name+"."); err != nil {
				return err
			}
		}

		return event.Dispatch(ctx, AppointmentCancelled{Appointment: *appointment, Service: service, ByStaff: byStaff})
	})
}

func (a Appointment) IsOpen(now time.Time) bool {
	return a.Status == Booked && a.StartsAt.After(now)
}

func leadFor(ctx context.Context, request Request) (leads.Lead, error) {
	email := strings.ToLower(request.Email)
	open, err := leads.OpenByEmail(ctx, email)
	if err != nil {
		return leads.Lead{}, err
	}
	if open != nil {
		if open.Stage == leads.NewLead {
			err = leads.Move(ctx, open, leads.CheckupBooked, "", nil)
		}

		return *open, err
	}

	company := request.Name
	if request.Company != nil && strings.TrimSpace(*request.Company) != "" {
		company = strings.TrimSpace(*request.Company)
	}
	lead, err := leads.Create(ctx, leads.Details{
		Company: company, ContactName: &request.Name, Email: &email, Phone: request.Phone, Source: leads.Website, Notes: request.Notes,
	}, nil)
	if err != nil {
		return lead, err
	}

	return lead, leads.Move(ctx, &lead, leads.CheckupBooked, "", nil)
}

func leadOf(ctx context.Context, appointment Appointment) (*leads.Lead, error) {
	if appointment.LeadID == nil {
		return nil, nil
	}
	lead, err := model.Find[leads.Lead](ctx, *appointment.LeadID)
	if db.IsNotFound(err) {
		return nil, nil
	}

	return &lead, err
}

func noteOnLead(ctx context.Context, lead leads.Lead, body string) error {
	_, err := leads.AddNote(ctx, &lead, body, nil)

	return err
}

// when writes a time for people, in the business's time zone.
func when(t time.Time, loc *time.Location) string {
	return t.In(loc).Format("Monday, January 2 at 3:04 PM MST")
}
