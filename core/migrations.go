package core

import (
	"context"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/schema"

	"tradehall/core/audit"
	"tradehall/core/deliveries"
	"tradehall/core/impersonation"
	"tradehall/core/integrations"
	"tradehall/core/live"
	"tradehall/core/mailers"
)

var migrations = []db.Migration{
	{Name: "2026_12_02_000000_create_tradehall_core_tables", Run: createCoreTables},
	{Name: "2026_12_03_000000_create_activities_table", Run: createActivitiesTable},
	{Name: "2026_12_03_100000_create_settings_table", Run: createSettingsTable},
	{Name: "2026_12_06_000000_add_two_factor_columns", Run: addTwoFactorColumns},
	{Name: "2026_12_06_600000_create_custom_fields_tables", Run: createCustomFieldsTables},
	{Name: "2026_12_06_900000_create_pins_table", Run: createPinsTable},
	{Name: "2026_12_07_000000_create_user_preferences_table", Run: createUserPreferencesTable},
	{Name: "2026_12_07_100000_create_sent_emails_table", Run: createSentEmailsTable},
	{Name: "2026_12_08_500000_create_client_contacts_table", Run: createClientContactsTable},
	{Name: "2026_12_08_500001_add_parent_to_clients", Run: addParentToClients},
	{Name: "2026_12_08_700000_add_texted_two_factor_codes", Run: addTextedTwoFactorCodes},
	{Name: "2026_12_08_800000_create_delivery_statuses_table", Run: deliveries.Migrate},
	{Name: "2026_12_08_900000_create_integration_log_table", Run: integrations.Migrate},
	{Name: "2026_12_09_000000_create_impersonations_tables", Run: impersonation.Migrate},
	{Name: "2026_12_09_100000_add_conditions_to_grants", Run: addConditionsToGrants},
	{Name: "2026_12_09_200000_add_reply_channel_to_client_contacts", Run: addReplyChannelToContacts},
	{Name: "2026_12_09_300000_create_client_staff_table", Run: createClientStaffTable},
	{Name: "2026_12_09_600000_create_portal_permissions_table", Run: createPortalPermissionsTable},
	{Name: "2026_12_09_700000_add_assigned_clients_only_to_users", Run: addAssignedClientsOnlyToUsers},
	{Name: "2026_12_10_200000_add_call_passcode_to_users", Run: addCallPasscodeToUsers},
	{Name: "2026_12_10_600000_add_archived_at_to_clients", Run: addArchivedAtToClients},
	{Name: "2026_12_10_700000_move_client_email_and_phone_to_contacts", Run: moveClientEmailAndPhoneToContacts},
	{Name: "2026_12_10_800000_create_email_tracking_table", Run: mailers.MigrateTracking},
	{Name: "2026_12_10_950000_create_audit_log_table", Run: audit.Migrate},
	{Name: "2026_12_10_960000_add_sso_subject_to_users", Run: addSSOSubjectToUsers},
	{Name: "2026_12_11_600000_create_live_events_table", Run: live.Migrate},
	{Name: "2026_12_25_000000_add_billing_address_to_clients", Run: addBillingAddressToClients},
}

func createCoreTables(ctx context.Context) error {
	err := schema.Create(ctx, "clients", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.String("email").Nullable()
		table.String("phone").Nullable()
		table.Text("notes").Nullable()
		table.Timestamps()
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "roles", func(table *schema.Blueprint) {
		table.ID()
		table.String("name").Unique()
		table.Timestamps()
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "role_permissions", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("role_id").Constrained().CascadeOnDelete()
		table.String("permission")
		table.Timestamps()

		table.Unique("role_id", "permission")
	})
	if err != nil {
		return err
	}

	err = schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.ForeignID("client_id").Nullable().Constrained().NullOnDelete()
		table.ForeignID("role_id").Nullable().Constrained().NullOnDelete()
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "billable_items", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("client_id").Constrained().CascadeOnDelete()
		table.String("source")
		table.String("description")
		table.Decimal("quantity", 10, 2)
		table.Decimal("unit_price", 12, 2)
		table.Timestamp("billed_at").Nullable()
		table.String("billed_reference").Nullable()
		table.Timestamps()

		table.Index("client_id", "billed_at")
	})
}

func createActivitiesTable(ctx context.Context) error {
	return schema.Create(ctx, "activities", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("client_id").Constrained().CascadeOnDelete()
		table.ForeignID("user_id").Nullable().Constrained().NullOnDelete()
		table.String("module")
		table.String("description")
		table.String("url").Nullable()
		table.Boolean("visible_to_client").Default(false)
		table.Timestamps()

		table.Index("client_id", "created_at")
	})
}

