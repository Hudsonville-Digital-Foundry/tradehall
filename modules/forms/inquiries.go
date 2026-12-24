package forms

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strconv"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/inertia"
	lmail "go.laravel.com/mail"
	"go.laravel.com/model"
	"go.laravel.com/rate"
	"go.laravel.com/schema"
	"go.laravel.com/str"
	"go.laravel.com/urls"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"tradehall/core/branding"
	"tradehall/core/catalog"
	"tradehall/core/markdown"
	"tradehall/core/signals"
	"tradehall/modules/leads"
)

// leadPrefix starts the MapsTo of an answer on a public form that fills in the lead it makes.
const leadPrefix = "lead."

// maxLeadChars is what the lead's own columns hold.
const maxLeadChars = 255

var leadMappings = []Mapping{
	{Value: leadPrefix + "company", Label: "Business", Group: "Lead", Types: []Type{Text}},
	{Value: leadPrefix + "contact_name", Label: "Contact name", Group: "Lead", Types: []Type{Text}},
	{Value: leadPrefix + "email", Label: "Email", Group: "Lead", Types: []Type{Email}},
	{Value: leadPrefix + "phone", Label: "Phone", Group: "Lead", Types: []Type{Text}},
}

// InquiryReceived is dispatched when someone sends a public form.
type InquiryReceived struct {
	Form    Form
	Lead    leads.Lead
	Answers []InquiryAnswer
}

// InquiryAnswer is a question that was answered, and the answer as text.
type InquiryAnswer struct {
	Question string
	Answer   string
}

func addPublicForms(ctx context.Context) error {
	return schema.Alter(ctx, "forms", func(table *schema.Blueprint) {
		table.String("public_slug").Nullable().Unique()
		table.String("notify_email").Nullable()
	})
}

func inquiryPath(form Form) string {
	if form.PublicSlug == nil {
		return ""
	}

	return "/inquire/" + *form.PublicSlug
}

// checkPublic tidies a form's public address and notification email, and checks that a stranger's
// answers can become a lead.
func checkPublic(ctx context.Context, form *Form, problems map[string]string) error {
	if form.NotifyEmail != nil {
		address := strings.TrimSpace(*form.NotifyEmail)
		form.NotifyEmail = &address
		if address == "" {
			form.NotifyEmail = nil
		} else if parsed, err := mail.ParseAddress(address); err != nil || parsed.Address != address || len(address) > maxLeadChars {
			problems["notify_email"] = "Enter one email address."
		}
	}
	if form.PublicSlug == nil || strings.TrimSpace(*form.PublicSlug) == "" {
		form.PublicSlug = nil
		return nil
	}

	slug := str.Slug(*form.PublicSlug)
	form.PublicSlug = &slug
	if slug == "" || len(slug) > 100 {
		problems["public_slug"] = "Use up to 100 letters, numbers, and dashes."
		return nil
	}
	taken, err := model.Query[Form]().WhereEq("public_slug", slug).Where("id", "<>", form.ID).Exists(ctx)
	if err != nil {
		return err
	}
	if taken {
		problems["public_slug"] = "Another form uses that address."
		return nil
	}

	hasEmail, hasName := false, false
	for _, question := range form.Questions.V {
		if question.Type == File {
			problems["public_slug"] = "A public form can't take file uploads. Remove the file question first."
			return nil
		}
		if !question.Required {
			continue
		}
		hasEmail = hasEmail || (question.Type == Email && question.MapsTo == leadPrefix+"email")
		hasName = hasName || (question.Type == Text && (question.MapsTo == leadPrefix+"company" || question.MapsTo == leadPrefix+"contact_name"))
	}
	if !hasEmail || !hasName {
		problems["public_slug"] = "A public form needs a required email question that fills in the lead's email, and a required " +
			"short text question that fills in the lead's business or contact name."
	}

	return nil
}

