// Package websites keeps the sites a business builds and looks after for its clients: where each
// is hosted, what it's built with, and links to its repository and admin. Every few minutes it
// checks each site answers and reads its TLS certificate, emails staff when a site goes down or
// comes back and when a certificate nears expiry, and keeps the outages for uptime figures.
// Clients see their sites and how they're doing in the portal. Care plans are agreement plans.
package websites

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"net/url"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/schedule"

	"tradehall/core"
	"tradehall/core/catalog"
	"tradehall/core/dashboard"
	"tradehall/core/fields"
	"tradehall/core/models"
	"tradehall/core/signals"
	"tradehall/core/tools"
)

const (
	// ViewPermission lets a person see websites and their checks.
	ViewPermission = "websites.websites.view"
	// ManagePermission lets a person add, change, and remove websites, run checks, and get alerts.
	ManagePermission = "websites.websites.manage"
	portalWebsites   = "websites.portal.websites"
	// ChangesPermission lets a person work on website change requests: take them on with plan
	// hours or a quote, log time, share previews, comment, and mark them live.
	ChangesPermission = "websites.changes.manage"
	portalChanges     = "websites.portal.changes"
)

//go:embed resources/views
var views embed.FS

type Websites struct {
	core.Defaults
}

func New() *Websites {
	return &Websites{}
}

func (*Websites) Register(app *laravel.Registrar) error {
	app.Migrations(
		db.Migration{Name: "2026_12_09_500000_create_websites_tables", Run: createWebsitesTables},
		db.Migration{Name: "2026_12_10_800000_create_website_change_tables", Run: createChangeTables},
	)
	files, err := fs.Sub(views, "resources/views")
	if err != nil {
		return err
	}
	app.Views("websites", files)
	app.Listeners(
		laravel.Listen(publishAdded),
		laravel.Listen(liveDown),
		laravel.Listen(liveUp),
		laravel.Listen(liveWebsiteUpdated),
		laravel.Listen(liveChangeCreated),
		laravel.Listen(liveChangeUpdated),
		laravel.Listen(publishDown),
		laravel.Listen(publishUp),
		laravel.Listen(publishCertificateExpiring),
		laravel.Listen(signalDown),
		laravel.Listen(signalCertificateExpiring),
		laravel.Listen(alertDown),
		laravel.Listen(alertUp),
		laravel.Listen(alertCertificateExpiring),
		laravel.Listen(recordDown),
		laravel.Listen(recordUp),
		laravel.Listen(quoteAccepted),
		laravel.Listen(quoteDeclined),
		laravel.Listen(publishChangeRequested),
		laravel.Listen(publishChangeQuoted),
		laravel.Listen(publishChangeStarted),
		laravel.Listen(publishPreviewShared),
		laravel.Listen(publishChangeApproved),
		laravel.Listen(publishRevisionsRequested),
		laravel.Listen(publishChangeLive),
		laravel.Listen(publishChangeCommented),
		laravel.Listen(publishChangeCancelled),
		laravel.Listen(signalChangeRequested),
		laravel.Listen(signalChangeApproved),
		laravel.Listen(signalRevisionsRequested),
		laravel.Listen(recordChangeRequested),
		laravel.Listen(recordChangeApproved),
		laravel.Listen(recordChangeLive),
		laravel.Listen(mailRequested),
		laravel.Listen(mailApproved),
		laravel.Listen(mailRevisions),
		laravel.Listen(mailCancelled),
		laravel.Listen(mailComment),
		laravel.Listen(mailPreview),
		laravel.Listen(mailLive),
	)
	app.Commands(&checkCommand{})
	app.Schedule(func(_ context.Context, s *schedule.Schedule) {
		s.Command("websites:check").EveryFiveMinutes().WithoutOverlapping()
	})

	app.Web(func(route *routing.Router, _ *config.Config) {
		route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
			route.Get("/websites", index)
			route.Get("/websites/create", create)
			route.Post("/websites", store)
			route.Get("/websites/{website}", show)
			route.Get("/websites/{website}/edit", edit)
			route.Put("/websites/{website}", update)
			route.Delete("/websites/{website}", destroy)
			route.Post("/websites/{website}/checks", storeCheck)
			route.Get("/clients/{client}/websites", clientTab)

			route.Get("/website-changes", changeIndex)
			route.Get("/website-changes/create", changeCreate)
			route.Post("/website-changes", changeStore)
			route.Get("/website-changes/{change}", changeShow)
			route.Post("/website-changes/{change}/hours", changeHours)
			route.Post("/website-changes/{change}/quote", changeQuote)
			route.Post("/website-changes/{change}/time", changeTime)
			route.Post("/website-changes/{change}/preview", changePreview)
			route.Post("/website-changes/{change}/live", changeLive)
			route.Post("/website-changes/{change}/comments", changeComment)
			route.Post("/website-changes/{change}/cancel", changeCancel)

			route.Get("/portal/websites", portalIndex)
			route.Get("/portal/website-changes", portalChangeIndex)
			route.Post("/portal/website-changes", portalChangeStore)
			route.Get("/portal/website-changes/{change}", portalChangeShow)
			route.Post("/portal/website-changes/{change}/comments", portalChangeComment)
			route.Post("/portal/website-changes/{change}/approve", portalChangeApprove)
			route.Post("/portal/website-changes/{change}/revisions", portalChangeRevisions)
			route.Post("/portal/website-changes/{change}/cancel", portalChangeCancel)
		})
	})

	return nil
}

