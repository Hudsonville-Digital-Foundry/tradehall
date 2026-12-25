package invoicing

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/numeric"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"tradehall/core"
	"tradehall/core/access"
	corebilling "tradehall/core/billing"
	"tradehall/core/fields"
	"tradehall/core/lists"
	"tradehall/core/mailers"
	"tradehall/core/markdown"
	"tradehall/core/models"
)

type CreateQuery struct {
	Client *int64 `json:"client"`
	// Unbilled fills the new invoice with the client's unbilled work.
	Unbilled bool `json:"unbilled"`
}

type NewInvoice struct {
	ClientID int64     `json:"client_id"`
	IssuedOn date.Date `json:"issued_on"`
	DueOn    date.Date `json:"due_on"`
	Notes    *string   `json:"notes"`
	Lines    []NewLine `json:"lines"`
}

func (f *NewInvoice) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ClientID, rule.Required, model.Exists[models.Client]()),
		rule.Field(&f.IssuedOn, rule.Required),
		rule.Field(&f.DueOn, rule.Required, rule.AfterOrEqual(&f.IssuedOn)),
		rule.Field(&f.Lines, rule.Required, rule.Max(100)),
	)
}

type NewLine struct {
	Description string          `json:"description"`
	Quantity    numeric.Decimal `json:"quantity"`
	UnitPrice   numeric.Decimal `json:"unit_price"`
	// BillableItemID is the unbilled work the line bills, when it came from there.
	BillableItemID *int64 `json:"billable_item_id"`
}

func (f *NewLine) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Description, rule.Required, rule.Max(255)),
		rule.Field(&f.Quantity, rule.Required, rule.Min(0)),
		rule.Field(&f.UnitPrice, rule.Required, rule.Min(0)),
	)
}

func index(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, viewInvoices); err != nil {
		return web.Fail(err)
	}

	visible, err := visibleInvoices(r, user, viewInvoices)
	if err != nil {
		return web.Fail(err)
	}
	clients, err := access.ScopeClients(r, user, viewInvoices)
	if err != nil {
		return web.Fail(err)
	}
	client, err := lists.ClientFilter[Invoice](r, clients, "invoices.client_id")
	if err != nil {
		return web.Fail(err)
	}
	custom := fields.ListFrom(r.URL.Query())
	query, err := fields.Apply(r, model.Query[Invoice]().Scope(visible).With("client"), "invoice", custom)
	if err != nil {
		return web.Fail(err)
	}
	invoices, list, err := lists.Get(r, query, invoiceList(client, date.Today(r)))
	if err != nil {
		return web.Fail(err)
	}
	customFields, err := fields.ListPageFor(r, "invoice", custom, fields.IDs(invoices, func(i Invoice) int64 { return i.ID }))
	if err != nil {
		return web.Fail(err)
	}
	monthly, err := MonthlyRevenueFor(r, user)
	if err != nil {
		return web.Fail(err)
	}
	canCreate, err := user.Can(r, manageInvoices)
	if err != nil {
		return web.Fail(err)
	}
	open, err := model.Query[Invoice]().Scope(visible).WhereEq("status", Open).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	outstanding := numeric.FromInt(0)
	overdue := 0
	today := date.Today(r)
	for _, invoice := range open {
		outstanding = outstanding.Add(invoice.Balance())
		if invoice.DueOn.Before(today) {
			overdue++
		}
	}

	return inertia.Render("Invoicing/Index", inertia.Props{
		"invoices":        invoices,
		"list":            list,
		"outstanding":     outstanding.Round(2),
		"overdue":         overdue,
		"custom_fields":   customFields,
		"monthly_revenue": monthly,
		"can_create":      canCreate,
	})
}

