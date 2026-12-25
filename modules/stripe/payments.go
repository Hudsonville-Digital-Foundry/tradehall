package stripe

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/numeric"
	"go.laravel.com/urls"
	"go.laravel.com/web"

	"tradehall/core/activity"
	"tradehall/core/models"
	"tradehall/modules/invoicing"
)

// settleCheckout settles a Checkout Session once Stripe reports it paid. It is safe to call from
// both the return page and the webhook. It returns nil when there was nothing to settle.
func settleCheckout(ctx context.Context, session Object) (*invoicing.Invoice, error) {
	if session.String("payment_status") != "paid" {
		return nil, nil
	}

	return settleByStripeID(ctx, session)
}

// settlePaymentIntent settles an autopay PaymentIntent once Stripe reports it succeeded.
func settlePaymentIntent(ctx context.Context, intent Object) (*invoicing.Invoice, error) {
	if intent.String("status") != "succeeded" {
		return nil, nil
	}

	return settleByStripeID(ctx, intent)
}

func settleByStripeID(ctx context.Context, object Object) (*invoicing.Invoice, error) {
	stripeID, err := idOf(object)
	if err != nil {
		return nil, err
	}

	payment, err := model.Query[Payment]().WhereEq("stripe_id", stripeID).First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}

	invoice, err := settle(ctx, &payment)
	if err != nil {
		return nil, err
	}

	return &invoice, nil
}

func settle(ctx context.Context, payment *Payment) (invoicing.Invoice, error) {
	invoice, err := model.Find[invoicing.Invoice](ctx, payment.InvoiceID)
	if err != nil || payment.Status == Succeeded {
		return invoice, err
	}

	if err := model.Update(ctx, payment, db.Values{"status": Succeeded}); err != nil {
		return invoice, err
	}
	if invoice.IsPaid() {
		return invoice, nil
	}

	if err := invoicing.MarkPaid(ctx, &invoice); err != nil {
		return invoice, err
	}

	description := invoice.Number + " paid online by card"
	if payment.Kind == Autopay {
		description = invoice.Number + " paid automatically with the card on file"
	}
	_, err = activity.Record(ctx, activity.Entry{
		ClientID:        invoice.ClientID,
		Module:          "stripe",
		Description:     description,
		URL:             fmt.Sprintf("/invoices/%d", invoice.ID),
		VisibleToClient: true,
	})

	return invoice, err
}

// SetAutopay turns autopay on or off. Turning it on is the client's consent to charge their saved
// card for each new invoice, so the time and the contact who agreed are kept.
func SetAutopay(ctx context.Context, clientID int64, enabled bool, by *models.User) (Customer, error) {
	customer, err := customerFor(ctx, clientID)
	if err != nil {
		return customer, err
	}

	values := db.Values{"autopay": false}
	if enabled {
		values = db.Values{"autopay": true, "autopay_enabled_at": date.Now(ctx), "autopay_enabled_by": by.ID}
	}

	return customer, model.Update(ctx, &customer, values)
}

// manageCardsURL opens Stripe's hosted customer portal, where the client adds, removes, and
// updates cards.
func manageCardsURL(ctx context.Context, clientID int64) (string, error) {
	customer, err := customerFor(ctx, clientID)
	if err != nil {
		return "", err
	}

	session, err := post(ctx, "/billing_portal/sessions", url.Values{
		"customer":   {customer.CustomerID},
		"return_url": {urls.To(ctx, "/portal/billing")},
	}, "")
	if err != nil {
		return "", asBadGateway(err)
	}

	portalURL := session.String("url")
	if portalURL == "" {
		return "", &web.Error{Status: http.StatusBadGateway, Message: "Stripe didn't return a portal URL."}
	}

	return portalURL, nil
}

type Card struct {
	ID       string `json:"id"`
	Brand    string `json:"brand"`
	Last4    string `json:"last4"`
	ExpMonth int64  `json:"exp_month"`
	ExpYear  int64  `json:"exp_year"`
}

// cards are the customer's saved cards, newest first.
func cards(ctx context.Context, customer Customer) ([]Card, error) {
	list, err := get(ctx, "/customers/"+customer.CustomerID+"/payment_methods", url.Values{"type": {"card"}, "limit": {"10"}})
	if err != nil {
		return nil, asBadGateway(err)
	}

	saved := []Card{}
	methods, _ := list.Get("data").([]any)
	for _, entry := range methods {
		method, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		object := Object(method)
		card := Card{
			ID:       object.String("id"),
			Brand:    object.String("card", "brand"),
			Last4:    object.String("card", "last4"),
			ExpMonth: number(object.Get("card", "exp_month")),
			ExpYear:  number(object.Get("card", "exp_year")),
		}
		if card.Brand == "" {
			card.Brand = "card"
		}
		saved = append(saved, card)
	}

	return saved, nil
}

func number(value any) int64 {
	if n, ok := value.(float64); ok {
		return int64(n)
	}

	return 0
}

// cents converts an amount to Stripe's integer amount in the currency's smallest unit.
func cents(amount numeric.Decimal) int64 {
	whole, _ := strconv.ParseInt(amount.Mul(numeric.FromInt(100)).Round(0).String(), 10, 64)

	return whole
}

func idOf(object Object) (string, error) {
	stripeID := object.String("id")
	if stripeID == "" {
		return "", &web.Error{Status: http.StatusBadGateway, Message: "Stripe returned an object without an ID."}
	}

	return stripeID, nil
}

func id(n int64) string {
	return strconv.FormatInt(n, 10)
}
