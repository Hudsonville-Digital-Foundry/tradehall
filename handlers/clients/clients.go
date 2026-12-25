package clients

import (
	"context"
	"html/template"
	"strconv"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"tradehall/core"
	"tradehall/core/access"
	"tradehall/core/activity"
	"tradehall/core/deliveries"
	"tradehall/core/fields"
	"tradehall/core/lists"
	"tradehall/core/markdown"
	"tradehall/core/models"
)

type NewClient struct {
	Name string `json:"name"`
	// Contact is the first person at a new client. Editing a client ignores it.
	Contact      core.FirstContact `json:"contact"`
	Notes        *string           `json:"notes"`
	ParentID     *int64            `json:"parent_id"`
	Address      models.Address    `json:"address"`
	CustomFields map[string]any    `json:"custom_fields"`
}

func (f *NewClient) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(255)),
		rule.Field(&f.Contact.Name, rule.Max(255)),
		rule.Field(&f.Contact.Title, rule.Max(255)),
		rule.Field(&f.Contact.Email, rule.Email, rule.Max(255)),
		rule.Field(&f.Contact.Phone, rule.Max(50)),
		rule.Field(&f.ParentID, model.Exists[models.Client]()),
		rule.Field(&f.Address.Line1, rule.Max(255)),
		rule.Field(&f.Address.Line2, rule.Max(255)),
		rule.Field(&f.Address.City, rule.Max(255)),
		rule.Field(&f.Address.State, rule.Max(255)),
		rule.Field(&f.Address.PostalCode, rule.Max(255)),
		rule.Field(&f.Address.Country, rule.Max(255)),
	)
}

// address is the form's cleaned billing address, or the reason it can't be saved.
func (f *NewClient) address() (models.Address, *web.Response) {
	address := f.Address.Clean()
	if field, problem := address.Problem(); problem != "" {
		return address, web.Invalid("address."+field, problem)
	}

	return address, nil
}

func Index(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, "clients.view"); err != nil {
		return web.Fail(err)
	}

	visible, err := access.ScopeClients(r, user, "clients.view")
	if err != nil {
		return web.Fail(err)
	}
	custom := fields.ListFrom(r.URL.Query())
	query, err := fields.Apply(r, model.Query[models.Client]().Scope(visible), "client", custom)
	if err != nil {
		return web.Fail(err)
	}
	page, list, err := lists.Get(r, query, ListSpec(user))
	if err != nil {
		return web.Fail(err)
	}
	clientRows, err := rows(r, page)
	if err != nil {
		return web.Fail(err)
	}
	customFields, err := fields.ListPageFor(r, "client", custom, fields.IDs(page, func(c models.Client) int64 { return c.ID }))
	if err != nil {
		return web.Fail(err)
	}
	canManage, err := user.Can(r, "clients.manage")
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Clients/Index", inertia.Props{
		"clients":       clientRows,
		"list":          list,
		"custom_fields": customFields,
		"can_create":    canManage,
		"can_manage":    canManage,
	})
}

func Create(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), "clients.manage"); err != nil {
		return web.Fail(err)
	}

	schema, err := fields.Schema(r, "client")
	if err != nil {
		return web.Fail(err)
	}

	parents, err := parentChoices(r, models.CurrentUser(r), 0)
	if err != nil {
		return web.Fail(err)
	}
	var parentID *int64
	if id, err := strconv.ParseInt(r.URL.Query().Get("parent"), 10, 64); err == nil {
		parentID = &id
	}

	return inertia.Render("Clients/Create", inertia.Props{"custom_fields": schema, "parents": parents, "parent_id": parentID})
}

func Store(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, "clients.manage"); err != nil {
		return web.Fail(err)
	}

	form, err := r.Validate[NewClient]()
	if err != nil {
		return web.Fail(err)
	}

	values, invalid, err := fields.Validate(r, "client", form.CustomFields, true)
	if err != nil {
		return web.Fail(err)
	}
	if len(invalid) > 0 {
		return web.InvalidErrors(invalid)
	}

	if problem, err := parentProblem(r, user, 0, form.ParentID); err != nil {
		return web.Fail(err)
	} else if problem != "" {
		return web.Invalid("parent_id", problem)
	}

	if problem := form.Contact.Problem(); problem != "" {
		return web.Invalid("contact.name", problem)
	}
	address, refused := form.address()
	if refused != nil {
		return refused
	}

	client := models.Client{Name: form.Name, Notes: form.Notes, ParentID: form.ParentID}
	client.SetAddress(address)
	if err := core.CreateClient(r, &client, values, form.Contact, user); err != nil {
		return web.Fail(err)
	}
	if err := core.AssignCreator(r, user, client); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("clients.show", "client", client.ID)
}

