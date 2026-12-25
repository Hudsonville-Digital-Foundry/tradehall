package models

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/model"
)

type Client struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Notes are staff's notes on the business. Its email addresses and phone numbers live on
	// its contacts.
	Notes *string `json:"notes"`
	// ParentID makes the client a sub-brand of another client, such as one shop of an owner's
	// several. Only one level deep: a parent has no parent of its own.
	ParentID *int64 `json:"parent_id"`
	// ArchivedAt hides a client that's no longer active from the clients list and from the
	// client choices on new records. Its records, history, and portal sign-ins stay.
	ArchivedAt *time.Time `json:"archived_at"`
	// The billing address goes on printed invoices and to the client's Stripe customer, where
	// Stripe Tax needs it. Country is a two-letter code such as US. A sub-brand without one
	// uses its parent's.
	AddressLine1 *string   `json:"address_line1"`
	AddressLine2 *string   `json:"address_line2"`
	City         *string   `json:"city"`
	State        *string   `json:"state"`
	PostalCode   *string   `json:"postal_code"`
	Country      *string   `json:"country"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`

	Users    []User          `json:"users,omitzero" model:"has_many"`
	Contacts []ClientContact `json:"contacts,omitzero" model:"has_many"`
	Parent   *Client         `json:"parent,omitzero" model:"belongs_to,foreign_key=parent_id"`
}

// Unarchived narrows a client query to clients that aren't archived, for the client choices on
// a new record.
func Unarchived(query *model.Builder[Client]) *model.Builder[Client] {
	return query.WhereNull("clients.archived_at")
}

// Recipients are where email for a client goes: its active portal contacts, else its primary
// contact's address, else the first contact's with one.
func Recipients(ctx context.Context, clientID int64) ([]mail.Recipient, error) {
	users, err := model.Query[User]().WhereEq("client_id", clientID).WhereNull("deactivated_at").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}

	recipients := []mail.Recipient{}
	for _, user := range users {
		recipients = append(recipients, user.MailAddress())
	}
	if len(recipients) > 0 {
		return recipients, nil
	}

	// The primary contact first, else whoever was added first with an address, such as the
	// business's main line when its primary contact has no email.
	contact, err := model.Query[ClientContact]().WhereEq("client_id", clientID).WhereNotNull("email").
		OrderByDesc("is_primary").OrderBy("id").First(ctx)
	if err == nil {
		return append(recipients, mail.Addr(*contact.Email, contact.Name)), nil
	}
	if !db.IsNotFound(err) {
		return nil, err
	}

	return recipients, nil
}

// BillingRecipients are where invoices, reminders, and receipts go: the client's billing
// contacts, else its parent's when it's a sub-brand billed through the parent's office, else
// the client's usual Recipients.
func BillingRecipients(ctx context.Context, clientID int64) ([]mail.Recipient, error) {
	client, err := model.Find[Client](ctx, clientID)
	if err != nil {
		return nil, err
	}

	for _, id := range []*int64{&client.ID, client.ParentID} {
		if id == nil {
			continue
		}
		contacts, err := model.Query[ClientContact]().WhereEq("client_id", *id).WhereEq("is_billing", true).
			WhereNotNull("email").OrderBy("name").Get(ctx)
		if err != nil {
			return nil, err
		}
		recipients := []mail.Recipient{}
		for _, contact := range contacts {
			recipients = append(recipients, mail.Addr(*contact.Email, contact.Name))
		}
		if len(recipients) > 0 {
			return recipients, nil
		}
	}

	return Recipients(ctx, clientID)
}

// ParentProblem says why a client can't sit under the parent, or "" when it can. Sub-brands
// go one level deep, which is all an owner with several shops needs.
func ParentProblem(ctx context.Context, clientID int64, parentID *int64) (string, error) {
	if parentID == nil {
		return "", nil
	}
	if *parentID == clientID {
		return "A client can't be its own parent.", nil
	}
	parent, err := model.Find[Client](ctx, *parentID)
	if err != nil {
		return "", err
	}
	if parent.ParentID != nil {
		return parent.Name + " is a sub-brand itself. Pick the client it sits under.", nil
	}
	if clientID != 0 {
		hasSubBrands, err := model.Query[Client]().WhereEq("parent_id", clientID).Exists(ctx)
		if err != nil {
			return "", err
		}
		if hasSubBrands {
			return "This client has sub-brands of its own, so it can't sit under another client.", nil
		}
	}

	return "", nil
}
