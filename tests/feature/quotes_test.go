package feature_test

import (
	"fmt"
	"testing"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"
	"go.laravel.com/numeric"
	"go.laravel.com/webtest"

	"tradehall/core/billing"
	"tradehall/core/models"
	"tradehall/modules/invoicing"
	"tradehall/tests"
)

func sendQuote(t *testing.T, c *laraveltest.Client, client *models.Client, expiresOn date.Date) invoicing.Quote {
	t.Helper()

	quote, err := invoicing.SendQuote(c.Context(), invoicing.QuoteDraft{
		ClientID:  client.ID,
		IssuedOn:  date.Today(c.Context()),
		ExpiresOn: expiresOn,
		DueDays:   14,
		Lines:     []invoicing.Line{{Description: "Network survey", Quantity: numeric.MustParse("3"), UnitPrice: numeric.MustParse("120.00")}},
	})
	if err != nil {
		t.Fatal(err)
	}

	return quote
}

func TestStaffSendQuotesThatClientsAreEmailed(t *testing.T) {
	c := tests.New(t)
	mails := mailtest.New(c)
	client := tests.Client(c)
	tests.ContactOf(c, client)

	c.ActingAs(tests.Owner(c)).PostJSON("/quotes", map[string]any{
		"client_id":  client.ID,
		"issued_on":  "2026-12-01",
		"expires_on": "2026-12-31",
		"due_days":   14,
		"lines":      []map[string]string{{"description": "Camera install", "quantity": "2", "unit_price": "450.00"}},
	})

	c.AssertDatabaseHas("quotes", db.Values{"client_id": client.ID, "number": "Q-00001", "status": invoicing.Sent, "total": "900.00"})
	mails.AssertQueued[invoicing.QuoteMail](func(m invoicing.QuoteMail, _ mail.QueuedEmail) bool {
		return m.Number == "Q-00001" && m.Total == "900.00"
	})

	c.ActingAs(tests.StaffWith(c, "invoicing.invoices.view")).PostJSON("/quotes", map[string]any{"client_id": client.ID}).AssertForbidden()
}