func (*Websites) Manifest() core.Manifest {
	return core.Manifest{
		ID:          "websites",
		Name:        "Websites",
		Version:     "0.2.0",
		Description: "Client websites with hosting details, uptime and certificate checks, alerts, a portal view, and change requests clients sign off on.",
	}
}

func (*Websites) Permissions() []core.Permission {
	return []core.Permission{
		{Key: ViewPermission, Label: "See websites and their checks", Resource: websiteResource.Type},
		{Key: ManagePermission, Label: "Add, change, and remove websites, and get their alerts", Resource: websiteResource.Type},
		{Key: ChangesPermission, Label: "Work on website change requests and get their emails", Resource: changeResource.Type},
	}
}

func (*Websites) PortalPermissions() []core.Permission {
	return []core.Permission{
		{Key: portalWebsites, Label: "See their websites and uptime", Resource: websiteResource.Type},
		{Key: portalChanges, Label: "Ask for website changes and sign off on previews", Resource: changeResource.Type},
	}
}

func (*Websites) Navigation() []core.NavItem {
	return []core.NavItem{
		{Label: "Websites", Href: "/websites", Group: core.NavServices, Icon: "monitor", Order: 45, Permission: ViewPermission, Tabs: downBadge},
		{Label: "Website changes", Href: "/website-changes", Group: core.NavServices, Icon: "file-pen", Order: 45, Permission: ViewPermission, Tabs: changesBadge},
	}
}

func (*Websites) PortalNavigation() []core.NavItem {
	return []core.NavItem{
		{Label: "Websites", Href: "/portal/websites", Icon: "monitor", Order: 27, Permission: portalWebsites, Check: portalHasWebsites},
		{Label: "Website changes", Href: "/portal/website-changes", Icon: "file-pen", Order: 28, Permission: portalChanges, Check: portalMayAskForChanges},
	}
}

func (*Websites) ClientTabs() []core.ClientTab {
	return []core.ClientTab{{Label: "Websites", Path: "/clients/{client}/websites", Group: core.ClientServices, Order: 27, Permission: ViewPermission, Summary: websiteSummary, Optional: true}}
}

func (*Websites) QuickActions() []core.QuickAction {
	return []core.QuickAction{
		{Key: "websites.create", Label: "New website", Href: "/websites/create", Icon: "monitor", Permission: ManagePermission},
		{Key: "websites.changes.create", Label: "New website change request", Href: "/website-changes/create", Icon: "file-pen", Permission: ChangesPermission},
	}
}

func (*Websites) Dashboard() []dashboard.Source {
	return []dashboard.Source{
		{Order: 36, Permission: ViewPermission, Load: loadDashboard},
		{Order: 36, Permission: ChangesPermission, Load: loadChangesDashboard},
	}
}