func Show(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, "clients.view"); err != nil {
		return web.Fail(err)
	}

	client, err := model.FromRoute[models.Client](r, "client")
	if err != nil {
		return web.Fail(err)
	}
	if err := access.AuthorizeClientRecord(r, user, client, "clients.view"); err != nil {
		return web.Fail(err)
	}

	contacts, err := models.ContactsOf(r, client.ID)
	if err != nil {
		return web.Fail(err)
	}
	var parent *models.Client
	sharedContacts := []models.ClientContact{}
	if client.ParentID != nil {
		found, err := model.Find[models.Client](r, *client.ParentID)
		if err != nil {
			return web.Fail(err)
		}
		parent = &found
		if sharedContacts, err = models.ContactsOf(r, found.ID); err != nil {
			return web.Fail(err)
		}
	}
	visible, err := access.ScopeClients(r, user, "clients.view")
	if err != nil {
		return web.Fail(err)
	}
	subBrands, err := model.Query[models.Client]().Scope(visible).WhereEq("parent_id", client.ID).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	activities, err := activity.Recent(r, client.ID, 25)
	if err != nil {
		return web.Fail(err)
	}
	customFields, err := fields.PanelFor(r, user, "client", client.ID)
	if err != nil {
		return web.Fail(err)
	}
	canManage, err := access.Allows(r, user, "clients.manage", access.ClientRecord(client))
	if err != nil {
		return web.Fail(err)
	}
	staff, err := StaffOf(r, user, client, canManage)
	if err != nil {
		return web.Fail(err)
	}
	canInvite, err := user.Can(r, access.Users)
	if err != nil {
		return web.Fail(err)
	}
	canViewAs, err := user.Can(r, access.Impersonate)
	if err != nil {
		return web.Fail(err)
	}
	if !canViewAs {
		if canViewAs, err = user.Can(r, access.ImpersonateWrite); err != nil {
			return web.Fail(err)
		}
	}
	contactRows, err := ContactRows(r, contacts)
	if err != nil {
		return web.Fail(err)
	}
	sharedRows, err := ContactRows(r, sharedContacts)
	if err != nil {
		return web.Fail(err)
	}

	billingAddress, err := models.BillingAddress(r, client.ID)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Clients/Show", inertia.Props{
		"client":                      client,
		"notes_html":                  markdown.NoteOf(client.Notes),
		"billing_address":             billingAddress.Lines(),
		"billing_address_from_parent": client.Address().IsZero() && !billingAddress.IsZero(),
		"contacts":                    contactRows,
		"parent":                      parent,
		"shared_contacts":             sharedRows,
		"sub_brands":                  subBrands,
		"activities":                  activities,
		"custom_fields":               customFields,
		"can_manage":                  canManage,
		"can_invite":                  canInvite,
		"can_view_as":                 canViewAs,
		"staff":                       staff,
	})
}

func Edit(r *web.Request) *web.Response {
	client, err := manageable(r)
	if err != nil {
		return web.Fail(err)
	}
	parents, err := parentChoices(r, models.CurrentUser(r), client.ID)
	if err != nil {
		return web.Fail(err)
	}
	hasSubBrands, err := model.Query[models.Client]().WhereEq("parent_id", client.ID).Exists(r)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Clients/Edit", inertia.Props{"client": client, "parents": parents, "has_sub_brands": hasSubBrands})
}

func Update(r *web.Request) *web.Response {
	client, err := manageable(r)
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[NewClient]()
	if err != nil {
		return web.Fail(err)
	}
	if problem, err := parentProblem(r, models.CurrentUser(r), client.ID, form.ParentID); err != nil {
		return web.Fail(err)
	} else if problem != "" {
		return web.Invalid("parent_id", problem)
	}

	address, refused := form.address()
	if refused != nil {
		return refused
	}

	values := address.Values()
	values["name"], values["notes"], values["parent_id"] = form.Name, form.Notes, form.ParentID
	if err := core.UpdateClient(r, &client, values); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", "Saved "+client.Name+".")

	return web.RedirectRoute("clients.show", "client", client.ID)
}

