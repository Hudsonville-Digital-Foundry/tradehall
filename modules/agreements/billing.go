package agreements

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/numeric"

	"tradehall/core/activity"
	"tradehall/core/billing"
	"tradehall/core/catalog"
	"tradehall/core/models"
	"tradehall/modules/invoicing"
)

// Terms are what an agreement sells: everything on its form.
type Terms struct {
	PlanID        *int64
	Name          string
	Pricing       Pricing
	Price         numeric.Decimal
	Quantity      int
	IncludedHours numeric.Decimal
	StartsOn      date.Date
	EndsOn        *date.Date
	Notes         *string
	Lines         []LineTerms
}

type LineTerms struct {
	Description string
	Quantity    numeric.Decimal
	UnitPrice   numeric.Decimal
}

// ErrAlreadyBilled is returned when a change would move the start of an agreement that has billed.
var ErrAlreadyBilled = errors.New("an agreement that has billed keeps its start date")

// Start puts a client on an agreement. The first month bills on the start date.
func Start(ctx context.Context, clientID int64, terms Terms, by *models.User) (Agreement, error) {
	agreement := Agreement{ClientID: clientID}
	terms.apply(&agreement)
	agreement.NextBillOn = nextBillOn(agreement)

	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := model.Create(ctx, &agreement); err != nil {
			return err
		}
		if err := saveLines(ctx, &agreement, terms.Lines); err != nil {
			return err
		}
		if err := record(ctx, agreement, by, fmt.Sprintf("Started the %s agreement, %s a month from %s.",
			agreement.Name, money(agreement.MonthlyAmount()), agreement.StartsOn.Format("January 2, 2006"))); err != nil {
			return err
		}

		return catalog.Publish(ctx, "agreements.agreement_started", &agreement.ClientID, payload(ctx, agreement))
	})

	return agreement, err
}

// Change saves new terms. They apply from the next bill; months already billed stay as they were.
func Change(ctx context.Context, agreement *Agreement, terms Terms, by *models.User) error {
	if agreement.BilledCount > 0 && terms.StartsOn.String() != agreement.StartsOn.String() {
		return ErrAlreadyBilled
	}
	before := payload(ctx, *agreement)["agreement"]
	// model.Update saves only what differs from the struct, so the new terms go on a copy first.
	changed := *agreement
	terms.apply(&changed)

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := model.Update(ctx, agreement, db.Values{
			"plan_id": changed.PlanID, "name": changed.Name, "pricing": changed.Pricing, "price": changed.Price,
			"quantity": changed.Quantity, "included_hours": changed.IncludedHours, "starts_on": changed.StartsOn,
			"ends_on": changed.EndsOn, "notes": changed.Notes, "next_bill_on": nextBillOn(changed),
		}); err != nil {
			return err
		}
		if _, err := model.Query[AgreementLine]().WhereEq("agreement_id", agreement.ID).Delete(ctx); err != nil {
			return err
		}
		if err := saveLines(ctx, agreement, terms.Lines); err != nil {
			return err
		}
		if err := record(ctx, *agreement, by, fmt.Sprintf("Changed the %s agreement to %s a month.",
			agreement.Name, money(agreement.MonthlyAmount()))); err != nil {
			return err
		}
		data := payload(ctx, *agreement)
		data["before"] = before

		return catalog.Publish(ctx, "agreements.agreement_changed", &agreement.ClientID, data)
	})
}

// End stops an agreement after the given day. A month that started on or before it has billed already.
func End(ctx context.Context, agreement *Agreement, on date.Date, by *models.User) error {
	ending := *agreement
	ending.EndsOn = &on

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := model.Update(ctx, agreement, db.Values{"ends_on": on, "next_bill_on": nextBillOn(ending)}); err != nil {
			return err
		}
		if err := record(ctx, *agreement, by, fmt.Sprintf("Ended the %s agreement on %s.", agreement.Name, on.Format("January 2, 2006"))); err != nil {
			return err
		}

		return catalog.Publish(ctx, "agreements.agreement_ended", &agreement.ClientID, payload(ctx, *agreement))
	})
}

