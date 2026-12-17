package backoffice

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/numeric"
	"go.laravel.com/web"

	"tradehall/core/catalog"
	"tradehall/core/settings"
	"tradehall/modules/stripe"
)

// balanceEvery is how often a sync asks Stripe for a fresh balance. Stripe charges for each one.
const balanceEvery = 20 * time.Hour

// maxTransactionPages bounds one sync's reading, 100 transactions a page.
const maxTransactionPages = 50

// BankLink is what the browser needs to open Stripe's bank sign-in.
type BankLink struct {
	ClientSecret   string `json:"client_secret"`
	PublishableKey string `json:"publishable_key"`
}

var errNoStripe = &web.Error{Status: http.StatusConflict, Message: "Connect Stripe in Settings > Integrations before linking a bank."}

// BankReady says what's missing before a bank can be linked, or "" when nothing is.
func BankReady(ctx context.Context) (string, error) {
	if !stripe.Ready(ctx) {
		return errNoStripe.Message, nil
	}
	options, err := CurrentOptions(ctx)
	if err != nil {
		return "", err
	}
	if options.StripePublishableKey == "" {
		return "Add your Stripe publishable key in Settings > Back office before linking a bank.", nil
	}

	return "", nil
}

// StartBankLink opens a Financial Connections session that asks for balances and transactions.
// The accounts belong to one Stripe customer that stands for the business.
func StartBankLink(ctx context.Context) (BankLink, error) {
	missing, err := BankReady(ctx)
	if err != nil {
		return BankLink{}, err
	}
	if missing != "" {
		return BankLink{}, &web.Error{Status: http.StatusConflict, Message: missing}
	}
	options, err := CurrentOptions(ctx)
	if err != nil {
		return BankLink{}, err
	}

	session, err := openSession(ctx, &options)
	var refused *stripe.Refused
	if errors.As(err, &refused) && strings.Contains(refused.Message, "No such customer") {
		options.StripeCustomerID = ""
		session, err = openSession(ctx, &options)
	}
	if err != nil {
		return BankLink{}, stripeFailure(err)
	}

	return BankLink{ClientSecret: session.String("client_secret"), PublishableKey: options.StripePublishableKey}, nil
}

func openSession(ctx context.Context, options *Options) (stripe.Object, error) {
	if options.StripeCustomerID == "" {
		customer, err := stripe.Post(ctx, "/customers", url.Values{
			"description":         {"Back office bank link"},
			"metadata[tradehall]": {"backoffice"},
		}, "")
		if err != nil {
			return nil, err
		}
		options.StripeCustomerID = customer.String("id")
		if err := SaveOptions(ctx, *options); err != nil {
			return nil, err
		}
	}

	return stripe.Post(ctx, "/financial_connections/sessions", url.Values{
		"account_holder[type]":     {"customer"},
		"account_holder[customer]": {options.StripeCustomerID},
		"permissions[]":            {"balances", "transactions"},
		"prefetch[]":               {"balances"},
		"filters[countries][]":     {"US"},
	}, "")
}

// FinishBankLink saves the accounts the person linked in a session, subscribes to their daily
// transaction refreshes, and syncs them.
func FinishBankLink(ctx context.Context, sessionID string) ([]BankAccount, error) {
	if !strings.HasPrefix(sessionID, "fcsess_") {
		return nil, &web.Error{Status: http.StatusUnprocessableEntity, Message: "That isn't a Stripe bank link session."}
	}
	session, err := stripe.Get(ctx, "/financial_connections/sessions/"+url.PathEscape(sessionID), nil)
	if err != nil {
		return nil, stripeFailure(err)
	}
	options, err := CurrentOptions(ctx)
	if err != nil {
		return nil, err
	}
	if holder := session.String("account_holder", "customer"); holder == "" || holder != options.StripeCustomerID {
		return nil, &web.Error{Status: http.StatusUnprocessableEntity, Message: "That bank link session belongs to someone else."}
	}

	data, _ := session.Get("accounts", "data").([]any)
	linked := make([]BankAccount, 0, len(data))
	for _, item := range data {
		object, ok := item.(map[string]any)
		if !ok {
			continue
		}
		account, err := saveBankAccount(ctx, stripe.Object(object))
		if err != nil {
			return linked, err
		}
		if _, err := stripe.Post(ctx, "/financial_connections/accounts/"+url.PathEscape(account.StripeID)+"/subscribe",
			url.Values{"features[]": {"transactions"}}, ""); err != nil {
			return linked, stripeFailure(err)
		}
		linked = append(linked, account)
	}
	for _, account := range linked {
		if err := SyncBankAccount(ctx, account); err != nil {
			return linked, err
		}
	}

	return linked, nil
}

