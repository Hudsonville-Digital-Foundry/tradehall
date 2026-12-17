package feature_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/numeric"

	"tradehall/modules/backoffice"
	"tradehall/tests"
)

// fakeBank is a Stripe account with one linked checking account whose transactions change between syncs.
type fakeBank struct {
	refresh      string
	transactions []map[string]any
}

func (b *fakeBank) install(c *laraveltest.Client) *httpclienttest.Fake {
	account := func() map[string]any {
		return map[string]any{
			"id": "fca_1", "institution_name": "Lake Michigan Credit Union", "display_name": "Checking", "last4": "6789",
			"category": "cash", "status": "active",
			"balance":             map[string]any{"as_of": time.Now().Unix(), "current": map[string]any{"usd": 254012}},
			"transaction_refresh": map[string]any{"id": b.refresh, "status": "succeeded"},
		}
	}

	return httpclienttest.New(c).
		PreventStrayRequests().
		Respond("api.stripe.com/v1/customers", httpclienttest.JSON(map[string]string{"id": "cus_bank"})).
		Respond("api.stripe.com/v1/financial_connections/sessions", httpclienttest.JSON(map[string]string{
			"id": "fcsess_1", "client_secret": "fcsess_1_secret_abc",
		})).
		Respond("api.stripe.com/v1/financial_connections/sessions/fcsess_1", httpclienttest.AnswerFunc(func(*httpclienttest.Request) httpclienttest.Answer {
			return httpclienttest.JSON(map[string]any{
				"id": "fcsess_1", "account_holder": map[string]any{"type": "customer", "customer": "cus_bank"},
				"accounts": map[string]any{"data": []any{account()}, "has_more": false},
			})
		})).
		Respond("api.stripe.com/v1/financial_connections/accounts/fca_1/subscribe", httpclienttest.JSON(map[string]string{"id": "fca_1"})).
		Respond("api.stripe.com/v1/financial_connections/accounts/fca_1/refresh", httpclienttest.JSON(map[string]string{"id": "fca_1"})).
		Respond("api.stripe.com/v1/financial_connections/accounts/fca_1/disconnect", httpclienttest.JSON(map[string]string{"id": "fca_1"})).
		Respond("api.stripe.com/v1/financial_connections/accounts/fca_1", httpclienttest.AnswerFunc(func(*httpclienttest.Request) httpclienttest.Answer {
			return httpclienttest.JSON(account())
		})).
		Respond("api.stripe.com/v1/financial_connections/transactions*", httpclienttest.AnswerFunc(func(*httpclienttest.Request) httpclienttest.Answer {
			return httpclienttest.JSON(map[string]any{"data": b.transactions, "has_more": false})
		})).
		Respond("api.stripe.com/v1/balance", httpclienttest.JSON(map[string]any{
			"available": []any{map[string]any{"amount": 41000, "currency": "usd"}},
			"pending":   []any{map[string]any{"amount": 9900, "currency": "usd"}},
		})).
		Respond("api.stripe.com/v1/payouts*", httpclienttest.JSON(map[string]any{
			"data": []any{map[string]any{"amount": 120000, "arrival_date": time.Now().Unix(), "status": "paid"}},
		}))
}

func bankTransaction(id string, cents int64, description string, on time.Time) map[string]any {
	return map[string]any{"id": id, "amount": cents, "description": description, "status": "posted", "transacted_at": on.Unix()}
}

