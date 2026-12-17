package invoicing

import (
	"context"
	"errors"
	"fmt"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/model"
	"go.laravel.com/numeric"

	"tradehall/core/audit"
	corebilling "tradehall/core/billing"
	"tradehall/core/models"
)

type Line struct {
	Description    string
	Quantity       numeric.Decimal
	UnitPrice      numeric.Decimal
	BillableItemID *int64
}

type Draft struct {
	ClientID int64
	IssuedOn date.Date
	DueOn    date.Date
	Notes    *string
	Lines    []Line
}

// ErrWorkTaken is returned when a draft line bills work that another invoice billed already or that
// belongs to another client.
var ErrWorkTaken = errors.New("some of this work was billed already or belongs to another client")

// Issue creates an invoice from a draft and announces it. Unbilled work its lines carry is marked
// billed by the invoice, so no other invoice picks it up again.
func Issue(ctx context.Context, draft Draft) (Invoice, error) {
	var invoice Invoice

	work := make([]int64, 0, len(draft.Lines))
	seen := map[int64]bool{}
	for _, line := range draft.Lines {
		if line.BillableItemID == nil {
			continue
		}
		if seen[*line.BillableItemID] {
			return invoice, ErrWorkTaken
		}
		seen[*line.BillableItemID] = true
		work = append(work, *line.BillableItemID)
	}

	err := db.Transaction(ctx, func(ctx context.Context) error {
		if len(work) > 0 {
			open, err := model.Query[models.BillableItem]().
				WhereIn("id", work).
				WhereEq("client_id", draft.ClientID).
				WhereNull("billed_at").
				Count(ctx)
			if err != nil {
				return err
			}
			if open != len(work) {
				return ErrWorkTaken
			}
		}

		number, err := nextNumber(ctx)
		if err != nil {
			return err
		}

		invoice = Invoice{
			ClientID: draft.ClientID,
			Number:   number,
			IssuedOn: draft.IssuedOn,
			DueOn:    draft.DueOn,
			Notes:    draft.Notes,
		}
		if err := model.Create(ctx, &invoice); err != nil {
			return err
		}

		total := numeric.FromInt(0)
		for _, line := range draft.Lines {
			amount := line.Quantity.Mul(line.UnitPrice)
			total = total.Add(amount)

			err := model.Create(ctx, &InvoiceLine{
				InvoiceID:      invoice.ID,
				Description:    line.Description,
				Quantity:       line.Quantity,
				UnitPrice:      line.UnitPrice,
				Amount:         amount,
				BillableItemID: line.BillableItemID,
			})
			if err != nil {
				return err
			}
		}

		if err := model.Update(ctx, &invoice, db.Values{"total": total}); err != nil {
			return err
		}
		if len(work) > 0 {
			if err := corebilling.MarkBilled(ctx, work, invoice.Number); err != nil {
				return err
			}
		}
		if err := auditInvoice(ctx, "invoice.issued", "Issued", invoice, map[string]any{"total": total.String()}); err != nil {
			return err
		}

		return event.Dispatch(ctx, InvoiceIssued{Invoice: invoice})
	})

	return invoice, err
}

// InvoiceUnbilled invoices the client's unbilled work: all of it, or only the items in only. It
// returns nil when there is nothing to invoice.
func InvoiceUnbilled(ctx context.Context, clientID int64, issuedOn, dueOn date.Date, only ...int64) (*Invoice, error) {
	items, err := corebilling.Unbilled(ctx, clientID)
	if err != nil {
		return nil, err
	}
	if len(only) > 0 {
		wanted := map[int64]bool{}
		for _, id := range only {
			wanted[id] = true
		}
		picked := items[:0]
		for _, item := range items {
			if wanted[item.ID] {
				picked = append(picked, item)
			}
		}
		if len(picked) != len(wanted) {
			return nil, ErrWorkTaken
		}
		items = picked
	}
	if len(items) == 0 {
		return nil, nil
	}

	invoice, err := Issue(ctx, Draft{ClientID: clientID, IssuedOn: issuedOn, DueOn: dueOn, Lines: WorkLines(items)})
	if err != nil {
		return nil, err
	}

	return &invoice, nil
}

// WorkLines turns unbilled work into invoice lines that bill it.
func WorkLines(items []models.BillableItem) []Line {
	lines := make([]Line, 0, len(items))
	for _, item := range items {
		id := item.ID
		lines = append(lines, Line{Description: item.Description, Quantity: item.Quantity, UnitPrice: item.UnitPrice, BillableItemID: &id})
	}

	return lines
}

// ErrNotOpen is returned when an invoice that is paid or void is voided.
var ErrNotOpen = errors.New("only an open invoice can be voided")

// VoidInvoice withdraws an open invoice. Its number stays used and the invoice stays on record,
// and the billable work it billed goes back to unbilled for the next invoice. Voiding a void
// invoice changes nothing, so payment providers may call this from a webhook.
func VoidInvoice(ctx context.Context, invoice *Invoice, reason string) error {
	if invoice.Status == Void {
		return nil
	}
	if !invoice.IsOpen() {
		return ErrNotOpen
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		values := db.Values{"status": Void, "voided_at": date.Now(ctx)}
		if reason != "" {
			values["void_reason"] = reason
		}
		if err := model.Update(ctx, invoice, values); err != nil {
			return err
		}
		if err := corebilling.Release(ctx, invoice.Number); err != nil {
			return err
		}
		if err := auditInvoice(ctx, "invoice.voided", "Voided", *invoice, map[string]any{"reason": reason}); err != nil {
			return err
		}

		return event.Dispatch(ctx, InvoiceVoided{Invoice: *invoice})
	})
}

