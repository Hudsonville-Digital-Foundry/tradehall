// Package forms lets staff build intake forms, send them to clients, and collect structured
// answers in the client portal.
//
// A request can be attached to another module's record, such as a project, and its answers can
// fill custom fields or the record's own fields. Modules offer their records through FormTargets
// (see Target), so forms never writes another module's tables: the module's own Apply and Create
// functions do.
//
// A form with a public address takes answers from anyone, and files them as a lead. A request can
// also have its own link, for someone without a portal login to fill in that one request.
package forms

import (
	"context"
	"embed"
	"io/fs"
	"slices"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/schema"
	"go.laravel.com/web"

	"tradehall/core"
	"tradehall/core/dashboard"
	"tradehall/core/tools"
)

const (
	manageForms  = "forms.forms.manage"
	viewRequests = "forms.requests.view"
	sendRequests = "forms.requests.send"
	portalForms  = "forms.portal.forms"
)

var (
	// editorLimits leave room for long forms, whose questions each send several fields.
	editorLimits = web.Limits{Fields: 20000, Body: 4 << 20}
	// answerLimits leave room for table answers and several files.
	answerLimits = web.Limits{Fields: 10000, Uploads: 200 << 20}
)

//go:embed resources/views
var views embed.FS

type Forms struct {
	core.Defaults
}

func New() *Forms {
	return &Forms{}
}

func (*Forms) Register(app *laravel.Registrar) error {
	files, err := fs.Sub(views, "resources/views")
	if err != nil {
		return err
	}
	app.Views("forms", files)

	app.Migrations(db.Migration{Name: "2026_12_07_200000_create_forms_tables", Run: createFormsTables})
	app.Migrations(db.Migration{Name: "2026_12_24_180000_add_public_forms", Run: addPublicForms})
	app.Migrations(db.Migration{Name: "2026_12_29_040000_add_form_links", Run: addFormLinks})
	app.Listeners(
		laravel.Listen(emailSent),
		laravel.Listen(recordSent),
		laravel.Listen(publishSent),
		laravel.Listen(emailSubmitted),
		laravel.Listen(recordSubmitted),
		laravel.Listen(publishSubmitted),
		laravel.Listen(signalSubmitted),
		laravel.Listen(emailInquiry),
		laravel.Listen(publishInquiry),
		laravel.Listen(signalInquiry),
	)

	app.Web(func(route *routing.Router, _ *config.Config) {
		route.Get("/inquire/{slug}", inquiryShow)
		route.Post("/inquire/{slug}", inquiryStore).Middleware(middleware.ThrottlePerMinute(10))
		route.Get("/f/{token}", linkShow).Middleware(middleware.ThrottlePerMinute(30))
		route.Post("/f/{token}/submission", linkSubmit).Limits(answerLimits).Middleware(middleware.ThrottlePerMinute(10))
		route.Post("/f/{token}/draft", linkDraft).Limits(answerLimits).Middleware(middleware.ThrottlePerMinute(20))
		route.Get("/f/{token}/files/{file}", linkFile).Middleware(middleware.ThrottlePerMinute(30))

		route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
			route.Get("/forms", index)
			route.Get("/forms/create", create)
			route.Post("/forms", store).Limits(editorLimits)
			route.Get("/forms/{form}/edit", edit)
			route.Put("/forms/{form}", update).Limits(editorLimits)
			route.Delete("/forms/{form}", destroy)

			route.Post("/form-requests", storeRequest)
			route.Get("/form-requests/{request}", showRequest)
			route.Delete("/form-requests/{request}", destroyRequest)
			route.Post("/form-requests/{request}/reopening", reopenRequest)
			route.Get("/form-requests/{request}/files/{file}", showFile)
			route.Post("/form-requests/{request}/link", storeLink)
			route.Delete("/form-requests/{request}/link", destroyLink)
			route.Post("/form-requests/{request}/link/texts", storeLinkText)

			route.Get("/clients/{client}/forms", clientIndex)

			route.Get("/portal/forms", portalIndex)
			route.Post("/portal/form-starts", portalStart)
			route.Get("/portal/forms/{request}", portalShow)
			route.Post("/portal/forms/{request}/submission", portalSubmit).Limits(answerLimits)
			route.Post("/portal/forms/{request}/draft", portalDraft).Limits(answerLimits)
			route.Get("/portal/forms/{request}/files/{file}", portalFile)
		})
	})

	return nil
}

