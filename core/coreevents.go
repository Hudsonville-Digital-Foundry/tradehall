package core

import (
	"context"
	"fmt"

	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/model"

	"tradehall/core/catalog"
	"tradehall/core/fields"
	"tradehall/core/models"
)

func coreEvents() []catalog.Kind {
	return []catalog.Kind{
		{
			Key:    "core.client_created",
			Module: "core",
			Label:  "Client added",
			Description: "A client business was added, by staff, an agent, or an automation. contact is the first " +
				"person added with it, its primary and billing contact, or null.",
			Example: map[string]any{"client": exampleClient(), "contact": map[string]any{
				"id": 12, "name": "Dan Whitfield", "title": "Agency principal", "email": "dan@lakeshore.test", "phone": "616-555-0143",
			}},
		},
		{
			Key:         "core.client_archived",
			Module:      "core",
			Label:       "Client archived",
			Description: "A client was archived because it's no longer active. Its sub-brands are archived with it.",
			Example:     map[string]any{"client": exampleClient()},
		},
		{
			Key:         "core.client_restored",
			Module:      "core",
			Label:       "Client restored",
			Description: "An archived client was brought back to the clients list.",
			Example:     map[string]any{"client": exampleClient()},
		},
		{
			Key:         "core.contact_joined",
			Module:      "core",
			Label:       "Contact joined the portal",
			Description: "A client's contact accepted their invitation and set a password.",
			Example: map[string]any{
				"client":  exampleClient(),
				"contact": map[string]any{"id": 12, "name": "Dana Whitfield", "email": "dana@lakeshore.test"},
			},
		},
		{
			Key:    "core.custom_fields_changed",
			Module: "core",
			Label:  "Custom field changed",
			Description: "Someone changed custom field values on a client or another record. entity names the record " +
				"type, the record is under that name with its custom_fields, and changes holds each changed field's " +
				"from and to.",
			Example: map[string]any{
				"entity": "client",
				"client": exampleClient(),
				"changes": map[string]any{
					"lead_stage": map[string]any{"from": "Contacted", "to": "Proposal sent"},
				},
			},
		},
	}
}

func exampleClient() map[string]any {
	return map[string]any{
		"id": 7, "name": "Lakeshore Insurance Agency", "notes": nil, "parent_id": nil,
		"custom_fields": map[string]any{"lead_stage": "Proposal sent", "referral_source": "Chamber of commerce"},
	}
}

// CreateClient adds a client with its custom field values, cleaned by fields.Validate, and its
// first contact when one is given, and announces it.
func CreateClient(ctx context.Context, client *models.Client, values fields.Values, first FirstContact, by *models.User) error {
	if err := model.Create(ctx, client); err != nil {
		return err
	}
	if err := fields.SaveNew(ctx, "client", client.ID, values); err != nil {
		return err
	}
	contact, err := addFirstContact(ctx, *client, first, by)
	if err != nil {
		return err
	}

	return catalog.Publish(ctx, "core.client_created", &client.ID, map[string]any{"client": client, "contact": contact})
}

// ClientUpdated is dispatched after staff or a tool change a client's details, so modules that
// keep a copy, such as the client's Stripe customer, can catch up.
type ClientUpdated struct {
	Client models.Client
}

// UpdateClient saves changes to a client's details and announces them.
func UpdateClient(ctx context.Context, client *models.Client, values db.Values) error {
	if err := model.Update(ctx, client, values); err != nil {
		return err
	}

	return event.Dispatch(ctx, ClientUpdated{Client: *client})
}

func coreEntities() []fields.Entity {
	return []fields.Entity{{
		Key: "client", Label: "Clients", Module: "core", Table: "clients",
		ViewPermission: "clients.view", EditPermission: "clients.manage", Portal: true,
		Find: fields.FindModel(func(client models.Client) *int64 { return &client.ID }),
	}}
}

func publishFieldChanges(ctx context.Context, changed fields.Changed) error {
	entity, ok := fields.From(ctx).Entity(changed.Entity)
	if !ok {
		return nil
	}
	record, err := entity.Find(ctx, changed.RecordID)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("custom fields: finding %s %d: %w", changed.Entity, changed.RecordID, err)
	}

	return catalog.Publish(ctx, "core.custom_fields_changed", record.ClientID, map[string]any{
		"entity":   entity.Key,
		entity.Key: record.Data,
		"changes":  changed.Changes,
	})
}
