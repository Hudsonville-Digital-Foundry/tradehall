// Package assessments runs Tech Checkups: a checklist filled in on a phone at a lead's or client's
// business, with photos, where every failing check becomes a finding rated by risk. A default
// checklist covers the network, computers, accounts, email, backups, and the questions cyber
// insurers ask; Settings > Checkup checklists edits it or adds others.
package assessments

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/routing"

	"tradehall/core"
	"tradehall/core/catalog"
	"tradehall/core/dashboard"
	"tradehall/core/models"
	"tradehall/core/tools"
)

const (
	viewAssessments   = "assessments.assessments.view"
	manageAssessments = "assessments.assessments.manage"
	manageTemplates   = "assessments.templates.manage"
	portalCheckupsKey = "assessments.portal.checkups"
)

type Assessments struct {
	core.Defaults
}

func New() *Assessments {
	return &Assessments{}
}

func (*Assessments) Register(app *laravel.Registrar) error {
	app.Migrations(
		db.Migration{Name: "2026_12_08_400000_create_assessments_tables", Run: createAssessmentsTables},
		db.Migration{Name: "2026_12_08_400100_seed_tech_checkup_checklist", Run: seedTechCheckup},
		db.Migration{Name: "2026_12_08_500000_add_checkup_report_columns", Run: addReportColumns},
	)
	app.Listeners(laravel.Listen(attachClient), laravel.Listen(startAgreement))

	app.Web(func(route *routing.Router, _ *config.Config) {
		route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
			route.Get("/checkups", index)
			route.Get("/checkups/create", create)
			route.Post("/checkups", store)
			route.Get("/checkups/{assessment}", show)
			route.Delete("/checkups/{assessment}", destroy)
			route.Put("/checkups/{assessment}/answers/{key}", updateAnswer)
			route.Post("/checkups/{assessment}/completion", storeCompletion)
			route.Delete("/checkups/{assessment}/completion", destroyCompletion)
			route.Post("/checkups/{assessment}/photos", storePhoto)
			route.Get("/checkups/{assessment}/photos/{photo}", showPhoto)
			route.Delete("/checkups/{assessment}/photos/{photo}", destroyPhoto)
			route.Get("/checkups/{assessment}/report", showReport)
			route.Post("/checkups/{assessment}/sharing", storeSharing)
			route.Delete("/checkups/{assessment}/sharing", destroySharing)
			route.Get("/checkups/{assessment}/proposal/create", createProposal)
			route.Post("/checkups/{assessment}/proposal", storeProposal)
			route.Get("/clients/{client}/checkups", clientTab)

			route.Get("/portal/checkups", portalIndex)
			route.Get("/portal/checkups/{assessment}", portalShow)
			route.Get("/portal/checkups/{assessment}/print", portalPrint)

			route.Get("/settings/checkups", templatesIndex)
			route.Post("/settings/checkups", storeTemplate)
			route.Get("/settings/checkups/{template}/edit", editTemplate)
			route.Put("/settings/checkups/{template}", updateTemplate)
		})
	})

	return nil
}

func (*Assessments) Manifest() core.Manifest {
	return core.Manifest{
		ID:          "assessments",
		Name:        "Checkups",
		Version:     "0.1.0",
		Description: "Tech Checkups filled in on a phone on site, with photos, findings rated by risk, a client report, and a proposal from the findings.",
	}
}

func (*Assessments) Permissions() []core.Permission {
	return []core.Permission{
		{Key: viewAssessments, Label: "View checkups and their findings", Resource: assessmentResource.Type},
		{Key: manageAssessments, Label: "Run checkups: start, fill in, add photos, and finish them", Resource: assessmentResource.Type},
		{Key: manageTemplates, Label: "Edit checkup checklists"},
	}
}

func (*Assessments) Navigation() []core.NavItem {
	return []core.NavItem{{
		Label: "Checkups", Href: "/checkups", Group: core.NavSales, Icon: "clipboard-check", Order: 8,
		Permission: viewAssessments, Tabs: checkupsUnderway,
	}}
}

// checkupsUnderway badges the nav, and the list's Underway tab, with checkups started and not yet
// finished.
func checkupsUnderway(ctx context.Context, user *models.User) (map[string]int, error) {
	visible, err := visibleAssessments(ctx, user, viewAssessments)
	if err != nil {
		return nil, err
	}
	count, err := model.Query[Assessment]().Scope(visible).WhereEq("status", InProgress).Count(ctx)

	return map[string]int{"/checkups?status=" + string(InProgress): int(count)}, err
}

func (*Assessments) PortalNavigation() []core.NavItem {
	return []core.NavItem{{Label: "Checkups", Href: "/portal/checkups", Icon: "clipboard-check", Order: 57, Permission: portalCheckupsKey, Check: portalHasCheckups}}
}

func (*Assessments) PortalPermissions() []core.Permission {
	return []core.Permission{{Key: portalCheckupsKey, Label: "Read the checkup reports staff share with them", Resource: assessmentResource.Type}}
}

func (*Assessments) ClientTabs() []core.ClientTab {
	return []core.ClientTab{{Label: "Checkups", Path: "/clients/{client}/checkups", Group: core.ClientWork, Order: 47, Permission: viewAssessments, Summary: checkupSummary, Optional: true}}
}

func (*Assessments) Settings() []core.SettingsSection {
	return []core.SettingsSection{{
		Label:       "Checkup checklists",
		Href:        "/settings/checkups",
		Description: "The questions a Tech Checkup asks, and the finding and advice each failing answer gives.",
		Group:       core.Services,
		Permission:  manageTemplates,
		Keywords:    []string{"tech checkup", "assessment", "questions", "templates"},
	}}
}

func (*Assessments) QuickActions() []core.QuickAction {
	return []core.QuickAction{{Key: "assessments.create", Label: "Start a checkup", Href: "/checkups/create", Icon: "clipboard-check", Permission: manageAssessments}}
}

func (*Assessments) Events() []catalog.Kind {
	return catalogKinds()
}

func (*Assessments) Dashboard() []dashboard.Source {
	return []dashboard.Source{{Order: 16, Permission: viewAssessments, Load: loadDashboard}}
}

func (*Assessments) Tools() []tools.Tool {
	return allTools()
}

func (*Assessments) Tour() []core.TourStep {
	return []core.TourStep{{
		Key:   "assessments.checkups",
		Title: "Checkups",
		Body:  "Run a Tech Checkup from your phone on site. Answer each check, snap photos, and every no or unsure becomes a finding rated by risk, ready for the report.",
		Try:   "Start a checkup for a lead, or change the questions under Settings > Checkup checklists.",
		Href:  "/checkups",
	}}
}