func (*Websites) Events() []catalog.Kind {
	return catalogKinds()
}

func (*Websites) Signals() []signals.Kind {
	return []signals.Kind{
		{Key: "websites.website_down", Label: "A client website stops answering", Path: "/websites/{website_id}", Permission: ViewPermission},
		{Key: "websites.certificate_expiring", Label: "A website's TLS certificate nears expiry", Path: "/websites/{website_id}", Permission: ViewPermission, Quiet: true},
		{Key: "websites.change_requested", Label: "A client asks for a website change", Path: "/website-changes/{change_id}", Permission: ChangesPermission},
		{Key: "websites.change_approved", Label: "A client approves a website change's preview", Path: "/website-changes/{change_id}", Permission: ChangesPermission},
		{Key: "websites.revisions_requested", Label: "A client asks for revisions to a website change's preview", Path: "/website-changes/{change_id}", Permission: ChangesPermission},
	}
}

func (*Websites) Tools() []tools.Tool {
	return append(allTools(), changeTools()...)
}

func (*Websites) CustomFields() []fields.Entity {
	return []fields.Entity{{
		Key: "website", Label: "Websites", Module: "websites", Table: "websites",
		ViewPermission: ViewPermission, EditPermission: ManagePermission, Portal: true,
		Find: fields.FindModel(func(website Website) *int64 { return &website.ClientID }),
	}}
}

func (*Websites) Tour() []core.TourStep {
	return []core.TourStep{{
		Key:   "websites.websites",
		Title: "Websites",
		Body:  "The sites you build and look after, with where each is hosted and what it runs on. Tradehall checks every site every five minutes and emails you when one goes down or its certificate is about to expire.",
		Try:   "Add a client's site and run its first check.",
		Href:  "/websites",
	}, {
		Key:   "websites.changes",
		Title: "Website changes",
		Body:  "Changes clients ask for on their sites. Take a small one on with their plan hours or send a quote for a bigger one, then share a preview. Nothing goes live until the client approves it.",
		Try:   "Open a request and share a preview link.",
		Href:  "/website-changes",
	}}
}

func (*Websites) PortalTour() []core.TourStep {
	return []core.TourStep{{
		Key:   "websites.websites",
		Title: "Websites",
		Body:  "The websites we look after for you, whether each is up right now, and how reliably it has run this month.",
		Href:  "/portal/websites",
	}, {
		Key:   "websites.changes",
		Title: "Website changes",
		Body:  "Ask for a change to one of your websites here. We'll tell you whether it fits your plan's hours or needs a quote, and send you a preview to approve before anything goes live.",
		Href:  "/portal/website-changes",
	}}
}

// downBadge counts the websites the person can see that are down, on the list's Down tab.
func downBadge(ctx context.Context, user *models.User) (map[string]int, error) {
	visible, err := visibleWebsites(ctx, user, ViewPermission)
	if err != nil {
		return nil, err
	}
	down, err := model.Query[Website]().Scope(visible).WhereEq("status", string(Down)).Count(ctx)

	return map[string]int{"/websites?status=" + string(Down): int(down)}, err
}

// portalHasWebsites shows the portal entry only to contacts whose client has a website to show.
func portalHasWebsites(ctx context.Context, user *models.User) (bool, int, error) {
	visible, err := visibleWebsites(ctx, user, portalWebsites)
	if err != nil {
		return false, 0, err
	}
	exists, err := model.Query[Website]().Scope(visible).WhereEq("portal_visible", true).Exists(ctx)

	return exists, 0, err
}

// changesBadge counts the change requests the person can see that wait on staff: new ones and
// approved ones ready to go live. Both sit on the list's Open tab.
func changesBadge(ctx context.Context, user *models.User) (map[string]int, error) {
	visible, err := visibleChanges(ctx, user, ViewPermission)
	if err != nil {
		return nil, err
	}
	waiting, err := model.Query[ChangeRequest]().Scope(visible).WhereIn("status", []any{string(Requested), string(Approved)}).Count(ctx)

	return map[string]int{"/website-changes?status=open": int(waiting)}, err
}

