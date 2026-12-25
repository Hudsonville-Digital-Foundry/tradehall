package core

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"maps"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"tradehall/actions"
	"tradehall/core/access"
	"tradehall/core/models"
	"tradehall/core/tools"
)

// contactTools change a client's details and its people, as the client page does.
func contactTools() []tools.Tool {
	id := map[string]any{"type": "integer"}
	text := map[string]any{"type": "string"}
	contact := map[string]any{
		"client_id":  id,
		"contact_id": id,
	}
	details := map[string]any{
		"name": text, "title": text, "email": text, "phone": text, "notes": text,
		"is_primary": map[string]any{"type": "boolean", "description": "The client's main contact. Setting it moves it from anyone else."},
		"is_billing": map[string]any{"type": "boolean", "description": "Gets invoices and billing email."},
		"reply_channel": map[string]any{
			"type": "string", "enum": models.ReplyChannels,
			"description": "How they hear back on tickets they open in the portal or staff open for them. " +
				"Tickets they text or email in stay on that channel. text needs a phone that takes texts.",
		},
		"portal": map[string]any{
			"type": "boolean",
			"description": "Can sign in to the client portal. Turning it on emails them an invitation to choose a " +
				"password, so confirm with the user first; it needs an email address and permission to manage users.",
		},
	}
	with := func(base map[string]any, keys ...string) map[string]any {
		properties := map[string]any{}
		for key, value := range details {
			properties[key] = value
		}
		for _, key := range keys {
			properties[key] = base[key]
		}

		return properties
	}

	return []tools.Tool{
		{
			Name: "clients_update", Module: "core", Title: "Update a client",
			Description: "Change a client's name, notes, or billing address, or make it a sub-brand of another " +
				"client with parent_id (null makes it stand alone). Sub-brands go one level deep. Leave out what " +
				"shouldn't change. custom_fields_set changes custom fields.",
			Schema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"client_id": id, "name": text, "notes": text,
					"parent_id": map[string]any{"type": []string{"integer", "null"}, "description": "The client this one is a sub-brand of."},
					"address":   AddressSchema(true),
				},
				"required": []string{"client_id"},
			},
			Permission: "clients.manage", Effect: tools.Write, Run: updateClient,
		},
		{
			Name: "clients_list_contacts", Module: "core", Title: "List a client's contacts",
			Description: "A client's people: name, title, email, phone, notes, whether they're the primary or billing " +
				"contact, and whether they can sign in to the portal.",
			Schema:     tools.ClientIDSchema(),
			Permission: "clients.view", Effect: tools.Read, Run: listContacts,
		},
		{
			Name: "clients_add_contact", Module: "core", Title: "Add a contact",
			Description: "Add a person at a client. Set portal to true to email them an invitation to the client " +
				"portal; confirm that with the user first.",
			Schema:     map[string]any{"type": "object", "properties": with(contact, "client_id"), "required": []string{"client_id", "name"}},
			Permission: "clients.manage", Effect: tools.Write, Run: addContact,
		},
		{
			Name: "clients_update_contact", Module: "core", Title: "Update a contact",
			Description: "Change a contact's details, or turn their portal sign-in on or off with portal. Turning it " +
				"on emails an invitation, so confirm with the user first; turning it off keeps their past tickets " +
				"and messages. Leave out what shouldn't change, and send an empty string to clear a field.",
			Schema:     map[string]any{"type": "object", "properties": with(contact, "contact_id"), "required": []string{"contact_id"}},
			Permission: "clients.manage", Effect: tools.Write, Run: updateContact,
		},
		{
			Name: "clients_remove_contact", Module: "core", Title: "Remove a contact",
			Description: "Remove a person from a client and turn off their portal sign-in. Their past tickets and " +
				"messages stay. Confirm with the user first.",
			Schema:     map[string]any{"type": "object", "properties": map[string]any{"contact_id": id}, "required": []string{"contact_id"}},
			Permission: "clients.manage", Effect: tools.Write, Run: removeContact,
		},
		{
			Name: "clients_invite_contact", Module: "core", Title: "Resend a portal invitation",
			Description: "Email a contact who has portal access a new link to choose a password, such as when the " +
				"first one expired. Confirm with the user first.",
			Schema:     map[string]any{"type": "object", "properties": map[string]any{"contact_id": id}, "required": []string{"contact_id"}},
			Permission: access.Users, Effect: tools.Write, Run: inviteContact,
		},
	}
}

type clientChanges struct {
	ClientID int64   `json:"client_id"`
	Name     *string `json:"name"`
	Notes    *string `json:"notes"`
	// ParentID is left out to keep the parent, and null to make the client stand alone.
	ParentID jsontext.Value `json:"parent_id"`
	// Address is left out to keep the address, and null to remove it.
	Address jsontext.Value `json:"address"`
}

