package backoffice

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"unicode"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/numeric"
	"go.laravel.com/web"
)

// genericWords are words in cost names too common to match a bank description on their own.
var genericWords = []string{
	"monthly", "yearly", "annual", "renewal", "subscription", "domain", "domains", "hosting", "server", "droplet", "backup",
	"backups", "business", "account", "license", "licenses", "phone", "email", "service", "services", "plan", "basic",
	"standard", "premium", "storage", "snapshots", "insurance",
}

// fileTransactions decides new transactions: a rule whose pattern the description contains wins;
// otherwise a charge whose description names a Running cost's vendor and whose amount is within
// 10% (or a dollar) of it is filed as business under that cost. The rest wait for a person.
func fileTransactions(ctx context.Context, ids []int64) error {
	query := model.Query[BankTransaction]().WhereEq("review", string(Unreviewed)).WhereNe("status", "void")
	if ids != nil {
		query = query.WhereIn("id", anySlice(ids))
	}
	waiting, err := query.Get(ctx)
	if err != nil || len(waiting) == 0 {
		return err
	}
	rules, err := model.Query[BankRule]().OrderBy("id").Get(ctx)
	if err != nil {
		return err
	}
	costs, err := model.Query[Cost]().With("account").WhereEq("status", string(Running)).Get(ctx)
	if err != nil {
		return err
	}

	now := date.Now(ctx)
	for _, transaction := range waiting {
		values := db.Values{"updated_at": now}
		if rule, ok := ruleFor(rules, transaction.Description); ok {
			values["review"], values["cost_id"], values["matched_by"] = string(rule.Review), rule.CostID, "rule"
		} else if !transaction.Out() {
			continue
		} else if cost, ok := costFor(costs, transaction); ok {
			values["review"], values["cost_id"], values["matched_by"] = string(Business), cost.ID, "auto"
		} else {
			continue
		}
		if _, err := db.Table("backoffice_bank_transactions").WhereEq("id", transaction.ID).Update(ctx, values); err != nil {
			return err
		}
	}

	return nil
}

func ruleFor(rules []BankRule, description string) (BankRule, bool) {
	text := strings.ToLower(description)
	for _, rule := range rules {
		if pattern := strings.ToLower(strings.TrimSpace(rule.Pattern)); pattern != "" && strings.Contains(text, pattern) {
			return rule, true
		}
	}

	return BankRule{}, false
}

// costFor is the Running cost a charge most likely pays: named in the description, closest in amount.
func costFor(costs []Cost, transaction BankTransaction) (Cost, bool) {
	text := squash(transaction.Description)
	paid := transaction.Amount.Neg()
	var best Cost
	var bestGap numeric.Decimal
	found := false
	for _, cost := range costs {
		if cost.Amount.Sign() <= 0 || !names(cost, text) {
			continue
		}
		gap := paid.Sub(cost.Amount).Abs()
		allowed := cost.Amount.Div(numeric.FromInt(10), 2)
		if allowed.Cmp(numeric.FromInt(1)) < 0 {
			allowed = numeric.FromInt(1)
		}
		if gap.Cmp(allowed) > 0 {
			continue
		}
		if !found || gap.Cmp(bestGap) < 0 {
			best, bestGap, found = cost, gap, true
		}
	}

	return best, found
}

// names says whether a squashed description mentions the cost's vendor or a distinctive word of its name.
func names(cost Cost, text string) bool {
	if cost.Account != nil {
		if vendor := squash(cost.Account.Name); len(vendor) >= 4 && strings.Contains(text, vendor) {
			return true
		}
	}
	for _, word := range strings.Fields(strings.ToLower(cost.Name)) {
		word = squash(word)
		if len(word) >= 5 && !slices.Contains(genericWords, word) && strings.Contains(text, word) {
			return true
		}
	}

	return false
}

// squash lowercases text and keeps only letters and digits, so "DIGITALOCEAN.COM" holds "digitalocean".
func squash(text string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(text) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			out.WriteRune(r)
		}
	}

	return out.String()
}