func TestOwnersLinkABankAndSortItsCharges(t *testing.T) {
	c := tests.New(t, withStripe)
	owner := tests.Owner(c)
	now := time.Now()
	bank := &fakeBank{refresh: "fctxnref_1", transactions: []map[string]any{
		bankTransaction("fctxn_do", -1800, "DIGITALOCEAN.COM 8669184252 NY", now),
		bankTransaction("fctxn_meijer", -8412, "MEIJER #123 HUDSONVILLE MI", now),
		bankTransaction("fctxn_pay", 250000, "PAYROLL DEPOSIT", now),
	}}
	api := bank.install(c)

	c.ActingAs(owner).PostJSON("/backoffice/accounts", map[string]any{"name": "DigitalOcean"}).AssertRedirectContains("/backoffice/accounts/")
	account, err := model.Query[backoffice.Account]().WhereEq("name", "DigitalOcean").First(c.Context())
	if err != nil {
		t.Fatal(err)
	}
	c.ActingAs(owner).PostJSON("/backoffice/costs", map[string]any{
		"account_id": account.ID, "name": "Portal droplet", "category": "hosting", "amount": "18.00", "cadence": "monthly",
		"status": "running", "kind": "overhead",
	}).AssertRedirectContains("/backoffice/")

	// Linking needs the publishable key, in the same mode as the secret key.
	c.ActingAs(owner).PostJSON("/backoffice/bank/sessions", map[string]any{}).AssertStatus(409)
	c.ActingAs(owner).PutJSON("/settings/backoffice", map[string]any{"revenue_goal": "3000", "stripe_publishable_key": "pk_live_123"}).
		AssertInvalid("stripe_publishable_key")
	c.ActingAs(owner).PutJSON("/settings/backoffice", map[string]any{"revenue_goal": "3000", "stripe_publishable_key": "pk_test_123"}).
		AssertRedirect("/settings/backoffice")

	res := c.ActingAs(owner).PostJSON("/backoffice/bank/sessions", map[string]any{})
	res.AssertOK()
	var link backoffice.BankLink
	if err := json.Unmarshal([]byte(res.Body), &link); err != nil || link.ClientSecret != "fcsess_1_secret_abc" || link.PublishableKey != "pk_test_123" {
		t.Fatalf("link = %+v (%v)", link, err)
	}
	api.AssertSent(func(req *httpclienttest.Request) bool {
		return req.URL == "https://api.stripe.com/v1/financial_connections/sessions" &&
			strings.Contains(string(req.Body), "account_holder%5Bcustomer%5D=cus_bank") && strings.Contains(string(req.Body), "transactions")
	})

	c.ActingAs(owner).PostJSON("/backoffice/bank/accounts", map[string]any{"session_id": "fcsess_1"}).AssertRedirect("/backoffice/bank")
	api.AssertSent(sentTo("/financial_connections/accounts/fca_1/subscribe"))
	linked, err := model.Query[backoffice.BankAccount]().First(c.Context())
	if err != nil || linked.Balance == nil || !linked.Balance.Equal(numeric.MustParse("2540.12")) || linked.Institution != "Lake Michigan Credit Union" {
		t.Fatalf("linked = %+v (%v)", linked, err)
	}

	// The droplet charge matches its cost; groceries wait; money in never waits.
	do, _ := model.Query[backoffice.BankTransaction]().WhereEq("stripe_id", "fctxn_do").First(c.Context())
	if do.Review != backoffice.Business || do.CostID == nil || do.MatchedBy == nil || *do.MatchedBy != "auto" {
		t.Fatalf("droplet charge = %+v", do)
	}
	meijer, _ := model.Query[backoffice.BankTransaction]().WhereEq("stripe_id", "fctxn_meijer").First(c.Context())
	if meijer.Review != backoffice.Unreviewed || meijer.TransactedOn != date.Today(c.Context()) {
		t.Fatalf("grocery charge = %+v", meijer)
	}
	tests.Page(c.ActingAs(owner).Get("/backoffice/bank"), "Backoffice/Bank").AssertOK().AssertSee("MEIJER #123").AssertSee(`"review":1`)
	c.ActingAs(owner).Get("/backoffice").AssertOK().AssertSee(`"cash":"2540.12"`).AssertSee(`"waiting":1`)
	backOffice := navEntry(t, c.ActingAs(owner).Get("/backoffice"), "Back office")
	if backOffice.Badge != 1 || len(backOffice.TabBadges) != 1 || backOffice.TabBadges["/backoffice/bank?show=review"] != 1 {
		t.Fatalf("the sidebar and the Bank tab count %+v, want 1 on To review", backOffice)
	}

	// Always personal: the charge and the next one like it.
	c.ActingAs(owner).From("/backoffice/bank").PostJSON("/backoffice/bank/reviews", map[string]any{
		"ids": []int64{meijer.ID}, "review": "personal", "remember_as": backoffice.MerchantOf(meijer.Description),
	}).AssertRedirect("/backoffice/bank")
	if entry := navEntry(t, c.ActingAs(owner).Get("/backoffice/bank"), "Back office"); entry.Badge != 0 || len(entry.TabBadges) != 0 {
		t.Fatalf("nothing waits, yet the sidebar counts %+v", entry)
	}
	bank.refresh = "fctxnref_2"
	bank.transactions = []map[string]any{bankTransaction("fctxn_meijer2", -2210, "MEIJER #456 GRANDVILLE MI", now)}
	if err := backoffice.SyncAllBanks(c.Context()); err != nil {
		t.Fatal(err)
	}
	second, _ := model.Query[backoffice.BankTransaction]().WhereEq("stripe_id", "fctxn_meijer2").First(c.Context())
	if second.Review != backoffice.Personal || second.MatchedBy == nil || *second.MatchedBy != "rule" {
		t.Fatalf("second grocery charge = %+v", second)
	}
	api.AssertSent(func(req *httpclienttest.Request) bool {
		return strings.Contains(req.URL, "transaction_refresh%5Bafter%5D=fctxnref_1") || strings.Contains(req.URL, "transaction_refresh[after]=fctxnref_1")
	})

	actuals, err := backoffice.Actuals(c.Context(), backoffice.ActualMonths)
	if err != nil {
		t.Fatal(err)
	}
	thisMonth := actuals[len(actuals)-1]
	if !thisMonth.Spent.Equal(numeric.MustParse("18")) || !thisMonth.Budgeted.Equal(numeric.MustParse("18")) || thisMonth.Waiting != 0 {
		t.Fatalf("this month = %+v", thisMonth)
	}
	snapshot, err := backoffice.CurrentStripeSnapshot(c.Context())
	if err != nil || snapshot == nil || !snapshot.Available.Equal(numeric.MustParse("410")) || len(snapshot.Payouts) != 1 {
		t.Fatalf("stripe snapshot = %+v (%v)", snapshot, err)
	}

	// Disconnecting keeps the history.
	c.ActingAs(owner).Delete("/backoffice/bank/accounts/" + itoa(linked.ID)).AssertRedirect("/backoffice/bank")
	api.AssertSent(sentTo("/financial_connections/accounts/fca_1/disconnect"))
	if n, _ := model.Query[backoffice.BankTransaction]().Count(c.Context()); n != 4 {
		t.Fatalf("transactions after disconnect = %d, want 4", n)
	}
}

