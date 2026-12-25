// Package stripe hands collecting invoices to Stripe Invoicing. Each invoice Tradehall issues is
// mirrored as a Stripe invoice, which Stripe emails, renders as a PDF, reminds the client about,
// taxes with Stripe Tax, and collects by card or bank debit on its hosted page. Clients keep cards
// on file in Stripe's hosted customer portal and can turn on autopay so Stripe charges new invoices
// to their saved card. No card or bank data touches Tradehall. docs/stripe.md has the design.
package stripe

import (
	"cmp"
	"context"
	"log/slog"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/numeric"
	"go.laravel.com/routing"
	"go.laravel.com/schema"

	"tradehall/core"
	"tradehall/core/integrations"
	"tradehall/core/models"
	"tradehall/modules/invoicing"
)

type Config struct {
	// SecretKey is the secret API key. Empty turns online payment off.
	SecretKey string
	// WebhookSecret is the signing secret of the webhook endpoint pointed at /stripe/webhook.
	WebhookSecret string
	Currency      string
	// Tax turns on Stripe Tax for every invoice.
	Tax bool
	// PaymentMethods, when set, overrides the payment methods in the Stripe Dashboard's invoice
	// settings, such as card and us_bank_account.
	PaymentMethods []string
}

type Stripe struct {
	core.Defaults

	// env is the configuration from STRIPE_*. A secret key there wins over Settings > Integrations.
	env Config
}

func New() *Stripe {
	return &Stripe{}
}

// settings is the configuration in use: the environment's when it sets a secret key, otherwise
// what Settings > Integrations saved. A saved key that no longer decrypts counts as none.
func settings(ctx context.Context) Config {
	env := laravel.ServicesOf[*Stripe](ctx).env
	if env.SecretKey != "" {
		return env
	}
	saved, err := savedConnection(ctx)
	if err != nil {
		slog.WarnContext(ctx, "stripe: ignoring the saved connection", "error", err)
		return env
	}

	return Config{
		SecretKey:      saved.SecretKey,
		WebhookSecret:  saved.WebhookSecret,
		Currency:       cmp.Or(saved.Currency, env.Currency),
		Tax:            saved.Tax,
		PaymentMethods: env.PaymentMethods,
	}
}

// configured reports whether a secret key is set. Without one the module hides its buttons and
// pages.
func configured(ctx context.Context) bool {
	return settings(ctx).SecretKey != ""
}

func (s *Stripe) Register(app *laravel.Registrar) error {
	env := app.Env()
	s.env = Config{
		SecretKey:      env.String("STRIPE_SECRET", ""),
		WebhookSecret:  env.String("STRIPE_WEBHOOK_SECRET", ""),
		Currency:       env.String("STRIPE_CURRENCY", "usd"),
		Tax:            env.Bool("STRIPE_TAX", false),
		PaymentMethods: env.List("STRIPE_PAYMENT_METHODS"),
	}
	app.Services(s)

	app.Migrations(
		db.Migration{Name: "2026_12_03_500000_create_stripe_tables", Run: createStripeTables},
		db.Migration{Name: "2026_12_06_500000_create_stripe_invoices_table", Run: createStripeInvoicesTable},
	)
	app.Listeners(laravel.Listen(queueSync), laravel.Listen(markPaidOutOfBand), laravel.Listen(queuePartialPayment), laravel.Listen(voidOnStripe),
		laravel.Listen(queueCustomerUpdates),
	)
	app.Jobs(SyncInvoice{}, ReportPayment{}, UpdateCustomer{})

	// Stripe signs its webhook instead of sending a CSRF token or a session.
	app.Bare(func(route *routing.Router, _ *config.Config) {
		route.Post("/stripe/webhook", storeWebhook)
	})
	app.Web(func(route *routing.Router, _ *config.Config) {
		route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
			route.Post("/portal/invoices/{invoice}/pay", storePayment)
			route.Get("/portal/billing", showBilling)
			route.Post("/portal/billing/cards", manageCards)
			route.Put("/portal/billing/autopay", updateAutopay)
		})
	})

	return nil
}