func createSettingsTable(ctx context.Context) error {
	err := schema.Create(ctx, "settings", func(table *schema.Blueprint) {
		table.ID()
		table.String("key").Unique()
		table.JSONB("value")
		table.Timestamps()
	})
	if err != nil {
		return err
	}

	return schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.Timestamp("deactivated_at").Nullable()
	})
}

func addTwoFactorColumns(ctx context.Context) error {
	err := schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.Text("two_factor_secret").Nullable()
		table.Text("two_factor_recovery_codes").Nullable()
		table.Timestamp("two_factor_confirmed_at").Nullable()
		table.BigInteger("two_factor_last_step").Nullable()
	})
	if err != nil {
		return err
	}

	return schema.Alter(ctx, "roles", func(table *schema.Blueprint) {
		table.Boolean("requires_two_factor").Default(false)
	})
}

func addTextedTwoFactorCodes(ctx context.Context) error {
	return schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.String("two_factor_method").Nullable()
		table.String("two_factor_phone").Nullable()
		table.Text("two_factor_code").Nullable()
		table.Timestamp("two_factor_code_expires_at").Nullable()
		table.Integer("two_factor_code_attempts").Default(0)
	})
}

func createPinsTable(ctx context.Context) error {
	return schema.Create(ctx, "pins", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("href")
		table.Timestamps()

		table.Unique("user_id", "href")
	})
}

func createUserPreferencesTable(ctx context.Context) error {
	return schema.Create(ctx, "user_preferences", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("key")
		table.JSONB("value")
		table.Timestamps()

		table.Unique("user_id", "key")
	})
}

func createSentEmailsTable(ctx context.Context) error {
	return schema.Create(ctx, "sent_emails", func(table *schema.Blueprint) {
		table.ID()
		table.String("message_id").Unique()
		table.String("mailer")
		table.String("status")
		table.Text("error").Nullable()
		table.String("mailable")
		table.String("from_address")
		table.Text("to_addresses")
		table.Text("cc_addresses")
		table.Text("bcc_addresses")
		table.Text("reply_to")
		table.Text("subject")
		table.LongText("html").Nullable()
		table.LongText("text").Nullable()
		table.JSONB("attachments")
		table.Boolean("private").Default(false)
		table.Timestamps()

		table.Index("created_at")
	})
}

func createCustomFieldsTables(ctx context.Context) error {
	err := schema.Create(ctx, "custom_fields", func(table *schema.Blueprint) {
		table.ID()
		table.String("entity")
		table.String("key")
		table.String("label")
		table.String("type")
		table.JSONB("options").Nullable()
		table.Text("help").Nullable()
		table.Boolean("required").Default(false)
		table.Boolean("show_in_list").Default(false)
		table.Boolean("visible_to_client").Default(false)
		table.Integer("position").Default(0)
		table.Timestamps()

		table.Unique("entity", "key")
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "custom_field_values", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("field_id").References("custom_fields").CascadeOnDelete()
		table.BigInteger("record_id")
		table.JSONB("value")
		table.Timestamps()

		table.Unique("field_id", "record_id")
		table.Index("record_id")
	})
}

// createClientContactsTable gives every client a list of people, and makes a contact of each
// portal account that already exists.
func createClientContactsTable(ctx context.Context) error {
	err := schema.Create(ctx, "client_contacts", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("client_id").Constrained().CascadeOnDelete()
		table.ForeignID("user_id").Nullable().Unique().Constrained().NullOnDelete()
		table.String("name")
		table.String("title").Nullable()
		table.String("email").Nullable()
		table.String("phone").Nullable()
		table.Text("notes").Nullable()
		table.Boolean("is_primary").Default(false)
		table.Boolean("is_billing").Default(false)
		table.Timestamps()

		table.Index("client_id", "name")
	})
	if err != nil {
		return err
	}

	type account struct {
		ID        int64     `json:"id"`
		Name      string    `json:"name"`
		Email     string    `json:"email"`
		ClientID  int64     `json:"client_id"`
		CreatedAt time.Time `json:"created_at"`
	}
	accounts, err := db.Table("users").Select("id", "name", "email", "client_id", "created_at").
		WhereNotNull("client_id").OrderBy("id").Get[account](ctx)
	if err != nil {
		return err
	}
	for _, a := range accounts {
		err := db.Table("client_contacts").Insert(ctx, db.Values{
			"client_id": a.ClientID, "user_id": a.ID, "name": a.Name, "email": a.Email,
			"is_primary": false, "is_billing": false, "created_at": a.CreatedAt, "updated_at": a.CreatedAt,
		})
		if err != nil {
			return err
		}
	}

	return nil
}

func addReplyChannelToContacts(ctx context.Context) error {
	return schema.Alter(ctx, "client_contacts", func(table *schema.Blueprint) {
		table.String("reply_channel").Default("email")
	})
}

func addParentToClients(ctx context.Context) error {
	return schema.Alter(ctx, "clients", func(table *schema.Blueprint) {
		table.ForeignID("parent_id").Nullable().References("clients").NullOnDelete()
	})
}

