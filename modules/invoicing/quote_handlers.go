package invoicing

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/mail"
	"go.laravel.com/model"
	"go.laravel.com/urls"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"tradehall/core/access"
	"tradehall/core/activity"
	"tradehall/core/fields"
	"tradehall/core/lists"
	"tradehall/core/mailers"
	"tradehall/core/markdown"
	"tradehall/core/models"
)

type NewQuote struct {
	ClientID  int64     `json:"client_id"`
	IssuedOn  date.Date `json:"issued_on"`
	ExpiresOn date.Date `json:"expires_on"`
	DueDays   int       `json:"due_days"`
	Notes     *string   `json:"notes"`
	Lines     []NewLine `json:"lines"`
}

func (f *NewQuote) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ClientID, rule.Required, model.Exists[models.Client]()),
		rule.Field(&f.IssuedOn, rule.Required),
		rule.Field(&f.ExpiresOn, rule.Required, rule.AfterOrEqual(&f.IssuedOn)),
		rule.Field(&f.DueDays, rule.Required, rule.Min(1), rule.Max(365)),
		rule.Field(&f.Lines, rule.Required, rule.Max(100)),
	)
}

func quotePath(quote Quote) string {
	return fmt.Sprintf("/quotes/%d", quote.ID)
}

func portalQuotePath(quote Quote) string {
	return fmt.Sprintf("/portal/quotes/%d", quote.ID)
}

func quoteIndex(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, viewInvoices); err != nil {
		return web.Fail(err)
	}

	visible, err := visibleQuotes(r, user, viewInvoices)
	if err != nil {
		return web.Fail(err)
	}
	clients, err := access.ScopeClients(r, user, viewInvoices)
	if err != nil {
		return web.Fail(err)
	}
	client, err := lists.ClientFilter[Quote](r, clients, "quotes.client_id")
	if err != nil {
		return web.Fail(err)
	}
	today := date.Today(r)
	status := lists.Filter[Quote]{
		Key: "status", Label: "Status", Tabs: true,
		Options: []lists.Option{
			{Value: "", Label: "All"}, {Value: "waiting", Label: "Waiting"}, {Value: "accepted", Label: "Accepted"},
			{Value: "declined", Label: "Declined"}, {Value: "expired", Label: "Expired"}, {Value: "withdrawn", Label: "Withdrawn"},
		},
		Apply: func(q *model.Builder[Quote], value string) *model.Builder[Quote] {
			switch value {
			case "waiting":
				return q.WhereEq("quotes.status", Sent).WhereGe("quotes.expires_on", today)
			case "expired":
				return q.WhereEq("quotes.status", Sent).WhereLt("quotes.expires_on", today)
			}

			return q.WhereEq("quotes.status", value)
		},
	}
	custom := fields.ListFrom(r.URL.Query())
	query, err := fields.Apply(r, model.Query[Quote]().Scope(visible).With("client"), "quote", custom)
	if err != nil {
		return web.Fail(err)
	}
	quotes, list, err := lists.Get(r, query, lists.Spec[Quote]{
		SearchPlaceholder: "Find a quote or client",
		Search: func(q *model.Builder[Quote], pattern string) *model.Builder[Quote] {
			return lists.OrClientNamed(q.WhereLike("quotes.number", pattern, false), "quotes.client_id", pattern)
		},
		Sorts: map[string]string{
			"number": "quotes.id", "client": lists.ClientName("quotes.client_id"),
			"issued": "quotes.issued_on", "expires": "quotes.expires_on", "total": "quotes.total",
		},
		Sort: "number", Direction: "desc", Tiebreak: "quotes.id",
		Filters: []lists.Filter[Quote]{status, client},
	})
	if err != nil {
		return web.Fail(err)
	}
	customFields, err := fields.ListPageFor(r, "quote", custom, fields.IDs(quotes, func(q Quote) int64 { return q.ID }))
	if err != nil {
		return web.Fail(err)
	}
	canCreate, err := user.Can(r, manageInvoices)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Invoicing/Quotes/Index", inertia.Props{
		"quotes":        quotes,
		"list":          list,
		"custom_fields": customFields,
		"can_create":    canCreate,
		"today":         today,
	})
}

func quoteCreate(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), manageInvoices); err != nil {
		return web.Fail(err)
	}

	query, err := r.Query[CreateQuery]()
	if err != nil {
		return web.Fail(err)
	}
	clients, err := clientChoices(r, models.CurrentUser(r), manageInvoices)
	if err != nil {
		return web.Fail(err)
	}
	today := date.Today(r)

	return inertia.Render("Invoicing/Quotes/Create", inertia.Props{
		"clients":    clients,
		"client_id":  query.Client,
		"issued_on":  today,
		"expires_on": today.AddDays(30),
		"due_days":   30,
	})
}

