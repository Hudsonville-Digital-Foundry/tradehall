package domains

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"tradehall/core/access"
	"tradehall/core/fields"
	"tradehall/core/lists"
	"tradehall/core/models"
	"tradehall/modules/cloudflare"
)

// row is a domain as lists show it, without its DNS records.
func row(domain Domain, today date.Date) map[string]any {
	out := map[string]any{
		"id": domain.ID, "name": domain.Name, "registrar": domain.Registrar, "status": domain.Status,
		"expires_on": domain.ExpiresOn, "auto_renew": domain.AutoRenew, "locked": domain.Locked,
		"zone_status": domain.ZoneStatus, "name_servers": domain.NameServers.V, "account_name": domain.AccountName,
		"missing_since": domain.MissingSince, "excluded_at": domain.ExcludedAt, "portal_visible": domain.PortalVisible, "client": nil, "days_left": nil,
	}
	if domain.Client != nil {
		out["client"] = map[string]any{"id": domain.Client.ID, "name": domain.Client.Name}
	}
	if left, ok := domain.DaysLeft(today); ok {
		out["days_left"] = left
	}

	return out
}

// inView narrows a query to one of the list's views. Excluded domains show only in their own view.
func inView(query *model.Builder[Domain], view string, today date.Date) *model.Builder[Domain] {
	if view == "excluded" {
		return query.WhereNotNull("domains.excluded_at")
	}
	query = query.Scope(managed)
	switch view {
	case "renewals":
		return query.WhereNotNull("domains.expires_on").WhereNull("domains.missing_since").Where("domains.expires_on", "<=", today.AddDays(renewalWindow))
	case "unassigned":
		return query.WhereNull("domains.client_id").WhereNull("domains.missing_since")
	case "missing":
		return query.WhereNotNull("domains.missing_since")
	}

	return query
}

func index(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, ViewPermission); err != nil {
		return web.Fail(err)
	}
	today := date.Today(r)

	visible, err := visibleDomains(r, user, ViewPermission)
	if err != nil {
		return web.Fail(err)
	}
	clients, err := access.ScopeClients(r, user, ViewPermission)
	if err != nil {
		return web.Fail(err)
	}
	client, err := lists.ClientFilter[Domain](r, clients, "domains.client_id")
	if err != nil {
		return web.Fail(err)
	}
	// Renewals read soonest first unless someone picks another order.
	sort := "name"
	if r.URL.Query().Get("view") == "renewals" {
		sort = "expires"
	}
	found, list, err := lists.Get(r, model.Query[Domain]().Scope(visible).With("client"), lists.Spec[Domain]{
		SearchPlaceholder: "Find a domain or client",
		Search: func(q *model.Builder[Domain], pattern string) *model.Builder[Domain] {
			return lists.OrClientNamed(q.WhereLike("domains.name", pattern, false), "domains.client_id", pattern)
		},
		Sorts: map[string]string{
			"name": "domains.name", "client": lists.ClientName("domains.client_id"),
			"expires": "domains.expires_on", "account": "lower(domains.account_name)",
		},
		Sort: sort, Tiebreak: "domains.id", PerPage: 50,
		Filters: []lists.Filter[Domain]{
			{
				Key: "view", Label: "View", Default: "all", Tabs: true,
				Options: []lists.Option{
					{Value: "all", Label: "All"}, {Value: "renewals", Label: "Renewing in 60 days"},
					{Value: "unassigned", Label: "Unassigned"}, {Value: "missing", Label: "Missing"},
					{Value: "excluded", Label: "Excluded"},
				},
				Apply: func(q *model.Builder[Domain], value string) *model.Builder[Domain] { return inView(q, value, today) },
			},
			lists.Is[Domain]("registrar", "Registrar", "domains.registrar",
				lists.Option{Value: string(Cloudflare), Label: "Cloudflare"},
				lists.Option{Value: string(Namecheap), Label: "Namecheap"},
				lists.Option{Value: string(Elsewhere), Label: "Another registrar"},
			),
			{
				Key: "renewal", Label: "Renewal",
				Options: []lists.Option{{Value: "auto", Label: "Renews on its own"}, {Value: "manual", Label: "Needs renewing by hand"}},
				Apply: func(q *model.Builder[Domain], value string) *model.Builder[Domain] {
					if value == "auto" {
						return q.WhereEq("domains.auto_renew", true)
					}

					return q.WhereGroup(func(q *model.Builder[Domain]) *model.Builder[Domain] {
						return q.WhereNull("domains.auto_renew").OrWhereEq("domains.auto_renew", false)
					})
				},
			},
			{
				Key: "portal", Label: "Client portal",
				Options: []lists.Option{{Value: "shown", Label: "Shown"}, {Value: "hidden", Label: "Hidden"}},
				Apply: func(q *model.Builder[Domain], value string) *model.Builder[Domain] {
					return q.WhereEq("domains.portal_visible", value == "shown")
				},
			},
			client,
		},
	})
	if err != nil {
		return web.Fail(err)
	}
	rows := make([]map[string]any, len(found))
	for i, domain := range found {
		rows[i] = row(domain, today)
	}

	connected, err := model.Query[cloudflare.Connection]().Exists(r)
	if err != nil {
		return web.Fail(err)
	}
	connected = connected || NamecheapConnected(r)
	canManage, err := user.Can(r, ManagePermission)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Domains/Index", inertia.Props{
		"domains": rows, "list": list, "connected": connected, "can_manage": canManage,
	})
}