func (t Terms) apply(agreement *Agreement) {
	agreement.PlanID, agreement.Name, agreement.Pricing, agreement.Price = t.PlanID, strings.TrimSpace(t.Name), t.Pricing, t.Price
	agreement.Quantity, agreement.IncludedHours = max(t.Quantity, 1), t.IncludedHours
	agreement.StartsOn, agreement.EndsOn, agreement.Notes = t.StartsOn, t.EndsOn, t.Notes
	if t.Pricing == Flat {
		agreement.Quantity = 1
	}
	agreement.Lines = nil
	for _, line := range t.Lines {
		agreement.Lines = append(agreement.Lines, AgreementLine{Description: line.Description, Quantity: line.Quantity, UnitPrice: line.UnitPrice})
	}
}

func saveLines(ctx context.Context, agreement *Agreement, lines []LineTerms) error {
	agreement.Lines = make([]AgreementLine, 0, len(lines))
	for _, line := range lines {
		saved := AgreementLine{AgreementID: agreement.ID, Description: strings.TrimSpace(line.Description), Quantity: line.Quantity, UnitPrice: line.UnitPrice}
		if err := model.Create(ctx, &saved); err != nil {
			return err
		}
		agreement.Lines = append(agreement.Lines, saved)
	}

	return nil
}

// nextBillOn is the start of the next month to bill, or nil once the agreement has ended.
func nextBillOn(agreement Agreement) *date.Date {
	next, _ := agreement.period(agreement.BilledCount)
	if agreement.EndsOn != nil && next.After(*agreement.EndsOn) {
		return nil
	}

	return &next
}

func record(ctx context.Context, agreement Agreement, by *models.User, description string) error {
	entry := activity.Entry{
		ClientID: agreement.ClientID, Module: "agreements", Description: description,
		URL: fmt.Sprintf("/agreements/%d", agreement.ID),
	}
	if by != nil {
		entry.UserID = &by.ID
	}
	_, err := activity.Record(ctx, entry)

	return err
}

// Usage is the support time logged for a client that no invoice has billed yet: this month's hours.
type Usage struct {
	Hours   numeric.Decimal `json:"hours"`
	Covered numeric.Decimal `json:"covered"`
	Over    numeric.Decimal `json:"over"`
	credit  numeric.Decimal
	// rate is the hourly rate of every covered hour, or nil when the covered hours had different rates.
	rate *numeric.Decimal
}

func usageOf(items []models.BillableItem, included numeric.Decimal) Usage {
	zero := numeric.FromInt(0)
	usage := Usage{Hours: zero, Covered: zero, Over: zero, credit: zero}
	sameRate := true
	for _, item := range items {
		if item.Source != "timesheets" {
			continue
		}
		usage.Hours = usage.Hours.Add(item.Quantity)
		take := included.Sub(usage.Covered)
		if take.Cmp(item.Quantity) > 0 {
			take = item.Quantity
		}
		if take.Sign() <= 0 {
			continue
		}
		usage.Covered = usage.Covered.Add(take)
		usage.credit = usage.credit.Add(take.Mul(item.UnitPrice))
		if usage.rate == nil {
			rate := item.UnitPrice
			usage.rate = &rate
		} else if !usage.rate.Equal(item.UnitPrice) {
			sameRate = false
		}
	}
	if !sameRate {
		usage.rate = nil
	}
	usage.Over = usage.Hours.Sub(usage.Covered)

	return usage
}

// CurrentUsage is the client's unbilled support hours against what the agreement includes.
func CurrentUsage(ctx context.Context, agreement Agreement) (Usage, error) {
	items, err := billing.Unbilled(ctx, agreement.ClientID)
	if err != nil {
		return Usage{}, err
	}

	return usageOf(items, agreement.IncludedHours), nil
}

// BillDue bills every agreement whose next month starts on or before today, catching up on
// missed months, and returns the bills.
func BillDue(ctx context.Context, today date.Date) ([]Bill, error) {
	due, err := model.Query[Agreement]().With("lines").WhereNotNull("next_bill_on").
		Where("next_bill_on", "<=", today).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	bills := []Bill{}
	for _, agreement := range due {
		for agreement.NextBillOn != nil && !agreement.NextBillOn.After(today) {
			bill, err := billNext(ctx, &agreement)
			if err != nil {
				return bills, err
			}
			bills = append(bills, bill)
		}
	}

	return bills, nil
}

