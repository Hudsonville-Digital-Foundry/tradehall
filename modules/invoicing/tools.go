package invoicing

import (
	"context"
	"errors"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/numeric"

	"tradehall/core/access"
	"tradehall/core/mailers"
	"tradehall/core/models"
	"tradehall/core/tools"
)

func allTools() []tools.Tool {
	return []tools.Tool{
		{
			Name: "invoicing_list_invoices", Module: "invoicing", Title: "List invoices",
			Description: "List invoices, newest first. Filter by client, or by status: open, paid, void, or overdue " +
				"(open and past its due date).",
			Schema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"client_id": map[string]any{"type": "integer"},
					"status":    map[string]any{"type": "string", "enum": []string{"open", "paid", "void", "overdue"}},
					"limit":     map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
				},
			},
			Permission: viewInvoices, Effect: tools.Read, Run: listTool,
		},
		{
			Name: "invoicing_get_invoice", Module: "invoicing", Title: "Get an invoice",
			Description: "One invoice with its line items, the payments recorded against it, and the balance still " +
				"due, by ID or by number such as INV-00012. Its emails (the invoice and its reminders) list when each email about it went out, to whom, whether it arrived, and, with open and click tracking on, when it was first opened and clicked; opens counted in machine_opens were made by Apple Mail's privacy protection, not by a person reading.",
			Schema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"invoice_id": map[string]any{"type": "integer"},
					"number":     map[string]any{"type": "string"},
				},
			},
			Permission: viewInvoices, Effect: tools.Read, Run: getTool,
		},
		{
			Name: "invoicing_summary", Module: "invoicing", Title: "Billing summary",
			Description: "What is owed in total, how much of it is overdue, and the monthly recurring revenue from " +
				"active plans.",
			Schema:     map[string]any{"type": "object", "properties": map[string]any{}},
			Permission: viewInvoices, Effect: tools.Read, Run: summaryTool,
		},
		{
			Name: "invoicing_create_invoice", Module: "invoicing", Title: "Issue an invoice",
			Description: "Issue an invoice to a client. Issuing emails it to the client right away, so confirm the " +
				"lines and amounts first. Amounts are in the account's currency, such as 45.00.",
			Schema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"client_id": map[string]any{"type": "integer"},
					"due_on":    map[string]any{"type": "string", "description": "YYYY-MM-DD. Defaults to 30 days from today."},
					"notes":     map[string]any{"type": "string"},
					"lines": map[string]any{
						"type":     "array",
						"minItems": 1,
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"description": map[string]any{"type": "string"},
								"quantity":    map[string]any{"type": []string{"number", "string"}},
								"unit_price":  map[string]any{"type": []string{"number", "string"}},
							},
							"required": []string{"description", "quantity", "unit_price"},
						},
					},
				},
				"required": []string{"client_id", "lines"},
			},
			Permission: manageInvoices, Effect: tools.Write, Run: createTool,
		},
		{
			Name: "invoicing_list_unbilled", Module: "invoicing", Title: "List unbilled work",
			Description: "Work waiting to be invoiced, grouped by client with each client's total, largest first: " +
				"logged hours, completed milestone fees, domain renewals, agreement charges, and revenue shares. " +
				"Each item says which module recorded it. Pass client_id for one client.",
			Schema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"client_id": map[string]any{"type": "integer"}},
			},
			Permission: viewInvoices, Effect: tools.Read, Run: listUnbilledTool,
		},
		{
			Name: "invoicing_invoice_unbilled", Module: "invoicing", Title: "Invoice unbilled work",
			Description: "Issue an invoice to a client for their unbilled work: all of it, or only the items in " +
				"item_ids (from invoicing_list_unbilled). Each item becomes a line and is marked billed. Issuing " +
				"emails the invoice to the client right away, so show the user the items and total and confirm first.",
			Schema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"client_id": map[string]any{"type": "integer"},
					"item_ids":  map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "Defaults to all of the client's unbilled work."},
					"due_on":    map[string]any{"type": "string", "description": "YYYY-MM-DD. Defaults to 30 days from today."},
				},
				"required": []string{"client_id"},
			},
			Permission: manageInvoices, Effect: tools.Write, Run: invoiceUnbilledTool,
		},
		importToolDefinition(),
		{
			Name: "invoicing_record_payment", Module: "invoicing", Title: "Record a payment",
			Description: "Record a payment received outside Tradehall, such as a mailed check, cash, or an ACH or " +
				"bank transfer. Leave amount out to pay the whole balance. An amount less than the balance " +
				"leaves the invoice open with the rest still due; the payment that clears the balance marks it " +
				"paid, which emails the client a receipt and tells Stripe it was paid outside Stripe.",
			Schema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"invoice_id": map[string]any{"type": "integer"},
					"number":     map[string]any{"type": "string", "description": "Instead of invoice_id, such as INV-00012."},
					"amount":     map[string]any{"type": []string{"number", "string"}, "description": "Defaults to the balance."},
					"method":     map[string]any{"type": "string", "enum": []string{"check", "cash", "bank_transfer", "other"}, "description": "Defaults to check."},
					"reference":  map[string]any{"type": "string", "description": "Check number or transfer reference."},
					"paid_on":    map[string]any{"type": "string", "description": "YYYY-MM-DD the payment was received. Defaults to today."},
					"memo":       map[string]any{"type": "string", "description": "Staff-only note. The client never sees it."},
				},
			},
			Permission: manageInvoices, Effect: tools.Write, Run: recordPaymentTool,
		},
		{
			Name: "invoicing_void_invoice", Module: "invoicing", Title: "Void an invoice",
			Description: "Void an open invoice issued by mistake. The client sees it as void, any online payment " +
				"page closes, and work it billed goes back to unbilled. Paid invoices can't be voided.",
			Schema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"invoice_id": map[string]any{"type": "integer"},
					"reason":     map[string]any{"type": "string", "description": "Shown to the client."},
				},
				"required": []string{"invoice_id"},
			},
			Permission: manageInvoices, Effect: tools.Write, Run: voidTool,
		},
		{
			Name: "invoicing_list_quotes", Module: "invoicing", Title: "List quotes",
			Description: "List quotes, newest first, with their status: sent (waiting on the client), accepted, " +
				"declined, or withdrawn. A sent quote past expires_on can no longer be accepted. Each quote's emails say " +
				"when it was emailed, whether it arrived, and, with open and click tracking on, when the client first opened " +
				"and clicked it (opens in machine_opens were Apple Mail's privacy protection, not a person reading).",
			Schema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"client_id": map[string]any{"type": "integer"}},
			},
			Permission: viewInvoices, Effect: tools.Read, Run: listQuotesTool,
		},
		{
			Name: "invoicing_send_quote", Module: "invoicing", Title: "Send a quote",
			Description: "Send a client a quote to accept or decline in their portal. It's emailed right away, so " +
				"confirm the lines and amounts first. Accepting it issues an invoice with the same lines, due " +
				"due_days later.",
			Schema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"client_id":  map[string]any{"type": "integer"},
					"expires_on": map[string]any{"type": "string", "description": "YYYY-MM-DD. Defaults to 30 days from today."},
					"due_days":   map[string]any{"type": "integer", "minimum": 1, "maximum": 365, "description": "Defaults to 30."},
					"notes":      map[string]any{"type": "string"},
					"lines": map[string]any{
						"type":     "array",
						"minItems": 1,
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"description": map[string]any{"type": "string"},
								"quantity":    map[string]any{"type": []string{"number", "string"}},
								"unit_price":  map[string]any{"type": []string{"number", "string"}},
							},
							"required": []string{"description", "quantity", "unit_price"},
						},
					},
				},
				"required": []string{"client_id", "lines"},
			},
			Permission: manageInvoices, Effect: tools.Write, Run: sendQuoteTool,
		},
	}
}

