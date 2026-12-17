// Package leads tracks businesses that might become clients, from first contact to signed plan,
// and the referral partners who send them.
package leads

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/routing"

	"tradehall/core"
	"tradehall/core/catalog"
	"tradehall/core/dashboard"
	"tradehall/core/fields"
	"tradehall/core/models"
	"tradehall/core/tools"
)

const (
	viewLeads   = "leads.leads.view"
	manageLeads = "leads.leads.manage"
)

type Leads struct {
	core.Defaults
}

func New() *Leads {
	return &Leads{}
}

func (*Leads) Register(app *laravel.Registrar) error {
	app.Migrations(db.Migration{Name: "2026_12_08_100000_create_leads_tables", Run: createLeadsTables})
	app.Listeners(
		laravel.Listen(publishCreated),
		laravel.Listen(publishMoved),
		laravel.Listen(publishConverted),
		laravel.Listen(moveOnProposalSent),
		laravel.Listen(winOnProposalAccepted),
	)

	app.Web(func(route *routing.Router, _ *config.Config) {
		route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
			route.Get("/leads", index)
			route.Get("/leads/create", create)
			route.Post("/leads", store)
			route.Get("/leads/{lead}", show)
			route.Get("/leads/{lead}/edit", edit)
			route.Put("/leads/{lead}", update)
			route.Delete("/leads/{lead}", destroy)
			route.Post("/leads/{lead}/stage", moveStage)
			route.Post("/leads/{lead}/notes", storeNote)
			route.Post("/leads/{lead}/conversion", convert)

			route.Get("/referral-partners", partnersIndex)
			route.Get("/referral-partners/create", partnersCreate)
			route.Post("/referral-partners", partnersStore)
			route.Get("/referral-partners/{partner}", partnersShow)
			route.Get("/referral-partners/{partner}/edit", partnersEdit)
			route.Put("/referral-partners/{partner}", partnersUpdate)
			route.Delete("/referral-partners/{partner}", partnersDestroy)
		})
	})

	return nil
}

func (*Leads) Manifest() core.Manifest {
	return core.Manifest{
		ID:          "leads",
		Name:        "Leads",
		Version:     "0.1.0",
		Description: "Prospects from first contact to client, and the referral partners who send them.",
	}
}

func (*Leads) Permissions() []core.Permission {
	return []core.Permission{
		{Key: viewLeads, Label: "View leads and referral partners"},
		{Key: manageLeads, Label: "Add and work leads and referral partners"},
	}
}

func (*Leads) Navigation() []core.NavItem {
	return []core.NavItem{
		{Label: "Leads", Href: "/leads", Group: core.NavSales, Icon: "target", Order: 5, Permission: viewLeads, Tabs: followUpsDue},
		{Label: "Referral partners", Href: "/referral-partners", Group: core.NavSales, Icon: "handshake", Order: 6, Permission: viewLeads},
	}
}

// followUpsDue badges the Leads entry with the open leads due a follow-up today or earlier, which
// the list shows on its Open tab with the Follow up filter set to due.
func followUpsDue(ctx context.Context, _ *models.User) (map[string]int, error) {
	due, err := model.Query[Lead]().WhereIn("stage", openStageValues()).WhereNotNull("follow_up_on").
		Where("follow_up_on", "<=", date.Today(ctx)).Count(ctx)

	return map[string]int{"/leads?stage=open&follow_up=due": int(due)}, err
}

func (*Leads) QuickActions() []core.QuickAction {
	return []core.QuickAction{{Key: "leads.create", Label: "New lead", Href: "/leads/create", Icon: "target", Permission: manageLeads}}
}

func (*Leads) Events() []catalog.Kind {
	return catalogKinds()
}

func (*Leads) Dashboard() []dashboard.Source {
	return []dashboard.Source{{Order: 15, Permission: viewLeads, Load: loadDashboard}}
}

func (*Leads) CustomFields() []fields.Entity {
	return []fields.Entity{{
		Key: "lead", Label: "Leads", Module: "leads", Table: "leads",
		ViewPermission: viewLeads, EditPermission: manageLeads,
		Find: fields.FindModel(func(lead Lead) *int64 { return lead.ClientID }),
	}}
}

func (*Leads) Tools() []tools.Tool {
	return allTools()
}

func (*Leads) Tour() []core.TourStep {
	return []core.TourStep{
		{
			Key:   "leads.leads",
			Title: "Leads",
			Body:  "Every business that might become a client, from first call to signed plan. Move each one along as you book and run their checkup, and set a follow-up date so nobody slips.",
			Try:   "Add a lead and note who referred them.",
			Href:  "/leads",
		},
		{
			Key:   "leads.partners",
			Title: "Referral partners",
			Body:  "The insurance agents, accountants, and others who send you work, with how many leads each has sent and how many became clients.",
			Href:  "/referral-partners",
		},
	}
}