func show(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, ViewPermission); err != nil {
		return web.Fail(err)
	}
	domain, err := staffDomain(r, ViewPermission)
	if err != nil {
		return web.Fail(err)
	}
	if domain.ClientID != nil {
		client, err := model.Find[models.Client](r, *domain.ClientID)
		if err != nil {
			return web.Fail(err)
		}
		domain.Client = &client
	}
	canManage, err := access.Allows(r, user, ManagePermission, domainRecord(domain))
	if err != nil {
		return web.Fail(err)
	}
	clients := []map[string]any{}
	if canManage {
		choices, err := access.ScopeClients(r, user, ManagePermission)
		if err != nil {
			return web.Fail(err)
		}
		all, err := model.Query[models.Client]().Scope(choices).OrderBy("name").Get(r)
		if err != nil {
			return web.Fail(err)
		}
		for _, client := range all {
			clients = append(clients, map[string]any{"id": client.ID, "name": client.Name})
		}
	}
	customFields, err := fields.PanelFor(r, user, "domain", domain.ID)
	if err != nil {
		return web.Fail(err)
	}
	today := date.Today(r)
	var left any
	if n, ok := domain.DaysLeft(today); ok {
		left = n
	}

	options, err := currentOptions(r)
	if err != nil {
		return web.Fail(err)
	}
	renewals, err := model.Query[Renewal]().WhereEq("domain_id", domain.ID).OrderByDesc("expires_on").Limit(10).Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Domains/Show", inertia.Props{
		"domain": domain, "days_left": left, "clients": clients, "can_manage": canManage,
		"custom_fields": customFields, "sections": portalSections, "renewals": renewals,
		"billing": map[string]any{
			"enabled": options.BillRenewals, "yearly_price": yearlyPrice(domain, options),
			"default_price": options.RenewalPrice, "markup": options.RenewalMarkup,
			"markup_max": options.RenewalMarkupMax,
		},
	})
}

// DomainChanges is the domain page's form.
type DomainChanges struct {
	ClientID      *int64   `json:"client_id"`
	PortalVisible bool     `json:"portal_visible"`
	PortalFields  []string `json:"portal_fields"`
	Registrant    string   `json:"registrant"`
	Notes         string   `json:"notes"`
	// ExpiresOn is the renewal date for a domain whose registrar no sync reads.
	ExpiresOn    string `json:"expires_on"`
	RenewalCost  string `json:"renewal_cost"`
	RenewalPrice string `json:"renewal_price"`
	BillRenewals bool   `json:"bill_renewals"`
}

func (f *DomainChanges) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ClientID, model.Exists[models.Client]()),
		rule.Field(&f.Registrant, rule.Max(255)),
		rule.Field(&f.Notes, rule.Max(5000)),
		rule.Field(&f.ExpiresOn, rule.Max(10)),
		rule.Field(&f.RenewalCost, rule.Max(12)),
		rule.Field(&f.RenewalPrice, rule.Max(12)),
	)
}