func quoteStore(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), manageInvoices); err != nil {
		return web.Fail(err)
	}

	input, err := r.Validate[NewQuote]()
	if err != nil {
		return web.Fail(err)
	}
	if err := staffClient(r, manageInvoices, input.ClientID); err != nil {
		return web.Invalid("client_id", "Pick a client you look after.")
	}

	draft := QuoteDraft{ClientID: input.ClientID, IssuedOn: input.IssuedOn, ExpiresOn: input.ExpiresOn, DueDays: input.DueDays, Notes: input.Notes}
	for _, line := range input.Lines {
		draft.Lines = append(draft.Lines, Line{Description: line.Description, Quantity: line.Quantity, UnitPrice: line.UnitPrice})
	}

	quote, err := SendQuote(r, draft)
	if err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", quote.Number+" sent.")

	return web.Redirect(quotePath(quote))
}

func quoteShow(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, viewInvoices); err != nil {
		return web.Fail(err)
	}

	quote, err := staffQuote(r, viewInvoices)
	if err != nil {
		return web.Fail(err)
	}
	client, err := model.Find[models.Client](r, quote.ClientID)
	if err != nil {
		return web.Fail(err)
	}
	lines, err := quoteLines(r, quote)
	if err != nil {
		return web.Fail(err)
	}
	canManage, err := user.Can(r, manageInvoices)
	if err != nil {
		return web.Fail(err)
	}
	customFields, err := fields.PanelFor(r, user, "quote", quote.ID)
	if err != nil {
		return web.Fail(err)
	}

	emails, err := mailers.ActivityFor(r, TrackedQuote, quote.ID)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Invoicing/Quotes/Show", inertia.Props{
		"emails":        emails,
		"quote":         quote,
		"notes_html":    markdown.NoteOf(quote.Notes),
		"client":        client,
		"lines":         lines,
		"can_manage":    canManage,
		"today":         date.Today(r),
		"custom_fields": customFields,
	})
}

// quoteWithdraw takes back a quote the client hasn't answered, such as one sent with a mistake.
func quoteWithdraw(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), manageInvoices); err != nil {
		return web.Fail(err)
	}

	quote, err := staffQuote(r, manageInvoices)
	if err != nil {
		return web.Fail(err)
	}
	if err := WithdrawQuote(r, &quote); errors.Is(err, ErrQuoteClosed) {
		return web.Fail(&web.Error{Status: http.StatusConflict, Message: "Only a quote waiting on the client can be withdrawn."})
	} else if err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", quote.Number+" withdrawn.")

	return web.Redirect(quotePath(quote))
}

// quotePrintable is the quote's standalone page for printing or saving as PDF, for staff and the
// quote's own client.
func quotePrintable(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	quote, err := model.FromRoute[Quote](r, "quote")
	if err != nil {
		return web.Fail(err)
	}

	if user.IsStaff() {
		if err := access.AuthorizeRecord(r, user, viewInvoices, quoteRecord(quote)); err != nil {
			return web.Fail(err)
		}
	} else if err := access.AuthorizeRecord(r, user, portalQuotes, quoteRecord(quote)); err != nil {
		return web.Fail(err)
	}

	client, err := model.Find[models.Client](r, quote.ClientID)
	if err != nil {
		return web.Fail(err)
	}
	lines, err := quoteLines(r, quote)
	if err != nil {
		return web.Fail(err)
	}

	contact, err := models.ContactToAddress(r, client.ID, false)
	if err != nil {
		return web.Fail(err)
	}
	address, err := models.BillingAddress(r, client.ID)
	if err != nil {
		return web.Fail(err)
	}

	page := printPage{
		Address:  address.Lines(),
		Contact:  contact,
		Business: config.From(r).App.Name,
		Kind:     "Quote",
		Number:   quote.Number,
		Dates:    []printDate{{"Issued", quote.IssuedOn}, {"Valid until", quote.ExpiresOn}},
		Client:   client,
		Total:    quote.Total.Round(2),
		Notes:    markdown.NoteOf(quote.Notes),
	}
	if quote.Status == Accepted {
		page.Badge = "Accepted"
	}
	for _, line := range lines {
		page.Lines = append(page.Lines, printLine{line.Description, line.Quantity, line.UnitPrice.Round(2), line.Amount.Round(2)})
	}

	return web.View("invoicing::print", page)
}

// portalQuote loads the route's quote when it belongs to the signed-in contact's client.
func portalQuote(r *web.Request) (Quote, *web.Response) {
	quote, err := model.FromRoute[Quote](r, "quote")
	if err != nil {
		return quote, web.Fail(err)
	}
	user := models.CurrentUser(r)
	if user.IsStaff() || quote.Status == Withdrawn {
		return quote, web.Abort(http.StatusNotFound)
	}
	if err := access.AuthorizeRecord(r, user, portalQuotes, quoteRecord(quote)); err != nil {
		return quote, web.Fail(err)
	}

	return quote, nil
}