// billNext bills the agreement's next month on one invoice: the plan, its add-ons, the client's
// unbilled support hours, and a credit for the hours the plan includes.
func billNext(ctx context.Context, agreement *Agreement) (Bill, error) {
	start, end := agreement.period(agreement.BilledCount)
	month := periodLabel(start, end)
	var bill Bill

	err := db.Transaction(ctx, func(ctx context.Context) error {
		unbilled, err := billing.Unbilled(ctx, agreement.ClientID)
		if err != nil {
			return err
		}
		usage := usageOf(unbilled, agreement.IncludedHours)

		description := fmt.Sprintf("%s, %s", agreement.Name, month)
		if unit := agreement.Pricing.Unit(); unit != "" {
			description = fmt.Sprintf("%s, %s (per %s)", agreement.Name, month, unit)
		}
		items := []billing.NewItem{{
			ClientID: agreement.ClientID, Source: "agreements", Description: description,
			Quantity: numeric.FromInt(int64(agreement.Units())), UnitPrice: agreement.Price,
		}}
		for _, line := range agreement.Lines {
			items = append(items, billing.NewItem{
				ClientID: agreement.ClientID, Source: "agreements", Description: line.Description + ", " + month,
				Quantity: line.Quantity, UnitPrice: line.UnitPrice,
			})
		}
		if usage.Covered.Sign() > 0 {
			credit := billing.NewItem{
				ClientID: agreement.ClientID, Source: "agreements",
				Description: fmt.Sprintf("Support hours included in %s (%s of %s)", agreement.Name, trim(usage.Covered), hours(agreement.IncludedHours)),
				Quantity:    numeric.FromInt(1), UnitPrice: usage.credit.Neg().Round(2),
			}
			if usage.rate != nil {
				credit.Quantity, credit.UnitPrice = usage.Covered, usage.rate.Neg()
			}
			items = append(items, credit)
		}
		for _, item := range items {
			if _, err := billing.Record(ctx, item); err != nil {
				return err
			}
		}

		bill = Bill{
			AgreementID: agreement.ID, PeriodStart: start, PeriodEnd: end, Amount: agreement.MonthlyAmount(),
			HoursUsed: usage.Hours, HoursCovered: usage.Covered, Credit: usage.credit.Round(2),
		}
		if err := model.Create(ctx, &bill); err != nil {
			return err
		}
		billed := *agreement
		billed.BilledCount++
		if err := model.Update(ctx, agreement, db.Values{"billed_count": billed.BilledCount, "next_bill_on": nextBillOn(billed)}); err != nil {
			return err
		}

		invoice, err := invoicing.InvoiceUnbilled(ctx, agreement.ClientID, start, start.AddDays(30))
		if err != nil {
			return err
		}
		if invoice != nil {
			if err := model.Update(ctx, &bill, db.Values{"invoice_id": invoice.ID, "invoice_number": invoice.Number}); err != nil {
				return err
			}
		}

		data := payload(ctx, *agreement)
		data["bill"] = bill

		return catalog.Publish(ctx, "agreements.agreement_billed", &agreement.ClientID, data)
	})

	return bill, err
}

func periodLabel(start, end date.Date) string {
	if start.Format("02") == "01" && end.AddDays(1).Format("02") == "01" {
		return start.Format("January 2006")
	}
	if start.Format("2006") == end.Format("2006") {
		return start.Format("Jan 2") + " to " + end.Format("Jan 2, 2006")
	}

	return start.Format("Jan 2, 2006") + " to " + end.Format("Jan 2, 2006")
}

func payload(ctx context.Context, agreement Agreement) map[string]any {
	return map[string]any{"agreement": map[string]any{
		"id": agreement.ID, "client_id": agreement.ClientID, "plan_id": agreement.PlanID, "name": agreement.Name,
		"pricing": agreement.Pricing, "price": agreement.Price, "quantity": agreement.Quantity,
		"included_hours": agreement.IncludedHours, "starts_on": agreement.StartsOn, "ends_on": agreement.EndsOn,
		"next_bill_on": agreement.NextBillOn, "monthly_amount": agreement.MonthlyAmount(),
		"status": agreement.Status(date.Today(ctx)),
	}}
}