// Receive checks a stranger's answers to a public form and files them on a lead: the open one with
// their email, or a new one. problems are keyed answers.<question key> for them to fix.
func Receive(ctx context.Context, form Form, raw Answers) (map[string]string, error) {
	answers, problems, err := cleanAnswers(ctx, form.Questions.V, raw, true)
	if err != nil {
		return nil, err
	}
	details := leads.Details{Source: leads.Website}
	for _, question := range form.Questions.V {
		answer, ok := answers[question.Key].(string)
		if !ok || !strings.HasPrefix(question.MapsTo, leadPrefix) {
			continue
		}
		if len([]rune(answer)) > maxLeadChars {
			problems["answers."+question.Key] = fmt.Sprintf("%s can't be longer than %d characters.", question.Label, maxLeadChars)
			continue
		}
		switch strings.TrimPrefix(question.MapsTo, leadPrefix) {
		case "company":
			details.Company = answer
		case "contact_name":
			details.ContactName = &answer
		case "email":
			email := strings.ToLower(answer)
			details.Email = &email
		case "phone":
			details.Phone = &answer
		}
	}
	if len(problems) > 0 {
		return problems, nil
	}
	if details.Company == "" && details.ContactName != nil {
		details.Company = *details.ContactName
	}

	said := inquiryAnswers(form.Questions.V, answers)

	return nil, db.Transaction(ctx, func(ctx context.Context) error {
		lead, err := fileInquiry(ctx, form, details, said)
		if err != nil {
			return err
		}

		return event.Dispatch(ctx, InquiryReceived{Form: form, Lead: lead, Answers: said})
	})
}

func fileInquiry(ctx context.Context, form Form, details leads.Details, said []InquiryAnswer) (leads.Lead, error) {
	open, err := leads.OpenByEmail(ctx, *details.Email)
	if err != nil {
		return leads.Lead{}, err
	}
	if open != nil {
		_, err := leads.AddNote(ctx, open, fmt.Sprintf("Sent the form \"%s\".\n\n%s", form.Name, answersMarkdown(said)), nil)

		return *open, err
	}
	notes := fmt.Sprintf("From the form \"%s\".\n\n%s", form.Name, answersMarkdown(said))
	details.Notes = &notes

	return leads.Create(ctx, details, nil)
}

// inquiryAnswers lists every answer, even the ones the lead's own fields hold, since a second
// inquiry can give a new phone number.
func inquiryAnswers(questions []Question, answers Answers) []InquiryAnswer {
	var said []InquiryAnswer
	for _, question := range questions {
		if answer, ok := answers[question.Key]; ok {
			said = append(said, InquiryAnswer{Question: question.Label, Answer: answerText(answer)})
		}
	}

	return said
}

func answersMarkdown(said []InquiryAnswer) string {
	parts := make([]string, 0, len(said))
	for _, answer := range said {
		parts = append(parts, fmt.Sprintf("**%s**\n%s", answer.Question, answer.Answer))
	}

	return strings.Join(parts, "\n\n")
}

func answerText(answer any) string {
	switch value := answer.(type) {
	case bool:
		return "Yes"
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	case []string:
		return strings.Join(value, ", ")
	case [][]string:
		rows := make([]string, 0, len(value))
		for _, row := range value {
			rows = append(rows, strings.Join(row, " / "))
		}

		return strings.Join(rows, "\n")
	}

	return fmt.Sprint(answer)
}

// publicForm loads the route's form, answering 404 for one that isn't public.
func publicForm(r *web.Request) (Form, *web.Response) {
	form, err := model.Query[Form]().WhereEq("public_slug", r.PathValue("slug")).WhereNull("archived_at").First(r)
	if db.IsNotFound(err) {
		return form, web.Fail(&web.Error{Status: http.StatusNotFound, Message: "Not found."})
	}
	if err != nil {
		return form, web.Fail(err)
	}

	return form, nil
}