func TestAcceptingAQuoteIssuesItsInvoice(t *testing.T) {
	c := tests.New(t)
	client := tests.Client(c)
	contact := tests.ContactOf(c, client)
	quote := sendQuote(t, c, client, date.Today(c.Context()).AddDays(10))

	c.ActingAs(contact).Post(fmt.Sprintf("/portal/quotes/%d/accept", quote.ID), nil)

	accepted, err := model.Find[invoicing.Quote](c.Context(), quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	if accepted.Status != invoicing.Accepted || accepted.InvoiceID == nil || accepted.AnsweredBy == nil || *accepted.AnsweredBy != contact.ID {
		t.Fatalf("the quote wasn't recorded as accepted by the contact: %+v", accepted)
	}

	invoice, err := model.Find[invoicing.Invoice](c.Context(), *accepted.InvoiceID)
	if err != nil {
		t.Fatal(err)
	}
	today := date.Today(c.Context())
	if !invoice.Total.Equal(numeric.MustParse("360.00")) || invoice.DueOn != today.AddDays(14) || invoice.ClientID != client.ID {
		t.Errorf("the invoice doesn't match the quote: %+v", invoice)
	}
	c.AssertDatabaseHas("invoice_lines", db.Values{"invoice_id": invoice.ID, "description": "Network survey", "amount": "360.00"})

	// A quote is answered once.
	c.ActingAs(contact).Post(fmt.Sprintf("/portal/quotes/%d/decline", quote.ID), nil)
	c.AssertDatabaseHas("quotes", db.Values{"id": quote.ID, "status": invoicing.Accepted})
	c.AssertDatabaseCount("invoices", 1)
}

func TestExpiredAndWithdrawnQuotesCannotBeAccepted(t *testing.T) {
	c := tests.New(t)
	client := tests.Client(c)
	contact := tests.ContactOf(c, client)
	expired := sendQuote(t, c, client, date.Today(c.Context()).AddDays(-1))
	withdrawn := sendQuote(t, c, client, date.Today(c.Context()).AddDays(10))

	c.ActingAs(tests.Owner(c)).Post(fmt.Sprintf("/quotes/%d/withdraw", withdrawn.ID), nil)

	c.ActingAs(contact).Post(fmt.Sprintf("/portal/quotes/%d/accept", expired.ID), nil)
	c.ActingAs(contact).Post(fmt.Sprintf("/portal/quotes/%d/accept", withdrawn.ID), nil).AssertNotFound()

	c.AssertDatabaseHas("quotes", db.Values{"id": expired.ID, "status": invoicing.Sent})
	c.AssertDatabaseHas("quotes", db.Values{"id": withdrawn.ID, "status": invoicing.Withdrawn})
	c.AssertDatabaseCount("invoices", 0)
}

func TestContactsSeeOnlyTheirOwnQuotes(t *testing.T) {
	c := tests.New(t)
	mine := tests.Client(c)
	contact := tests.ContactOf(c, mine)
	theirs := sendQuote(t, c, tests.Client(c), date.Today(c.Context()).AddDays(10))
	own := sendQuote(t, c, mine, date.Today(c.Context()).AddDays(10))

	tests.Page(c.ActingAs(contact).Get(fmt.Sprintf("/portal/quotes/%d", own.ID)).AssertOK(), "Invoicing/Quotes/Portal/Show")
	c.ActingAs(contact).Get(fmt.Sprintf("/portal/quotes/%d", theirs.ID)).AssertNotFound()
	c.ActingAs(contact).Get(fmt.Sprintf("/quotes/%d/print", theirs.ID)).AssertNotFound()
	c.ActingAs(contact).Post(fmt.Sprintf("/portal/quotes/%d/accept", theirs.ID), nil).AssertNotFound()
	c.ActingAs(contact).Get(fmt.Sprintf("/quotes/%d/print", own.ID)).AssertOK()
}

func TestVoidingAnInvoiceReleasesItsWork(t *testing.T) {
	c := tests.New(t)
	client := tests.Client(c)
	contact := tests.ContactOf(c, client)

	if _, err := billing.Record(c.Context(), billing.NewItem{
		ClientID: client.ID, Source: "Timesheets", Description: "Support", Quantity: numeric.MustParse("2"), UnitPrice: numeric.MustParse("95.00"),
	}); err != nil {
		t.Fatal(err)
	}
	invoice, err := invoicing.InvoiceUnbilled(c.Context(), client.ID, date.Today(c.Context()), date.Today(c.Context()).AddDays(30))
	if err != nil || invoice == nil {
		t.Fatalf("nothing was invoiced (%v)", err)
	}

	c.ActingAs(tests.StaffWith(c, "invoicing.invoices.view")).PostJSON(fmt.Sprintf("/invoices/%d/void", invoice.ID), map[string]any{}).AssertForbidden()
	c.ActingAs(tests.Owner(c)).PostJSON(fmt.Sprintf("/invoices/%d/void", invoice.ID), map[string]any{"reason": "Billed to the wrong client"})

	c.AssertDatabaseHas("invoices", db.Values{"id": invoice.ID, "status": invoicing.Void, "void_reason": "Billed to the wrong client"})
	unbilled, err := billing.Unbilled(c.Context(), client.ID)
	if err != nil || len(unbilled) != 1 {
		t.Fatalf("the work wasn't released for the next invoice: %d items (%v)", len(unbilled), err)
	}

	// A void invoice can't be paid, online or by hand.
	c.ActingAs(tests.Owner(c)).PostJSON(fmt.Sprintf("/invoices/%d/payments", invoice.ID), map[string]any{"method": "check"}).AssertStatus(409)
	c.AssertDatabaseHas("invoices", db.Values{"id": invoice.ID, "status": invoicing.Void})
	tests.Page(c.ActingAs(contact).Get(fmt.Sprintf("/portal/invoices/%d", invoice.ID)).AssertOK(), "Invoicing/Portal/Show").
		AssertInertiaMatches(func(props *webtest.JSON) { props.Count("actions", 0) })
}