type filter struct {
	ClientID *int64  `json:"client_id"`
	Status   *string `json:"status"`
	Limit    *int    `json:"limit"`
}

func listTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[filter](call)
	if err != nil {
		return nil, err
	}

	visible, err := visibleInvoices(ctx, call.User, viewInvoices)
	if err != nil {
		return nil, err
	}
	query := model.Query[Invoice]().Scope(visible).With("client").OrderByDesc("issued_on").OrderByDesc("id")
	if input.ClientID != nil {
		query = query.WhereEq("client_id", *input.ClientID)
	}
	if input.Status != nil {
		switch *input.Status {
		case "open":
			query = query.WhereEq("status", Open)
		case "paid":
			query = query.WhereEq("status", Paid)
		case "void":
			query = query.WhereEq("status", Void)
		case "overdue":
			query = query.WhereEq("status", Open).Where("due_on", "<", date.Of(date.Now(ctx)))
		default:
			return nil, tools.InvalidInput("Unknown status " + *input.Status + ".")
		}
	}

	limit := 25
	if input.Limit != nil {
		limit = max(1, min(*input.Limit, 100))
	}

	invoices, err := query.Limit(limit).Get(ctx)
	if err != nil {
		return nil, err
	}

	return map[string]any{"invoices": invoices}, nil
}