// DeliversInvoices tells invoicing that Stripe emails invoices and receipts, so it sends neither.
func (s *Stripe) DeliversInvoices(ctx context.Context) bool {
	return configured(ctx)
}

// PortalActivityPermission shows payments on a client's portal home to the contacts who may see
// invoices.
func (*Stripe) PortalActivityPermission() string {
	return invoicing.PortalInvoices
}

func (*Stripe) Manifest() core.Manifest {
	return core.Manifest{
		ID:          "stripe",
		Name:        "Stripe",
		Version:     "0.2.0",
		Description: "Stripe Invoicing: emailed and PDF invoices, reminders, tax, card and bank payments, saved cards, and autopay.",
	}
}

func (s *Stripe) PortalNavigation() []core.NavItem {
	return []core.NavItem{{
		Label: "Billing", Href: "/portal/billing", Icon: "credit-card", Order: 70, Permission: invoicing.PortalInvoices,
		Check: func(ctx context.Context, _ *models.User) (bool, int, error) { return configured(ctx), 0, nil },
	}}
}

func (s *Stripe) InvoiceActions() []core.InvoiceAction {
	return []core.InvoiceAction{{Label: "Pay online", Path: "/portal/invoices/{invoice}/pay", Show: configured}}
}

func (s *Stripe) Integrations() []integrations.Integration {
	return []integrations.Integration{integration()}
}

// Customer is the Stripe customer that holds a client's saved cards.
type Customer struct {
	ID               int64      `json:"id"`
	ClientID         int64      `json:"client_id"`
	CustomerID       string     `json:"customer_id"`
	Autopay          bool       `json:"autopay" db:",default"`
	AutopayEnabledAt *time.Time `json:"autopay_enabled_at"`
	AutopayEnabledBy *int64     `json:"autopay_enabled_by"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

func (Customer) TableName() string { return "stripe_customers" }

type PaymentKind string

const (
	// Checkout is a payment the client made on Stripe's hosted Checkout page, before invoices moved
	// to Stripe Invoicing. Sessions started then still settle through the webhook.
	Checkout PaymentKind = "checkout"
	// Autopay is a charge Tradehall made to the client's saved card, before Stripe Invoicing
	// charged autopay invoices itself.
	Autopay PaymentKind = "autopay"
)

type PaymentStatus string

const (
	Pending   PaymentStatus = "pending"
	Succeeded PaymentStatus = "succeeded"
	Failed    PaymentStatus = "failed"
)

// Payment is an attempt to collect an invoice made before Stripe Invoicing: a Checkout Session or
// a PaymentIntent. New payments happen on Stripe invoices instead.
type Payment struct {
	ID             int64           `json:"id"`
	InvoiceID      int64           `json:"invoice_id"`
	Kind           PaymentKind     `json:"kind"`
	StripeID       string          `json:"stripe_id"`
	Amount         numeric.Decimal `json:"amount"`
	Status         PaymentStatus   `json:"status" db:",default"`
	FailureMessage *string         `json:"failure_message"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

func (Payment) TableName() string { return "stripe_payments" }

func createStripeTables(ctx context.Context) error {
	err := schema.Create(ctx, "stripe_customers", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("client_id").Unique().Constrained().CascadeOnDelete()
		table.String("customer_id").Unique()
		table.Boolean("autopay").Default(false)
		table.Timestamp("autopay_enabled_at").Nullable()
		table.ForeignID("autopay_enabled_by").Nullable().References("users").NullOnDelete()
		table.Timestamps()
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "stripe_payments", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("invoice_id").Constrained().CascadeOnDelete()
		table.String("kind")
		table.String("stripe_id").Unique()
		table.Decimal("amount", 12, 2)
		table.String("status").Default("pending")
		table.String("failure_message").Nullable()
		table.Timestamps()

		table.Index("invoice_id", "status")
	})
}

func servicesOf(ctx context.Context) *Stripe {
	return laravel.ServicesOf[*Stripe](ctx)
}