// MerchantOf guesses the merchant part of a bank description, for a rule: its first words, leaving
// out reference numbers.
func MerchantOf(description string) string {
	words := []string{}
	for _, word := range strings.Fields(description) {
		if strings.ContainsFunc(word, unicode.IsDigit) || strings.Contains(word, "*") && len(words) > 0 {
			break
		}
		words = append(words, strings.Trim(word, "*#.,"))
		if len(words) == 2 {
			break
		}
	}
	merchant := strings.TrimSpace(strings.Join(words, " "))
	if merchant == "" {
		merchant = strings.TrimSpace(description)
	}

	return strings.ToLower(truncate(merchant, 100))
}

// ReviewDecision is what a person decided about some transactions.
type ReviewDecision struct {
	IDs    []int64
	Review Review
	// CostID files business charges under a budget line. It's ignored for other reviews.
	CostID *int64
	// RememberAs, when set, saves a rule so later transactions whose description contains it are
	// decided the same way, and applies it to those still waiting.
	RememberAs string
}

// ReviewTransactions saves a decision, and the rule it asks for. It returns how many transactions changed.
func ReviewTransactions(ctx context.Context, decision ReviewDecision) (int, error) {
	if !slices.Contains(reviews, string(decision.Review)) {
		return 0, &web.Error{Status: http.StatusUnprocessableEntity, Message: "Review must be business, personal, ignored, or unreviewed."}
	}
	costID := decision.CostID
	if decision.Review != Business || (costID != nil && *costID == 0) {
		costID = nil
	}
	if costID != nil {
		if _, err := model.Query[Cost]().Find(ctx, *costID); err != nil {
			if db.IsNotFound(err) {
				return 0, &web.Error{Status: http.StatusUnprocessableEntity, Message: "That cost doesn't exist."}
			}
			return 0, err
		}
	}
	pattern := strings.ToLower(strings.TrimSpace(decision.RememberAs))
	if pattern != "" && decision.Review == Unreviewed {
		return 0, &web.Error{Status: http.StatusUnprocessableEntity, Message: "A rule needs a decision: business, personal, or ignored."}
	}

	changed := 0
	err := db.Transaction(ctx, func(ctx context.Context) error {
		matchedBy := any("staff")
		if decision.Review == Unreviewed {
			matchedBy = nil
		}
		if len(decision.IDs) > 0 {
			count, err := db.Table("backoffice_bank_transactions").WhereIn("id", anySlice(decision.IDs)).Update(ctx, db.Values{
				"review": string(decision.Review), "cost_id": costID, "matched_by": matchedBy, "updated_at": date.Now(ctx),
			})
			if err != nil {
				return err
			}
			changed = int(count)
		}
		if pattern == "" {
			return nil
		}
		now := date.Now(ctx)
		if err := db.Table("backoffice_bank_rules").Insert(ctx, db.Values{
			"pattern": truncate(pattern, 255), "review": string(decision.Review), "cost_id": costID, "created_at": now, "updated_at": now,
		}); err != nil {
			return err
		}
		before, err := model.Query[BankTransaction]().WhereEq("review", string(Unreviewed)).Count(ctx)
		if err != nil {
			return err
		}
		if err := fileTransactions(ctx, nil); err != nil {
			return err
		}
		after, err := model.Query[BankTransaction]().WhereEq("review", string(Unreviewed)).Count(ctx)
		changed += before - after

		return err
	})
	if err != nil {
		return changed, err
	}

	return changed, bankChanged(ctx)
}

// RemoveBankRule deletes a rule. Transactions it already decided keep their decision.
func RemoveBankRule(ctx context.Context, rule BankRule) error {
	rule.Cost = nil
	return model.Delete(ctx, &rule)
}

// waitingCount is how many charges wait for a person to say whether they're business or personal.
func waitingCount(ctx context.Context) (int, error) {
	return model.Query[BankTransaction]().WhereEq("review", string(Unreviewed)).Where("amount", "<", 0).WhereNe("status", "void").Count(ctx)
}

