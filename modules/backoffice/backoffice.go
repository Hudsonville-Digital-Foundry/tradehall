// Package backoffice runs the business's own books: the vendors it has accounts with, what it pays
// each month or year, which renewals are coming, and how its costs compare with its recurring
// revenue now and over the months ahead. Its own equipment and domains live in the Assets and
// Domains modules under a client record that stands for the business. It never stores passwords.
package backoffice

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/routing"
	"go.laravel.com/schedule"

	"tradehall/core"
	"tradehall/core/catalog"
	"tradehall/core/dashboard"
	"tradehall/core/models"
	"tradehall/core/signals"
	"tradehall/core/tools"
)

const (
	// ViewPermission lets a person see the business's own budget, accounts, and costs.
	ViewPermission = "backoffice.budget.view"
	// ManagePermission lets a person add, change, import, and remove them, and change the settings.
	ManagePermission = "backoffice.budget.manage"
)

type Backoffice struct {
	core.Defaults
}

func New() *Backoffice {
	return &Backoffice{}
}

func (*Backoffice) Register(app *laravel.Registrar) error {
	app.Migrations(
		db.Migration{Name: "2026_12_10_300000_create_backoffice_tables", Run: createTables},
		db.Migration{Name: "2026_12_10_730000_create_backoffice_bank_tables", Run: createBankTables},
	)
	app.Commands(&remindCommand{}, &bankSyncCommand{})
	app.Schedule(func(_ context.Context, s *schedule.Schedule) {
		s.Command("backoffice:remind").DailyAt("07:25").WithoutOverlapping()
		s.Command("backoffice:bank-sync").HourlyAt(35).WithoutOverlapping()
	})
	app.Web(func(route *routing.Router, _ *config.Config) {
		route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
			route.Get("/backoffice", budget)
			route.Get("/backoffice/costs", costsIndex)
			route.Get("/backoffice/costs/create", createCost)
			route.Post("/backoffice/costs", storeCost)
			route.Get("/backoffice/costs/{cost}/edit", editCost)
			route.Put("/backoffice/costs/{cost}", updateCost)
			route.Delete("/backoffice/costs/{cost}", destroyCost)
			route.Get("/backoffice/imports/create", createImport)
			route.Post("/backoffice/imports", storeImport)
			route.Get("/backoffice/accounts", accountsIndex)
			route.Get("/backoffice/accounts/create", createAccount)
			route.Post("/backoffice/accounts", storeAccount)
			route.Get("/backoffice/accounts/{account}", showAccount)
			route.Get("/backoffice/accounts/{account}/edit", editAccount)
			route.Put("/backoffice/accounts/{account}", updateAccount)
			route.Delete("/backoffice/accounts/{account}", destroyAccount)
			route.Get("/backoffice/bank", bankIndex)
			route.Post("/backoffice/bank/sessions", storeBankSession)
			route.Post("/backoffice/bank/accounts", storeBankAccounts)
			route.Delete("/backoffice/bank/accounts/{account}", destroyBankAccount)
			route.Post("/backoffice/bank/syncs", storeBankSync)
			route.Post("/backoffice/bank/reviews", storeReview)
			route.Delete("/backoffice/bank/rules/{rule}", destroyBankRule)
			route.Get("/settings/backoffice", editSettings)
			route.Put("/settings/backoffice", updateSettings)
		})
	})

	return nil
}

func (*Backoffice) Manifest() core.Manifest {
	return core.Manifest{
		ID:          "backoffice",
		Name:        "Back office",
		Version:     "0.1.0",
		Description: "The business's own budget: vendor accounts, recurring costs, renewals, and a forecast against recurring revenue.",
	}
}

func (*Backoffice) Permissions() []core.Permission {
	return []core.Permission{
		{Key: ViewPermission, Label: "See the business's own budget, accounts, and costs"},
		{Key: ManagePermission, Label: "Change the business's own budget, accounts, and costs"},
	}
}

func (*Backoffice) Navigation() []core.NavItem {
	return []core.NavItem{{
		Label: "Back office", Href: "/backoffice", Group: core.NavAdmin, Icon: "wallet", Order: 5, Permission: ViewPermission,
		Tabs: func(ctx context.Context, _ *models.User) (map[string]int, error) {
			waiting, err := waitingCount(ctx)
			return map[string]int{"/backoffice/bank?show=review": waiting}, err
		},
	}}
}

func (*Backoffice) QuickActions() []core.QuickAction {
	return []core.QuickAction{
		{Key: "backoffice.costs.create", Label: "New business cost", Href: "/backoffice/costs/create", Icon: "wallet", Permission: ManagePermission},
	}
}

func (*Backoffice) Settings() []core.SettingsSection {
	return []core.SettingsSection{{
		Label:       "Back office",
		Href:        "/settings/backoffice",
		Description: "The client record that stands for your business, the monthly revenue you're working toward, and the Stripe key for linking a bank.",
		Group:       core.Workspace,
		Permission:  ManagePermission,
		Keywords:    []string{"budget", "company", "revenue goal", "costs", "bank", "financial connections", "publishable key"},
	}}
}

func (*Backoffice) Dashboard() []dashboard.Source {
	return []dashboard.Source{{Order: 80, Permission: ViewPermission, Load: loadDashboard}}
}

func (*Backoffice) Events() []catalog.Kind {
	return catalogKinds()
}

func (*Backoffice) Signals() []signals.Kind {
	return []signals.Kind{{Key: "backoffice.charge_coming", Label: "One of the business's own renewals or charges is coming", Path: "/backoffice/costs", Permission: ViewPermission, Quiet: true}}
}

func (*Backoffice) Tools() []tools.Tool {
	return allTools()
}

func (*Backoffice) Tour() []core.TourStep {
	return []core.TourStep{{
		Key:   "backoffice.budget",
		Title: "Back office",
		Body:  "Your own business's books: the vendors you have accounts with, what each costs a month or year, the renewals coming up, and how it all compares with your recurring revenue.",
		Try:   "Import your cost list from a spreadsheet.",
		Href:  "/backoffice",
	}}
}
