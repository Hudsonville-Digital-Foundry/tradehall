package booking

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"tradehall/core/branding"
	"tradehall/core/markdown"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

func managePath(appointment Appointment) string {
	return "/book/manage/" + appointment.Token
}

func notFound() *web.Response {
	return web.Fail(&web.Error{Status: http.StatusNotFound, Message: "Not found."})
}

// bookingOpen loads the options, answering 404 while the owner hasn't turned booking on.
func bookingOpen(r *web.Request) (Options, *web.Response) {
	options, err := CurrentOptions(r)
	if err != nil {
		return options, web.Fail(err)
	}
	if !options.Enabled {
		return options, notFound()
	}

	return options, nil
}

// publicIndex handles GET /book: the services to pick from, or the only one.
func publicIndex(r *web.Request) *web.Response {
	if _, stop := bookingOpen(r); stop != nil {
		return stop
	}
	services, err := model.Query[Service]().WhereEq("active", true).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	if len(services) == 1 {
		return web.Redirect("/book/" + services[0].Slug)
	}
	for i, service := range services {
		services[i].DescriptionHTML = markdown.NoteOf(service.Description)
	}

	brand, err := branding.Current(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := branding.PageHead(r, "Book a time", "Book a time with "+brand.Name+"."); err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Booking/Public/Index", inertia.Props{"services": services})
}

func activeService(r *web.Request) (Service, *web.Response) {
	service, err := model.Query[Service]().WhereEq("slug", r.PathValue("service")).WhereEq("active", true).First(r)
	if db.IsNotFound(err) {
		return service, notFound()
	}
	if err != nil {
		return service, web.Fail(err)
	}
	service.DescriptionHTML = markdown.NoteOf(service.Description)

	return service, nil
}

// publicShow handles GET /book/{service}: the open times and the form.
func publicShow(r *web.Request) *web.Response {
	options, stop := bookingOpen(r)
	if stop != nil {
		return stop
	}
	service, stop := activeService(r)
	if stop != nil {
		return stop
	}
	days, err := Slots(r, options, service, 0)
	if err != nil {
		return web.Fail(err)
	}

	if err := branding.PageHead(r, "Book a "+service.Name, markdown.Plain(service.Description)); err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Booking/Public/Book", inertia.Props{
		"service": service, "days": days, "timezone": options.Timezone, "appointment": nil,
	})
}

type BookForm struct {
	Name    string    `json:"name"`
	Company *string   `json:"company"`
	Email   string    `json:"email"`
	Phone   *string   `json:"phone"`
	Notes   *string   `json:"notes"`
	Start   time.Time `json:"start"`
	// Website is a field people never see. Bots fill it in.
	Website string `json:"website"`
}

func (f *BookForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(255)),
		rule.Field(&f.Company, rule.Max(255)),
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(255)),
		rule.Field(&f.Phone, rule.Max(50)),
		rule.Field(&f.Notes, rule.Max(5_000)),
		rule.Field(&f.Start, rule.Required),
	)
}

// publicStore handles POST /book/{service}.
func publicStore(r *web.Request) *web.Response {
	if _, stop := bookingOpen(r); stop != nil {
		return stop
	}
	service, stop := activeService(r)
	if stop != nil {
		return stop
	}
	input, err := r.Validate[BookForm]()
	if err != nil {
		return web.Fail(err)
	}
	if _, err := rate.Attempt(r, "booking:"+r.IP(), rate.PerHour(5)); err != nil {
		if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			return web.Fail(tooMany.On("start", "Too many bookings from here. Please try again later."))
		}
		return web.Fail(err)
	}
	if strings.TrimSpace(input.Website) != "" {
		return web.Back().WithError("start", "That time can't be booked.")
	}

	appointment, err := Book(r, service, Request{
		Name: strings.TrimSpace(input.Name), Company: input.Company, Email: input.Email, Phone: input.Phone, Notes: input.Notes, Start: input.Start,
	})
	if errors.Is(err, ErrSlotTaken) {
		return web.Back().WithError("start", "That time was just taken. Please pick another.")
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.Redirect(managePath(appointment) + "?booked=1")
}

