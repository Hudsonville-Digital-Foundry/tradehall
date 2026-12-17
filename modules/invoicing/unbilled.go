package invoicing

import (
	"context"
	"sort"

	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/numeric"
	"go.laravel.com/web"

	"tradehall/core"
	"tradehall/core/access"
	"tradehall/core/models"
)

// UnbilledClient is one client's work waiting for an invoice.
type UnbilledClient struct {
	Client    models.Client         `json:"client"`
	Items     []models.BillableItem `json:"items"`
	Total     numeric.Decimal       `json:"total"`
	CanManage bool                  `json:"can_manage"`
}

// unbilledByClient is the unbilled work of every client the user may see invoices for, the largest
// total first.
func unbilledByClient(ctx context.Context, user *models.User, clientID *int64) ([]UnbilledClient, error) {
	scope, err := access.ScopeClients(ctx, user, viewInvoices)
	if err != nil {
		return nil, err
	}
	query := model.Query[models.Client]().Scope(scope)
	if clientID != nil {
		query = query.WhereEq("id", *clientID)
	}
	clients, err := query.Get(ctx)
	if err != nil || len(clients) == 0 {
		return []UnbilledClient{}, err
	}

	byID := map[int64]*UnbilledClient{}
	ids := make([]int64, 0, len(clients))
	for _, client := range clients {
		byID[client.ID] = &UnbilledClient{Client: client, Items: []models.BillableItem{}, Total: numeric.FromInt(0)}
		ids = append(ids, client.ID)
	}
	items, err := model.Query[models.BillableItem]().WhereIn("client_id", ids).WhereNull("billed_at").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}

	groups := []UnbilledClient{}
	for _, item := range items {
		group := byID[item.ClientID]
		group.Items = append(group.Items, item)
		group.Total = group.Total.Add(item.Amount())
	}
	for _, client := range clients {
		group := byID[client.ID]
		if len(group.Items) == 0 {
			continue
		}
		if user != nil {
			if group.CanManage, err = access.MayUseForClient(ctx, user, manageInvoices, client.ID); err != nil {
				return nil, err
			}
		}
		groups = append(groups, *group)
	}
	sort.SliceStable(groups, func(i, j int) bool {
		if c := groups[i].Total.Cmp(groups[j].Total); c != 0 {
			return c > 0
		}
		return groups[i].Client.Name < groups[j].Client.Name
	})

	return groups, nil
}

// unbilledIndex lists the work waiting for an invoice, by client.
func unbilledIndex(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, viewInvoices); err != nil {
		return web.Fail(err)
	}

	groups, err := unbilledByClient(r, user, nil)
	if err != nil {
		return web.Fail(err)
	}
	total := numeric.FromInt(0)
	for _, group := range groups {
		total = total.Add(group.Total)
	}

	sources := map[string]string{}
	for _, manifest := range core.RegistryFrom(r).Manifests() {
		sources[manifest.ID] = manifest.Name
	}

	return inertia.Render("Invoicing/Unbilled", inertia.Props{
		"clients": groups,
		"total":   total,
		"sources": sources,
	})
}