func TestBankToolsListReviewAndRemember(t *testing.T) {
	c := tests.New(t, withStripe)
	owner := tests.Owner(c)
	staff := tests.StaffWith(c, backoffice.ViewPermission)
	now := time.Now()
	bank := &fakeBank{refresh: "fctxnref_1", transactions: []map[string]any{
		bankTransaction("fctxn_a", -4999, "ADOBE *CREATIVE CLD 4085366000 CA", now),
		bankTransaction("fctxn_b", -1299, "NETFLIX.COM", now),
		bankTransaction("fctxn_c", -1299, "NETFLIX.COM", now.AddDate(0, 0, -1)),
	}}
	bank.install(c)
	if err := backoffice.SaveOptions(c.Context(), backoffice.Options{RevenueGoal: numeric.FromInt(3000), StripePublishableKey: "pk_test_1", StripeCustomerID: "cus_bank"}); err != nil {
		t.Fatal(err)
	}
	if _, err := backoffice.FinishBankLink(c.Context(), "fcsess_1"); err != nil {
		t.Fatal(err)
	}

	out := runTool(t, c, staff, "backoffice_list_bank_transactions", map[string]any{})
	if !strings.Contains(out, "ADOBE") || !strings.Contains(out, "NETFLIX") || !strings.Contains(out, `"merchant":"netflix.com"`) {
		t.Fatalf("waiting = %s", out)
	}
	if _, err := callTool(c, staff, "backoffice_review_bank_transactions", map[string]any{"review": "personal", "remember_as": "netflix"}); err == nil {
		t.Fatal("a viewer could review transactions")
	}

	out = runTool(t, c, owner, "backoffice_review_bank_transactions", map[string]any{"review": "personal", "remember_as": "netflix"})
	if !strings.Contains(out, `"changed":2`) || !strings.Contains(out, `"still_waiting":1`) {
		t.Fatalf("review = %s", out)
	}
	out = runTool(t, c, owner, "backoffice_list_bank_rules", map[string]any{})
	if !strings.Contains(out, `"pattern":"netflix"`) {
		t.Fatalf("rules = %s", out)
	}
	rule, err := model.Query[backoffice.BankRule]().First(c.Context())
	if err != nil {
		t.Fatal(err)
	}
	runTool(t, c, owner, "backoffice_delete_bank_rule", map[string]any{"rule_id": rule.ID})

	out = runTool(t, c, owner, "backoffice_summary", map[string]any{})
	if !strings.Contains(out, `"waiting":1`) || !strings.Contains(out, `"cash":"2540.12"`) {
		t.Fatalf("summary = %s", out)
	}
	out = runTool(t, c, owner, "backoffice_sync_bank", map[string]any{})
	if strings.Contains(out, "problem") || !strings.Contains(out, `"waiting_for_review":1`) {
		t.Fatalf("sync = %s", out)
	}
	out = runTool(t, c, staff, "backoffice_list_bank_accounts", map[string]any{})
	if !strings.Contains(out, "Lake Michigan Credit Union") || !strings.Contains(out, `"available":"410`) {
		t.Fatalf("accounts = %s", out)
	}
}