func invoiceList(client lists.Filter[Invoice], today date.Date) lists.Spec[Invoice] {
	return lists.Spec[Invoice]{
		SearchPlaceholder: "Find an invoice or client",
		Search: func(q *model.Builder[Invoice], pattern string) *model.Builder[Invoice] {
			return lists.OrClientNamed(q.WhereLike("invoices.number", pattern, false), "invoices.client_id", pattern)
		},
		Sorts: map[string]string{
			"number": "invoices.id",
			"client": lists.ClientName("invoices.client_id"),
			"issued": "invoices.issued_on",
			"due":    "invoices.due_on",
			"total":  "invoices.total",
		},
		Sort: "number", Direction: "desc", Tiebreak: "invoices.id",
		Filters: []lists.Filter[Invoice]{
			{
				Key: "status", Label: "Status", Tabs: true,
				Options: []lists.Option{
					{Value: "", Label: "All"}, {Value: "open", Label: "Open"}, {Value: "overdue", Label: "Overdue"},
					{Value: "paid", Label: "Paid"}, {Value: "void", Label: "Void"},
				},
				Apply: func(q *model.Builder[Invoice], value string) *model.Builder[Invoice] {
					if value == "overdue" {
						return q.WhereEq("invoices.status", Open).WhereLt("invoices.due_on", today)
					}

					return q.WhereEq("invoices.status", value)
				},
			},
			client,
		},
	}
}

func create(r *web.Request) *web.Response {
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
	today := date.Of(date.Now(r))

	lines := []NewLine{}
	if query.Client != nil && query.Unbilled {
		if err := staffClient(r, manageInvoices, *query.Client); err != nil {
			return web.Fail(err)
		}
		items, err := corebilling.Unbilled(r, *query.Client)
		if err != nil {
			return web.Fail(err)
		}
		for _, line := range WorkLines(items) {
			lines = append(lines, NewLine{Description: line.Description, Quantity: line.Quantity, UnitPrice: line.UnitPrice, BillableItemID: line.BillableItemID})
		}
	}

	return inertia.Render("Invoicing/Create", inertia.Props{
		"clients":   clients,
		"client_id": query.Client,
		"issued_on": today,
		"due_on":    today.AddDays(30),
		"lines":     lines,
	})
}

func store(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), manageInvoices); err != nil {
		return web.Fail(err)
	}

	input, err := r.Validate[NewInvoice]()
	if err != nil {
		return web.Fail(err)
	}
	if err := staffClient(r, manageInvoices, input.ClientID); err != nil {
		return web.Invalid("client_id", "Pick a client you look after.")
	}

	draft := Draft{ClientID: input.ClientID, IssuedOn: input.IssuedOn, DueOn: input.DueOn, Notes: input.Notes}
	for _, line := range input.Lines {
		draft.Lines = append(draft.Lines, Line{Description: line.Description, Quantity: line.Quantity, UnitPrice: line.UnitPrice, BillableItemID: line.BillableItemID})
	}

	invoice, err := Issue(r, draft)
	if errors.Is(err, ErrWorkTaken) {
		return web.Invalid("lines", "Some of this work was billed already or belongs to another client. Start the invoice again from Unbilled work.")
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.Redirect(invoicePath(invoice))
}

func show(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, viewInvoices); err != nil {
		return web.Fail(err)
	}

	invoice, err := staffInvoice(r, viewInvoices)
	if err != nil {
		return web.Fail(err)
	}
	client, err := model.Find[models.Client](r, invoice.ClientID)
	if err != nil {
		return web.Fail(err)
	}
	lines, err := linesOf(r, invoice)
	if err != nil {
		return web.Fail(err)
	}
	canManage, err := user.Can(r, manageInvoices)
	if err != nil {
		return web.Fail(err)
	}
	customFields, err := fields.PanelFor(r, user, "invoice", invoice.ID)
	if err != nil {
		return web.Fail(err)
	}
	payments, err := staffPayments(r, invoice)
	if err != nil {
		return web.Fail(err)
	}

	emails, err := mailers.ActivityFor(r, TrackedInvoice, invoice.ID)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Invoicing/Show", inertia.Props{
		"emails":        emails,
		"invoice":       invoice,
		"notes_html":    markdown.NoteOf(invoice.Notes),
		"client":        client,
		"lines":         lines,
		"payments":      payments,
		"balance":       invoice.Balance().Round(2),
		"today":         date.Today(r),
		"can_manage":    canManage,
		"custom_fields": customFields,
	})
}

