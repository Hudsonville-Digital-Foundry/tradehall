package leads

import (
	"context"
	"errors"
	"html/template"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/model"
	"go.laravel.com/schema"

	"tradehall/core"
	"tradehall/core/activity"
	"tradehall/core/fields"
	"tradehall/core/models"
)

// Stage is where a lead is on the way to becoming a client.
type Stage string

const (
	NewLead       Stage = "new"
	CheckupBooked Stage = "checkup_booked"
	CheckupDone   Stage = "checkup_done"
	ProposalSent  Stage = "proposal_sent"
	// Won is set by Convert, which also makes the lead a client.
	Won  Stage = "won"
	Lost Stage = "lost"
)

var stages = []Stage{NewLead, CheckupBooked, CheckupDone, ProposalSent, Won, Lost}

// openStages are the stages a lead can be moved between by hand.
var openStages = []Stage{NewLead, CheckupBooked, CheckupDone, ProposalSent}

func (s Stage) Label() string {
	switch s {
	case CheckupBooked:
		return "Checkup booked"
	case CheckupDone:
		return "Checkup done"
	case ProposalSent:
		return "Proposal sent"
	case Won:
		return "Won"
	case Lost:
		return "Lost"
	}

	return "New"
}

func (s Stage) IsOpen() bool {
	return s != Won && s != Lost
}

// Source is how a lead found the business.
type Source string

const (
	Referral Source = "referral"
	Website  Source = "website"
	Event    Source = "event"
	Outreach Source = "outreach"
	Other    Source = "other"
)

var sources = []Source{Referral, Website, Event, Outreach, Other}