// saveBankAccount adds or updates a linked account from Stripe's object.
func saveBankAccount(ctx context.Context, object stripe.Object) (BankAccount, error) {
	values := db.Values{
		"institution": orDefault(object.String("institution_name"), "Bank"),
		"name":        orDefault(object.String("display_name"), object.String("subcategory")),
		"last4":       blankNil(ptr(object.String("last4"))),
		"category":    orDefault(object.String("category"), "cash"),
		"status":      orDefault(object.String("status"), "active"),
		"updated_at":  date.Now(ctx),
	}
	if balance, asOf, ok := balanceOf(object); ok {
		values["balance"], values["balance_as_of"] = balance, asOf
	}
	stripeID := object.String("id")
	existing, err := model.Query[BankAccount]().WhereEq("stripe_id", stripeID).First(ctx)
	switch {
	case err == nil:
		if _, err := db.Table("backoffice_bank_accounts").WhereEq("id", existing.ID).Update(ctx, values); err != nil {
			return existing, err
		}

		return model.Query[BankAccount]().Find(ctx, existing.ID)
	case !db.IsNotFound(err):
		return BankAccount{}, err
	}
	values["stripe_id"], values["created_at"] = stripeID, values["updated_at"]
	id, err := db.Table("backoffice_bank_accounts").InsertGetID(ctx, values)
	if err != nil {
		return BankAccount{}, err
	}

	return model.Query[BankAccount]().Find(ctx, id)
}

// balanceOf reads the current balance in dollars and when the bank reported it.
func balanceOf(object stripe.Object) (numeric.Decimal, time.Time, bool) {
	cents, ok := object.Get("balance", "current", "usd").(float64)
	if !ok {
		return numeric.Decimal{}, time.Time{}, false
	}
	asOf, _ := object.Get("balance", "as_of").(float64)

	return numeric.New(int64(cents), 2), time.Unix(int64(asOf), 0).UTC(), true
}

// SyncAllBanks syncs every active linked account, then reads the Stripe balance and payouts.
func SyncAllBanks(ctx context.Context) error {
	accounts, err := model.Query[BankAccount]().WhereEq("status", "active").Get(ctx)
	if err != nil {
		return err
	}
	var failed []error
	for _, account := range accounts {
		if err := SyncBankAccount(ctx, account); err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", account.Name, err))
		}
	}
	if len(accounts) > 0 && stripe.Ready(ctx) {
		if err := syncStripeBalance(ctx); err != nil {
			failed = append(failed, err)
		}
	}

	return errors.Join(failed...)
}

// SyncBankAccount reads an account's status and balance, asks for a fresh balance once a day, reads
// transactions from refreshes it hasn't read yet, and files new ones by rule or budget line.
func SyncBankAccount(ctx context.Context, account BankAccount) error {
	err := syncBankAccount(ctx, account)
	values := db.Values{"sync_error": nil, "updated_at": date.Now(ctx)}
	if err != nil {
		values["sync_error"] = err.Error()
	} else {
		values["synced_at"] = date.Now(ctx)
	}
	if _, saveErr := db.Table("backoffice_bank_accounts").WhereEq("id", account.ID).Update(ctx, values); saveErr != nil {
		return saveErr
	}
	if liveErr := bankChanged(ctx); liveErr != nil {
		return liveErr
	}

	return err
}