type staffPayment struct {
	Payment
	RecordedBy *string `json:"recorded_by"`
}

func staffPayments(r *web.Request, invoice Invoice) ([]staffPayment, error) {
	payments, err := PaymentsOf(r, invoice)
	if err != nil {
		return nil, err
	}

	ids := []int64{}
	for _, payment := range payments {
		if payment.RecordedByID != nil {
			ids = append(ids, *payment.RecordedByID)
		}
	}
	names := map[int64]string{}
	if len(ids) > 0 {
		users, err := model.Query[models.User]().WhereIn("id", ids).Get(r)
		if err != nil {
			return nil, err
		}
		for _, user := range users {
			names[user.ID] = user.Name
		}
	}

	rows := make([]staffPayment, 0, len(payments))
	for _, payment := range payments {
		row := staffPayment{Payment: payment}
		if payment.RecordedByID != nil {
			if name, ok := names[*payment.RecordedByID]; ok {
				row.RecordedBy = &name
			}
		}
		rows = append(rows, row)
	}

	return rows, nil
}

// portalPayment is a payment as the client sees it, without the staff memo.
type portalPayment struct {
	ID        int64           `json:"id"`
	Amount    numeric.Decimal `json:"amount"`
	Method    Method          `json:"method"`
	Reference *string         `json:"reference"`
	PaidOn    date.Date       `json:"paid_on"`
}

func portalPayments(r *web.Request, invoice Invoice) ([]portalPayment, error) {
	payments, err := PaymentsOf(r, invoice)
	if err != nil {
		return nil, err
	}

	rows := make([]portalPayment, 0, len(payments))
	for _, payment := range payments {
		rows = append(rows, portalPayment{payment.ID, payment.Amount, payment.Method, payment.Reference, payment.PaidOn})
	}

	return rows, nil
}

func linesOf(r *web.Request, invoice Invoice) ([]InvoiceLine, error) {
	return model.Query[InvoiceLine]().WhereEq("invoice_id", invoice.ID).OrderBy("id").Get(r)
}

// printPage is the standalone page for printing an invoice or a quote.
type printPage struct {
	Business string
	Kind     string
	Number   string
	Dates    []printDate
	Badge    string
	Client   models.Client
	// Address is the client's billing address, one line each.
	Address []string
	// Contact is who it's addressed to at the client, or nil.
	Contact *models.ClientContact
	Lines   []printLine
	Total   numeric.Decimal
	// Paid and Balance are set for an invoice paid in part.
	Paid    string
	Balance string
	Notes   template.HTML
}

type printDate struct {
	Label string
	Value date.Date
}

type printLine struct {
	Description string
	Quantity    numeric.Decimal
	UnitPrice   numeric.Decimal
	Amount      numeric.Decimal
}

// printable is a standalone page for printing or saving as PDF, for staff and the invoice's own
// client.
func printable(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	invoice, err := model.FromRoute[Invoice](r, "invoice")
	if err != nil {
		return web.Fail(err)
	}

	if user.IsStaff() {
		if err := access.AuthorizeRecord(r, user, viewInvoices, invoiceRecord(invoice)); err != nil {
			return web.Fail(err)
		}
	} else if err := access.AuthorizeRecord(r, user, PortalInvoices, invoiceRecord(invoice)); err != nil {
		return web.Fail(err)
	}

	client, err := model.Find[models.Client](r, invoice.ClientID)
	if err != nil {
		return web.Fail(err)
	}
	lines, err := linesOf(r, invoice)
	if err != nil {
		return web.Fail(err)
	}

	contact, err := models.ContactToAddress(r, client.ID, true)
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
		Kind:     "Invoice",
		Number:   invoice.Number,
		Dates:    []printDate{{"Issued", invoice.IssuedOn}, {"Due", invoice.DueOn}},
		Client:   client,
		Total:    invoice.Total.Round(2),
		Notes:    markdown.NoteOf(invoice.Notes),
	}
	if invoice.PartlyPaid() {
		page.Paid, page.Balance = invoice.AmountPaid.Round(2).String(), invoice.Balance().Round(2).String()
	}
	switch invoice.Status {
	case Paid:
		page.Badge = "Paid"
	case Void:
		page.Badge = "Void"
	}
	for _, line := range lines {
		page.Lines = append(page.Lines, printLine{line.Description, line.Quantity, line.UnitPrice.Round(2), line.Amount.Round(2)})
	}

	return web.View("invoicing::print", page)
}

