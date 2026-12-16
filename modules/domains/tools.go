package domains

import (
	"context"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"tradehall/core/models"
	"tradehall/core/tools"
)

func allTools() []tools.Tool {
	id := map[string]any{"type": "integer"}

	return []tools.Tool{
		{
			Name: "domains_list", Module: "domains", Title: "List domains",
			Description: "List the domains synced from Cloudflare and Namecheap, soonest expiry first, with registrar, expiry date, " +
				"auto-renew, transfer lock, nameservers, and the client each belongs to. registrar is \"cloudflare\" " +
				"for Cloudflare Registrar domains, \"namecheap\" for domains registered at the connected Namecheap " +
				"account, or \"other\" for domains whose DNS is on Cloudflare but whose registration is elsewhere. Filter by client, by expiring within a number of days, or unassigned. " +
				"Domains staff excluded from Tradehall are left out unless excluded is true, which lists only those.",
			Schema: map[string]any{"type": "object", "properties": map[string]any{
				"client_id":            id,
				"expiring_within_days": map[string]any{"type": "integer", "minimum": 0, "maximum": 3650},
				"unassigned":           map[string]any{"type": "boolean"},
				"name_contains":        map[string]any{"type": "string"},
				"excluded":             map[string]any{"type": "boolean"},
			}},
			Permission: ViewPermission, Effect: tools.Read, Run: listTool,
		},
		{
			Name: "domains_get", Module: "domains", Title: "Get a domain",
			Description: "One domain by domain_id or name, with its registration, zone, SSL mode, DNSSEC, and DNS records.",
			Schema: map[string]any{"type": "object", "properties": map[string]any{
				"domain_id": id,
				"name":      map[string]any{"type": "string", "description": "Such as example.com."},
			}},
			Permission: ViewPermission, Effect: tools.Read, Run: getTool,
		},
		{
			Name: "domains_assign", Module: "domains", Title: "Assign a domain to a client",
			Description: "Assign a domain to a client, or pass client_id null to unassign it. portal_visible shows it " +
				"to the client's contacts in the portal, with the sections chosen on the domain's page.",
			Schema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"domain_id":      id,
					"client_id":      map[string]any{"type": []string{"integer", "null"}},
					"portal_visible": map[string]any{"type": "boolean"},
				},
				"required": []string{"domain_id", "client_id"},
			},
			Permission: ManagePermission, Effect: tools.Write, Run: assignTool,
		},
		{
			Name: "domains_set_billing", Module: "domains", Title: "Set how a domain's renewals are billed",
			Description: "Choose whether a domain's renewals go on its client's next invoice, and what the registrar " +
				"charges (cost_per_year, which the markup in Settings > Domains is added to) or a fixed price_per_year that " +
				"overrides it. Turn billing off for a domain the client already pays for another way, such as a recurring " +
				"invoice, so it isn't billed twice. Leave out what shouldn't change; send an empty string to clear a cost or price.",
			Schema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"domain_id":      id,
					"bill_renewals":  map[string]any{"type": "boolean"},
					"cost_per_year":  map[string]any{"type": "string", "description": "Such as 10.44."},
					"price_per_year": map[string]any{"type": "string", "description": "Such as 15.00."},
				},
				"required": []string{"domain_id"},
			},
			Permission: ManagePermission, Effect: tools.Write, Run: setBillingTool,
		},
		{
			Name: "domains_exclude", Module: "domains", Title: "Exclude a domain from Tradehall",
			Description: "Exclude a domain that isn't managed through Tradehall, such as the business's own domain in a " +
				"connected Cloudflare account. Syncs stop updating it, and it gets no renewal reminders, renewal billing, " +
				"dashboard entry, or portal page. It stays listed under the Excluded view. Undo with domains_include.",
			Schema:     map[string]any{"type": "object", "properties": map[string]any{"domain_id": id}, "required": []string{"domain_id"}},
			Permission: ManagePermission, Effect: tools.Write, Run: excludeTool,
		},
		{
			Name: "domains_include", Module: "domains", Title: "Include an excluded domain again",
			Description: "Put a domain excluded with domains_exclude back under Tradehall's care. The next sync brings it up to date.",
			Schema:      map[string]any{"type": "object", "properties": map[string]any{"domain_id": id}, "required": []string{"domain_id"}},
			Permission:  ManagePermission, Effect: tools.Write, Run: includeTool,
		},
		{
			Name: "domains_sync", Module: "domains", Title: "Sync domains from the registrars",
			Description: "Queue a sync of every connected Cloudflare account and, when connected, the Namecheap account, " +
				"instead of waiting for the next scheduled one. It only reads them; it never renews or changes a domain. " +
				"Namecheap syncs also update each domain's renewal cost from Namecheap's price. Results show on the domains " +
				"list in a minute or so.",
			Schema:     map[string]any{"type": "object", "properties": map[string]any{}},
			Permission: ManagePermission, Effect: tools.Write, Run: syncTool,
		},
		{
			Name: "domains_get_prices", Module: "domains", Title: "Get Namecheap renewal prices",
			Description: "Look up what Namecheap charges this business's account to renew a domain for one year, by TLD " +
				"(such as games or com) or domain name, including any fee Namecheap adds such as ICANN's. Use it to quote " +
				"a client or check a domain's renewal cost. Needs Namecheap connected on Settings > Integrations. Read only.",
			Schema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"tlds": map[string]any{
						"type": "array", "items": map[string]any{"type": "string"}, "minItems": 1, "maxItems": 20,
						"description": "TLDs or domain names, such as [\"games\", \"tcb-games.com\"].",
					},
				},
				"required": []string{"tlds"},
			},
			Permission: ViewPermission, Effect: tools.Read, Run: pricesTool,
		},
	}
}

