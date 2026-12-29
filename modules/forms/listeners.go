package forms

import (
	"context"
	"fmt"
	"html/template"

	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/model"
	"go.laravel.com/urls"

	"tradehall/core/activity"
	"tradehall/core/branding"
	"tradehall/core/catalog"
	"tradehall/core/markdown"
	"tradehall/core/models"
	"tradehall/core/signals"
)

// RequestedMail asks a client's contacts to fill in a form.
type RequestedMail struct {
	Business string
	Title    string
	Message  string
	DueOn    string
	URL      string
}

// MessageHTML is the note to the client rendered from Markdown for the email.
func (m RequestedMail) MessageHTML() template.HTML {
	return markdown.Note(m.Message)
}

func (m RequestedMail) Build() mail.Message {
	return mail.Message{Subject: fmt.Sprintf("%s: please fill in %s", m.Business, m.Title), View: "forms::mail.requested", Data: m}
}

// SubmittedMail tells the staff member who sent a form that the client answered it.
type SubmittedMail struct {
	Client  string
	Person  string
	Title   string
	Created string
	URL     string
}

func (m SubmittedMail) Build() mail.Message {
	return mail.Message{Subject: fmt.Sprintf("%s submitted %s", m.Client, m.Title), View: "forms::mail.submitted", Data: m}
}

func (*Forms) Events() []catalog.Kind {
	request := map[string]any{
		"id": 21, "form_id": 3, "client_id": 7, "title": "New project request", "status": "submitted",
		"record_type": "project", "record_id": 14,
		"answers": map[string]any{"project_name": "Second floor Wi-Fi", "budget": 4000, "deadline": "2027-02-01"},
	}

	return []catalog.Kind{
		{
			Key:         "forms.request_sent",
			Module:      "forms",
			Label:       "Form sent to a client",
			Description: "Staff, an agent, or an automation sent a client a form to fill in.",
			Example:     map[string]any{"request": map[string]any{"id": 21, "form_id": 3, "client_id": 7, "title": "New project request", "status": "open"}},
		},
		{
			Key:    "forms.form_submitted",
			Module: "forms",
			Label:  "Form submitted",
			Description: "A client submitted a form. request.answers holds the answers by question key; " +
				"created is true when the submission made the record in record_type and record_id. by_link is true when it came in " +
				"through a link from someone not signed in; then submitted_by has only the name the link was for.",
			Example: map[string]any{
				"request": request, "created": true,
				"submitted_by": map[string]any{"id": 12, "name": "Todd Becker", "email": "todd@becker.test"}, "by_link": false,
			},
		},
		{
			Key:         "forms.inquiry_received",
			Module:      "forms",
			Label:       "Public form sent",
			Description: "Someone sent a public form. It's filed on lead, and answers is what they wrote, as text.",
			Example: map[string]any{
				"form":    map[string]any{"id": 5, "name": "Start a project"},
				"lead":    map[string]any{"id": 12, "company": "Lakeshore Books", "contact_name": "Dana Whitfield", "email": "dana@lakeshore.example", "stage": "new", "source": "website"},
				"answers": "**Business name**\nLakeshore Books\n\n**What do you need?**\nA new website.",
			},
		},
	}
}

func (*Forms) Signals() []signals.Kind {
	return []signals.Kind{
		{Key: "forms.form_submitted", Label: "A client submits a form", Path: "/form-requests/{request_id}", Permission: viewRequests},
		{Key: "forms.inquiry_received", Label: "Someone sends a public form", Path: "/leads/{lead_id}", Permission: "leads.leads.view"},
	}
}

func emailSent(ctx context.Context, e RequestSent) error {
	if e.Link != nil {
		return nil
	}
	recipients, err := models.Recipients(ctx, e.Request.ClientID)
	if err != nil || len(recipients) == 0 {
		return err
	}
	brand, err := branding.Current(ctx)
	if err != nil {
		return err
	}

	message := RequestedMail{Business: brand.Name, Title: e.Request.Title, URL: urls.To(ctx, portalPath(e.Request))}
	if e.Request.Message != nil {
		message.Message = *e.Request.Message
	}
	if e.Request.DueOn != nil {
		message.DueOn = e.Request.DueOn.Format("January 2")
	}

	return mail.To(recipients...).Queue(ctx, message)
}

