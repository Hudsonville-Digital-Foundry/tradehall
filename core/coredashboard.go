package core

import (
	"context"
	"fmt"

	"go.laravel.com/model"
	"go.laravel.com/numeric"

	"tradehall/core/dashboard"
	"tradehall/core/models"
)

func coreDashboard() []dashboard.Source {
	return []dashboard.Source{{Order: 25, Permission: "clients.view", Load: unbilledWork}}
}

func unbilledWork(ctx context.Context, user *models.User) ([]dashboard.Widget, error) {
	items, err := model.Query[models.BillableItem]().WhereNull("billed_at").Get(ctx)
	if err != nil {
		return nil, err
	}

	total := numeric.FromInt(0)
	clients := map[int64]bool{}
	for _, item := range items {
		total = total.Add(item.Amount())
		clients[item.ClientID] = true
	}

	detail := fmt.Sprintf("For %d clients", len(clients))
	switch len(clients) {
	case 0:
		detail = "Nothing waiting to bill"
	case 1:
		detail = "For 1 client"
	}

	stat := dashboard.MoneyStat("Unbilled work", total).WithDetail(detail)
	// Staff who can see invoices get a link to the unbilled work, listed by client.
	canSee, err := user.Can(ctx, "invoicing.invoices.view")
	if err != nil {
		return nil, err
	}
	if canSee && len(clients) > 0 {
		stat = stat.WithHref("/invoices/unbilled")
	}

	return []dashboard.Widget{stat}, nil
}