// inquiryShow handles GET /inquire/{slug}: a public form, or thanks once it's sent.
func inquiryShow(r *web.Request) *web.Response {
	form, failed := publicForm(r)
	if failed != nil {
		return failed
	}

	if err := branding.PageHead(r, form.Name, markdown.Plain(form.Description)); err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Forms/Public", inertia.Props{
		"name":      form.Name,
		"slug":      form.PublicSlug,
		"intro":     markdown.NoteOf(form.Description),
		"questions": publicQuestions(form.Questions.V),
		"sent":      r.URL.Query().Get("sent") == "1",
	})
}

// publicQuestions leaves out where answers go, which is no business of the public's.
func publicQuestions(questions []Question) []Question {
	shown := rendered(questions)
	for i := range shown {
		shown[i].MapsTo = ""
	}

	return shown
}

type InquiryInput struct {
	Answers map[string]any `json:"answers"`
	// FaxNumber is a field people never see. Bots fill it in.
	FaxNumber string `json:"fax_number"`
}

// inquiryStore handles POST /inquire/{slug}.
func inquiryStore(r *web.Request) *web.Response {
	form, failed := publicForm(r)
	if failed != nil {
		return failed
	}
	input, err := r.Bind[InquiryInput]()
	if err != nil {
		return web.Fail(err)
	}
	thanks := web.Redirect(inquiryPath(form) + "?sent=1")
	if strings.TrimSpace(input.FaxNumber) != "" {
		return thanks
	}

	answers := Answers{}
	for key, value := range input.Answers {
		answers[key] = listed(value)
	}
	if _, problems, err := cleanAnswers(r, form.Questions.V, answers, true); err != nil {
		return web.Fail(err)
	} else if len(problems) > 0 {
		return invalid(problems)
	}
	if _, err := rate.Attempt(r, "inquiry:"+r.IP(), rate.PerHour(5)); err != nil {
		if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			return web.Fail(tooMany.On("form", "Too many forms sent from here. Please try again later."))
		}
		return web.Fail(err)
	}
	problems, err := Receive(r, form, answers)
	if err != nil {
		return web.Fail(err)
	}
	if len(problems) > 0 {
		return invalid(problems)
	}

	return thanks
}

func invalid(problems map[string]string) *web.Response {
	var fields validation.Errors
	for key, problem := range problems {
		fields.Add(key, problem)
	}

	return web.Fail(&web.InputError{Fields: fields})
}

// InquiryMail tells the business someone sent a public form.
type InquiryMail struct {
	Form    string
	From    string
	Answers []InquiryAnswer
	URL     string
}

func (m InquiryMail) Build() lmail.Message {
	return lmail.Message{Subject: fmt.Sprintf("%s: %s", m.Form, m.From), View: "forms::mail.inquiry", Data: m}
}

func emailInquiry(ctx context.Context, e InquiryReceived) error {
	if e.Form.NotifyEmail == nil {
		return nil
	}

	return lmail.To(lmail.Addr(*e.Form.NotifyEmail, "")).Queue(ctx, InquiryMail{
		Form: e.Form.Name, From: e.Lead.Company, Answers: e.Answers,
		URL: urls.To(ctx, fmt.Sprintf("/leads/%d", e.Lead.ID)),
	})
}

func publishInquiry(ctx context.Context, e InquiryReceived) error {
	return catalog.Publish(ctx, "forms.inquiry_received", nil, map[string]any{
		"form": map[string]any{"id": e.Form.ID, "name": e.Form.Name}, "lead": e.Lead, "answers": answersMarkdown(e.Answers),
	})
}

func signalInquiry(ctx context.Context, e InquiryReceived) error {
	return signals.Send(ctx, "forms.inquiry_received", nil,
		fmt.Sprintf("%s sent the public form \"%s\", filed on lead %d. They wrote:\n\n%s", e.Lead.Company, e.Form.Name, e.Lead.ID, answersMarkdown(e.Answers)),
		map[string]any{"lead_id": e.Lead.ID, "form_id": e.Form.ID},
	)
}