type NewPayment struct {
	Amount    *numeric.Decimal `json:"amount"`
	Method    Method           `json:"method"`
	Reference *string          `json:"reference"`
	PaidOn    *date.Date       `json:"paid_on"`
	Memo      *string          `json:"memo"`
}

func (f *NewPayment) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Amount, rule.DecimalBetween(0, 2), rule.Min(0.01)),
		rule.Field(&f.Method, rule.Required, rule.In(Check, Cash, BankTransfer, OtherMethod)),
		rule.Field(&f.Reference, rule.Max(100)),
		rule.Field(&f.Memo, rule.Max(2000)),
	)
}

// draft turns the form into a payment against the invoice. An amount left out pays the balance.
func (f NewPayment) draft(ctx context.Context, invoice Invoice) (PaymentDraft, validation.Errors) {
	today := date.Today(ctx)
	draft := PaymentDraft{
		Amount:    invoice.Balance(),
		Method:    f.Method,
		Reference: trimmed(f.Reference),
		PaidOn:    today,
		Memo:      trimmed(f.Memo),
	}
	if f.Amount != nil {
		draft.Amount = *f.Amount
	}
	if f.PaidOn != nil {
		draft.PaidOn = *f.PaidOn
	}

	var invalid validation.Errors
	if draft.Amount.Cmp(invoice.Balance()) > 0 {
		invalid.Add("amount", "The payment can't be more than the "+money(invoice.Balance())+" still due.")
	}
	if draft.PaidOn.After(today) {
		invalid.Add("paid_on", "The payment date can't be in the future.")
	}

	return draft, invalid
}

func trimmed(s *string) *string {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil
	}
	t := strings.TrimSpace(*s)

	return &t
}

// storePayment records a payment received outside Tradehall, such as a mailed check. It may be
// part of the balance, which leaves the invoice open with the rest still due.
func storePayment(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, manageInvoices); err != nil {
		return web.Fail(err)
	}

	invoice, err := staffInvoice(r, manageInvoices)
	if err != nil {
		return web.Fail(err)
	}
	if !invoice.IsOpen() {
		return web.Fail(&web.Error{Status: http.StatusConflict, Message: "Only an open invoice can take a payment."})
	}
	input, err := r.Validate[NewPayment]()
	if err != nil {
		return web.Fail(err)
	}
	draft, invalid := input.draft(r, invoice)
	if len(invalid) > 0 {
		return web.InvalidErrors(invalid)
	}
	draft.RecordedByID = &user.ID

	if _, err := RecordPayment(r, &invoice, draft); err != nil {
		return web.Fail(err)
	}

	if invoice.IsPaid() {
		inertia.Flash(r, "toast", invoice.Number+" paid in full.")
	} else {
		inertia.Flash(r, "toast", fmt.Sprintf("Payment recorded. %s still due on %s.", money(invoice.Balance()), invoice.Number))
	}

	return web.Redirect(invoicePath(invoice))
}

type VoidInput struct {
	Reason *string `json:"reason"`
}

func (f *VoidInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Reason, rule.Max(255)))
}

// storeVoid voids an open invoice issued by mistake.
func storeVoid(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), manageInvoices); err != nil {
		return web.Fail(err)
	}

	invoice, err := staffInvoice(r, manageInvoices)
	if err != nil {
		return web.Fail(err)
	}
	input, err := r.Validate[VoidInput]()
	if err != nil {
		return web.Fail(err)
	}

	reason := ""
	if input.Reason != nil {
		reason = strings.TrimSpace(*input.Reason)
	}
	if err := VoidInvoice(r, &invoice, reason); errors.Is(err, ErrNotOpen) {
		return web.Fail(&web.Error{Status: http.StatusConflict, Message: "Only an open invoice can be voided."})
	} else if err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", invoice.Number+" voided.")

	return web.Redirect(invoicePath(invoice))
}