type listInput struct {
	ClientID           *int64  `json:"client_id"`
	ExpiringWithinDays *int    `json:"expiring_within_days"`
	Unassigned         bool    `json:"unassigned"`
	NameContains       *string `json:"name_contains"`
	Excluded           bool    `json:"excluded"`
}

func listTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[listInput](call)
	if err != nil {
		return nil, err
	}

	visible, err := visibleDomains(ctx, call.User, ViewPermission)
	if err != nil {
		return nil, err
	}
	query := model.Query[Domain]().Scope(visible).With("client")
	if input.Excluded {
		query = query.WhereNotNull("excluded_at")
	} else {
		query = query.Scope(managed)
	}
	query = query.OrderByRaw("expires_on is null").OrderBy("expires_on").OrderBy("name").Limit(200)
	if input.ClientID != nil {
		query = query.WhereEq("client_id", *input.ClientID)
	}
	if input.Unassigned {
		query = query.WhereNull("client_id")
	}
	if input.ExpiringWithinDays != nil {
		query = query.WhereNotNull("expires_on").Where("expires_on", "<=", date.Today(ctx).AddDays(*input.ExpiringWithinDays))
	}
	if input.NameContains != nil && strings.TrimSpace(*input.NameContains) != "" {
		query = query.WhereLike("name", "%"+strings.ToLower(strings.TrimSpace(*input.NameContains))+"%", false)
	}
	found, err := query.Get(ctx)
	if err != nil {
		return nil, err
	}

	today := date.Today(ctx)
	list := make([]map[string]any, len(found))
	for i, domain := range found {
		row := payload(domain)
		if left, ok := domain.DaysLeft(today); ok {
			row["days_left"] = left
		}
		if domain.Client != nil {
			row["client_name"] = domain.Client.Name
		}
		list[i] = row
	}

	return map[string]any{"domains": list}, nil
}

type lookup struct {
	DomainID *int64  `json:"domain_id"`
	Name     *string `json:"name"`
}

func getTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[lookup](call)
	if err != nil {
		return nil, err
	}
	query := model.Query[Domain]().With("client")
	switch {
	case input.DomainID != nil:
		query = query.WhereEq("id", *input.DomainID)
	case input.Name != nil:
		query = query.WhereEq("name", strings.ToLower(strings.TrimSpace(*input.Name)))
	default:
		return nil, tools.InvalidInput("Pass domain_id or name.")
	}
	domain, err := query.First(ctx)
	if db.IsNotFound(err) {
		return nil, tools.NotFound("domain")
	}
	if err != nil {
		return nil, err
	}
	if err := reachable(ctx, call.User, ViewPermission, domain); err != nil {
		return nil, err
	}

	out := payload(domain)
	out["dns_records"] = domain.DNSRecords.V
	out["notes"] = domain.Notes
	out["portal_fields"] = domain.PortalFields.V
	if domain.Client != nil {
		out["client_name"] = domain.Client.Name
	}

	return map[string]any{"domain": out}, nil
}

type assignInput struct {
	DomainID      int64  `json:"domain_id"`
	ClientID      *int64 `json:"client_id"`
	PortalVisible *bool  `json:"portal_visible"`
}

func assignTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[assignInput](call)
	if err != nil {
		return nil, err
	}
	domain, err := model.Find[Domain](ctx, input.DomainID)
	if db.IsNotFound(err) {
		return nil, tools.NotFound("domain")
	}
	if err != nil {
		return nil, err
	}
	if err := reachable(ctx, call.User, ManagePermission, domain); err != nil {
		return nil, err
	}
	if input.ClientID != nil {
		if _, err := model.Find[models.Client](ctx, *input.ClientID); db.IsNotFound(err) {
			return nil, tools.NotFound("client")
		} else if err != nil {
			return nil, err
		}
		if allowed, err := mayAssignTo(ctx, call.User, input.ClientID); err != nil {
			return nil, err
		} else if !allowed {
			return nil, tools.NotFound("client")
		}
	}
	visible := domain.PortalVisible
	if input.PortalVisible != nil {
		visible = *input.PortalVisible
	} else if input.ClientID != nil && (domain.ClientID == nil || *domain.ClientID != *input.ClientID) {
		visible = true
	}
	if input.ClientID == nil {
		visible = false
	}

	updated, err := Assign(ctx, domain, input.ClientID, visible, call.User)
	if err != nil {
		return nil, err
	}

	return map[string]any{"domain": payload(updated)}, nil
}

