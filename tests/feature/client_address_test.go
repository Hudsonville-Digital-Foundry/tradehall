package feature_test

import (
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/model"

	"tradehall/core/models"
	"tradehall/core/tools"
	"tradehall/modules/stripe"
	"tradehall/tests"
)

var grandHaven = map[string]any{
	"line1": "200 Washington Ave", "line2": "Suite 3", "city": "Grand Haven", "state": "mi",
	"postal_code": "49417", "country": "us",
}

func TestStaffSaveAClientsBillingAddress(t *testing.T) {
	c := tests.New(t)
	owner := tests.Owner(c)
	client := tests.Client(c)
	path := "/clients/" + itoa(client.ID)

	c.ActingAs(owner).From(path+"/edit").PutJSON(path, map[string]any{
		"name": client.Name, "address": map[string]any{"line1": "200 Washington Ave", "country": "US"},
	}).AssertInvalid("address.city")

	c.ActingAs(owner).PutJSON(path, map[string]any{"name": client.Name, "address": grandHaven}).AssertRedirect(path)
	c.AssertDatabaseHas("clients", db.Values{
		"id": client.ID, "address_line1": "200 Washington Ave", "address_line2": "Suite 3", "city": "Grand Haven",
		"state": "MI", "postal_code": "49417", "country": "US",
	})

	lines := c.ActingAs(owner).Get(path).AssertOK().Prop[[]string]("billing_address")
	if strings.Join(lines, " / ") != "200 Washington Ave / Suite 3 / Grand Haven, MI 49417" {
		t.Errorf("the client page shows the address as %v", lines)
	}

	c.ActingAs(owner).PutJSON(path, map[string]any{"name": client.Name}).AssertRedirect(path)
	c.AssertDatabaseHas("clients", db.Values{"id": client.ID, "address_line1": nil, "country": nil})
}

func TestSubBrandsBillAtTheirParentsAddressUntilTheyHaveTheirOwn(t *testing.T) {
	c := tests.New(t)
	owner := tests.Owner(c)
	parent := tests.Client(c)
	shop := models.Client{Name: "Shop", ParentID: &parent.ID}
	if err := model.Create(c.Context(), &shop); err != nil {
		t.Fatal(err)
	}
	c.ActingAs(owner).PutJSON("/clients/"+itoa(parent.ID), map[string]any{"name": parent.Name, "address": grandHaven})

	res := c.ActingAs(owner).Get("/clients/" + itoa(shop.ID)).AssertOK()
	if lines := res.Prop[[]string]("billing_address"); len(lines) != 3 || !res.Prop[bool]("billing_address_from_parent") {
		t.Errorf("the sub-brand shows %v as its own address", lines)
	}

	invoice := issue(t, c, &shop)
	page := c.ActingAs(owner).Get("/invoices/" + itoa(invoice.ID) + "/print").AssertOK().Body
	if !strings.Contains(page, "Grand Haven, MI 49417") {
		t.Error("the printed invoice leaves out the billing address")
	}
}

func TestToolsSetAndClearTheBillingAddress(t *testing.T) {
	c := tests.New(t)
	call := caller(t, c)
	owner := tests.Owner(c)

	created := succeeded(t)(call(owner, "clients_create", map[string]any{"name": "Lakeshore Insurance", "address": grandHaven}))
	clientID := idOf(created["client"])
	c.AssertDatabaseHas("clients", db.Values{"id": clientID, "city": "Grand Haven", "state": "MI", "country": "US"})

	got := succeeded(t)(call(owner, "clients_get", map[string]any{"client_id": clientID}))
	if address := got["billing_address"].(map[string]any); address["postal_code"] != "49417" {
		t.Errorf("clients_get gave the billing address as %v", address)
	}

	if _, err := call(owner, "clients_update", map[string]any{"client_id": clientID, "address": map[string]any{"line1": "1 Main St"}}); tools.KindOf(err) != tools.KindInvalidInput {
		t.Errorf("an address without a city was saved: %v", err)
	}
	succeeded(t)(call(owner, "clients_update", map[string]any{"client_id": clientID, "name": "Lakeshore Insurance Agency"}))
	c.AssertDatabaseHas("clients", db.Values{"id": clientID, "city": "Grand Haven"})

	succeeded(t)(call(owner, "clients_update", map[string]any{"client_id": clientID, "address": nil}))
	c.AssertDatabaseHas("clients", db.Values{"id": clientID, "address_line1": nil, "city": nil})
}

func TestStripeCustomersGetTheBillingAddress(t *testing.T) {
	c := tests.New(t, withStripe)
	api := fakeStripe(c, nil)
	owner := tests.Owner(c)
	client := tests.Client(c)
	tests.ContactOf(c, client)
	c.ActingAs(owner).PutJSON("/clients/"+itoa(client.ID), map[string]any{"name": client.Name, "address": grandHaven})

	issue(t, c, client)
	api.AssertSent(func(req *httpclienttest.Request) bool {
		data := req.Data()
		return sentTo("/customers")(req) && data["address[line1]"] == "200 Washington Ave" &&
			data["address[state]"] == "MI" && data["address[postal_code]"] == "49417" && data["address[country]"] == "US"
	})
}

func TestChangingTheAddressUpdatesTheStripeCustomer(t *testing.T) {
	c := tests.New(t, withStripe)
	api := fakeStripe(c, nil).Respond("api.stripe.com/v1/customers/cus_123", httpclienttest.JSON(map[string]string{"id": "cus_123"}))
	owner := tests.Owner(c)
	parent := tests.Client(c)
	shop := models.Client{Name: "Shop", ParentID: &parent.ID}
	if err := model.Create(c.Context(), &shop); err != nil {
		t.Fatal(err)
	}
	if err := model.Create(c.Context(), &stripe.Customer{ClientID: shop.ID, CustomerID: "cus_123"}); err != nil {
		t.Fatal(err)
	}

	c.ActingAs(owner).PutJSON("/clients/"+itoa(parent.ID), map[string]any{"name": parent.Name, "address": grandHaven})
	api.AssertSent(func(req *httpclienttest.Request) bool {
		data := req.Data()
		return sentTo("/customers/cus_123")(req) && data["name"] == "Shop" && data["address[city]"] == "Grand Haven"
	})

	// Removing the address in Tradehall leaves Stripe's, which may have been typed in there.
	c.ActingAs(owner).PutJSON("/clients/"+itoa(parent.ID), map[string]any{"name": parent.Name})
	api.AssertNotSent(func(req *httpclienttest.Request) bool {
		_, cleared := req.Data()["address"]
		return cleared
	})
}
