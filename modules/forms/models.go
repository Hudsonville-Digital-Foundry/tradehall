package forms

import (
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"

	"tradehall/core/models"
)

// Form is an intake form staff design and send to clients.
type Form struct {
	ID          int64               `json:"id"`
	Name        string              `json:"name"`
	Description *string             `json:"description"`
	Questions   db.JSON[[]Question] `json:"questions"`
	// ClientsCanStart lists the form in the portal, so a client fills it in without being sent it.
	ClientsCanStart bool `json:"clients_can_start" db:",default"`
	// Creates is the kind of record a submission makes when the request isn't attached to one,
	// such as "project", or empty.
	Creates string `json:"creates" db:",default"`
	// PublicSlug puts the form at /inquire/<slug> for anyone to fill in, filing each one as a lead.
	PublicSlug *string `json:"public_slug"`
	// NotifyEmail gets an email for every public form sent.
	NotifyEmail *string    `json:"notify_email"`
	ArchivedAt  *time.Time `json:"archived_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

func (f Form) values() db.Values {
	return db.Values{
		"name":              f.Name,
		"description":       f.Description,
		"questions":         f.Questions,
		"clients_can_start": f.ClientsCanStart,
		"creates":           f.Creates,
		"public_slug":       f.PublicSlug,
		"notify_email":      f.NotifyEmail,
	}
}

type Status string

const (
	Open      Status = "open"
	Submitted Status = "submitted"
)

// Request is one form sent to (or started by) a client. It keeps its own copy of the questions,
// so changing the form later doesn't change what the client was asked.
type Request struct {
	ID          int64               `json:"id"`
	FormID      int64               `json:"form_id"`
	ClientID    int64               `json:"client_id"`
	Title       string              `json:"title"`
	Message     *string             `json:"message"`
	Questions   db.JSON[[]Question] `json:"questions"`
	RecordType  *string             `json:"record_type"`
	RecordID    *int64              `json:"record_id"`
	Status      Status              `json:"status" db:",default"`
	Answers     db.JSON[Answers]    `json:"answers"`
	DueOn       *date.Date          `json:"due_on"`
	RequestedBy *int64              `json:"requested_by"`
	SubmittedBy *int64              `json:"submitted_by"`
	// SubmittedName is who a link was for, when the form came in through it.
	SubmittedName *string    `json:"submitted_name"`
	SubmittedAt   *time.Time `json:"submitted_at"`
	// LinkHash finds the request from its link. LinkToken is the link itself, kept encrypted so
	// staff can copy it again.
	LinkHash      *string                  `json:"-"`
	LinkToken     *crypt.Encrypted[string] `json:"-"`
	LinkFor       *string                  `json:"link_for"`
	LinkExpiresAt *time.Time               `json:"link_expires_at"`
	CreatedAt     time.Time                `json:"created_at"`
	UpdatedAt     time.Time                `json:"updated_at"`

	Client *models.Client `json:"client,omitzero" model:"belongs_to"`
}

func (Request) TableName() string { return "form_requests" }

// Answers are a request's answers by question key. A file question's answer is the list of its
// files, each {id, name, size}.
type Answers map[string]any

// Upload is a file a client attached to a file question.
type Upload struct {
	ID          int64     `json:"id"`
	RequestID   int64     `json:"request_id"`
	Question    string    `json:"question"`
	Name        string    `json:"name"`
	ContentType string    `json:"content_type"`
	Size        int64     `json:"size"`
	Path        string    `json:"-"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (Upload) TableName() string { return "form_files" }