func syncBankAccount(ctx context.Context, account BankAccount) error {
	path := "/financial_connections/accounts/" + url.PathEscape(account.StripeID)
	object, err := stripe.Get(ctx, path, nil)
	if err != nil {
		return stripeFailure(err)
	}
	account, err = saveBankAccount(ctx, object)
	if err != nil || account.Status != "active" {
		return err
	}

	now := date.Now(ctx)
	if account.BalanceAskedAt == nil || now.Sub(*account.BalanceAskedAt) >= balanceEvery {
		_, refreshErr := stripe.Post(ctx, path+"/refresh", url.Values{"features[]": {"balance"}}, "")
		var refused *stripe.Refused
		if refreshErr != nil && !errors.As(refreshErr, &refused) {
			return refreshErr
		}
		if _, err := db.Table("backoffice_bank_accounts").WhereEq("id", account.ID).Update(ctx, db.Values{"balance_asked_at": now}); err != nil {
			return err
		}
	}

	refresh := object.String("transaction_refresh", "id")
	if refresh == "" || (account.RefreshID != nil && *account.RefreshID == refresh) {
		return nil
	}
	added, err := readTransactions(ctx, account)
	if err != nil {
		return err
	}
	if _, err := db.Table("backoffice_bank_accounts").WhereEq("id", account.ID).Update(ctx, db.Values{"refresh_id": refresh}); err != nil {
		return err
	}
	if len(added) == 0 {
		return nil
	}
	if err := fileTransactions(ctx, added); err != nil {
		return err
	}

	return announceUnreviewed(ctx, account, added)
}

// readTransactions saves the transactions Stripe found since the last refresh read, and returns
// the IDs of those it hadn't seen before.
func readTransactions(ctx context.Context, account BankAccount) ([]int64, error) {
	query := url.Values{"account": {account.StripeID}, "limit": {"100"}}
	if account.RefreshID != nil {
		query.Set("transaction_refresh[after]", *account.RefreshID)
	}
	var added []int64
	for range maxTransactionPages {
		page, err := stripe.Get(ctx, "/financial_connections/transactions", query)
		if err != nil {
			return added, stripeFailure(err)
		}
		data, _ := page.Get("data").([]any)
		last := ""
		for _, item := range data {
			object, ok := item.(map[string]any)
			if !ok {
				continue
			}
			id, isNew, err := saveTransaction(ctx, account, stripe.Object(object))
			if err != nil {
				return added, err
			}
			if isNew {
				added = append(added, id)
			}
			last = stripe.Object(object).String("id")
		}
		if more, _ := page.Get("has_more").(bool); !more || last == "" {
			break
		}
		query.Set("starting_after", last)
	}

	return added, nil
}

func saveTransaction(ctx context.Context, account BankAccount, object stripe.Object) (int64, bool, error) {
	cents, _ := object.Get("amount").(float64)
	at, _ := object.Get("transacted_at").(float64)
	values := db.Values{
		"amount":        numeric.New(int64(cents), 2),
		"description":   truncate(orDefault(strings.TrimSpace(object.String("description")), "Transaction"), 500),
		"status":        orDefault(object.String("status"), "posted"),
		"transacted_on": date.Of(time.Unix(int64(at), 0).In(date.Now(ctx).Location())),
		"updated_at":    date.Now(ctx),
	}
	stripeID := object.String("id")
	existing, err := model.Query[BankTransaction]().WhereEq("stripe_id", stripeID).First(ctx)
	switch {
	case err == nil:
		_, err := db.Table("backoffice_bank_transactions").WhereEq("id", existing.ID).Update(ctx, values)
		return existing.ID, false, err
	case !db.IsNotFound(err):
		return 0, false, err
	}
	values["bank_account_id"], values["stripe_id"], values["review"], values["created_at"] = account.ID, stripeID, string(Unreviewed), values["updated_at"]
	id, err := db.Table("backoffice_bank_transactions").InsertGetID(ctx, values)

	return id, true, err
}

// announceUnreviewed tells automations when a sync left charges for someone to sort.
func announceUnreviewed(ctx context.Context, account BankAccount, added []int64) error {
	waiting, err := model.Query[BankTransaction]().WhereIn("id", anySlice(added)).WhereEq("review", string(Unreviewed)).
		Where("amount", "<", 0).WhereNe("status", "void").Count(ctx)
	if err != nil || waiting == 0 {
		return err
	}

	return catalog.Publish(ctx, "backoffice.bank_charges_to_review", nil, map[string]any{
		"bank_account": map[string]any{"id": account.ID, "institution": account.Institution, "name": account.Name, "last4": account.Last4},
		"new_charges":  waiting,
		"path":         "/backoffice/bank",
	})
}

