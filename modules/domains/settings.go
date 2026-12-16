package domains

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"tradehall/core/access"
	"tradehall/core/models"
	"tradehall/modules/cloudflare"
)

func editSettings(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), ManagePermission); err != nil {
		return web.Fail(err)
	}
	options, err := currentOptions(r)
	if err != nil {
		return web.Fail(err)
	}
	connections, err := model.Query[cloudflare.Connection]().OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	list := make([]map[string]any, len(connections))
	for i, connection := range connections {
		count, err := model.Query[Domain]().WhereEq("connection_id", connection.ID).Count(r)
		if err != nil {
			return web.Fail(err)
		}
		var latest any
		last, err := model.Query[Sync]().WhereEq("connection_id", connection.ID).OrderByDesc("id").First(r)
		if err == nil {
			latest = last
		} else if !db.IsNotFound(err) {
			return web.Fail(err)
		}
		list[i] = map[string]any{"connection": connection, "domains": count, "latest_sync": latest, "missing": cloudflare.Missing(connection)}
	}

	namecheap, err := namecheapSummary(r)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Domains/Settings", inertia.Props{
		"options": options, "connections": list, "sections": portalSections, "namecheap": namecheap,
	})
}

type OptionsForm struct {
	ReminderDays  []int    `json:"reminder_days"`
	PortalFields  []string `json:"portal_fields"`
	BillRenewals  bool     `json:"bill_renewals"`
	RenewalPrice  string   `json:"renewal_price"`
	RenewalMarkup string   `json:"renewal_markup"`
	MarkupMax     string   `json:"renewal_markup_max"`
}

func (f *OptionsForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ReminderDays, rule.Max(10)),
		rule.Field(&f.RenewalPrice, rule.Max(12)),
		rule.Field(&f.RenewalMarkup, rule.Max(12)),
		rule.Field(&f.MarkupMax, rule.Max(12)),
	)
}

func updateSettings(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), ManagePermission); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[OptionsForm]()
	if err != nil {
		return web.Fail(err)
	}
	days := []int{}
	for _, d := range form.ReminderDays {
		if d < 1 || d > 365 {
			return web.Invalid("reminder_days", "Each reminder is between 1 and 365 days before expiry.")
		}
		if !slices.Contains(days, d) {
			days = append(days, d)
		}
	}
	slices.Sort(days)
	slices.Reverse(days)
	chosen := []string{}
	for _, section := range form.PortalFields {
		if !slices.Contains(portalSections, section) {
			return web.Invalid("portal_fields", "Choose from registration, security, nameservers, and DNS.")
		}
		if !slices.Contains(chosen, section) {
			chosen = append(chosen, section)
		}
	}
	price, ok := parseMoney(form.RenewalPrice)
	if !ok {
		return web.Invalid("renewal_price", "Enter the yearly price as an amount, such as 25.00.")
	}
	markup, ok := parseMoney(strings.TrimSuffix(strings.TrimSpace(form.RenewalMarkup), "%"))
	if !ok {
		return web.Invalid("renewal_markup", "Enter the markup as a percent, such as 50.")
	}
	markupMax, ok := parseMoney(form.MarkupMax)
	if !ok {
		return web.Invalid("renewal_markup_max", "Enter the most markup a year as an amount, such as 20.00.")
	}
	options := Options{ReminderDays: days, PortalFields: chosen, BillRenewals: form.BillRenewals}
	if price != nil {
		options.RenewalPrice = *price
	}
	if markup != nil {
		options.RenewalMarkup = *markup
	}
	if markupMax != nil {
		options.RenewalMarkupMax = *markupMax
	}
	if err := SaveOptions(r, options); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", "Domain settings saved.")

	return web.Redirect("/settings/domains")
}

func syncConnection(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, ManagePermission); err != nil {
		return web.Fail(err)
	}
	connection, err := model.FromRoute[cloudflare.Connection](r, "connection")
	if err != nil {
		return web.Fail(err)
	}
	if _, err := QueueSync(r, connection, "manual", &user.ID); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", "Syncing "+connection.Name+".")

	return web.Redirect("/settings/domains")
}

// namecheapSummary is what Settings > Domains shows about the Namecheap account.
func namecheapSummary(ctx context.Context) (map[string]any, error) {
	c := currentNamecheap(ctx)
	if !c.ready() {
		return map[string]any{"connected": false}, nil
	}
	count, err := model.Query[Domain]().WhereEq("registrar", string(Namecheap)).Count(ctx)
	if err != nil {
		return nil, err
	}
	var latest any
	last, err := model.Query[NamecheapSync]().OrderByDesc("id").First(ctx)
	if err == nil {
		latest = last
	} else if !db.IsNotFound(err) {
		return nil, err
	}

	return map[string]any{"connected": true, "username": c.Username, "sandbox": c.Sandbox, "domains": count, "latest_sync": latest}, nil
}

func syncNamecheap(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, ManagePermission); err != nil {
		return web.Fail(err)
	}
	if !NamecheapConnected(r) {
		return web.Abort(http.StatusUnprocessableEntity)
	}
	if _, err := QueueNamecheap(r, "manual", &user.ID); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", "Syncing Namecheap.")

	return web.Redirect("/settings/domains")
}