func recordSent(ctx context.Context, e RequestSent) error {
	description := fmt.Sprintf("%s sent the form \"%s\"", e.By.Name, e.Request.Title)
	if e.Link != nil {
		description = fmt.Sprintf("%s made a link to the form \"%s\"", e.By.Name, e.Request.Title)
		if e.Link.For != nil {
			description += " for " + *e.Link.For
		}
	}
	_, err := activity.Record(ctx, activity.Entry{
		ClientID:        e.Request.ClientID,
		UserID:          &e.By.ID,
		Module:          "forms",
		Description:     description,
		URL:             requestPath(e.Request),
		VisibleToClient: true,
	})

	return err
}

func publishSent(ctx context.Context, e RequestSent) error {
	return catalog.Publish(ctx, "forms.request_sent", &e.Request.ClientID, map[string]any{"request": e.Request})
}

// emailSubmitted tells whoever sent the form. A form the client started themselves has no sender,
// so nobody is emailed; automations and agents can pick those up.
func emailSubmitted(ctx context.Context, e FormSubmitted) error {
	if e.Request.RequestedBy == nil {
		return nil
	}
	sender, err := model.Find[models.User](ctx, *e.Request.RequestedBy)
	if db.IsNotFound(err) || (err == nil && (sender.IsServiceAccount() || !sender.IsActive())) {
		return nil
	}
	if err != nil {
		return err
	}
	client, err := model.Find[models.Client](ctx, e.Request.ClientID)
	if err != nil {
		return err
	}

	message := SubmittedMail{Client: client.Name, Person: e.Person, Title: e.Request.Title, URL: urls.To(ctx, requestPath(e.Request))}
	if e.Created && e.Request.RecordType != nil {
		message.Created = *e.Request.RecordType
	}

	return mail.To(sender.MailAddress()).Queue(ctx, message)
}

func recordSubmitted(ctx context.Context, e FormSubmitted) error {
	entry := activity.Entry{
		ClientID:        e.Request.ClientID,
		Module:          "forms",
		Description:     fmt.Sprintf("%s submitted the form \"%s\"", e.Person, e.Request.Title),
		URL:             requestPath(e.Request),
		VisibleToClient: true,
	}
	if e.ByLink() {
		entry.Description += " through a link"
	} else {
		entry.UserID = &e.By.ID
	}
	_, err := activity.Record(ctx, entry)

	return err
}

func publishSubmitted(ctx context.Context, e FormSubmitted) error {
	return catalog.Publish(ctx, "forms.form_submitted", &e.Request.ClientID, map[string]any{
		"request":      e.Request,
		"created":      e.Created,
		"submitted_by": submittedBy(e),
		"by_link":      e.ByLink(),
	})
}

// submittedBy is who sent the form, for automations: the user, or the name a link was for.
func submittedBy(e FormSubmitted) map[string]any {
	if e.ByLink() {
		return map[string]any{"id": nil, "name": e.Person, "email": nil}
	}

	return map[string]any{"id": e.By.ID, "name": e.By.Name, "email": e.By.Email}
}

func signalSubmitted(ctx context.Context, e FormSubmitted) error {
	if !e.ByLink() && e.By.IsStaff() {
		return nil
	}

	summary := fmt.Sprintf("%s submitted the form \"%s\". Read the answers with forms_get_request (request_id %d).",
		e.Person, e.Request.Title, e.Request.ID)
	if e.Created && e.Request.RecordType != nil {
		summary += fmt.Sprintf(" It created a new %s (id %d).", *e.Request.RecordType, *e.Request.RecordID)
	}

	return signals.Send(ctx, "forms.form_submitted", &e.Request.ClientID, summary,
		map[string]any{"request_id": e.Request.ID, "client_id": e.Request.ClientID},
	)
}