// ErrNotPayable is returned when a payment is recorded against an invoice that is paid or void.
var ErrNotPayable = errors.New("only an open invoice can take a payment")

// ErrOverpaid is returned when a payment is more than the invoice's balance.
var ErrOverpaid = errors.New("the payment is more than the balance")

// PaymentDraft is a payment received outside Tradehall, such as a mailed check.
type PaymentDraft struct {
	Amount       numeric.Decimal
	Method       Method
	Reference    *string
	PaidOn       date.Date
	Memo         *string
	RecordedByID *int64
}

// RecordPayment applies a payment to an open invoice. A payment less than the balance leaves the
// invoice open with the rest still owed; the payment that clears the balance marks it paid.
func RecordPayment(ctx context.Context, invoice *Invoice, draft PaymentDraft) (Payment, error) {
	if !invoice.IsOpen() {
		return Payment{}, ErrNotPayable
	}
	if draft.Amount.Sign() <= 0 {
		return Payment{}, errors.New("a payment must be more than zero")
	}
	if draft.Amount.Cmp(invoice.Balance()) > 0 {
		return Payment{}, ErrOverpaid
	}

	payment := Payment{
		InvoiceID:    invoice.ID,
		Amount:       draft.Amount,
		Method:       draft.Method,
		Reference:    draft.Reference,
		PaidOn:       draft.PaidOn,
		Memo:         draft.Memo,
		RecordedByID: draft.RecordedByID,
	}

	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := model.Create(ctx, &payment); err != nil {
			return err
		}

		values := db.Values{"amount_paid": invoice.AmountPaid.Add(draft.Amount)}
		settled := draft.Amount.Equal(invoice.Balance())
		if settled {
			values["status"], values["paid_at"] = Paid, date.Now(ctx)
		}
		if err := model.Update(ctx, invoice, values); err != nil {
			return err
		}
		err := auditInvoice(ctx, "invoice.payment_recorded", "Recorded a "+string(draft.Method)+" payment of "+draft.Amount.String()+" on", *invoice,
			map[string]any{"amount": draft.Amount.String(), "method": draft.Method, "paid_on": draft.PaidOn.String(), "settled": settled})
		if err != nil {
			return err
		}

		if err := event.Dispatch(ctx, PaymentRecorded{Invoice: *invoice, Payment: payment}); err != nil {
			return err
		}
		if settled {
			return event.Dispatch(ctx, InvoicePaid{Invoice: *invoice})
		}

		return nil
	})

	return payment, err
}

// MarkPaid records that a payment provider collected the rest of the invoice online. Paying an
// invoice twice changes nothing, so payment providers may call this from both their return page
// and their webhook.
func MarkPaid(ctx context.Context, invoice *Invoice) error {
	if invoice.IsPaid() {
		return nil
	}
	if invoice.Status == Void {
		return errors.New("a void invoice can't be paid")
	}

	if invoice.Balance().Sign() <= 0 {
		if err := model.Update(ctx, invoice, db.Values{"status": Paid, "paid_at": date.Now(ctx)}); err != nil {
			return err
		}

		return event.Dispatch(ctx, InvoicePaid{Invoice: *invoice})
	}

	_, err := RecordPayment(ctx, invoice, PaymentDraft{Amount: invoice.Balance(), Method: Online, PaidOn: date.Today(ctx)})

	return err
}

// PaymentsOf lists an invoice's payments, oldest first.
func PaymentsOf(ctx context.Context, invoice Invoice) ([]Payment, error) {
	return model.Query[Payment]().WhereEq("invoice_id", invoice.ID).OrderBy("paid_on").OrderBy("id").Get(ctx)
}

func nextNumber(ctx context.Context) (string, error) {
	issued, err := model.Query[Invoice]().Count(ctx)

	return fmt.Sprintf("INV-%05d", issued+1), err
}

// Document is what a payment provider produced for an invoice: a PDF to link to in place of
// Tradehall's print page, and the tax it calculated on top of the total.
type Document struct {
	PDFURL string
	Tax    numeric.Decimal
}

// AttachDocument stores a provider's document for the invoice.
func AttachDocument(ctx context.Context, invoice *Invoice, document Document) error {
	values := db.Values{"tax": document.Tax}
	if document.PDFURL != "" {
		values["pdf_url"] = document.PDFURL
	}

	return model.Update(ctx, invoice, values)
}

// auditInvoice records what happened to an invoice in the audit log, such as "Voided invoice
// INV-0042 for Acme".
func auditInvoice(ctx context.Context, action, verb string, invoice Invoice, details map[string]any) error {
	summary := verb + " invoice " + invoice.Number
	if client, err := model.Find[models.Client](ctx, invoice.ClientID); err == nil {
		summary += " for " + client.Name
	}
	details["number"] = invoice.Number

	return audit.Record(ctx, audit.Change{
		Action: action, Summary: summary, ClientID: &invoice.ClientID,
		Subject: "invoice", SubjectID: invoice.ID, Details: details,
	})
}
