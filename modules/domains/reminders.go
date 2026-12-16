package domains

import (
	"context"
	"fmt"
	"slices"

	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/model"
	"go.laravel.com/numeric"

	"tradehall/core/settings"
)

const settingsKey = "domains.settings"

// Options are what an owner changes in Settings > Domains.
type Options struct {
	// ReminderDays are the days before expiry that renewal reminders fire, such as 30, 14, and 7.
	ReminderDays []int `json:"reminder_days"`
	// PortalFields are the sections a newly found domain shows its client.
	PortalFields []string `json:"portal_fields"`
	// BillRenewals sends a charge to the client's next invoice when a domain's expiry moves forward.
	BillRenewals bool `json:"bill_renewals"`
	// RenewalPrice is what a client pays a year for a domain with no price or cost of its own.
	RenewalPrice numeric.Decimal `json:"renewal_price"`
	// RenewalMarkup is the percent added to a domain's registrar cost.
	RenewalMarkup numeric.Decimal `json:"renewal_markup"`
	// RenewalMarkupMax caps the markup on one domain-year, so a premium domain isn't overcharged. Zero is no cap.
	RenewalMarkupMax numeric.Decimal `json:"renewal_markup_max"`
}

func defaultOptions() Options {
	return Options{ReminderDays: []int{60, 30, 14, 7, 1}, PortalFields: []string{ShowRegistration, ShowNameservers}}
}

func currentOptions(ctx context.Context) (Options, error) {
	stored, ok, err := settings.Get[Options](ctx, settingsKey)
	if err != nil || !ok {
		return defaultOptions(), err
	}
	if stored.ReminderDays == nil {
		stored.ReminderDays = []int{}
	}
	if stored.PortalFields == nil {
		stored.PortalFields = []string{}
	}

	return stored, nil
}

// SaveOptions stores what an owner chose in Settings > Domains.
func SaveOptions(ctx context.Context, options Options) error {
	return settings.Put(ctx, settingsKey, options)
}

func defaultPortalFields() []string {
	return defaultOptions().PortalFields
}

// Remind fires DomainExpiring once for each reminder threshold a domain's expiry crosses, and
// DomainExpired once after it passes. A domain first seen with 5 days left fires the 7 day
// reminder, not every larger one. A renewal moves the expiry date, which starts the reminders
// over. Returns how many fired.
func Remind(ctx context.Context) (int, error) {
	options, err := currentOptions(ctx)
	if err != nil {
		return 0, err
	}
	thresholds := slices.Sorted(slices.Values(options.ReminderDays))

	domains, err := model.Query[Domain]().Scope(managed).WhereNotNull("expires_on").WhereNull("missing_since").OrderBy("expires_on").Get(ctx)
	if err != nil {
		return 0, err
	}

	today := date.Today(ctx)
	fired := 0
	for _, domain := range domains {
		left, ok := domain.DaysLeft(today)
		if !ok {
			continue
		}

		threshold := -1
		if left < 0 {
			threshold = 0
		} else {
			for _, t := range thresholds {
				if t >= left {
					threshold = t
					break
				}
			}
		}
		if threshold < 0 {
			continue
		}

		first, err := remember(ctx, domain, threshold)
		if err != nil {
			return fired, err
		}
		if !first {
			continue
		}
		if threshold == 0 {
			err = event.Dispatch(ctx, DomainExpired{Domain: domain})
		} else {
			err = event.Dispatch(ctx, DomainExpiring{Domain: domain, DaysLeft: left, Threshold: threshold})
		}
		if err != nil {
			return fired, err
		}
		fired++
	}

	return fired, nil
}

// remember records a reminder, reporting false when it was already sent.
func remember(ctx context.Context, domain Domain, days int) (bool, error) {
	exists, err := model.Query[Reminder]().
		WhereEq("domain_id", domain.ID).WhereEq("expires_on", *domain.ExpiresOn).WhereEq("days", days).
		Exists(ctx)
	if err != nil || exists {
		return false, err
	}
	err = model.Create(ctx, &Reminder{DomainID: domain.ID, ExpiresOn: *domain.ExpiresOn, Days: days})
	if db.IsUniqueViolation(err) {
		return false, nil
	}

	return err == nil, err
}

type remindCommand struct{}

func (*remindCommand) Name() string { return "domains:remind" }
func (*remindCommand) Description() string {
	return "Fire renewal reminder events for domains nearing their expiry date"
}

func (*remindCommand) Run(ctx context.Context, out *console.Console) error {
	fired, err := Remind(ctx)
	if err != nil {
		return err
	}
	out.Info(fmt.Sprintf("Sent %d domain reminders.", fired))

	return nil
}