// portalMayAskForChanges shows the portal entry to contacts with a website to ask about or a
// request already made.
func portalMayAskForChanges(ctx context.Context, user *models.User) (bool, int, error) {
	websites, err := visibleWebsites(ctx, user, portalChanges)
	if err != nil {
		return false, 0, err
	}
	if exists, err := model.Query[Website]().Scope(websites).WhereEq("portal_visible", true).Exists(ctx); err != nil || exists {
		return exists, 0, err
	}
	changes, err := visibleChanges(ctx, user, portalChanges)
	if err != nil {
		return false, 0, err
	}
	exists, err := model.Query[ChangeRequest]().Scope(changes).Exists(ctx)

	return exists, 0, err
}

// Details are what staff enter about a website.
type Details struct {
	Name          string
	URL           string
	Host          *string
	Stack         *string
	RepositoryURL *string
	AdminURL      *string
	ExpectedText  *string
	Notes         *string
	Monitored     bool
	PortalVisible bool
}

func (d Details) values() db.Values {
	return db.Values{
		"name": strings.TrimSpace(d.Name), "url": NormalizeURL(d.URL), "host": blankNil(d.Host), "stack": blankNil(d.Stack),
		"repository_url": blankNil(d.RepositoryURL), "admin_url": blankNil(d.AdminURL),
		"expected_text": blankNil(d.ExpectedText), "notes": blankNil(d.Notes),
		"monitored": d.Monitored, "portal_visible": d.PortalVisible,
	}
}

// Add records a client's website. A monitored one is checked on the next run.
func Add(ctx context.Context, clientID int64, details Details, by *models.User) (Website, error) {
	values := details.values()
	values["client_id"] = clientID
	values["status"] = string(Unknown)
	if !details.Monitored {
		values["status"] = string(Paused)
	}
	now := date.Now(ctx)
	values["created_at"], values["updated_at"] = now, now
	id, err := db.Table("websites").InsertGetID(ctx, values)
	if err != nil {
		return Website{}, err
	}
	website, err := model.Query[Website]().With("client").Find(ctx, id)
	if err != nil {
		return website, err
	}

	return website, event.Dispatch(ctx, WebsiteAdded{Website: website, By: userID(by)})
}

// Change saves new details. Turning checks off closes any open outage, and turning them back on
// starts the website over as not checked yet.
func Change(ctx context.Context, website Website, details Details) (Website, error) {
	values := details.values()
	now := date.Now(ctx)
	values["updated_at"] = now
	switch {
	case !details.Monitored && website.Monitored:
		values["status"], values["failures"], values["down_since"] = string(Paused), 0, nil
		if err := closeOutage(ctx, website.ID, now); err != nil {
			return website, err
		}
	case details.Monitored && !website.Monitored:
		values["status"], values["failures"] = string(Unknown), 0
	case NormalizeURL(details.URL) != website.URL:
		values["cert_expires_at"], values["cert_issuer"], values["cert_error"], values["cert_reminder"] = nil, nil, nil, nil
	}
	if _, err := db.Table("websites").WhereEq("id", website.ID).Update(ctx, values); err != nil {
		return website, err
	}

	return model.Query[Website]().With("client").Find(ctx, website.ID)
}

// Remove deletes a website, its outages, and its custom field values.
func Remove(ctx context.Context, website Website) error {
	if err := fields.Forget(ctx, "website", website.ID); err != nil {
		return err
	}

	return model.Delete(ctx, &website)
}

// NormalizeURL trims a URL and adds https:// when it has no scheme, so "example.com" works.
func NormalizeURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw != "" && !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}

	return raw
}

// validURL says whether the URL is an http or https address with a host.
func validURL(raw string) bool {
	parsed, err := url.Parse(NormalizeURL(raw))

	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Hostname() != ""
}

func blankNil(s *string) *string {
	if s == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*s)
	if trimmed == "" {
		return nil
	}

	return &trimmed
}

func userID(user *models.User) *int64 {
	if user == nil {
		return nil
	}

	return &user.ID
}

func websitePath(website Website) string {
	return fmt.Sprintf("/websites/%d", website.ID)
}
