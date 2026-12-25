package core

import (
	"context"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"tradehall/core/access"
	"tradehall/core/activity"
	"tradehall/core/fields"
	"tradehall/core/impersonation"
	"tradehall/core/models"
	"tradehall/core/tools"
)

// coreTools are core's own tools: finding, reading, and adding clients.
func coreTools() []tools.Tool {
	return []tools.Tool{
		{
			Name: "clients_search", Module: "core", Title: "Search clients",
			Description: "Find clients by part of their name, email, or phone, or by custom field. Returns up to 25 " +
				"matches with their IDs and custom fields. Leave the query out to list clients alphabetically. Archived " +
				"clients are left out unless include_archived is true.",
			Schema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{"type": "string", "description": "Part of a name, email address, or phone number."},
					"custom_fields": map[string]any{
						"type": "object",
						"description": "Field keys to the value to match, such as {\"lead_stage\": \"Qualified\"}. Text " +
							"matches part of the value; select, multi_select, user, and checkbox match exactly.",
						"additionalProperties": map[string]any{"type": "string"},
					},
					"include_archived": map[string]any{"type": "boolean", "description": "Also find clients archived because they're no longer active."},
					"limit":            map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
				},
			},
			Permission: "clients.view",
			Effect:     tools.Read,
			Run:        searchClients,
		},
		{
			Name: "clients_get", Module: "core", Title: "Get a client",
			Description: "A client's details and custom fields, the billing address it's invoiced at (its own or its parent's), their contacts (people with title, email, phone, and " +
				"whether they're the primary or billing contact or can use the portal), its parent client and " +
				"sub-brands, and their 20 most recent activities from every module.",
			Schema:     tools.ClientIDSchema(),
			Permission: "clients.view",
			Effect:     tools.Read,
			Run:        getClient,
		},
		{
			Name: "clients_create", Module: "core", Title: "Add a client",
			Description: "Add a new client business. Search first so you don't add one that already exists. Set " +
				"parent_id to add it as a sub-brand of another client, such as one shop of an owner's several. " +
				"A client's email addresses and phone numbers live on its contacts: give contact to add the first " +
				"person as its primary and billing contact, and clients_add_contact adds more.",
			Schema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name": map[string]any{"type": "string"},
					"contact": map[string]any{
						"type":        "object",
						"description": "The first person at the client. No portal login is made; clients_set_portal_access does that.",
						"properties": map[string]any{
							"name": map[string]any{"type": "string"}, "title": map[string]any{"type": "string"},
							"email": map[string]any{"type": "string"}, "phone": map[string]any{"type": "string"},
						},
						"required": []string{"name"},
					},
					"notes":     map[string]any{"type": "string"},
					"parent_id": map[string]any{"type": "integer", "description": "The client this one is a sub-brand of."},
					"address":   AddressSchema(false),
					"custom_fields": map[string]any{
						"type":        "object",
						"description": "Custom field keys to values. custom_fields_list names the fields and their types.",
					},
				},
				"required": []string{"name"},
			},
			Permission: "clients.manage",
			Effect:     tools.Write,
			Run:        addClient,
		},
		{
			Name: "impersonations_list", Module: "core", Title: "List portal views",
			Description: "The latest times staff viewed the client portal as a client contact, newest first: who, as whom, " +
				"which client, the reason given, whether they switched to acting as the contact (and why), when it " +
				"ended, and each change made while acting. Read-only; viewing as a contact can't be started from here.",
			Schema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"client_id": map[string]any{"type": "integer", "description": "Only views of this client's contacts."},
					"limit":     map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
				},
			},
			Permission: access.Users,
			Effect:     tools.Read,
			Run:        listImpersonations,
		},
		{
			Name: "users_check_access", Module: "core", Title: "Check access",
			Description: "Whether a person (staff, agent, or client contact) may use a permission, either at all or for " +
				"one client's records (client_id) or one record described by its attributes (such as {\"client_id\": 4, " +
				"\"assignee_id\": 7}). Returns each grant that bears on it: where it comes from (role, person, portal, " +
				"assigned_clients_only), its conditions in words, whether it holds, and which one decides. Use it to " +
				"explain why someone can or can't see something. Permission keys come from Settings > Roles and " +
				"Settings > Portal access, such as clients.view or support.portal.tickets.",
			Schema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"user_id":    map[string]any{"type": "integer"},
					"permission": map[string]any{"type": "string", "description": "A permission key, such as clients.view."},
					"client_id":  map[string]any{"type": "integer", "description": "Ask about this client's records."},
					"record":     map[string]any{"type": "object", "description": "The record's attributes. Leave out to ask about the permission at all."},
				},
				"required": []string{"user_id", "permission"},
			},
			Permission: access.Roles,
			Effect:     tools.Read,
			Run:        checkAccess,
		},
	}
}

