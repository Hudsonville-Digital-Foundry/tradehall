package feature_test

import (
	"fmt"
	"net/url"
	"slices"
	"testing"

	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"tradehall/core"
	"tradehall/core/models"
	"tradehall/tests"
)

// navEntry is the sidebar entry with the label on the page res answered with.
func navEntry(t *testing.T, res *webtest.Response, label string) core.NavItem {
	t.Helper()
	for _, item := range res.AssertOK().Prop[[]core.NavItem]("navigation") {
		if item.Label == label {
			return item
		}
	}
	t.Fatalf("the sidebar has no %s", label)

	return core.NavItem{}
}

func labelsAndGroups(items []map[string]any) ([]any, []any) {
	labels, groups := []any{}, []any{}
	for _, item := range items {
		labels = append(labels, item["label"])
		if group := item["group"]; group != "" && !slices.Contains(groups, group) {
			groups = append(groups, group)
		}
	}

	return labels, groups
}

func TestTheStaffSidebarIsGroupedAndOrdered(t *testing.T) {
	c := tests.New(t)

	items := c.ActingAs(tests.Owner(c)).Get("/").Prop[[]map[string]any]("navigation")
	labels, groups := labelsAndGroups(items)

	if fmt.Sprint(groups) != "[Work Services Sales Automation Admin]" {
		t.Errorf("the sidebar's groups are %v", groups)
	}
	if labels[0] != "Dashboard" || labels[len(labels)-1] != "Settings" {
		t.Errorf("the sidebar reads %v", labels)
	}
	if want := "[Dashboard Clients Tickets Projects Forms Chat Reports Websites Website changes Microsoft 365 Google Workspace 1Password Assets Shopify Domains Leads Referral partners Bookings Checkups Proposals]"; fmt.Sprint(labels[:20]) != want {
		t.Errorf("the sidebar starts %v, want %v", labels[:20], want)
	}
	for _, item := range items {
		if item["icon"] == "" {
			t.Errorf("%v has no icon", item["label"])
		}
	}

	technician := tests.StaffWith(c, "support.tickets.view")
	labels, _ = labelsAndGroups(c.ActingAs(technician).Get("/").Prop[[]map[string]any]("navigation"))
	if fmt.Sprint(labels) != "[Dashboard Tickets Settings]" {
		t.Errorf("a technician's sidebar reads %v", labels)
	}
}

func TestThePortalSidebarStartsAtHomeAndEndsAtSettings(t *testing.T) {
	c := tests.New(t)
	contact := tests.ContactOf(c, tests.Client(c))

	labels, groups := labelsAndGroups(c.ActingAs(contact).Get("/portal").Prop[[]map[string]any]("navigation"))
	if len(groups) != 0 {
		t.Errorf("the portal sidebar has groups %v", groups)
	}
	if labels[0] != "Home" || labels[1] != "Support" || labels[len(labels)-1] != "Settings" {
		t.Errorf("the portal sidebar reads %v", labels)
	}
}

func TestStaffPinAndUnpinSidebarPages(t *testing.T) {
	c := tests.New(t)
	owner := tests.Owner(c)

	c.ActingAs(owner).From("/").PostJSON("/pins", map[string]any{"href": "/invoices"}).AssertRedirect("/")
	c.ActingAs(owner).From("/").PostJSON("/pins", map[string]any{"href": "/invoices"}).AssertRedirect("/")
	c.ActingAs(owner).PostJSON("/pins", map[string]any{"href": "/somewhere-else"}).AssertInvalid("href")

	pins := c.ActingAs(owner).Get("/").Prop[[]map[string]any]("pins")
	if len(pins) != 1 || pins[0]["href"] != "/invoices" {
		t.Fatalf("the owner's pins are %v", pins)
	}

	technician := tests.StaffWith(c, "support.tickets.view")
	c.ActingAs(technician).PostJSON("/pins", map[string]any{"href": "/invoices"}).AssertInvalid("href")
	c.ActingAs(technician).Delete(fmt.Sprintf("/pins/%v", pins[0]["id"])).AssertNotFound()

	c.ActingAs(owner).From("/").Delete(fmt.Sprintf("/pins/%v", pins[0]["id"])).AssertRedirect("/")
	count, err := model.Query[models.Pin]().Count(c.Context())
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Errorf("%d pins are left", count)
	}
}

func TestStaffSearchRecordsTheyMayOpen(t *testing.T) {
	c := tests.New(t)
	client, _, ticket := openTicket(t, c)
	invoice := issue(t, c, client)

	c.ActingAs(tests.Owner(c)).Get("/search?q=wi-fi").
		AssertOK().
		AssertJSONPath("results.0.kind", "Ticket").
		AssertJSONPath("results.0.href", fmt.Sprintf("/tickets/%d", ticket.ID))
	c.ActingAs(tests.Owner(c)).Get(fmt.Sprintf("/search?q=%%23%d", ticket.ID)).AssertJSONPath("results.0.title", "Wi-Fi drops")
	c.ActingAs(tests.Owner(c)).Get("/search?q="+invoice.Number).AssertJSONPath("results.0.href", fmt.Sprintf("/invoices/%d", invoice.ID))
	c.ActingAs(tests.Owner(c)).Get("/search?q="+url.QueryEscape(client.Name)).AssertJSONPath("results.0.kind", "Client")

	technician := tests.StaffWith(c, "support.tickets.view")
	c.ActingAs(technician).Get("/search?q="+invoice.Number).AssertJSONCount("results", 0)
	c.ActingAs(tests.ContactOf(c, client)).Get("/search?q=wi-fi").AssertJSONCount("results", 0)
}

func TestClientTabsComeGroupedForTheClientPage(t *testing.T) {
	c := tests.New(t)
	client := tests.Client(c)

	tabs := c.ActingAs(tests.Owner(c)).Get("/clients/" + itoa(client.ID)).Prop[[]map[string]any]("client_tabs")
	got := []string{}
	for _, tab := range tabs {
		got = append(got, fmt.Sprint(tab["group"], ":", tab["label"]))
	}
	want := "[Support:Tickets Support:Messages Support:Forms Work:Projects Work:Reports Work:Checkups Work:Time " +
		"Services:Websites Services:Domains Services:Microsoft 365 Services:Google Workspace Services:1Password Services:Assets Services:Shopify " +
		"Billing:Proposals Billing:Invoices Billing:Agreement Billing:Contracts]"
	if fmt.Sprint(got) != want {
		t.Errorf("the client tabs are\n%v\nwant\n%v", got, want)
	}
}
