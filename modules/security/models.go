package security

import (
	"context"
	"html/template"
	"time"

	"go.laravel.com/schema"

	"tradehall/core/models"
)

// Status is how far a report has come.
type Status string

const (
	Unread        Status = "new"
	Investigating Status = "investigating"
	Confirmed     Status = "confirmed"
	Fixed         Status = "fixed"
	Declined      Status = "declined"
	Spam          Status = "spam"
)

var (
	statuses     = []Status{Unread, Investigating, Confirmed, Fixed, Declined, Spam}
	openStatuses = []any{Unread, Investigating, Confirmed}
)

func (s Status) Label() string {
	switch s {
	case Investigating:
		return "Investigating"
	case Confirmed:
		return "Confirmed"
	case Fixed:
		return "Fixed"
	case Declined:
		return "Declined"
	case Spam:
		return "Spam"
	}

	return "New"
}

// Severity is how bad the hole is, empty until someone has judged it.
type Severity string

const (
	Unrated  Severity = ""
	Low      Severity = "low"
	Medium   Severity = "medium"
	High     Severity = "high"
	Critical Severity = "critical"
)

var severities = []Severity{Unrated, Low, Medium, High, Critical}

func (s Severity) Label() string {
	switch s {
	case Low:
		return "Low"
	case Medium:
		return "Medium"
	case High:
		return "High"
	case Critical:
		return "Critical"
	}

	return "Not set"
}

// Report is one reported vulnerability, with every email and note about it.
type Report struct {
	ID int64 `json:"id"`
	// Product is what the report is about, such as "Slate". Empty until someone sorts it, unless it
	// came to a plus address such as security+slate@example.com.
	Product       string   `json:"product"`
	Title         string   `json:"title"`
	ReporterName  string   `json:"reporter_name"`
	ReporterEmail string   `json:"reporter_email"`
	Status        Status   `json:"status"`
	Severity      Severity `json:"severity"`
	// AdvisoryURL links to where the fix is tracked or published, such as a GitHub advisory.
	AdvisoryURL string    `json:"advisory_url" db:"advisory_url"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (Report) TableName() string { return "security_reports" }

const (
	kindEmail  = "email"
	kindNote   = "note"
	kindChange = "change"
)

// Entry is one thing in a report's history: an email that came in, a staff note, or a change.
type Entry struct {
	ID       int64  `json:"id"`
	ReportID int64  `json:"report_id"`
	UserID   *int64 `json:"user_id"`
	Kind     string `json:"kind"`
	// MessageKey is a hash of an email's Message-ID, which finds repeats and replies. Senders pick
	// their Message-IDs, so one can be any length.
	MessageKey  *string `json:"-"`
	FromName    string  `json:"from_name"`
	FromAddress string  `json:"from_address"`
	// SenderVerified is true when Cloudflare says the From address passed DMARC.
	SenderVerified bool   `json:"sender_verified"`
	Body           string `json:"body"`
	// BodyHTML is a staff note rendered from Markdown. What strangers write is never rendered.
	BodyHTML  template.HTML `json:"body_html,omitzero" db:"-"`
	CreatedAt time.Time     `json:"created_at"`
	UpdatedAt time.Time     `json:"-"`

	User        *models.User `json:"user,omitzero" model:"belongs_to"`
	Attachments []Attachment `json:"attachments" db:"-"`
}

func (Entry) TableName() string { return "security_report_entries" }

// Attachment is a file that came with an email. Its contents are whatever a stranger sent.
type Attachment struct {
	ID        int64     `json:"id"`
	ReportID  int64     `json:"report_id"`
	EntryID   int64     `json:"entry_id"`
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	Path      string    `json:"-"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"-"`
}

func (Attachment) TableName() string { return "security_report_attachments" }

func createTables(ctx context.Context) error {
	err := schema.Create(ctx, "security_reports", func(table *schema.Blueprint) {
		table.ID()
		table.String("product").Default("")
		table.Text("title")
		table.Text("reporter_name").Default("")
		table.Text("reporter_email").Default("")
		table.String("status").Default("new")
		table.String("severity").Default("")
		table.Text("advisory_url").Default("")
		table.Timestamps()

		table.Index("status")
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "security_report_entries", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("report_id").References("security_reports").CascadeOnDelete()
		table.ForeignID("user_id").Nullable().Constrained().NullOnDelete()
		table.String("kind")
		table.String("message_key").Nullable().Unique()
		table.Text("from_name").Default("")
		table.Text("from_address").Default("")
		table.Boolean("sender_verified").Default(false)
		table.Text("body")
		table.Timestamps()

		table.Index("report_id")
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "security_report_attachments", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("report_id").References("security_reports").CascadeOnDelete()
		table.ForeignID("entry_id").References("security_report_entries").CascadeOnDelete()
		table.Text("name")
		table.BigInteger("size")
		table.String("path")
		table.Timestamps()

		table.Index("report_id")
	})
}