func addArchivedAtToClients(ctx context.Context) error {
	return schema.Alter(ctx, "clients", func(table *schema.Blueprint) {
		table.Timestamp("archived_at").Nullable().Index()
	})
}

func addBillingAddressToClients(ctx context.Context) error {
	return schema.Alter(ctx, "clients", func(table *schema.Blueprint) {
		table.String("address_line1").Nullable()
		table.String("address_line2").Nullable()
		table.String("city").Nullable()
		table.String("state").Nullable()
		table.String("postal_code").Nullable()
		table.String("country").Nullable()
	})
}

// moveClientEmailAndPhoneToContacts puts each client's own email and phone, which now live on
// contacts, on a "Main line" contact named for the business, unless a contact already has them.
// It's the primary contact when the client had none. The clients table keeps its email and
// phone columns, empty and unused.
func moveClientEmailAndPhoneToContacts(ctx context.Context) error {
	type client struct {
		ID    int64   `json:"id"`
		Name  string  `json:"name"`
		Email *string `json:"email"`
		Phone *string `json:"phone"`
	}
	type contact struct {
		ID        int64   `json:"id"`
		Email     *string `json:"email"`
		Phone     *string `json:"phone"`
		IsPrimary bool    `json:"is_primary"`
	}
	clients, err := db.Table("clients").Select("id", "name", "email", "phone").
		WhereRaw("(email is not null or phone is not null)").
		OrderBy("id").Get[client](ctx)
	if err != nil {
		return err
	}
	now := time.Now()
	for _, c := range clients {
		contacts, err := db.Table("client_contacts").Select("id", "email", "phone", "is_primary").
			WhereEq("client_id", c.ID).OrderBy("id").Get[contact](ctx)
		if err != nil {
			return err
		}
		email, phone := filled(c.Email), filled(c.Phone)
		hasPrimary := false
		for _, existing := range contacts {
			if email != nil && existing.Email != nil && strings.EqualFold(*existing.Email, *email) {
				email = nil
			}
			if phone != nil && existing.Phone != nil && *existing.Phone == *phone {
				phone = nil
			}
			hasPrimary = hasPrimary || existing.IsPrimary
		}
		if email != nil || phone != nil {
			err := db.Table("client_contacts").Insert(ctx, db.Values{
				"client_id": c.ID, "name": c.Name, "title": "Main line", "email": email, "phone": phone,
				"is_primary": !hasPrimary, "is_billing": false, "reply_channel": "email", "created_at": now, "updated_at": now,
			})
			if err != nil {
				return err
			}
		}
	}

	_, err = db.Table("clients").WhereRaw("(email is not null or phone is not null)").Update(ctx, db.Values{"email": nil, "phone": nil})

	return err
}

func filled(value *string) *string {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}
	trimmed := strings.TrimSpace(*value)

	return &trimmed
}

// addConditionsToGrants lets a grant carry conditions and deny instead of allow, and lets a person
// hold grants beyond their role. Every existing grant stays an unconditional allow.
func addConditionsToGrants(ctx context.Context) error {
	// A role may hold the same permission more than once, each grant with its own conditions.
	err := schema.Alter(ctx, "role_permissions", func(table *schema.Blueprint) {
		table.String("effect").Default("allow")
		table.JSON("conditions").Nullable()
		table.DropUnique("role_permissions_role_id_permission_unique")
		table.Index("role_id", "permission")
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "user_permissions", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("permission")
		table.String("effect").Default("allow")
		table.JSON("conditions").Nullable()
		table.Timestamps()

		table.Index("user_id")
	})
}

func createClientStaffTable(ctx context.Context) error {
	return schema.Create(ctx, "client_staff", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("client_id").Constrained().CascadeOnDelete()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.Timestamps()

		table.Unique("client_id", "user_id")
		table.Index("user_id")
	})
}

func createPortalPermissionsTable(ctx context.Context) error {
	return schema.Create(ctx, "portal_permissions", func(table *schema.Blueprint) {
		table.ID()
		table.String("permission").Unique()
		table.String("effect").Default("allow")
		table.JSON("conditions").Nullable()
		table.Timestamps()
	})
}

func addAssignedClientsOnlyToUsers(ctx context.Context) error {
	return schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.Boolean("assigned_clients_only").Default(false)
	})
}

func addCallPasscodeToUsers(ctx context.Context) error {
	return schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.String("call_passcode").Nullable()
	})
}

// addSSOSubjectToUsers links a staff account to the single sign-on provider's ID for the person,
// so later sign-ins find them by it rather than by an email either side could change.
func addSSOSubjectToUsers(ctx context.Context) error {
	return schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.String("sso_subject").Nullable()
		table.Unique("sso_subject")
	})
}