// clientIndex is the Invoices tab on a client's page.
func clientIndex(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, viewInvoices); err != nil {
		return web.Fail(err)
	}

	client, err := model.FromRoute[models.Client](r, "client")
	if err != nil {
		return web.Fail(err)
	}
	if err := staffClient(r, viewInvoices, client.ID); err != nil {
		return web.Fail(err)
	}
	visible, err := visibleInvoices(r, user, viewInvoices)
	if err != nil {
		return web.Fail(err)
	}
	invoices, err := model.Query[Invoice]().Scope(visible).WhereEq("client_id", client.ID).OrderByDesc("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	unbilled, err := corebilling.Unbilled(r, client.ID)
	if err != nil {
		return web.Fail(err)
	}
	recurring, err := summaries(r, client.ID)
	if err != nil {
		return web.Fail(err)
	}
	visibleQuotes, err := visibleQuotes(r, user, viewInvoices)
	if err != nil {
		return web.Fail(err)
	}
	quotes, err := model.Query[Quote]().Scope(visibleQuotes).WhereEq("client_id", client.ID).OrderByDesc("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	canManage, err := access.MayUseForClient(r, user, manageInvoices, client.ID)
	if err != nil {
		return web.Fail(err)
	}

	sources := map[string]string{}
	for _, manifest := range core.RegistryFrom(r).Manifests() {
		sources[manifest.ID] = manifest.Name
	}

	return inertia.Render("Invoicing/ClientTab", inertia.Props{
		"client":     client,
		"invoices":   invoices,
		"unbilled":   unbilled,
		"sources":    sources,
		"recurring":  recurring,
		"quotes":     quotes,
		"can_manage": canManage,
		"today":      date.Today(r),
	})
}

// clientStore invoices the client's unbilled work.
func clientStore(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), manageInvoices); err != nil {
		return web.Fail(err)
	}

	client, err := model.FromRoute[models.Client](r, "client")
	if err != nil {
		return web.Fail(err)
	}
	if err := staffClient(r, manageInvoices, client.ID); err != nil {
		return web.Fail(err)
	}

	today := date.Of(date.Now(r))
	invoice, err := InvoiceUnbilled(r, client.ID, today, today.AddDays(30))
	if err != nil {
		return web.Fail(err)
	}
	if invoice == nil {
		inertia.Flash(r, "toast", "Nothing to invoice yet.")
		return web.Redirect(clientInvoicesPath(client.ID))
	}

	return web.Redirect(invoicePath(*invoice))
}

func clientInvoicesPath(clientID int64) string {
	return fmt.Sprintf("/clients/%d/invoices", clientID)
}

type NewPlan struct {
	Interval Interval   `json:"interval"`
	StartsOn date.Date  `json:"starts_on"`
	EndsOn   *date.Date `json:"ends_on"`
	DueDays  int        `json:"due_days"`
	Notes    *string    `json:"notes"`
	Lines    []NewLine  `json:"lines"`
}

func (f *NewPlan) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Interval, rule.Required, rule.In(Monthly, Quarterly, Yearly)),
		rule.Field(&f.StartsOn, rule.Required),
		rule.Field(&f.EndsOn, rule.After(&f.StartsOn)),
		rule.Field(&f.DueDays, rule.Required, rule.Min(0), rule.Max(365)),
		rule.Field(&f.Lines, rule.Required, rule.Max(100)),
	)
}

func createRecurring(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), manageInvoices); err != nil {
		return web.Fail(err)
	}

	client, err := model.FromRoute[models.Client](r, "client")
	if err != nil {
		return web.Fail(err)
	}
	if err := staffClient(r, manageInvoices, client.ID); err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Invoicing/Recurring/Create", inertia.Props{
		"client":    client,
		"starts_on": date.Of(date.Now(r)),
	})
}