func update(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, ManagePermission); err != nil {
		return web.Fail(err)
	}
	domain, err := staffDomain(r, ManagePermission)
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[DomainChanges]()
	if err != nil {
		return web.Fail(err)
	}
	if allowed, err := mayAssignTo(r, user, form.ClientID); err != nil {
		return web.Fail(err)
	} else if !allowed {
		return web.Invalid("client_id", "Pick a client you look after.")
	}
	chosen := []string{}
	for _, section := range form.PortalFields {
		if !slices.Contains(portalSections, section) {
			return web.Invalid("portal_fields", "Choose from registration, security, nameservers, and DNS.")
		}
		if !slices.Contains(chosen, section) {
			chosen = append(chosen, section)
		}
	}
	cost, ok := parseMoney(form.RenewalCost)
	if !ok {
		return web.Invalid("renewal_cost", "Enter the yearly cost as an amount, such as 10.44.")
	}
	price, ok := parseMoney(form.RenewalPrice)
	if !ok {
		return web.Invalid("renewal_price", "Enter the yearly price as an amount, such as 25.00.")
	}
	values := db.Values{
		"portal_fields": db.NewJSON(chosen), "registrant": nullable(strings.TrimSpace(form.Registrant)),
		"notes": nullable(strings.TrimSpace(form.Notes)), "renewal_cost": cost, "renewal_price": price,
		"bill_renewals": form.BillRenewals, "updated_at": time.Now(),
	}
	before := domain.ExpiresOn
	if !domain.Registrar.Synced() {
		values["expires_on"] = nil
		if text := strings.TrimSpace(form.ExpiresOn); text != "" {
			expires, err := date.Parse(text)
			if err != nil {
				return web.Invalid("expires_on", "Enter the renewal date as YYYY-MM-DD.")
			}
			values["expires_on"] = expires
		}
	}
	if err := model.Update(r, &domain, values); err != nil {
		return web.Fail(err)
	}
	saved, err := Assign(r, domain, form.ClientID, form.PortalVisible, user)
	if err != nil {
		return web.Fail(err)
	}
	toast := "Domain saved."
	// A domain registered elsewhere renews when staff move its date forward.
	if !saved.Registrar.Synced() {
		renewal, err := Renewed(r, saved, before)
		if err != nil {
			return web.Fail(err)
		}
		if renewal != nil && renewal.BillableID != nil {
			toast = "Domain saved. The renewal goes on the client's next invoice."
		}
	}
	inertia.Flash(r, "toast", toast)

	return web.Redirect(domainPath(domain))
}

// destroy forgets a domain, such as one transferred away. A sync adds it back if it's still in a
// connected account.
func destroy(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), ManagePermission); err != nil {
		return web.Fail(err)
	}
	domain, err := staffDomain(r, ManagePermission)
	if err != nil {
		return web.Fail(err)
	}
	if err := fields.Forget(r, "domain", domain.ID); err != nil {
		return web.Fail(err)
	}
	if err := model.Delete(r, &domain); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", domain.Name+" removed.")

	return web.Redirect("/domains")
}

// exclude takes a domain out of Tradehall's care, such as one in a connected account that isn't
// managed for a client.
func exclude(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, ManagePermission); err != nil {
		return web.Fail(err)
	}
	domain, err := staffDomain(r, ManagePermission)
	if err != nil {
		return web.Fail(err)
	}
	if _, err := Exclude(r, domain, &user.ID); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", domain.Name+" is excluded. Syncs leave it alone until you include it again.")

	return web.Back()
}

// include puts an excluded domain back in Tradehall's care.
func include(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), ManagePermission); err != nil {
		return web.Fail(err)
	}
	domain, err := staffDomain(r, ManagePermission)
	if err != nil {
		return web.Fail(err)
	}
	if _, err := Include(r, domain); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", domain.Name+" is included again. The next sync brings it up to date.")

	return web.Back()
}

func syncAll(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, ManagePermission); err != nil {
		return web.Fail(err)
	}
	queued, err := queueEverything(r, "manual", &user.ID)
	if err != nil {
		return web.Fail(err)
	}
	if queued == 0 {
		return web.Abort(http.StatusUnprocessableEntity)
	}
	inertia.Flash(r, "toast", "Syncing your registrars. Refresh in a minute to see changes.")

	return web.Back()
}

func clientTab(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, ViewPermission); err != nil {
		return web.Fail(err)
	}
	client, err := model.FromRoute[models.Client](r, "client")
	if err != nil {
		return web.Fail(err)
	}
	if allowed, err := access.MayUseForClient(r, user, ViewPermission, client.ID); err != nil {
		return web.Fail(err)
	} else if !allowed {
		return web.Fail(&web.Error{Status: http.StatusNotFound})
	}
	found, err := model.Query[Domain]().Scope(managed).WhereEq("client_id", client.ID).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	today := date.Today(r)
	rows := make([]map[string]any, len(found))
	for i, domain := range found {
		rows[i] = row(domain, today)
	}

	return inertia.Render("Domains/ClientTab", inertia.Props{"client": client, "domains": rows})
}
