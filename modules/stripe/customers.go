package stripe

import (
	"context"
	"net/url"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"tradehall/core"
	"tradehall/core/models"
)

// customerFor returns the client's Stripe customer, creating it on first use.
func customerFor(ctx context.Context, clientID int64) (Customer, error) {
	customer, err := model.Query[Customer]().WhereEq("client_id", clientID).First(ctx)
	if !db.IsNotFound(err) {
		return customer, err
	}

	params, err := customerDetails(ctx, clientID)
	if err != nil {
		return customer, err
	}
	params.Set("metadata[tradehall_client_id]", id(clientID))
	created, err := post(ctx, "/customers", params, "")
	if err != nil {
		return customer, asBadGateway(err)
	}
	stripeID, err := idOf(created)
	if err != nil {
		return customer, err
	}

	customer = Customer{ClientID: clientID, CustomerID: stripeID}

	return customer, model.Create(ctx, &customer)
}

// customerDetails are what Stripe keeps about the client: its name, the address Stripe emails
// invoices to (the first Tradehall would use), and the billing address Stripe prints on invoices
// and taxes by. Without a billing address in Tradehall, one typed into the Stripe Dashboard stays.
func customerDetails(ctx context.Context, clientID int64) (url.Values, error) {
	client, err := model.Find[models.Client](ctx, clientID)
	if err != nil {
		return nil, err
	}
	params := url.Values{"name": {client.Name}}

	recipients, err := models.BillingRecipients(ctx, clientID)
	if err != nil {
		return nil, err
	}
	if len(recipients) > 0 {
		params.Set("email", recipients[0].MailAddress().Email)
	}

	address, err := models.BillingAddress(ctx, clientID)
	if err != nil {
		return nil, err
	}
	if address.IsZero() {
		return params, nil
	}
	for key, value := range map[string]string{
		"line1": address.Line1, "line2": address.Line2, "city": address.City,
		"state": address.State, "postal_code": address.PostalCode, "country": address.Country,
	} {
		params.Set("address["+key+"]", value)
	}

	return params, nil
}

// queueCustomerUpdates brings the Stripe customers of a changed client, and of its sub-brands,
// which bill at its address when they have none, up to date.
func queueCustomerUpdates(ctx context.Context, e core.ClientUpdated) error {
	if !settingsReady(ctx) {
		return nil
	}

	subBrands, err := db.Table("clients").WhereEq("parent_id", e.Client.ID).Pluck[int64](ctx, "id")
	if err != nil {
		return err
	}
	customers, err := model.Query[Customer]().WhereIn("client_id", append(subBrands, e.Client.ID)).Get(ctx)
	if err != nil {
		return err
	}
	for _, customer := range customers {
		if _, err := queue.Dispatch(ctx, UpdateCustomer{ClientID: customer.ClientID}); err != nil {
			return err
		}
	}

	return nil
}

// UpdateCustomer sends a client's current name, email, and billing address to its Stripe
// customer. Invoices Stripe already finalized keep the address they were made with.
type UpdateCustomer struct {
	ClientID int64
}

func (UpdateCustomer) JobName() string { return "stripe.update-customer" }

func (UpdateCustomer) JobOptions() queue.Options {
	return queue.Options{Tries: 5, Backoff: []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute}}
}

func (j UpdateCustomer) Handle(ctx context.Context) error {
	customer, err := model.Query[Customer]().WhereEq("client_id", j.ClientID).First(ctx)
	if db.IsNotFound(err) {
		return nil
	} else if err != nil {
		return err
	}
	params, err := customerDetails(ctx, j.ClientID)
	if err != nil {
		return err
	}
	_, err = post(ctx, "/customers/"+customer.CustomerID, params, "")

	return err
}