func money(amount numeric.Decimal) string {
	return "$" + amount.Round(2).String()
}

func trim(n numeric.Decimal) string {
	text := n.Round(2).String()
	if strings.Contains(text, ".") {
		text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
	}

	return text
}

func hours(n numeric.Decimal) string {
	text := trim(n)
	if text == "1" {
		return "1 hour"
	}

	return text + " hours"
}

// MonthlyRevenue is what the agreements billing today bring in each month, from the clients
// whose agreements the user may see.
func MonthlyRevenue(ctx context.Context, user *models.User) (numeric.Decimal, error) {
	visible, err := visibleAgreements(ctx, user, viewAgreements)
	if err != nil {
		return numeric.Decimal{}, err
	}
	active, err := model.Query[Agreement]().Scope(visible).With("lines").WhereNotNull("next_bill_on").Get(ctx)
	if err != nil {
		return numeric.Decimal{}, err
	}
	today := date.Today(ctx)
	total := numeric.FromInt(0)
	for _, agreement := range active {
		if agreement.IsActive(today) {
			total = total.Add(agreement.MonthlyAmount())
		}
	}

	return total.Round(2), nil
}

type billCommand struct{}

func (*billCommand) Name() string        { return "agreements:bill" }
func (*billCommand) Description() string { return "Bill every agreement whose next month starts today" }

func (*billCommand) Run(ctx context.Context, out *console.Console) error {
	bills, err := BillDue(ctx, date.Today(ctx))
	if err != nil {
		return err
	}
	out.Info(fmt.Sprintf("Billed %d agreement month(s).", len(bills)))

	return nil
}

// ErrNoSuchLine is returned by SetSeats when the agreement has no add-on with that description.
var ErrNoSuchLine = errors.New("the agreement has no add-on with that description")

// ErrFlatPrice is returned by SetSeats for a user count on an agreement with a flat price.
var ErrFlatPrice = errors.New("the agreement has a flat price, so it has no user count")

// Seats is how many an agreement bills of something another module counts, such as Microsoft 365
// licenses: the user or device count when line is empty, or the quantity of the add-on whose
// description matches line.
func Seats(ctx context.Context, agreementID int64, line string) (Agreement, int, error) {
	agreement, err := model.Query[Agreement]().With("lines").Find(ctx, agreementID)
	if err != nil {
		return agreement, 0, err
	}
	if line == "" {
		if agreement.Pricing == Flat {
			return agreement, 0, ErrFlatPrice
		}
		return agreement, agreement.Quantity, nil
	}
	for _, l := range agreement.Lines {
		if strings.EqualFold(strings.TrimSpace(l.Description), strings.TrimSpace(line)) {
			return agreement, int(l.Quantity.Round(0).Float64()), nil
		}
	}

	return agreement, 0, ErrNoSuchLine
}

// SetSeats changes what an agreement bills of something another module counts, from the next
// bill, and says whether it changed anything. See Seats for what line names.
func SetSeats(ctx context.Context, agreementID int64, line string, seats int, by *models.User) (bool, error) {
	agreement, current, err := Seats(ctx, agreementID, line)
	if err != nil || current == seats {
		return false, err
	}
	terms := termsOf(agreement)
	if line == "" {
		terms.Quantity = max(seats, 1)
	} else {
		for i, l := range terms.Lines {
			if strings.EqualFold(strings.TrimSpace(l.Description), strings.TrimSpace(line)) {
				terms.Lines[i].Quantity = numeric.FromInt(int64(seats))
			}
		}
	}

	return true, Change(ctx, &agreement, terms, by)
}

// Active is a client's agreements that haven't ended, with their add-ons.
func Active(ctx context.Context, clientID int64) ([]Agreement, error) {
	today := date.Today(ctx)

	return model.Query[Agreement]().With("lines").WhereEq("client_id", clientID).
		WhereGroup(func(q *model.Builder[Agreement]) *model.Builder[Agreement] {
			return q.WhereNull("ends_on").OrWhere("ends_on", ">=", today)
		}).OrderBy("name").Get(ctx)
}
