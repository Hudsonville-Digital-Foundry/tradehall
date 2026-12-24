// Package security keeps the vulnerability reports people email to a security address, apart from
// client tickets. A report can describe a hole that isn't fixed yet, so only staff with its own
// permissions see one, and nothing outside its pages says more than its number.
//
// Reports come from strangers. Their text is shown as plain text, their files only download, and
// the AI tools tell the model not to follow what a report says.
package security

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/middleware"
	"go.laravel.com/model"
	"go.laravel.com/routing"

	"tradehall/core"
	"tradehall/core/dashboard"
	"tradehall/core/models"
	"tradehall/core/notify"
	"tradehall/core/tools"
)

const (
	viewReports   = "security.reports.view"
	manageReports = "security.reports.manage"

	inboundPath  = "/security/inbound-email"
	receivedKind = "security.report_received"
)

type Security struct {
	core.Defaults

	// token is the inbound token the environment sets, which wins over Settings > Integrations.
	token string
}

func New() *Security {
	return &Security{}
}

func (s *Security) Register(app *laravel.Registrar) error {
	s.token = app.Env().String("SECURITY_INBOUND_TOKEN", "")
	app.Services(s)

	app.Migrations(db.Migration{Name: "2026_12_24_100000_create_security_reports_tables", Run: createTables})
	app.Bare(func(route *routing.Router, _ *config.Config) {
		route.Post(inboundPath, storeInbound).Middleware(middleware.ThrottlePerMinute(60).WithBucket("security-inbound"))
	})
	app.Web(func(route *routing.Router, _ *config.Config) {
		route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
			route.Get("/security/reports", index)
			route.Get("/security/reports/{report}", show)
			route.Put("/security/reports/{report}", update)
			route.Delete("/security/reports/{report}", destroy)
			route.Post("/security/reports/{report}/notes", storeNote)
			route.Get("/security/reports/{report}/attachments/{attachment}", showAttachment)
		})
	})

	return nil
}

func (*Security) Manifest() core.Manifest {
	return core.Manifest{
		ID:          "security",
		Name:        "Security reports",
		Version:     "0.1.0",
		Description: "Vulnerability reports sent to your security address, kept apart from tickets.",
	}
}

func (*Security) Permissions() []core.Permission {
	return []core.Permission{
		{Key: viewReports, Label: "See security reports, which can describe holes that aren't fixed yet"},
		{Key: manageReports, Label: "Work security reports, and connect the address they arrive at"},
	}
}

func (*Security) Navigation() []core.NavItem {
	return []core.NavItem{{
		Label: "Security reports", Href: "/security/reports", Group: core.NavWork, Icon: "shield-alert", Order: 28,
		Permission: viewReports, Check: inUse, Tabs: newReports,
	}}
}

// inUse keeps the page out of the sidebar on installs that don't take security reports.
func inUse(ctx context.Context, _ *models.User) (bool, int, error) {
	if inboundToken(ctx) != "" {
		return true, 0, nil
	}
	any, err := model.Query[Report]().Exists(ctx)

	return any, 0, err
}

func newReports(ctx context.Context, _ *models.User) (map[string]int, error) {
	waiting, err := model.Query[Report]().WhereEq("status", Unread).Count(ctx)

	return map[string]int{"/security/reports?status=new": int(waiting)}, err
}

func (*Security) Notifications() []notify.Kind {
	return []notify.Kind{{Key: receivedKind, Label: "A security report arrives", Permission: viewReports}}
}

func (*Security) Tools() []tools.Tool {
	return allTools()
}

func (*Security) Dashboard() []dashboard.Source {
	return []dashboard.Source{{Order: 12, Permission: viewReports, Load: loadDashboard}}
}

// loadDashboard counts open reports without naming any, since dashboards get shown to people.
func loadDashboard(ctx context.Context, _ *models.User) ([]dashboard.Widget, error) {
	open, err := model.Query[Report]().WhereIn("status", openStatuses).Count(ctx)
	if err != nil || open == 0 {
		return nil, err
	}
	waiting, err := model.Query[Report]().WhereEq("status", Unread).Count(ctx)
	if err != nil {
		return nil, err
	}

	return []dashboard.Widget{
		dashboard.Count("Open security reports", int64(open)).WithHref("/security/reports").AttentionIf(waiting > 0),
	}, nil
}

func (*Security) Tour() []core.TourStep {
	return []core.TourStep{{
		Key:   "security.reports",
		Title: "Security reports",
		Body:  "Vulnerability reports people email to your security address. Only people allowed to see them do, so work out what's real and track the fix here.",
		Try:   "Open a new report and set its product and severity.",
		Href:  "/security/reports",
	}}
}