type impersonationSearch struct {
	ClientID int64 `json:"client_id"`
	Limit    int   `json:"limit"`
}

func listImpersonations(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[impersonationSearch](call)
	if err != nil {
		return nil, err
	}
	if input.Limit <= 0 || input.Limit > 100 {
		input.Limit = 25
	}

	rows, err := impersonation.Latest(ctx, input.Limit, input.ClientID)
	if err != nil {
		return nil, err
	}

	return map[string]any{"impersonations": rows}, nil
}

type clientSearch struct {
	Query           string            `json:"query"`
	CustomFields    map[string]string `json:"custom_fields"`
	IncludeArchived bool              `json:"include_archived"`
	Limit           int               `json:"limit"`
}

func searchClients(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[clientSearch](call)
	if err != nil {
		return nil, err
	}

	limit := input.Limit
	if limit <= 0 {
		limit = 25
	}

	query := model.Query[models.Client]()
	if call.User != nil {
		visible, err := access.ScopeClients(ctx, call.User, "clients.view")
		if err != nil {
			return nil, err
		}
		query = query.Scope(visible)
	}
	if !input.IncludeArchived {
		query = query.Scope(models.Unarchived)
	}
	query, err = fields.Apply(ctx, query, "client", fields.List{Filters: input.CustomFields})
	if err != nil {
		return nil, err
	}
	query = query.OrderBy("name").Limit(min(limit, 100))
	if term := strings.TrimSpace(input.Query); term != "" {
		pattern := "%" + term + "%"
		query = query.WhereGroup(func(q *model.Builder[models.Client]) *model.Builder[models.Client] {
			return models.OrHasContactMatching(q.WhereLike("clients.name", pattern, false), pattern)
		})
	}

	clients, err := query.Get(ctx)
	if err != nil {
		return nil, err
	}

	ids := []int64{}
	for _, client := range clients {
		ids = append(ids, client.ID)
	}
	values, err := fields.Load(ctx, "client", ids...)
	if err != nil {
		return nil, err
	}
	primaries, err := models.PrimaryContacts(ctx, ids...)
	if err != nil {
		return nil, err
	}
	found := []map[string]any{}
	for _, client := range clients {
		row := map[string]any{"id": client.ID, "name": client.Name, "primary_contact": nil, "custom_fields": values[client.ID]}
		if contact, ok := primaries[client.ID]; ok {
			row["primary_contact"] = map[string]any{"id": contact.ID, "name": contact.Name, "email": contact.Email, "phone": contact.Phone}
		}
		found = append(found, row)
	}

	return map[string]any{"clients": found}, nil
}

// ClientID is the input of a tool that takes only a client's ID.
type ClientID struct {
	ClientID int64 `json:"client_id"`
}

func getClient(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[ClientID](call)
	if err != nil {
		return nil, err
	}

	client, err := ToolClient(ctx, call.User, input.ClientID, "clients.view")
	if err != nil {
		return nil, err
	}

	contacts, err := contactsFor(ctx, client.ID)
	if err != nil {
		return nil, err
	}
	subBrands := model.Query[models.Client]().WhereEq("parent_id", client.ID).OrderBy("name")
	if call.User != nil {
		visible, err := access.ScopeClients(ctx, call.User, "clients.view")
		if err != nil {
			return nil, err
		}
		subBrands = subBrands.Scope(visible)
	}
	brands, err := subBrands.Get(ctx)
	if err != nil {
		return nil, err
	}
	staff, err := ClientStaff(ctx, client.ID)
	if err != nil {
		return nil, err
	}
	billingAddress, err := models.BillingAddress(ctx, client.ID)
	if err != nil {
		return nil, err
	}
	result := map[string]any{
		"client": client, "billing_address": billingAddress, "contacts": contacts, "sub_brands": brands, "assigned_staff": staff,
	}
	if client.ParentID != nil {
		parent, err := model.Find[models.Client](ctx, *client.ParentID)
		if err != nil {
			return nil, err
		}
		parentContacts, err := contactsFor(ctx, parent.ID)
		if err != nil {
			return nil, err
		}
		result["parent"] = parent
		result["parent_contacts"] = parentContacts
	}

	activities, err := activity.Recent(ctx, client.ID, 20)
	if err != nil {
		return nil, err
	}
	values, err := fields.Load(ctx, "client", client.ID)
	if err != nil {
		return nil, err
	}

	result["custom_fields"] = values[client.ID]
	result["recent_activity"] = activities

	return result, nil
}