// AddressSchema describes a billing address in a tool's input. nullable lets null remove it.
func AddressSchema(nullable bool) map[string]any {
	text := map[string]any{"type": "string"}
	schema := map[string]any{
		"type": "object",
		"description": "The billing address printed on invoices and sent to Stripe, which needs it for tax. It " +
			"replaces the whole address. Street, city, postal code, and country are needed, and a state in the " +
			"US and Canada. A sub-brand without one uses its parent's.",
		"properties": map[string]any{
			"line1": text, "line2": text, "city": text, "postal_code": text,
			"state":   map[string]any{"type": "string", "description": "Such as MI."},
			"country": map[string]any{"type": "string", "description": "Two-letter code, such as US."},
		},
	}
	if nullable {
		schema["type"] = []string{"object", "null"}
		schema["description"] = schema["description"].(string) + " null removes it."
	}

	return schema
}

// toolAddress is a cleaned address from a tool's input, or why it can't be saved.
func toolAddress(address models.Address) (models.Address, error) {
	address = address.Clean()
	if field, problem := address.Problem(); problem != "" {
		return address, tools.InvalidInput("address." + field + ": " + problem)
	}

	return address, nil
}

func updateClient(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[clientChanges](call)
	if err != nil {
		return nil, err
	}
	client, err := ToolClient(ctx, call.User, input.ClientID, "clients.manage")
	if err != nil {
		return nil, err
	}

	values := db.Values{}
	if input.Name != nil {
		if strings.TrimSpace(*input.Name) == "" {
			return nil, tools.InvalidInput("A client needs a name.")
		}
		values["name"] = strings.TrimSpace(*input.Name)
	}
	if input.Notes != nil {
		values["notes"] = blankToNil(input.Notes)
	}
	if len(input.ParentID) > 0 {
		var parentID *int64
		if err := json.Unmarshal(input.ParentID, &parentID); err != nil {
			return nil, tools.InvalidInput("parent_id must be a client ID or null.")
		}
		if parentID != nil {
			if _, err := ToolClient(ctx, call.User, *parentID, "clients.manage"); err != nil {
				return nil, parentNotFound(err)
			}
		}
		problem, err := models.ParentProblem(ctx, client.ID, parentID)
		if err != nil {
			return nil, err
		}
		if problem != "" {
			return nil, tools.InvalidInput(problem)
		}
		values["parent_id"] = parentID
	}
	if len(input.Address) > 0 {
		var given *models.Address
		if err := json.Unmarshal(input.Address, &given); err != nil {
			return nil, tools.InvalidInput("address must be an object with line1, line2, city, state, postal_code, and country, or null.")
		}
		address := models.Address{}
		if given != nil {
			if address, err = toolAddress(*given); err != nil {
				return nil, err
			}
		}
		maps.Copy(values, address.Values())
	}
	if len(values) == 0 {
		return map[string]any{"client": client}, nil
	}

	if err := UpdateClient(ctx, &client, values); err != nil {
		return nil, err
	}

	return map[string]any{"client": client}, nil
}

func listContacts(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[ClientID](call)
	if err != nil {
		return nil, err
	}
	if _, err := ToolClient(ctx, call.User, input.ClientID, "clients.view"); err != nil {
		return nil, err
	}
	contacts, err := contactsFor(ctx, input.ClientID)
	if err != nil {
		return nil, err
	}

	return map[string]any{"contacts": contacts}, nil
}

type contactInput struct {
	ClientID  int64   `json:"client_id"`
	ContactID int64   `json:"contact_id"`
	Name      *string `json:"name"`
	Title     *string `json:"title"`
	Email     *string `json:"email"`
	Phone     *string `json:"phone"`
	Notes     *string `json:"notes"`
	IsPrimary *bool   `json:"is_primary"`
	IsBilling *bool   `json:"is_billing"`
	Portal    *bool   `json:"portal"`

	ReplyChannel *models.ReplyChannel `json:"reply_channel"`
}

func addContact(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[contactInput](call)
	if err != nil {
		return nil, err
	}
	if _, err := ToolClient(ctx, call.User, input.ClientID, "clients.manage"); err != nil {
		return nil, err
	}
	if input.Name == nil || strings.TrimSpace(*input.Name) == "" {
		return nil, tools.InvalidInput("A contact needs a name.")
	}

	portal := input.Portal != nil && *input.Portal
	contact := models.ClientContact{ClientID: input.ClientID}
	fillContact(&contact, input)

	return saveContact(ctx, call.User, &contact, portal, portal)
}