// StripeSnapshot is the Stripe account's balance and latest payouts, read on each sync.
type StripeSnapshot struct {
	Available numeric.Decimal `json:"available"`
	Pending   numeric.Decimal `json:"pending"`
	Payouts   []Payout        `json:"payouts"`
	ReadAt    time.Time       `json:"read_at"`
}

// Payout is money Stripe sent, or is sending, to the bank.
type Payout struct {
	Amount    numeric.Decimal `json:"amount"`
	ArrivesOn date.Date       `json:"arrives_on"`
	Status    string          `json:"status"`
}

const stripeSnapshotKey = "backoffice.stripe_snapshot"

func syncStripeBalance(ctx context.Context) error {
	balance, err := stripe.Get(ctx, "/balance", nil)
	if err != nil {
		return stripeFailure(err)
	}
	payouts, err := stripe.Get(ctx, "/payouts", url.Values{"limit": {"5"}})
	if err != nil {
		return stripeFailure(err)
	}
	snapshot := StripeSnapshot{Available: usd(balance.Get("available")), Pending: usd(balance.Get("pending")), ReadAt: date.Now(ctx)}
	data, _ := payouts.Get("data").([]any)
	for _, item := range data {
		object := stripe.Object(asMap(item))
		cents, _ := object.Get("amount").(float64)
		arrives, _ := object.Get("arrival_date").(float64)
		snapshot.Payouts = append(snapshot.Payouts, Payout{
			Amount: numeric.New(int64(cents), 2), Status: object.String("status"),
			ArrivesOn: date.Of(time.Unix(int64(arrives), 0).In(date.Now(ctx).Location())),
		})
	}

	return settings.Put(ctx, stripeSnapshotKey, snapshot)
}

// CurrentStripeSnapshot is the last Stripe balance a sync read, if any.
func CurrentStripeSnapshot(ctx context.Context) (*StripeSnapshot, error) {
	snapshot, ok, err := settings.Get[StripeSnapshot](ctx, stripeSnapshotKey)
	if err != nil || !ok {
		return nil, err
	}

	return &snapshot, nil
}

// usd totals the US dollar amounts in a Stripe balance list.
func usd(list any) numeric.Decimal {
	total := numeric.FromInt(0)
	items, _ := list.([]any)
	for _, item := range items {
		object := stripe.Object(asMap(item))
		if object.String("currency") != "usd" {
			continue
		}
		cents, _ := object.Get("amount").(float64)
		total = total.Add(numeric.New(int64(cents), 2))
	}

	return total
}

// DisconnectBank stops Stripe reading an account. Its transactions stay for the budget's history.
func DisconnectBank(ctx context.Context, account BankAccount) error {
	_, err := stripe.Post(ctx, "/financial_connections/accounts/"+url.PathEscape(account.StripeID)+"/disconnect", nil, "")
	var refused *stripe.Refused
	if err != nil && !errors.As(err, &refused) {
		return err
	}
	_, err = db.Table("backoffice_bank_accounts").WhereEq("id", account.ID).Update(ctx, db.Values{"status": "disconnected", "updated_at": date.Now(ctx)})

	return err
}

func stripeFailure(err error) error {
	var refused *stripe.Refused
	if errors.As(err, &refused) {
		return &web.Error{Status: http.StatusBadGateway, Message: refused.Error()}
	}

	return err
}

func asMap(item any) map[string]any {
	object, _ := item.(map[string]any)
	return object
}

func anySlice(ids []int64) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = id
	}

	return out
}

func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}

	return value
}

func ptr(value string) *string {
	return &value
}

func truncate(text string, limit int) string {
	if len(text) <= limit {
		return text
	}

	return strings.ToValidUTF8(text[:limit], "")
}

type bankSyncCommand struct{}

func (*bankSyncCommand) Name() string { return "backoffice:bank-sync" }
func (*bankSyncCommand) Description() string {
	return "Read new transactions and balances from bank accounts linked through Stripe"
}

func (*bankSyncCommand) Run(ctx context.Context, out *console.Console) error {
	if err := SyncAllBanks(ctx); err != nil {
		return err
	}
	out.Info("Synced linked bank accounts.")

	return nil
}