func portalQuoteIndex(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if _, ok, err := access.PortalClient(r, user, portalQuotes); err != nil {
		return web.Fail(err)
	} else if !ok {
		return web.Abort(http.StatusNotFound)
	}

	visible, err := access.Scope[Quote](r, user, portalQuotes, quoteResource)
	if err != nil {
		return web.Fail(err)
	}
	quotes, err := model.Query[Quote]().
		Scope(visible).
		Where("status", "!=", Withdrawn).
		OrderByDesc("id").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Invoicing/Quotes/Portal/Index", inertia.Props{"quotes": quotes, "today": date.Today(r)})
}

func portalQuoteShow(r *web.Request) *web.Response {
	quote, failed := portalQuote(r)
	if failed != nil {
		return failed
	}
	lines, err := quoteLines(r, quote)
	if err != nil {
		return web.Fail(err)
	}
	customFields, err := fields.PortalPanelFor(r, "quote", quote.ID)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Invoicing/Quotes/Portal/Show", inertia.Props{
		"quote":         quote,
		"notes_html":    markdown.NoteOf(quote.Notes),
		"lines":         lines,
		"can_answer":    quote.AnswerURL == nil && quote.CanBeAnswered(date.Today(r)),
		"today":         date.Today(r),
		"custom_fields": customFields,
	})
}

func portalQuoteAccept(r *web.Request) *web.Response {
	quote, failed := portalQuote(r)
	if failed != nil {
		return failed
	}
	if quote.AnswerURL != nil {
		return web.Redirect(*quote.AnswerURL)
	}

	invoice, err := AcceptQuote(r, &quote, models.CurrentUser(r))
	if failed := answerFailed(r, quote, err); failed != nil {
		return failed
	}

	inertia.Flash(r, "toast", fmt.Sprintf("Thank you. %s is accepted, and invoice %s is on its way.", quote.Number, invoice.Number))

	return web.Redirect(fmt.Sprintf("/portal/invoices/%d", invoice.ID))
}

func portalQuoteDecline(r *web.Request) *web.Response {
	quote, failed := portalQuote(r)
	if failed != nil {
		return failed
	}
	if quote.AnswerURL != nil {
		return web.Redirect(*quote.AnswerURL)
	}

	err := DeclineQuote(r, &quote, models.CurrentUser(r))
	if failed := answerFailed(r, quote, err); failed != nil {
		return failed
	}

	inertia.Flash(r, "toast", quote.Number+" declined. Thanks for letting us know.")

	return web.Redirect(portalQuotePath(quote))
}

func answerFailed(r *web.Request, quote Quote, err error) *web.Response {
	switch {
	case errors.Is(err, ErrQuoteClosed), errors.Is(err, ErrQuoteExpired):
		inertia.Flash(r, "toast", "This quote can't be answered anymore: "+err.Error()+".")
		return web.Redirect(portalQuotePath(quote))
	case err != nil:
		return web.Fail(err)
	}

	return nil
}

type QuoteMail struct {
	QuoteID   int64
	Business  string
	Number    string
	Total     string
	ExpiresOn string
	URL       string
}

func (m QuoteMail) Build() mail.Message {
	return mailers.Track(mail.Message{
		Subject: fmt.Sprintf("Quote %s from %s", m.Number, m.Business),
		View:    "invoicing::mail.quote",
		Data:    m,
	}, TrackedQuote, m.QuoteID)
}

// emailQuote sends the quote to the client. Payment providers don't send quotes, so this goes out
// whether or not one delivers invoices.
func emailQuote(ctx context.Context, e QuoteSent) error {
	if e.Quote.AnswerURL != nil {
		return nil
	}
	recipients, err := models.Recipients(ctx, e.Quote.ClientID)
	if err != nil || len(recipients) == 0 {
		return err
	}

	return mail.To(recipients...).Queue(ctx, QuoteMail{
		QuoteID:   e.Quote.ID,
		Business:  config.From(ctx).App.Name,
		Number:    e.Quote.Number,
		Total:     e.Quote.Total.Round(2).String(),
		ExpiresOn: e.Quote.ExpiresOn.String(),
		URL:       urls.To(ctx, portalQuotePath(e.Quote)),
	})
}

func recordQuoteSent(ctx context.Context, e QuoteSent) error {
	return recordQuote(ctx, e.Quote, fmt.Sprintf("Quote %s sent for $%s", e.Quote.Number, e.Quote.Total))
}

func recordQuoteAccepted(ctx context.Context, e QuoteAccepted) error {
	return recordQuote(ctx, e.Quote, fmt.Sprintf("Quote %s accepted, invoiced as %s", e.Quote.Number, e.Invoice.Number))
}

func recordQuoteDeclined(ctx context.Context, e QuoteDeclined) error {
	return recordQuote(ctx, e.Quote, fmt.Sprintf("Quote %s declined", e.Quote.Number))
}

func recordQuote(ctx context.Context, quote Quote, description string) error {
	_, err := activity.Record(ctx, activity.Entry{
		ClientID:        quote.ClientID,
		Module:          "invoicing",
		Description:     description,
		URL:             quotePath(quote),
		VisibleToClient: true,
	})

	return err
}