// ContactRow is a contact as the client page shows it.
type ContactRow struct {
	models.ClientContact
	// Portal is "active" once they've chosen a password, "invited" until then, or "off".
	Portal string `json:"portal"`
	// EmailStatus and TextStatus are what the providers last said about the contact's email
	// address and phone, when they've said anything.
	EmailStatus *deliveries.Status `json:"email_status"`
	TextStatus  *deliveries.Status `json:"text_status"`
	NotesHTML   template.HTML      `json:"notes_html"`
}

func ContactRows(ctx context.Context, contacts []models.ClientContact) ([]ContactRow, error) {
	var emails, phones []string
	for _, contact := range contacts {
		if contact.Email != nil {
			emails = append(emails, *contact.Email)
		}
		if phone, ok := contactPhone(contact); ok {
			phones = append(phones, phone)
		}
	}
	emailStatus, err := deliveries.For(ctx, deliveries.Email, emails...)
	if err != nil {
		return nil, err
	}
	textStatus, err := deliveries.For(ctx, deliveries.Text, phones...)
	if err != nil {
		return nil, err
	}

	rows := []ContactRow{}
	for _, contact := range contacts {
		portal := "off"
		if contact.HasPortal() {
			portal = "invited"
			if contact.User.EmailVerifiedAt != nil {
				portal = "active"
			}
		}
		contact.User = nil
		row := ContactRow{ClientContact: contact, Portal: portal, NotesHTML: markdown.NoteOf(contact.Notes)}
		if contact.Email != nil {
			if status, ok := emailStatus[*contact.Email]; ok {
				row.EmailStatus = &status
			}
		}
		if phone, ok := contactPhone(contact); ok {
			if status, ok := textStatus[phone]; ok {
				row.TextStatus = &status
			}
		}
		rows = append(rows, row)
	}

	return rows, nil
}

func contactPhone(contact models.ClientContact) (string, bool) {
	if contact.Phone == nil {
		return "", false
	}

	return models.PhoneNumber(*contact.Phone)
}

type parentChoice struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// parentChoices are the clients that can hold sub-brands: those that aren't sub-brands
// themselves, other than the client being edited.
func parentChoices(ctx context.Context, user *models.User, clientID int64) ([]parentChoice, error) {
	manageable, err := access.ScopeClients(ctx, user, "clients.manage")
	if err != nil {
		return nil, err
	}
	clients, err := model.Query[models.Client]().Scope(manageable).WhereNull("parent_id").WhereNe("id", clientID).OrderBy("name").Get(ctx)
	if err != nil {
		return nil, err
	}
	choices := []parentChoice{}
	for _, client := range clients {
		choices = append(choices, parentChoice{ID: client.ID, Name: client.Name})
	}

	return choices, nil
}

// parentProblem is models.ParentProblem, plus that the parent must be a client the user manages.
func parentProblem(ctx context.Context, user *models.User, clientID int64, parentID *int64) (string, error) {
	if parentID != nil {
		parent, err := model.Find[models.Client](ctx, *parentID)
		if db.IsNotFound(err) {
			return "That parent client doesn't exist.", nil
		}
		if err != nil {
			return "", err
		}
		allowed, err := access.Allows(ctx, user, "clients.manage", access.ClientRecord(parent))
		if err != nil {
			return "", err
		}
		if !allowed {
			return "That parent client doesn't exist.", nil
		}
	}

	return models.ParentProblem(ctx, clientID, parentID)
}

// manageable loads the route's client for someone who may edit it.
func manageable(r *web.Request) (models.Client, error) {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, "clients.manage"); err != nil {
		return models.Client{}, err
	}
	client, err := model.FromRoute[models.Client](r, "client")
	if err != nil {
		return client, err
	}

	return client, access.AuthorizeClientRecord(r, user, client, "clients.manage")
}

// Staff is who is assigned to a client, and, for someone who may change that, who could be.
type Staff struct {
	Assigned []core.AssignedPerson `json:"assigned"`
	Choices  []core.AssignedPerson `json:"choices"`
	CanEdit  bool                  `json:"can_edit"`
}

// StaffOf is the client page's assigned staff panel.
func StaffOf(ctx context.Context, user *models.User, client models.Client, canManage bool) (Staff, error) {
	assigned, err := core.ClientStaff(ctx, client.ID)
	if err != nil {
		return Staff{}, err
	}
	staff := Staff{Assigned: assigned, Choices: []core.AssignedPerson{}, CanEdit: canManage}
	if canManage {
		if staff.Choices, err = core.AssignableStaff(ctx); err != nil {
			return Staff{}, err
		}
	}

	return staff, nil
}