func byToken(r *web.Request) (Appointment, *web.Response) {
	appointment, err := model.Query[Appointment]().With("service").WhereEq("token", r.PathValue("token")).First(r)
	if db.IsNotFound(err) {
		return appointment, notFound()
	}
	if err != nil {
		return appointment, web.Fail(err)
	}

	return appointment, nil
}

// manageShow handles GET /book/manage/{token}: the booking, with times to move it to.
func manageShow(r *web.Request) *web.Response {
	appointment, stop := byToken(r)
	if stop != nil {
		return stop
	}
	options, err := CurrentOptions(r)
	if err != nil {
		return web.Fail(err)
	}
	days := []Day{}
	open := appointment.IsOpen(date.Now(r))
	if open && options.Enabled {
		if days, err = Slots(r, options, *appointment.Service, appointment.ID); err != nil {
			return web.Fail(err)
		}
	}

	if err := branding.PageHead(r, appointment.Service.Name, ""); err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Booking/Public/Manage", inertia.Props{
		"appointment": appointment, "service": appointment.Service, "days": days, "timezone": options.Timezone,
		"open": open, "token": appointment.Token, "booked": r.URL.Query().Get("booked") == "1",
	})
}

type MoveForm struct {
	Start time.Time `json:"start"`
}

func (f *MoveForm) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Start, rule.Required))
}

// manageUpdate handles PUT /book/manage/{token}: a new time.
func manageUpdate(r *web.Request) *web.Response {
	appointment, stop := byToken(r)
	if stop != nil {
		return stop
	}
	input, err := r.Validate[MoveForm]()
	if err != nil {
		return web.Fail(err)
	}
	switch err := Move(r, &appointment, input.Start); {
	case errors.Is(err, ErrSlotTaken):
		return web.Back().WithError("start", "That time was just taken. Please pick another.")
	case errors.Is(err, ErrClosed):
		return web.Back().WithError("start", "This booking can't be changed any more.")
	case err != nil:
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Your booking has moved.")

	return web.Redirect(managePath(appointment))
}

// manageDestroy handles DELETE /book/manage/{token}.
func manageDestroy(r *web.Request) *web.Response {
	appointment, stop := byToken(r)
	if stop != nil {
		return stop
	}
	if err := Cancel(r, &appointment, false); errors.Is(err, ErrClosed) {
		return web.Back().WithError("start", "This booking was already cancelled or has passed.")
	} else if err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Your booking is cancelled.")

	return web.Redirect(managePath(appointment))
}

// feed handles GET /book/feed/{token}.ics: every booking from the last month on, for a calendar
// app to subscribe to.
func feed(r *web.Request) *web.Response {
	options, err := CurrentOptions(r)
	if err != nil {
		return web.Fail(err)
	}
	token := strings.TrimSuffix(r.PathValue("token"), ".ics")
	if options.FeedToken == "" || token != options.FeedToken {
		return notFound()
	}
	since := date.Now(r).AddDate(0, -1, 0)
	appointments, err := model.Query[Appointment]().With("service").Where("starts_at", ">=", since).OrderBy("starts_at").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	events := []calendarEvent{}
	for _, a := range appointments {
		description := a.Email
		if a.Phone != nil {
			description += "\n" + *a.Phone
		}
		if a.Notes != nil {
			description += "\n\n" + *a.Notes
		}
		summary := fmt.Sprintf("%s: %s", a.Service.Name, a.Name)
		if a.Company != nil && *a.Company != "" {
			summary += " (" + *a.Company + ")"
		}
		events = append(events, calendarEvent{
			UID: appointmentUID(a), Stamp: a.UpdatedAt, Start: a.StartsAt, End: a.EndsAt,
			Summary: summary, Description: description, Cancelled: a.Status == Cancelled,
		})
	}

	return web.Text(calendar("Tradehall", "", events...)).WithHeader("Content-Type", "text/calendar; charset=utf-8")
}