type domainInput struct {
	DomainID int64 `json:"domain_id"`
}

// manageable loads the tool's domain for a caller who may manage it.
func manageable(ctx context.Context, call tools.Invocation) (Domain, error) {
	input, err := tools.Input[domainInput](call)
	if err != nil {
		return Domain{}, err
	}
	domain, err := model.Find[Domain](ctx, input.DomainID)
	if db.IsNotFound(err) {
		return domain, tools.NotFound("domain")
	}
	if err != nil {
		return domain, err
	}

	return domain, reachable(ctx, call.User, ManagePermission, domain)
}

func excludeTool(ctx context.Context, call tools.Invocation) (any, error) {
	domain, err := manageable(ctx, call)
	if err != nil {
		return nil, err
	}
	var by *int64
	if call.User != nil {
		by = &call.User.ID
	}
	updated, err := Exclude(ctx, domain, by)
	if err != nil {
		return nil, err
	}

	return map[string]any{"domain": payload(updated)}, nil
}

func includeTool(ctx context.Context, call tools.Invocation) (any, error) {
	domain, err := manageable(ctx, call)
	if err != nil {
		return nil, err
	}
	updated, err := Include(ctx, domain)
	if err != nil {
		return nil, err
	}

	return map[string]any{"domain": payload(updated)}, nil
}

func syncTool(ctx context.Context, call tools.Invocation) (any, error) {
	queued, err := queueEverything(ctx, "manual", &call.User.ID)
	if err != nil {
		return nil, err
	}
	if queued == 0 {
		return nil, tools.InvalidInput("No Cloudflare account or Namecheap account is connected. An owner connects them on Settings > Integrations.")
	}

	return map[string]any{"queued_syncs": queued}, nil
}

type pricesInput struct {
	TLDs []string `json:"tlds"`
}

func pricesTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[pricesInput](call)
	if err != nil {
		return nil, err
	}
	if len(input.TLDs) == 0 || len(input.TLDs) > 20 {
		return nil, tools.InvalidInput("Pass between 1 and 20 TLDs or domain names.")
	}
	if !NamecheapConnected(ctx) {
		return nil, tools.InvalidInput("Namecheap isn't connected. An owner connects it on Settings > Integrations.")
	}
	tlds := make([]string, len(input.TLDs))
	for i, entry := range input.TLDs {
		entry = strings.ToLower(strings.Trim(strings.TrimSpace(entry), "."))
		if strings.Contains(entry, ".") {
			entry = tldOf(entry)
		}
		tlds[i] = entry
	}
	prices, missing, err := NamecheapPrices(ctx, tlds)
	if err != nil {
		return nil, err
	}

	return map[string]any{"prices": prices, "not_offered": missing, "term": "1 year renewal"}, nil
}

type billingInput struct {
	BillRenewals *bool   `json:"bill_renewals"`
	CostPerYear  *string `json:"cost_per_year"`
	PricePerYear *string `json:"price_per_year"`
}

func setBillingTool(ctx context.Context, call tools.Invocation) (any, error) {
	domain, err := manageable(ctx, call)
	if err != nil {
		return nil, err
	}
	input, err := tools.Input[billingInput](call)
	if err != nil {
		return nil, err
	}
	values := db.Values{"updated_at": time.Now()}
	if input.BillRenewals != nil {
		values["bill_renewals"] = *input.BillRenewals
	}
	if input.CostPerYear != nil {
		cost, ok := parseMoney(*input.CostPerYear)
		if !ok {
			return nil, tools.InvalidInput("cost_per_year is an amount, such as 10.44.")
		}
		values["renewal_cost"] = cost
	}
	if input.PricePerYear != nil {
		price, ok := parseMoney(*input.PricePerYear)
		if !ok {
			return nil, tools.InvalidInput("price_per_year is an amount, such as 15.00.")
		}
		values["renewal_price"] = price
	}
	if err := model.Update(ctx, &domain, values); err != nil {
		return nil, err
	}
	if domain, err = model.Find[Domain](ctx, domain.ID); err != nil {
		return nil, err
	}
	options, err := currentOptions(ctx)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"domain": payload(domain), "bill_renewals": domain.BillRenewals, "cost_per_year": domain.RenewalCost,
		"price_per_year": domain.RenewalPrice, "yearly_price": yearlyPrice(domain, options),
		"billing_on_in_settings": options.BillRenewals,
	}, nil
}