// ActualMonth compares one month's budget with what left the bank for the business.
type ActualMonth struct {
	Month string `json:"month"`
	// Budgeted is what Running costs were due to charge that month.
	Budgeted numeric.Decimal `json:"budgeted"`
	// Spent is every business charge, matched to a cost or not.
	Spent numeric.Decimal `json:"spent"`
	// Unbudgeted is the part of Spent with no cost line.
	Unbudgeted numeric.Decimal `json:"unbudgeted"`
	// Waiting counts charges nobody has called business or personal yet, so Spent may be short.
	Waiting int `json:"waiting"`
}

// Actuals compares the last months, this one included, oldest first.
func Actuals(ctx context.Context, months int) ([]ActualMonth, error) {
	today := date.Today(ctx)
	first := date.Date{Year: today.Year, Month: today.Month, Day: 1}.AddMonths(-(months - 1))
	transactions, err := model.Query[BankTransaction]().Where("amount", "<", 0).WhereNe("status", "void").
		Where("transacted_on", ">=", first).Get(ctx)
	if err != nil {
		return nil, err
	}
	costs, err := model.Query[Cost]().WhereEq("status", string(Running)).Get(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]ActualMonth, months)
	zero := numeric.FromInt(0)
	for i := range out {
		start := first.AddMonths(i)
		month := ActualMonth{Month: start.Format("2006-01"), Budgeted: zero, Spent: zero, Unbudgeted: zero}
		for _, cost := range costs {
			month.Budgeted = month.Budgeted.Add(budgetedIn(cost, start))
		}
		month.Budgeted = month.Budgeted.Round(2)
		out[i] = month
	}
	for _, transaction := range transactions {
		i := monthIndex(transaction.TransactedOn) - monthIndex(first)
		if i < 0 || i >= months {
			continue
		}
		switch transaction.Review {
		case Business:
			out[i].Spent = out[i].Spent.Add(transaction.Amount.Neg())
			if transaction.CostID == nil {
				out[i].Unbudgeted = out[i].Unbudgeted.Add(transaction.Amount.Neg())
			}
		case Unreviewed:
			out[i].Waiting++
		}
	}

	return out, nil
}

// budgetedIn is what a Running cost was due to charge in a past or current month. Unlike chargeIn,
// a yearly cost whose stored date is ahead still charged twelve months before it.
func budgetedIn(cost Cost, start date.Date) numeric.Decimal {
	if cost.Cadence == Yearly && cost.NextChargeOn != nil {
		if cost.StartsOn != nil && monthIndex(*cost.StartsOn) > monthIndex(start) {
			return numeric.FromInt(0)
		}
		if (monthIndex(*cost.NextChargeOn)-monthIndex(start))%12 == 0 {
			return cost.Amount
		}
		return numeric.FromInt(0)
	}

	return chargeIn(cost, start)
}

// BankSummary is the bank side of the budget: what's in the linked accounts, how the last months'
// business spending compared with the budget, and what waits for review.
type BankSummary struct {
	// Cash is the total balance of active cash accounts, such as checking and savings.
	Cash     numeric.Decimal  `json:"cash"`
	Accounts []map[string]any `json:"accounts"`
	Actuals  []ActualMonth    `json:"actuals"`
	Waiting  int              `json:"waiting"`
	Stripe   *StripeSnapshot  `json:"stripe"`
}

// ActualMonths is how many months the budget compares with the bank.
const ActualMonths = 6

// SummarizeBank is the bank side of the budget, or nil when no bank was ever linked.
func SummarizeBank(ctx context.Context) (*BankSummary, error) {
	linked, err := model.Query[BankAccount]().OrderBy("institution").Get(ctx)
	if err != nil || len(linked) == 0 {
		return nil, err
	}
	summary := BankSummary{Cash: numeric.FromInt(0), Accounts: make([]map[string]any, len(linked))}
	for i, account := range linked {
		summary.Accounts[i] = bankAccountRow(account)
		if account.Status == "active" && account.Category == "cash" && account.Balance != nil {
			summary.Cash = summary.Cash.Add(*account.Balance)
		}
	}
	if summary.Actuals, err = Actuals(ctx, ActualMonths); err != nil {
		return nil, err
	}
	if summary.Waiting, err = waitingCount(ctx); err != nil {
		return nil, err
	}
	summary.Stripe, err = CurrentStripeSnapshot(ctx)

	return &summary, err
}