func storeRecurring(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), manageInvoices); err != nil {
		return web.Fail(err)
	}

	client, err := model.FromRoute[models.Client](r, "client")
	if err != nil {
		return web.Fail(err)
	}
	if err := staffClient(r, manageInvoices, client.ID); err != nil {
		return web.Fail(err)
	}
	input, err := r.Validate[NewPlan]()
	if err != nil {
		return web.Fail(err)
	}

	plan := Plan{
		ClientID: client.ID,
		Interval: input.Interval,
		StartsOn: input.StartsOn,
		EndsOn:   input.EndsOn,
		DueDays:  input.DueDays,
		Notes:    input.Notes,
	}
	for _, line := range input.Lines {
		plan.Lines = append(plan.Lines, PlanLine{Description: line.Description, Quantity: line.Quantity, UnitPrice: line.UnitPrice})
	}
	if _, err := StartPlan(r, plan); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Recurring invoice scheduled.")

	return web.Redirect(clientInvoicesPath(client.ID))
}

// destroyRecurring stops a plan. Invoices it already issued stay as they are.
func destroyRecurring(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), manageInvoices); err != nil {
		return web.Fail(err)
	}

	recurring, err := model.FromRoute[RecurringInvoice](r, "recurring_invoice")
	if err != nil {
		return web.Fail(err)
	}
	if err := staffClient(r, manageInvoices, recurring.ClientID); err != nil {
		return web.Fail(err)
	}
	if err := StopPlan(r, &recurring); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Recurring invoice stopped.")

	return web.Redirect(clientInvoicesPath(recurring.ClientID))
}

type PlanSummary struct {
	ID          int64           `json:"id"`
	Interval    Interval        `json:"interval"`
	NextOn      date.Date       `json:"next_on"`
	EndsOn      *date.Date      `json:"ends_on"`
	Description string          `json:"description"`
	Amount      numeric.Decimal `json:"amount"`
}

func summaries(r *web.Request, clientID int64) ([]PlanSummary, error) {
	plans, err := model.Query[RecurringInvoice]().
		With("lines").
		WhereEq("client_id", clientID).
		WhereEq("active", true).
		OrderBy("next_on").
		Get(r)
	if err != nil {
		return nil, err
	}

	summaries := []PlanSummary{}
	for _, plan := range plans {
		descriptions := []string{}
		for _, line := range plan.Lines {
			descriptions = append(descriptions, line.Description)
		}

		summaries = append(summaries, PlanSummary{
			ID:          plan.ID,
			Interval:    plan.Interval,
			NextOn:      plan.NextOn,
			EndsOn:      plan.EndsOn,
			Description: strings.Join(descriptions, ", "),
			Amount:      planAmount(plan),
		})
	}

	return summaries, nil
}

func portalIndex(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if _, ok, err := access.PortalClient(r, user, PortalInvoices); err != nil {
		return web.Fail(err)
	} else if !ok {
		return web.Abort(http.StatusNotFound)
	}

	visible, err := access.Scope[Invoice](r, user, PortalInvoices, invoiceResource)
	if err != nil {
		return web.Fail(err)
	}
	invoices, err := model.Query[Invoice]().Scope(visible).OrderByDesc("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Invoicing/Portal/Index", inertia.Props{"invoices": invoices})
}

func portalShow(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	invoice, err := model.FromRoute[Invoice](r, "invoice")
	if err != nil {
		return web.Fail(err)
	}
	if allowed, err := PortalAllows(r, user, invoice); err != nil {
		return web.Fail(err)
	} else if !allowed {
		return web.Abort(http.StatusNotFound)
	}

	lines, err := linesOf(r, invoice)
	if err != nil {
		return web.Fail(err)
	}
	actions := []core.Link{}
	if invoice.IsOpen() {
		actions = core.RegistryFrom(r).InvoiceActionsFor(r, invoice.ID)
	}
	customFields, err := fields.PortalPanelFor(r, "invoice", invoice.ID)
	if err != nil {
		return web.Fail(err)
	}
	payments, err := portalPayments(r, invoice)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Invoicing/Portal/Show", inertia.Props{
		"invoice":       invoice,
		"notes_html":    markdown.NoteOf(invoice.Notes),
		"lines":         lines,
		"payments":      payments,
		"balance":       invoice.Balance().Round(2),
		"actions":       actions,
		"custom_fields": customFields,
	})
}