func updateContact(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[contactInput](call)
	if err != nil {
		return nil, err
	}
	contact, err := findContact(ctx, call.User, input.ContactID, "clients.manage")
	if err != nil {
		return nil, err
	}
	if input.Name != nil && strings.TrimSpace(*input.Name) == "" {
		return nil, tools.InvalidInput("A contact needs a name.")
	}

	portal := contact.HasPortal()
	if input.Portal != nil {
		portal = *input.Portal
	}
	fillContact(&contact, input)

	return saveContact(ctx, call.User, &contact, portal, portal != contact.HasPortal())
}

// saveContact saves a contact through the same rules as the client page. Changing portal access
// creates, invites, or deactivates a login, so it needs permission to manage users.
func saveContact(ctx context.Context, user *models.User, contact *models.ClientContact, portal, portalChanges bool) (any, error) {
	if portalChanges {
		if allowed, err := user.Can(ctx, access.Users); err != nil {
			return nil, err
		} else if !allowed {
			return nil, tools.Denied("Turning portal access on or off needs permission to manage users.")
		}
	}
	invited := portal && !contact.HasPortal()

	err := actions.SaveContact(ctx, contact, portal, user)
	if problem, ok := errors.AsType[*actions.ContactProblem](err); ok {
		return nil, tools.InvalidInput(problem.Message)
	} else if err != nil {
		return nil, err
	}

	return map[string]any{"contact": contactRow(*contact), "invited": invited}, nil
}

func fillContact(contact *models.ClientContact, input contactInput) {
	if input.Name != nil {
		contact.Name = strings.TrimSpace(*input.Name)
	}
	for field, value := range map[**string]*string{&contact.Title: input.Title, &contact.Email: input.Email, &contact.Phone: input.Phone, &contact.Notes: input.Notes} {
		if value != nil {
			*field = blankToNil(value)
		}
	}
	if input.IsPrimary != nil {
		contact.IsPrimary = *input.IsPrimary
	}
	if input.IsBilling != nil {
		contact.IsBilling = *input.IsBilling
	}
	if input.ReplyChannel != nil {
		contact.ReplyChannel = *input.ReplyChannel
	}
}

type contactID struct {
	ContactID int64 `json:"contact_id"`
}

func removeContact(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[contactID](call)
	if err != nil {
		return nil, err
	}
	contact, err := findContact(ctx, call.User, input.ContactID, "clients.manage")
	if err != nil {
		return nil, err
	}
	if contact.HasPortal() {
		if allowed, err := call.User.Can(ctx, access.Users); err != nil {
			return nil, err
		} else if !allowed {
			return nil, tools.Denied("Removing a contact with portal access needs permission to manage users.")
		}
	}
	if err := actions.RemoveContact(ctx, &contact); err != nil {
		return nil, err
	}

	return map[string]any{"removed": contact.ID, "name": contact.Name}, nil
}

func inviteContact(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[contactID](call)
	if err != nil {
		return nil, err
	}
	contact, err := findContact(ctx, call.User, input.ContactID, "clients.view")
	if err != nil {
		return nil, err
	}
	if !contact.HasPortal() {
		return nil, tools.InvalidInput("That contact has no portal access. Turn it on with clients_update_contact, which sends the invitation.")
	}
	if err := actions.SendInvitation(ctx, contact.User, call.User); err != nil {
		return nil, err
	}

	return map[string]any{"invited": contact.User.Email}, nil
}

// findContact loads a contact with their portal account, as not found when the user's grants for
// the permission don't reach the contact's client.
func findContact(ctx context.Context, user *models.User, id int64, permission string) (models.ClientContact, error) {
	contact, err := model.Query[models.ClientContact]().With("user").Find(ctx, id)
	if db.IsNotFound(err) {
		return contact, tools.NotFound("contact")
	}
	if err != nil {
		return contact, err
	}
	if _, err := ToolClient(ctx, user, contact.ClientID, permission); err != nil {
		if _, ok := errors.AsType[*tools.Error](err); ok {
			return contact, tools.NotFound("contact")
		}
		return contact, err
	}

	return contact, nil
}

// parentNotFound names the parent in a client lookup's not found.
func parentNotFound(err error) error {
	if _, ok := errors.AsType[*tools.Error](err); ok {
		return tools.NotFound("parent client")
	}

	return err
}

func contactRow(contact models.ClientContact) map[string]any {
	return map[string]any{
		"id": contact.ID, "client_id": contact.ClientID, "name": contact.Name, "title": contact.Title, "email": contact.Email,
		"phone": contact.Phone, "notes": contact.Notes, "is_primary": contact.IsPrimary, "is_billing": contact.IsBilling,
		"portal": contact.HasPortal(), "reply_channel": contact.ReplyChannel,
	}
}

func blankToNil(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}

	return &trimmed
}