// contactsFor lists a client's people for a tool, with whether each can sign in to the portal.
func contactsFor(ctx context.Context, clientID int64) ([]map[string]any, error) {
	contacts, err := models.ContactsOf(ctx, clientID)
	if err != nil {
		return nil, err
	}
	rows := []map[string]any{}
	for _, contact := range contacts {
		rows = append(rows, contactRow(contact))
	}

	return rows, nil
}

type newClient struct {
	Name         string         `json:"name"`
	Contact      FirstContact   `json:"contact"`
	Notes        *string        `json:"notes"`
	ParentID     *int64         `json:"parent_id"`
	Address      models.Address `json:"address"`
	CustomFields map[string]any `json:"custom_fields"`
}

func addClient(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[newClient](call)
	if err != nil {
		return nil, err
	}

	if strings.TrimSpace(input.Name) == "" {
		return nil, tools.InvalidInput("A client needs a name.")
	}

	if input.ParentID != nil {
		if _, err := ToolClient(ctx, call.User, *input.ParentID, "clients.manage"); err != nil {
			return nil, parentNotFound(err)
		}
		problem, err := models.ParentProblem(ctx, 0, input.ParentID)
		if err != nil {
			return nil, err
		}
		if problem != "" {
			return nil, tools.InvalidInput(problem)
		}
	}

	values, invalid, err := fields.Validate(ctx, "client", input.CustomFields, true)
	if err != nil {
		return nil, err
	}
	if len(invalid) > 0 {
		return nil, tools.InvalidInput(problems(invalid))
	}

	if problem := input.Contact.Problem(); problem != "" {
		return nil, tools.InvalidInput(problem)
	}
	address, err := toolAddress(input.Address)
	if err != nil {
		return nil, err
	}

	client := models.Client{Name: strings.TrimSpace(input.Name), Notes: input.Notes, ParentID: input.ParentID}
	client.SetAddress(address)
	if err := CreateClient(ctx, &client, values, input.Contact, call.User); err != nil {
		return nil, err
	}
	if err := AssignCreator(ctx, call.User, client); err != nil {
		return nil, err
	}
	contacts, err := models.ContactsOf(ctx, client.ID)
	if err != nil {
		return nil, err
	}

	return map[string]any{"client": client, "contacts": contacts, "custom_fields": values}, nil
}

type accessCheck struct {
	UserID     int64          `json:"user_id"`
	Permission string         `json:"permission"`
	ClientID   int64          `json:"client_id"`
	Record     map[string]any `json:"record"`
}

func checkAccess(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[accessCheck](call)
	if err != nil {
		return nil, err
	}
	user, err := model.Find[models.User](ctx, input.UserID)
	if db.IsNotFound(err) {
		return nil, tools.NotFound("user")
	}
	if err != nil {
		return nil, err
	}
	record, err := recordToCheck(ctx, input.ClientID, input.Record)
	if err != nil {
		return nil, err
	}

	return access.Explain(ctx, &user, input.Permission, record)
}

// recordToCheck is the record an access check is about: a client's, its attributes overridden by
// any given, or nil to ask about the permission at all.
func recordToCheck(ctx context.Context, clientID int64, attributes map[string]any) (access.Record, error) {
	if clientID == 0 && attributes == nil {
		return nil, nil
	}
	record := access.Record{}
	if clientID != 0 {
		client, err := model.Find[models.Client](ctx, clientID)
		if db.IsNotFound(err) {
			return nil, tools.NotFound("client")
		}
		if err != nil {
			return nil, err
		}
		record = access.ClientRecord(client)
	}
	for key, value := range attributes {
		record[key] = value
	}

	return record, nil
}
