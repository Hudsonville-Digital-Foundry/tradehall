package audit

import (
	"time"

	"go.laravel.com/model"
)

// Kind is a group of actions, the first part of an action key, such as invoice for invoice.voided.
type Kind struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// Kinds are the groups of actions the log records, for filters.
var Kinds = []Kind{
	{Key: "settings", Label: "Settings"},
	{Key: "integration", Label: "Integrations"},
	{Key: "user", Label: "People"},
	{Key: "role", Label: "Roles"},
	{Key: "impersonation", Label: "Portal views"},
	{Key: "client", Label: "Clients"},
	{Key: "invoice", Label: "Invoices"},
	{Key: "contract", Label: "Contracts"},
	{Key: "security_report", Label: "Security reports"},
	{Key: "agent", Label: "Agent approvals"},
	{Key: "tool", Label: "AI tool calls"},
	{Key: "audit", Label: "Audit log"},
}

// Vias are the ways a change can be made, for filters.
var Vias = []Kind{
	{Key: ViaWeb, Label: "Web"},
	{Key: ViaMCP, Label: "MCP client"},
	{Key: ViaAgent, Label: "Agent"},
	{Key: ViaAutomation, Label: "Automation"},
	{Key: ViaSystem, Label: "Automatic"},
}

// OfKind narrows a query to one group of actions.
func OfKind(query *model.Builder[Entry], kind string) *model.Builder[Entry] {
	return query.WhereLike("action", kind+".%", true)
}

// Since narrows a query to entries from the last few days.
func Since(query *model.Builder[Entry], since time.Time) *model.Builder[Entry] {
	return query.Where("created_at", ">=", since)
}