type lookup struct {
	InvoiceID *int64  `json:"invoice_id"`
	Number    *string `json:"number"`
}

// find loads an invoice for a tool, as not found when the caller's grants for the permission
// don't reach it.
func find(ctx context.Context, user *models.User, permission string, input lookup) (Invoice, error) {
	var invoice Invoice
	var err error

	switch {
	case input.InvoiceID != nil:
		invoice, err = model.Find[Invoice](ctx, *input.InvoiceID)
	case input.Number != nil:
		invoice, err = model.Query[Invoice]().WhereEq("number", strings.ToUpper(strings.TrimSpace(*input.Number))).First(ctx)
	default:
		return invoice, tools.InvalidInput("Give an invoice_id or a number.")
	}

	if db.IsNotFound(err) {
		return invoice, tools.NotFound("invoice")
	}
	if err != nil || user == nil {
		return invoice, err
	}
	if allowed, err := access.Allows(ctx, user, permission, invoiceRecord(invoice)); err != nil {
		return invoice, err
	} else if !allowed {
		return invoice, tools.NotFound("invoice")
	}

	return invoice, nil
}

func getTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[lookup](call)
	if err != nil {
		return nil, err
	}
	invoice, err := find(ctx, call.User, viewInvoices, input)
	if err != nil {
		return nil, err
	}

	lines, err := model.Query[InvoiceLine]().WhereEq("invoice_id", invoice.ID).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	client, err := model.Find[models.Client](ctx, invoice.ClientID)
	if err != nil {
		return nil, err
	}

	payments, err := PaymentsOf(ctx, invoice)
	if err != nil {
		return nil, err
	}

	emails, err := mailers.ActivityFor(ctx, TrackedInvoice, invoice.ID)
	if err != nil {
		return nil, err
	}

	return map[string]any{"invoice": invoice, "client": client, "lines": lines, "payments": payments, "balance": invoice.Balance().Round(2), "emails": emails}, nil
}

func summaryTool(ctx context.Context, call tools.Invocation) (any, error) {
	today := date.Of(date.Now(ctx))
	visible, err := visibleInvoices(ctx, call.User, viewInvoices)
	if err != nil {
		return nil, err
	}
	open, err := model.Query[Invoice]().Scope(visible).WhereEq("status", Open).Get(ctx)
	if err != nil {
		return nil, err
	}
	monthly, err := MonthlyRevenueFor(ctx, call.User)
	if err != nil {
		return nil, err
	}

	outstanding, overdue := numeric.FromInt(0), numeric.FromInt(0)
	overdueCount := 0
	for _, invoice := range open {
		outstanding = outstanding.Add(invoice.Balance())
		if invoice.DueOn.Before(today) {
			overdue = overdue.Add(invoice.Balance())
			overdueCount++
		}
	}

	return map[string]any{
		"open_invoices":             len(open),
		"outstanding":               outstanding,
		"overdue_invoices":          overdueCount,
		"overdue":                   overdue,
		"monthly_recurring_revenue": monthly,
	}, nil
}

type toolInvoice struct {
	ClientID int64      `json:"client_id"`
	DueOn    *date.Date `json:"due_on"`
	Notes    *string    `json:"notes"`
	Lines    []struct {
		Description string          `json:"description"`
		Quantity    numeric.Decimal `json:"quantity"`
		UnitPrice   numeric.Decimal `json:"unit_price"`
	} `json:"lines"`
}

func createTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[toolInvoice](call)
	if err != nil {
		return nil, err
	}

	if len(input.Lines) == 0 {
		return nil, tools.InvalidInput("An invoice needs at least one line.")
	}
	if err := toolClient(ctx, call.User, manageInvoices, input.ClientID); err != nil {
		return nil, err
	}

	today := date.Of(date.Now(ctx))
	dueOn := today.AddDays(30)
	if input.DueOn != nil {
		dueOn = *input.DueOn
	}
	if dueOn.Before(today) {
		return nil, tools.InvalidInput("due_on can't be in the past.")
	}

	draft := Draft{ClientID: input.ClientID, IssuedOn: today, DueOn: dueOn, Notes: input.Notes}
	for _, line := range input.Lines {
		draft.Lines = append(draft.Lines, Line{Description: line.Description, Quantity: line.Quantity, UnitPrice: line.UnitPrice})
	}

	invoice, err := Issue(ctx, draft)
	if err != nil {
		return nil, err
	}

	return map[string]any{"invoice": invoice}, nil
}

type toolPayment struct {
	lookup
	Amount    *numeric.Decimal `json:"amount"`
	Method    *Method          `json:"method"`
	Reference *string          `json:"reference"`
	PaidOn    *date.Date       `json:"paid_on"`
	Memo      *string          `json:"memo"`
}

func recordPaymentTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[toolPayment](call)
	if err != nil {
		return nil, err
	}
	invoice, err := find(ctx, call.User, manageInvoices, input.lookup)
	if err != nil {
		return nil, err
	}

	if !invoice.IsOpen() {
		return nil, &tools.Error{Kind: tools.KindFailed, Message: invoice.Number + " is already " + string(invoice.Status) + "."}
	}

	form := NewPayment{Amount: input.Amount, Method: Check, Reference: input.Reference, PaidOn: input.PaidOn, Memo: input.Memo}
	if input.Method != nil {
		switch *input.Method {
		case Check, Cash, BankTransfer, OtherMethod:
			form.Method = *input.Method
		default:
			return nil, tools.InvalidInput("method must be check, cash, bank_transfer, or other.")
		}
	}
	if form.Amount != nil && form.Amount.Sign() <= 0 {
		return nil, tools.InvalidInput("amount must be more than zero.")
	}
	draft, invalid := form.draft(ctx, invoice)
	if len(invalid) > 0 {
		return nil, tools.InvalidInput(invalid[0].Messages[0])
	}
	if user := call.User; user != nil {
		draft.RecordedByID = &user.ID
	}

	payment, err := RecordPayment(ctx, &invoice, draft)
	if err != nil {
		return nil, err
	}

	return map[string]any{"invoice": invoice, "payment": payment, "balance": invoice.Balance().Round(2)}, nil
}

type voidRequest struct {
	InvoiceID int64   `json:"invoice_id"`
	Reason    *string `json:"reason"`
}

func voidTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[voidRequest](call)
	if err != nil {
		return nil, err
	}
	invoice, err := find(ctx, call.User, manageInvoices, lookup{InvoiceID: &input.InvoiceID})
	if err != nil {
		return nil, err
	}

	reason := ""
	if input.Reason != nil {
		reason = strings.TrimSpace(*input.Reason)
	}
	if err := VoidInvoice(ctx, &invoice, reason); errors.Is(err, ErrNotOpen) {
		return nil, &tools.Error{Kind: tools.KindFailed, Message: invoice.Number + " is " + string(invoice.Status) + ", so it can't be voided."}
	} else if err != nil {
		return nil, err
	}

	return map[string]any{"invoice": invoice}, nil
}

type quoteFilter struct {
	ClientID *int64 `json:"client_id"`
}

func listQuotesTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[quoteFilter](call)
	if err != nil {
		return nil, err
	}

	visible, err := visibleQuotes(ctx, call.User, viewInvoices)
	if err != nil {
		return nil, err
	}
	query := model.Query[Quote]().Scope(visible).With("client").OrderByDesc("id").Limit(50)
	if input.ClientID != nil {
		query = query.WhereEq("client_id", *input.ClientID)
	}
	quotes, err := query.Get(ctx)
	if err != nil {
		return nil, err
	}

	ids := make([]int64, len(quotes))
	for i, quote := range quotes {
		ids[i] = quote.ID
	}
	emails, err := mailers.EmailsFor(ctx, TrackedQuote, ids...)
	if err != nil {
		return nil, err
	}
	listed := make([]quoteWithEmails, len(quotes))
	for i, quote := range quotes {
		listed[i] = quoteWithEmails{Quote: quote, Emails: emails[quote.ID]}
		if listed[i].Emails == nil {
			listed[i].Emails = []mailers.TrackedEmail{}
		}
	}

	return map[string]any{"quotes": listed}, nil
}

