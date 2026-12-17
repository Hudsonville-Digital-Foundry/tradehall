package feature_test

import (
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/numeric"

	"tradehall/core/billing"
	"tradehall/core/models"
	"tradehall/modules/invoicing"
	"tradehall/tests"
)

func recordWork(t *testing.T, c *laraveltest.Client, client *models.Client, description, quantity, price string) models.BillableItem {
	t.Helper()
	item, err := billing.Record(c.Context(), billing.NewItem{
		ClientID: client.ID, Source: "timesheets", Description: description,
		Quantity: numeric.MustParse(quantity), UnitPrice: numeric.MustParse(price),
	})
	if err != nil {
		t.Fatal(err)
	}

	return item
}

func TestUnbilledWorkIsListedByClient(t *testing.T) {
	c := tests.New(t)
	small, big := tests.Client(c), tests.Client(c)
	recordWork(t, c, small, "Printer fix", "1", "95.00")
	recordWork(t, c, big, "Firewall setup", "3", "125.00")
	recordWork(t, c, big, "Domain renewal", "1", "20.00")
	billed := recordWork(t, c, tests.Client(c), "Already billed", "1", "10.00")
	if err := billing.MarkBilled(c.Context(), []int64{billed.ID}, "INV-00001"); err != nil {
		t.Fatal(err)
	}

	res := tests.Page(c.ActingAs(tests.Owner(c)).Get("/invoices/unbilled"), "Invoicing/Unbilled")
	clients := res.Prop[[]map[string]any]("clients")
	if len(clients) != 2 {
		t.Fatalf("clients = %v, want the two with unbilled work", clients)
	}
	first := clients[0]
	if first["client"].(map[string]any)["name"] != big.Name || len(first["items"].([]any)) != 2 ||
		!same(first["total"], "395") || first["can_manage"] != true {
		t.Fatalf("first group = %v, want %s with 2 items totaling 395", first, big.Name)
	}
	if !same(res.Prop[any]("total"), "490") {
		t.Errorf("total = %v, want 490", res.Prop[any]("total"))
	}

	viewer := tests.StaffWith(c, "invoicing.invoices.view")
	viewed := tests.Page(c.ActingAs(viewer).Get("/invoices/unbilled"), "Invoicing/Unbilled")
	if viewed.Prop[[]map[string]any]("clients")[0]["can_manage"] != false {
		t.Error("a viewer was offered to invoice the work")
	}
	c.ActingAs(tests.StaffWith(c, "clients.view")).Get("/invoices/unbilled").AssertForbidden()
}

func TestAnInvoiceStartedFromUnbilledWorkBillsIt(t *testing.T) {
	c := tests.New(t)
	owner := tests.Owner(c)
	client, other := tests.Client(c), tests.Client(c)
	hours := recordWork(t, c, client, "Firewall setup", "3", "125.00")
	renewal := recordWork(t, c, client, "Domain renewal", "1", "20.00")
	theirs := recordWork(t, c, other, "Someone else's work", "1", "50.00")

	res := tests.Page(c.ActingAs(owner).Get("/invoices/create?client="+itoa(client.ID)+"&unbilled=1"), "Invoicing/Create")
	lines := res.Prop[[]map[string]any]("lines")
	if len(lines) != 2 || lines[0]["description"] != "Firewall setup" || lines[0]["billable_item_id"] != float64(hours.ID) {
		t.Fatalf("lines = %v, want the client's two unbilled items", lines)
	}
	if got := tests.Page(c.ActingAs(owner).Get("/invoices/create?client="+itoa(client.ID)), "Invoicing/Create").Prop[[]any]("lines"); len(got) != 0 {
		t.Errorf("a plain new invoice was filled in with %v", got)
	}

	// Another client's work can't go on this invoice.
	c.ActingAs(owner).PostJSON("/invoices", map[string]any{
		"client_id": client.ID, "issued_on": "2026-12-01", "due_on": "2026-12-31",
		"lines": []map[string]any{{"description": "Sneaky", "quantity": "1", "unit_price": "50", "billable_item_id": theirs.ID}},
	}).AssertInvalid("lines")

	// The firewall line is discounted and the renewal left for later.
	c.ActingAs(owner).PostJSON("/invoices", map[string]any{
		"client_id": client.ID, "issued_on": "2026-12-01", "due_on": "2026-12-31",
		"lines": []map[string]any{{"description": "Firewall setup", "quantity": "3", "unit_price": "100.00", "billable_item_id": hours.ID}},
	}).AssertRedirectContains("/invoices/")

	invoice, err := model.Query[invoicing.Invoice]().WhereEq("client_id", client.ID).First(c.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !invoice.Total.Equal(numeric.MustParse("300.00")) {
		t.Errorf("total = %s, want 300.00", invoice.Total)
	}
	c.AssertDatabaseHas("billable_items", db.Values{"id": hours.ID, "billed_reference": invoice.Number})
	c.AssertDatabaseHas("billable_items", db.Values{"id": renewal.ID, "billed_reference": nil})

	// The same work can't be billed twice.
	c.ActingAs(owner).PostJSON("/invoices", map[string]any{
		"client_id": client.ID, "issued_on": "2026-12-01", "due_on": "2026-12-31",
		"lines": []map[string]any{{"description": "Firewall setup", "quantity": "3", "unit_price": "125", "billable_item_id": hours.ID}},
	}).AssertInvalid("lines")
}

func TestToolsListAndInvoiceUnbilledWork(t *testing.T) {
	c := tests.New(t)
	owner := tests.Owner(c)
	client, other := tests.Client(c), tests.Client(c)
	hours := recordWork(t, c, client, "Firewall setup", "3", "125.00")
	renewal := recordWork(t, c, client, "Domain renewal", "1", "20.00")
	recordWork(t, c, other, "Printer fix", "1", "95.00")

	listed := runTool(t, c, owner, "invoicing_list_unbilled", map[string]any{})
	if !strings.Contains(listed, `"total":"490`) || !strings.Contains(listed, "Printer fix") {
		t.Fatalf("invoicing_list_unbilled = %s", listed)
	}
	mine := runTool(t, c, owner, "invoicing_list_unbilled", map[string]any{"client_id": client.ID})
	if strings.Contains(mine, "Printer fix") || !strings.Contains(mine, "Domain renewal") {
		t.Fatalf("invoicing_list_unbilled for one client = %s", mine)
	}

	if _, err := callTool(c, owner, "invoicing_invoice_unbilled", map[string]any{"client_id": other.ID, "item_ids": []int64{hours.ID}}); err == nil {
		t.Error("another client's work was invoiced")
	}

	runTool(t, c, owner, "invoicing_invoice_unbilled", map[string]any{"client_id": client.ID, "item_ids": []int64{renewal.ID}, "due_on": "2027-02-01"})
	invoice, err := model.Query[invoicing.Invoice]().WhereEq("client_id", client.ID).First(c.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !invoice.Total.Equal(numeric.MustParse("20.00")) || invoice.DueOn.String() != "2027-02-01" {
		t.Errorf("invoice totals %s due %s, want 20.00 due 2027-02-01", invoice.Total, invoice.DueOn)
	}
	c.AssertDatabaseHas("billable_items", db.Values{"id": hours.ID, "billed_reference": nil})
	c.AssertDatabaseHas("billable_items", db.Values{"id": renewal.ID, "billed_reference": invoice.Number})
}