// Partner is someone who sends the business work, such as an insurance agent or an accountant.
type Partner struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Company   *string   `json:"company"`
	Kind      string    `json:"kind" db:",default"`
	Email     *string   `json:"email"`
	Phone     *string   `json:"phone"`
	Notes     *string   `json:"notes"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (Partner) TableName() string {
	return "referral_partners"
}

func (p Partner) DisplayName() string {
	if p.Company != nil && *p.Company != "" {
		return p.Name + " (" + *p.Company + ")"
	}

	return p.Name
}

var partnerKinds = []string{"insurance", "accounting", "legal", "banking", "vendor", "client", "other"}

// Lead is a business that might become a client.
type Lead struct {
	ID          int64      `json:"id"`
	Company     string     `json:"company"`
	ContactName *string    `json:"contact_name"`
	Email       *string    `json:"email"`
	Phone       *string    `json:"phone"`
	Stage       Stage      `json:"stage" db:",default"`
	Source      Source     `json:"source" db:",default"`
	PartnerID   *int64     `json:"partner_id"`
	ClientID    *int64     `json:"client_id"`
	FollowUpOn  *date.Date `json:"follow_up_on"`
	// Notes is what the lead needs, in their words where possible.
	Notes          *string    `json:"notes"`
	LostReason     *string    `json:"lost_reason"`
	StageChangedAt time.Time  `json:"stage_changed_at"`
	ConvertedAt    *time.Time `json:"converted_at"`
	CreatedBy      *int64     `json:"created_by"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`

	Partner *Partner       `json:"partner,omitzero" model:"belongs_to"`
	Client  *models.Client `json:"client,omitzero" model:"belongs_to"`
}

// Activity is one entry on a lead's history: when it came in, a note, a stage change, or becoming a
// client.
type Activity struct {
	ID     int64  `json:"id"`
	LeadID int64  `json:"lead_id"`
	UserID *int64 `json:"user_id"`
	Kind   string `json:"kind"`
	Body   string `json:"body"`
	// BodyHTML is Body rendered from Markdown for the lead's page. It isn't stored.
	BodyHTML  template.HTML `json:"body_html,omitzero" db:"-"`
	FromStage *Stage        `json:"from_stage"`
	ToStage   *Stage        `json:"to_stage"`
	CreatedAt time.Time     `json:"created_at"`
	UpdatedAt time.Time     `json:"updated_at"`

	User *models.User `json:"user,omitzero" model:"belongs_to"`
}

func (Activity) TableName() string {
	return "lead_activities"
}

const (
	activityCreated   = "created"
	activityNote      = "note"
	activityStage     = "stage"
	activityConverted = "converted"
)

type LeadCreated struct {
	Lead Lead
}

type LeadMoved struct {
	Lead Lead
	From Stage
}

type LeadConverted struct {
	Lead   Lead
	Client models.Client
}

var (
	ErrClosed       = errors.New("this lead was already won or lost")
	ErrUseConvert   = errors.New("a lead is won by making it a client")
	ErrSameStage    = errors.New("the lead is already at that stage")
	ErrClientTaken  = errors.New("that client already came from another lead")
	ErrUnknownStage = errors.New("unknown stage")
)

func createLeadsTables(ctx context.Context) error {
	err := schema.Create(ctx, "referral_partners", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.String("company").Nullable()
		table.String("kind").Default("other")
		table.String("email").Nullable()
		table.String("phone").Nullable()
		table.Text("notes").Nullable()
		table.Timestamps()
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "leads", func(table *schema.Blueprint) {
		table.ID()
		table.String("company")
		table.String("contact_name").Nullable()
		table.String("email").Nullable()
		table.String("phone").Nullable()
		table.String("stage").Default("new")
		table.String("source").Default("other")
		table.ForeignID("partner_id").Nullable().References("referral_partners").NullOnDelete()
		table.ForeignID("client_id").Nullable().Constrained().NullOnDelete()
		table.Date("follow_up_on").Nullable()
		table.Text("notes").Nullable()
		table.Text("lost_reason").Nullable()
		table.Timestamp("stage_changed_at")
		table.Timestamp("converted_at").Nullable()
		table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
		table.Timestamps()

		table.Index("stage", "follow_up_on")
		table.Index("partner_id")
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "lead_activities", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("lead_id").Constrained().CascadeOnDelete()
		table.ForeignID("user_id").Nullable().Constrained().NullOnDelete()
		table.String("kind")
		table.Text("body")
		table.String("from_stage").Nullable()
		table.String("to_stage").Nullable()
		table.Timestamps()

		table.Index("lead_id")
		table.Index("to_stage", "created_at")
	})
}

// Details are the parts of a lead staff fill in.
type Details struct {
	Company     string
	ContactName *string
	Email       *string
	Phone       *string
	Source      Source
	PartnerID   *int64
	FollowUpOn  *date.Date
	Notes       *string
}

func (d Details) values() db.Values {
	source := d.Source
	if source == "" {
		source = Other
	}
	if d.PartnerID != nil {
		source = Referral
	}

	return db.Values{
		"company": d.Company, "contact_name": d.ContactName, "email": d.Email, "phone": d.Phone,
		"source": source, "partner_id": d.PartnerID, "follow_up_on": d.FollowUpOn, "notes": d.Notes,
	}
}

// Create adds a new lead and starts its history. by is nil when no one signed in made it, such as a
// public booking.
func Create(ctx context.Context, details Details, by *models.User) (Lead, error) {
	var lead Lead
	err := db.Transaction(ctx, func(ctx context.Context) error {
		values := details.values()
		lead = Lead{
			Company: details.Company, ContactName: details.ContactName, Email: details.Email, Phone: details.Phone,
			Source: values["source"].(Source), PartnerID: details.PartnerID, FollowUpOn: details.FollowUpOn,
			Notes: details.Notes, Stage: NewLead, StageChangedAt: date.Now(ctx), CreatedBy: userID(by),
		}
		if err := model.Create(ctx, &lead); err != nil {
			return err
		}
		if err := record(ctx, lead, by, activityCreated, "Lead added.", nil, nil); err != nil {
			return err
		}

		return event.Dispatch(ctx, LeadCreated{Lead: lead})
	})

	return lead, err
}

// Update changes a lead's details. Its stage changes through Move and Convert.
func Update(ctx context.Context, lead *Lead, details Details) error {
	return model.Update(ctx, lead, details.values())
}

// Move puts an open lead at another open stage, or marks it lost with a reason. note, when given,
// goes on the lead's history with the change.
func Move(ctx context.Context, lead *Lead, to Stage, note string, by *models.User) error {
	if !lead.Stage.IsOpen() {
		return ErrClosed
	}
	switch {
	case to == Won:
		return ErrUseConvert
	case to == lead.Stage:
		return ErrSameStage
	case to != Lost && !isOpenStage(to):
		return ErrUnknownStage
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		from := lead.Stage
		values := db.Values{"stage": to, "stage_changed_at": date.Now(ctx)}
		if to == Lost {
			values["follow_up_on"] = nil
			if note != "" {
				values["lost_reason"] = note
			}
		}
		if err := model.Update(ctx, lead, values); err != nil {
			return err
		}
		body := "Moved to " + to.Label() + "."
		if note != "" {
			body = note
		}
		if err := record(ctx, *lead, by, activityStage, body, &from, &to); err != nil {
			return err
		}

		return event.Dispatch(ctx, LeadMoved{Lead: *lead, From: from})
	})
}

func isOpenStage(stage Stage) bool {
	return slices.Contains(openStages, stage)
}

func openStageValues() []any {
	values := []any{}
	for _, stage := range openStages {
		values = append(values, stage)
	}

	return values
}

// AddNote puts a note on a lead's history, and sets or clears its next follow-up when asked.
func AddNote(ctx context.Context, lead *Lead, body string, by *models.User) (Activity, error) {
	var note Activity
	err := db.Transaction(ctx, func(ctx context.Context) error {
		note = Activity{LeadID: lead.ID, UserID: userID(by), Kind: activityNote, Body: body}
		if err := model.Create(ctx, &note); err != nil {
			return err
		}

		return model.Update(ctx, lead, db.Values{"updated_at": date.Now(ctx)})
	})

	return note, err
}

// SetFollowUp sets the day to follow up with a lead next, or clears it with nil.
func SetFollowUp(ctx context.Context, lead *Lead, on *date.Date) error {
	return model.Update(ctx, lead, db.Values{"follow_up_on": on})
}

// Convert wins a lead: it becomes a new client, or is linked to an existing one when clientID is
// set. The client's timeline notes where they came from, and the lead keeps its history.
func Convert(ctx context.Context, lead *Lead, clientID *int64, by *models.User) (models.Client, error) {
	if !lead.Stage.IsOpen() {
		return models.Client{}, ErrClosed
	}

	// A lead given a client record for a proposal (LinkClient) becomes that client.
	if clientID == nil && lead.ClientID != nil {
		clientID = lead.ClientID
	}

	var client models.Client
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if clientID != nil {
			taken, err := model.Query[Lead]().WhereEq("client_id", *clientID).Where("id", "<>", lead.ID).Exists(ctx)
			if err != nil {
				return err
			}
			if taken {
				return ErrClientTaken
			}
			if client, err = model.Find[models.Client](ctx, *clientID); err != nil {
				return err
			}
		} else {
			client = models.Client{Name: lead.Company}
			if err := core.CreateClient(ctx, &client, fields.Values{}, firstContact(*lead), by); err != nil {
				return err
			}
		}

		from := lead.Stage
		now := date.Now(ctx)
		if err := model.Update(ctx, lead, db.Values{
			"stage": Won, "stage_changed_at": now, "converted_at": now, "client_id": client.ID, "follow_up_on": nil,
		}); err != nil {
			return err
		}
		won := Won
		if err := record(ctx, *lead, by, activityConverted, "Became a client: "+client.Name+".", &from, &won); err != nil {
			return err
		}

		description := "Became a client from a lead"
		if lead.PartnerID != nil {
			if partner, err := model.Find[Partner](ctx, *lead.PartnerID); err == nil {
				description += ", referred by " + partner.DisplayName()
			}
		}
		if _, err := activity.Record(ctx, activity.Entry{
			ClientID: client.ID, UserID: userID(by), Module: "leads", Description: description + ".", URL: leadPath(*lead),
		}); err != nil {
			return err
		}

		return event.Dispatch(ctx, LeadConverted{Lead: *lead, Client: client})
	})

	return client, err
}

// LinkClient gives an open lead a client record without winning it, so a proposal can go to the
// business before it signs. The lead stays open; Convert later wins it as that client.
func LinkClient(ctx context.Context, lead *Lead, by *models.User) (models.Client, error) {
	if lead.ClientID != nil {
		return model.Find[models.Client](ctx, *lead.ClientID)
	}
	if !lead.Stage.IsOpen() {
		return models.Client{}, ErrClosed
	}

	client := models.Client{Name: lead.Company}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := core.CreateClient(ctx, &client, fields.Values{}, firstContact(*lead), by); err != nil {
			return err
		}
		if err := model.Update(ctx, lead, db.Values{"client_id": client.ID}); err != nil {
			return err
		}
		if err := record(ctx, *lead, by, activityNote, "Added "+client.Name+" as a client record, for a proposal. The lead stays open until it's won.", nil, nil); err != nil {
			return err
		}
		_, err := activity.Record(ctx, activity.Entry{
			ClientID: client.ID, UserID: userID(by), Module: "leads", Description: "Added from a lead, for a proposal.", URL: leadPath(*lead),
		})

		return err
	})

	return client, err
}

// firstContact is the lead's person, who becomes the new client's primary contact. A lead with
// an email or phone but no contact name keeps them under the business's name.
func firstContact(lead Lead) core.FirstContact {
	name := lead.ContactName
	if (name == nil || strings.TrimSpace(*name) == "") && (lead.Email != nil || lead.Phone != nil) {
		name = &lead.Company
	}

	return core.FirstContact{Name: name, Email: lead.Email, Phone: lead.Phone}
}

func record(ctx context.Context, lead Lead, by *models.User, kind, body string, from, to *Stage) error {
	return model.Create(ctx, &Activity{LeadID: lead.ID, UserID: userID(by), Kind: kind, Body: body, FromStage: from, ToStage: to})
}

// OpenByEmail is the newest open lead with an email, or nil, for filing something the same person
// sent again.
func OpenByEmail(ctx context.Context, email string) (*Lead, error) {
	lead, err := model.Query[Lead]().WhereEq("email", strings.ToLower(email)).WhereIn("stage", openStageValues()).
		OrderByDesc("id").First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	return &lead, nil
}

// History is a lead's activity, newest first.
func History(ctx context.Context, lead Lead) ([]Activity, error) {
	return model.Query[Activity]().With("user").WhereEq("lead_id", lead.ID).OrderByDesc("id").Get(ctx)
}

func userID(user *models.User) *int64 {
	if user == nil {
		return nil
	}

	return &user.ID
}

// PartnerStats counts what a partner has sent.
type PartnerStats struct {
	Referred int        `json:"referred"`
	Open     int        `json:"open"`
	Won      int        `json:"won"`
	Last     *time.Time `json:"last_referred_at"`
}

// StatsByPartner counts every partner's leads in one query.
func StatsByPartner(ctx context.Context) (map[int64]PartnerStats, error) {
	referred, err := model.Query[Lead]().WhereNotNull("partner_id").Get(ctx)
	if err != nil {
		return nil, err
	}

	stats := map[int64]PartnerStats{}
	for _, lead := range referred {
		s := stats[*lead.PartnerID]
		s.Referred++
		switch {
		case lead.Stage == Won:
			s.Won++
		case lead.Stage.IsOpen():
			s.Open++
		}
		if s.Last == nil || lead.CreatedAt.After(*s.Last) {
			created := lead.CreatedAt
			s.Last = &created
		}
		stats[*lead.PartnerID] = s
	}

	return stats, nil
}