type quoteWithEmails struct {
	Quote
	Emails []mailers.TrackedEmail `json:"emails"`
}

type toolQuote struct {
	toolInvoice
	ExpiresOn *date.Date `json:"expires_on"`
	DueDays   *int       `json:"due_days"`
}

func sendQuoteTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[toolQuote](call)
	if err != nil {
		return nil, err
	}

	if len(input.Lines) == 0 {
		return nil, tools.InvalidInput("A quote needs at least one line.")
	}
	if err := toolClient(ctx, call.User, manageInvoices, input.ClientID); err != nil {
		return nil, err
	}

	today := date.Today(ctx)
	draft := QuoteDraft{ClientID: input.ClientID, IssuedOn: today, ExpiresOn: today.AddDays(30), DueDays: 30, Notes: input.Notes}
	if input.ExpiresOn != nil {
		if input.ExpiresOn.Before(today) {
			return nil, tools.InvalidInput("expires_on can't be in the past.")
		}
		draft.ExpiresOn = *input.ExpiresOn
	}
	if input.DueDays != nil {
		if *input.DueDays < 1 || *input.DueDays > 365 {
			return nil, tools.InvalidInput("due_days must be from 1 to 365.")
		}
		draft.DueDays = *input.DueDays
	}
	for _, line := range input.Lines {
		draft.Lines = append(draft.Lines, Line{Description: line.Description, Quantity: line.Quantity, UnitPrice: line.UnitPrice})
	}

	quote, err := SendQuote(ctx, draft)
	if err != nil {
		return nil, err
	}

	return map[string]any{"quote": quote}, nil
}

func listUnbilledTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[struct {
		ClientID *int64 `json:"client_id"`
	}](call)
	if err != nil {
		return nil, err
	}
	if input.ClientID != nil {
		if err := toolClient(ctx, call.User, viewInvoices, *input.ClientID); err != nil {
			return nil, err
		}
	}

	groups, err := unbilledByClient(ctx, call.User, input.ClientID)
	if err != nil {
		return nil, err
	}
	total := numeric.FromInt(0)
	clients := make([]map[string]any, 0, len(groups))
	for _, group := range groups {
		total = total.Add(group.Total)
		items := make([]map[string]any, 0, len(group.Items))
		for _, item := range group.Items {
			items = append(items, map[string]any{
				"id": item.ID, "source": item.Source, "description": item.Description,
				"quantity": item.Quantity, "unit_price": item.UnitPrice, "amount": item.Amount(),
				"recorded_at": item.CreatedAt,
			})
		}
		clients = append(clients, map[string]any{
			"client_id": group.Client.ID, "client_name": group.Client.Name, "total": group.Total, "items": items,
		})
	}

	return map[string]any{"clients": clients, "total": total}, nil
}

type toolUnbilled struct {
	ClientID int64      `json:"client_id"`
	ItemIDs  []int64    `json:"item_ids"`
	DueOn    *date.Date `json:"due_on"`
}

func invoiceUnbilledTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[toolUnbilled](call)
	if err != nil {
		return nil, err
	}
	if err := toolClient(ctx, call.User, manageInvoices, input.ClientID); err != nil {
		return nil, err
	}

	today := date.Of(date.Now(ctx))
	dueOn := today.AddDays(30)
	if input.DueOn != nil {
		dueOn = *input.DueOn
	}
	if dueOn.Before(today) {
		return nil, tools.InvalidInput("due_on can't be in the past.")
	}

	invoice, err := InvoiceUnbilled(ctx, input.ClientID, today, dueOn, input.ItemIDs...)
	if errors.Is(err, ErrWorkTaken) {
		return nil, tools.InvalidInput("Some of those items aren't this client's unbilled work. List it again with invoicing_list_unbilled.")
	}
	if err != nil {
		return nil, err
	}
	if invoice == nil {
		return nil, &tools.Error{Kind: tools.KindFailed, Message: "This client has no unbilled work."}
	}
	return map[string]any{"invoice": invoice}, nil
}