func (*Forms) Manifest() core.Manifest {
	return core.Manifest{
		ID:          "forms",
		Name:        "Forms",
		Version:     "0.1.0",
		Description: "Intake forms clients fill in from the portal, with answers that fill fields or start projects, and public forms that become leads.",
	}
}

func (*Forms) Permissions() []core.Permission {
	return []core.Permission{
		{Key: manageForms, Label: "Build intake forms"},
		{Key: viewRequests, Label: "View clients' form answers", Resource: requestResource.Type},
		{Key: sendRequests, Label: "Send forms to clients", Resource: requestResource.Type},
	}
}

func (*Forms) QuickActions() []core.QuickAction {
	return []core.QuickAction{{Key: "forms.create", Label: "New form", Href: "/forms/create", Icon: "clipboard-list", Permission: manageForms}}
}

func (*Forms) Navigation() []core.NavItem {
	return []core.NavItem{{Label: "Forms", Href: "/forms", Group: core.NavWork, Icon: "clipboard-list", Order: 35, Permission: viewRequests}}
}

func (*Forms) PortalPermissions() []core.Permission {
	return []core.Permission{{Key: portalForms, Label: "Fill in forms and start the ones clients may start", Resource: requestResource.Type}}
}

func (*Forms) PortalNavigation() []core.NavItem {
	return []core.NavItem{{Label: "Forms", Href: "/portal/forms", Icon: "clipboard-list", Order: 25, Permission: portalForms}}
}

func (*Forms) ClientTabs() []core.ClientTab {
	return []core.ClientTab{{Label: "Forms", Path: "/clients/{client}/forms", Group: core.ClientSupport, Order: 25, Permission: viewRequests, Summary: requestSummary, Optional: true}}
}

func (*Forms) Dashboard() []dashboard.Source {
	return []dashboard.Source{{Order: 35, Permission: viewRequests, Load: loadDashboard}}
}

func (*Forms) EncryptedColumns() []core.EncryptedColumn {
	return []core.EncryptedColumn{{Table: "form_requests", Column: "link_token"}}
}

func (*Forms) Tools() []tools.Tool {
	return allTools()
}

// installed reports whether this application runs the forms module, for other modules that list
// a record's requests.
func installed(ctx context.Context) bool {
	return slices.ContainsFunc(core.RegistryFrom(ctx).Modules(), func(module core.Module) bool {
		return module.Manifest().ID == "forms"
	})
}

func createFormsTables(ctx context.Context) error {
	err := schema.Create(ctx, "forms", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.Text("description").Nullable()
		table.JSON("questions")
		table.Boolean("clients_can_start").Default(false)
		table.String("creates").Default("")
		table.Timestamp("archived_at").Nullable()
		table.Timestamps()
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "form_requests", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("form_id").Constrained().CascadeOnDelete()
		table.ForeignID("client_id").Constrained().CascadeOnDelete()
		table.String("title")
		table.Text("message").Nullable()
		table.JSON("questions")
		table.String("record_type").Nullable()
		table.BigInteger("record_id").Nullable()
		table.String("status").Default("open")
		table.JSON("answers")
		table.Date("due_on").Nullable()
		table.ForeignID("requested_by").Nullable().References("users").NullOnDelete()
		table.ForeignID("submitted_by").Nullable().References("users").NullOnDelete()
		table.Timestamp("submitted_at").Nullable()
		table.Timestamps()

		table.Index("client_id", "status")
		table.Index("record_type", "record_id")
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "form_files", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("request_id").References("form_requests").CascadeOnDelete()
		table.String("question")
		table.String("name")
		table.String("content_type")
		table.BigInteger("size")
		table.String("path")
		table.Timestamps()
	})
}
