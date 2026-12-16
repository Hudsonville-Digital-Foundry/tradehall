package domains

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/model"
	"go.laravel.com/numeric"

	"tradehall/core/billing"
)

// Renewal is a domain's expiry date moving forward, and what was billed for it.
type Renewal struct {
	ID         int64           `json:"id"`
	DomainID   int64           `json:"domain_id"`
	ClientID   *int64          `json:"client_id"`
	FromDate   *date.Date      `json:"from_date"`
	ExpiresOn  date.Date       `json:"expires_on"`
	Years      int             `json:"years"`
	Amount     numeric.Decimal `json:"amount" db:",default"`
	BillableID *int64          `json:"billable_item_id" db:"billable_item_id"`
	// Skipped says why nothing was billed, such as no client being assigned.
	Skipped   *string   `json:"skipped"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (Renewal) TableName() string { return "domain_renewals" }

// renewalYears is how many years a renewal added, rounding to the nearest year and at least one.
func renewalYears(from, to date.Date) int {
	years := int((float64(from.DaysUntil(to)) / 365.25) + 0.5)

	return max(years, 1)
}

// yearlyPrice is what the client pays for one year of the domain: the domain's own price, else its
// registrar cost plus the markup (no more than the markup cap), else the default price. Zero means don't bill.
func yearlyPrice(domain Domain, options Options) numeric.Decimal {
	switch {
	case domain.RenewalPrice != nil:
		return *domain.RenewalPrice
	case domain.RenewalCost != nil:
		markup := domain.RenewalCost.Mul(options.RenewalMarkup).Div(numeric.FromInt(100), 6)
		if options.RenewalMarkupMax.Sign() > 0 && markup.Cmp(options.RenewalMarkupMax) > 0 {
			markup = options.RenewalMarkupMax
		}
		return domain.RenewalCost.Add(markup).Round(2)
	default:
		return options.RenewalPrice
	}
}

// Renewed records a domain's expiry date moving forward and, when renewal billing is on, sends a
// charge for the years added to the client's next invoice. It runs once per new expiry date, so a
// later sync that sees the same date again bills nothing.
func Renewed(ctx context.Context, domain Domain, from *date.Date) (*Renewal, error) {
	if domain.ExcludedAt != nil || from == nil || from.IsZero() || domain.ExpiresOn == nil || !domain.ExpiresOn.After(*from) {
		return nil, nil
	}
	exists, err := model.Query[Renewal]().WhereEq("domain_id", domain.ID).WhereEq("expires_on", *domain.ExpiresOn).Exists(ctx)
	if err != nil || exists {
		return nil, err
	}
	options, err := currentOptions(ctx)
	if err != nil {
		return nil, err
	}
	years := renewalYears(*from, *domain.ExpiresOn)
	price := yearlyPrice(domain, options)
	renewal := Renewal{
		DomainID: domain.ID, ClientID: domain.ClientID, FromDate: from, ExpiresOn: *domain.ExpiresOn, Years: years,
		Amount: price.Mul(numeric.FromInt(int64(years))),
	}
	skip := func(reason string) { renewal.Skipped = &reason }
	switch {
	case !options.BillRenewals:
		skip("Renewal billing is off")
	case !domain.BillRenewals:
		skip("Not billed for this domain")
	case domain.ClientID == nil:
		skip("No client assigned")
	case price.Sign() <= 0:
		skip("No renewal price set")
	}

	err = db.Transaction(ctx, func(ctx context.Context) error {
		if renewal.Skipped == nil {
			item, err := billing.Record(ctx, billing.NewItem{
				ClientID: *domain.ClientID,
				Source:   "domains",
				Description: fmt.Sprintf("Domain renewal: %s (%s, through %s)",
					domain.Name, pluralYears(years), domain.ExpiresOn.Format("Jan 2, 2006")),
				Quantity:  numeric.FromInt(int64(years)),
				UnitPrice: price,
			})
			if err != nil {
				return err
			}
			renewal.BillableID = &item.ID
		}

		return model.Create(ctx, &renewal)
	})
	if err != nil {
		return nil, err
	}

	return &renewal, event.Dispatch(ctx, DomainRenewed{Domain: domain, Renewal: renewal})
}

// parseMoney reads an amount typed on a form. Blank is nil; a negative or unreadable amount isn't ok.
func parseMoney(text string) (*numeric.Decimal, bool) {
	text = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), "$"))
	if text == "" {
		return nil, true
	}
	amount, err := numeric.Parse(text)
	if err != nil || amount.Sign() < 0 {
		return nil, false
	}
	amount = amount.Round(2)

	return &amount, true
}

func pluralYears(n int) string {
	if n == 1 {
		return "1 year"
	}

	return fmt.Sprintf("%d years", n)
}
