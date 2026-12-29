package forms

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/urls"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"tradehall/core"
	"tradehall/core/access"
	"tradehall/core/fields"
	"tradehall/core/files"
	"tradehall/core/lists"
	"tradehall/core/markdown"
	"tradehall/core/models"
)

type FormInput struct {
	Name            string          `json:"name"`
	Description     *string         `json:"description"`
	Questions       []QuestionInput `json:"questions"`
	ClientsCanStart bool            `json:"clients_can_start"`
	Creates         *string         `json:"creates"`
	PublicSlug      *string         `json:"public_slug"`
	NotifyEmail     *string         `json:"notify_email"`
}

// QuestionInput is a question as the editor sends it. Blank text arrives as null, so every text
// is a pointer.
type QuestionInput struct {
	Key      *string     `json:"key"`
	Label    *string     `json:"label"`
	Type     *Type       `json:"type"`
	Options  []*string   `json:"options"`
	Rows     [][]*string `json:"rows"`
	Help     *string     `json:"help"`
	Required bool        `json:"required"`
	MapsTo   *string     `json:"maps_to"`
}

func (q QuestionInput) question() Question {
	question := Question{
		Key: text(q.Key), Label: text(q.Label), Type: Type(text((*string)(q.Type))),
		Help: text(q.Help), Required: q.Required, MapsTo: text(q.MapsTo),
	}
	for _, option := range q.Options {
		question.Options = append(question.Options, text(option))
	}
	for _, row := range q.Rows {
		cells := make([]string, 0, len(row))
		for _, cell := range row {
			cells = append(cells, text(cell))
		}
		question.Rows = append(question.Rows, cells)
	}

	return question
}

func text(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

func (f *FormInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(255)),
		rule.Field(&f.Description, rule.Max(5000)),
	)
}

type RequestInput struct {
	FormID   int64      `json:"form_id"`
	ClientID int64      `json:"client_id"`
	Record   string     `json:"record"`
	DueOn    *date.Date `json:"due_on"`
	Message  string     `json:"message"`
	// Delivery is "email" (the default) to email the client's portal contacts, or "link" for a
	// link staff copy or text to anyone.
	Delivery string `json:"delivery"`
	LinkFor  string `json:"link_for"`
}

func (f *RequestInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.FormID, rule.Required, model.Exists[Form]()),
		rule.Field(&f.ClientID, rule.Required, model.Exists[models.Client]()),
		rule.Field(&f.Message, rule.Max(5000)),
		rule.Field(&f.Delivery, rule.In("", "email", "link")),
		rule.Field(&f.LinkFor, rule.Max(maxLinkFor)),
	)
}

type CreateQuery struct {
	Template string `json:"template"`
}

func index(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, viewRequests); err != nil {
		return web.Fail(err)
	}

	forms, err := model.Query[Form]().WhereNull("archived_at").OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	visible, err := visibleRequests(r, user, viewRequests)
	if err != nil {
		return web.Fail(err)
	}
	clients, err := access.ScopeClients(r, user, viewRequests)
	if err != nil {
		return web.Fail(err)
	}
	client, err := lists.ClientFilter[Request](r, clients, "form_requests.client_id")
	if err != nil {
		return web.Fail(err)
	}
	formOptions := make([]lists.Option, len(forms))
	for i, form := range forms {
		formOptions[i] = lists.Option{Value: strconv.FormatInt(form.ID, 10), Label: form.Name}
	}
	today := date.Today(r)
	found, list, err := lists.Get(r, model.Query[Request]().Scope(visible).With("client"), lists.Spec[Request]{
		SearchPlaceholder: "Find a form or client",
		Search: func(q *model.Builder[Request], pattern string) *model.Builder[Request] {
			return lists.OrClientNamed(q.WhereLike("form_requests.title", pattern, false), "form_requests.client_id", pattern)
		},
		Sorts: map[string]string{
			"title": "lower(form_requests.title)", "client": lists.ClientName("form_requests.client_id"),
			"updated": "coalesce(form_requests.submitted_at, form_requests.updated_at)", "due": "form_requests.due_on",
		},
		Sort: "updated", Direction: "desc", Tiebreak: "form_requests.id",
		Filters: []lists.Filter[Request]{
			lists.Tabs(lists.Is[Request]("status", "Status", "form_requests.status",
				lists.Option{Value: "", Label: "All"}, lists.Option{Value: string(Submitted), Label: "Answered"},
				lists.Option{Value: string(Open), Label: "Waiting on clients"},
			)),
			lists.Is[Request]("form", "Form", "form_requests.form_id", formOptions...),
			{
				Key: "due", Label: "Due",
				Options: []lists.Option{{Value: "overdue", Label: "Overdue"}, {Value: "none", Label: "No due date"}},
				Apply: func(q *model.Builder[Request], value string) *model.Builder[Request] {
					if value == "none" {
						return q.WhereNull("form_requests.due_on")
					}

					return q.WhereEq("form_requests.status", Open).WhereLt("form_requests.due_on", today)
				},
			},
			client,
		},
	})
	if err != nil {
		return web.Fail(err)
	}
	canManage, err := user.Can(r, manageForms)
	if err != nil {
		return web.Fail(err)
	}
	canSend, err := user.Can(r, sendRequests)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Forms/Index", inertia.Props{
		"can_send":   canSend,
		"forms":      forms,
		"requests":   found,
		"list":       list,
		"can_manage": canManage,
	})
}

func create(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), manageForms); err != nil {
		return web.Fail(err)
	}

	query, err := r.Query[CreateQuery]()
	if err != nil {
		return web.Fail(err)
	}
	if template, ok := templateNamed(query.Template); ok {
		return renderEditor(r, &template)
	}

	return renderEditor(r, nil)
}

func store(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), manageForms); err != nil {
		return web.Fail(err)
	}

	form := Form{}
	if failed := fillForm(r, &form); failed != nil {
		return failed
	}
	if err := model.Create(r, &form); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Form saved.")

	return web.Redirect("/forms")
}

func edit(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), manageForms); err != nil {
		return web.Fail(err)
	}

	form, err := model.FromRoute[Form](r, "form")
	if err != nil {
		return web.Fail(err)
	}

	return renderEditor(r, &form)
}

func update(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), manageForms); err != nil {
		return web.Fail(err)
	}

	form, err := model.FromRoute[Form](r, "form")
	if err != nil {
		return web.Fail(err)
	}
	changed := Form{ID: form.ID}
	if failed := fillForm(r, &changed); failed != nil {
		return failed
	}
	err = model.Update(r, &form, changed.values())
	if err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Form saved. Forms already sent keep the questions they had.")

	return web.Redirect("/forms")
}

// destroy archives a form, so it can't be sent again, and frees its public address. Requests
// already sent stay.
func destroy(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), manageForms); err != nil {
		return web.Fail(err)
	}

	form, err := model.FromRoute[Form](r, "form")
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Update(r, &form, db.Values{"archived_at": date.Now(r), "public_slug": nil}); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Form archived.")

	return web.Redirect("/forms")
}

// fillForm validates the editor's input into form, or returns the response showing the problems.
func fillForm(r *web.Request, form *Form) *web.Response {
	input, err := r.Validate[FormInput]()
	if err != nil {
		return web.Fail(err)
	}

	given := make([]Question, 0, len(input.Questions))
	for _, question := range input.Questions {
		given = append(given, question.question())
	}
	form.Name = strings.TrimSpace(input.Name)
	form.Description = input.Description
	form.Questions = db.JSON[[]Question]{V: given}
	form.ClientsCanStart = input.ClientsCanStart
	form.Creates = text(input.Creates)
	form.PublicSlug = input.PublicSlug
	form.NotifyEmail = input.NotifyEmail

	problems, err := check(r, form)
	if err != nil {
		return web.Fail(err)
	}
	if len(problems) > 0 {
		return invalid(problems)
	}

	return nil
}

// check tidies a form before it's saved, and returns what's wrong with it by field.
func check(ctx context.Context, form *Form) (map[string]string, error) {
	questions, problems := cleanQuestions(form.Questions.V)
	form.Questions.V = questions
	if form.Creates != "" {
		if target, ok := targetOf(ctx, form.Creates); !ok || target.Create == nil {
			problems["creates"] = "Choose what a submission creates."
		}
	}

	return problems, checkPublic(ctx, form, problems)
}

// Mapping is a field an answer can fill, offered in the form editor.
type Mapping struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Group string `json:"group"`
	// Types are the question types whose answers fit.
	Types []Type `json:"types"`
}

func renderEditor(r *web.Request, form *Form) *web.Response {
	mappings, err := mappingsFor(r)
	if err != nil {
		return web.Fail(err)
	}

	creatable := []map[string]string{}
	for _, target := range targets(r) {
		if target.Create != nil {
			creatable = append(creatable, map[string]string{"kind": target.Kind, "label": target.Label})
		}
	}

	return inertia.Render("Forms/Edit", inertia.Props{
		"form":      form,
		"templates": Templates(),
		"types":     Types,
		"mappings":  mappings,
		"creatable": creatable,
		"base_url":  urls.To(r, "/inquire/"),
	})
}

// mappingsFor lists the fields answers can fill: the client's custom fields, and each target's own
// fields and custom fields.
func mappingsFor(ctx context.Context) ([]Mapping, error) {
	mappings := slices.Clone(leadMappings)
	clientFields, err := fields.Definitions(ctx, "client")
	if err != nil {
		return nil, err
	}
	for _, field := range clientFields {
		mappings = append(mappings, Mapping{
			Value: "client.custom." + field.Key, Label: field.Label, Group: "Client", Types: fitting(field.Type),
		})
	}

	for _, target := range targets(ctx) {
		for _, own := range target.Fields {
			mappings = append(mappings, Mapping{Value: "record." + own.Key, Label: own.Label, Group: target.Label, Types: own.Types})
		}
		if _, ok := fields.From(ctx).Entity(target.Kind); !ok {
			continue
		}
		definitions, err := fields.Definitions(ctx, target.Kind)
		if err != nil {
			return nil, err
		}
		for _, field := range definitions {
			mappings = append(mappings, Mapping{
				Value: "record.custom." + field.Key, Label: field.Label, Group: target.Label, Types: fitting(field.Type),
			})
		}
	}

	return mappings, nil
}

// fitting are the question types whose answers a custom field of type t can hold.
func fitting(t fields.Type) []Type {
	switch t {
	case fields.Text:
		return []Type{Text, Email, URL, Select}
	case fields.LongText:
		return []Type{LongText, Text, Email, URL, Select}
	case fields.User:
		return []Type{}
	}

	return []Type{Type(t)}
}

// storeRequest sends a form to a client, optionally attached to one of their records.
func storeRequest(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, sendRequests); err != nil {
		return web.Fail(err)
	}

	input, err := r.Validate[RequestInput]()
	if err != nil {
		return web.Fail(err)
	}
	form, err := model.Find[Form](r, input.FormID)
	if err != nil {
		return web.Fail(err)
	}
	if form.ArchivedAt != nil {
		return web.Fail(fieldError("form_id", "That form is archived."))
	}

	if allowed, err := maySendTo(r, user, input.ClientID); err != nil {
		return web.Fail(err)
	} else if !allowed {
		return web.Fail(fieldError("client_id", "Pick a client you look after."))
	}

	destination, ok := parseDestination(input.Record)
	if !ok {
		return web.Fail(fieldError("record", "Choose a record from the list."))
	}
	newRequest := NewRequest{ClientID: input.ClientID, Record: destination, DueOn: input.DueOn, Message: input.Message}
	if input.Delivery == "link" {
		newRequest.Link = &NewLink{For: input.LinkFor}
	}
	request, err := Send(r, form, newRequest, *user)
	if errors.Is(err, ErrNotAttachable) {
		return web.Fail(fieldError("record", "That record belongs to another client."))
	}
	if err != nil {
		return web.Fail(err)
	}

	if newRequest.Link != nil {
		inertia.Flash(r, "toast", "Link ready. Copy it or text it from here.")
	} else {
		inertia.Flash(r, "toast", "Form sent.")
	}

	return web.Redirect(requestPath(request))
}

// parseDestination reads "project:12" into a destination; an empty string is none.
func parseDestination(value string) (*Destination, bool) {
	if value == "" {
		return nil, true
	}
	kind, id, found := strings.Cut(value, ":")
	number, err := strconv.ParseInt(id, 10, 64)
	if !found || err != nil || kind == "" {
		return nil, false
	}

	return &Destination{Type: kind, ID: number}, true
}

func showRequest(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, viewRequests); err != nil {
		return web.Fail(err)
	}

	request, err := staffRequest(r, viewRequests)
	if err != nil {
		return web.Fail(err)
	}
	client, err := model.Find[models.Client](r, request.ClientID)
	if err != nil {
		return web.Fail(err)
	}
	record, err := recordOf(r, request)
	if err != nil {
		return web.Fail(err)
	}
	people, err := peopleOf(r, request)
	if err != nil {
		return web.Fail(err)
	}
	canSend, err := access.Allows(r, user, sendRequests, requestRecord(request))
	if err != nil {
		return web.Fail(err)
	}
	canText := false
	if texter := core.RegistryFrom(r).Texter(); texter != nil && canSend {
		if canText, err = texter.CanText(r); err != nil {
			return web.Fail(err)
		}
	}
	var link *Link
	if canSend {
		link = LinkOf(r, request)
	}

	return inertia.Render("Forms/Request", inertia.Props{
		"link":         link,
		"can_text":     canText,
		"request":      request,
		"message_html": markdown.NoteOf(request.Message),
		"questions":    rendered(request.Questions.V),
		"client":       client,
		"record":       record,
		"people":       people,
		"can_send":     canSend,
	})
}

// peopleOf names who sent and who submitted a request.
func peopleOf(ctx context.Context, request Request) (map[string]string, error) {
	people := map[string]string{}
	for role, id := range map[string]*int64{"requested_by": request.RequestedBy, "submitted_by": request.SubmittedBy} {
		if id == nil {
			continue
		}
		user, err := model.Find[models.User](ctx, *id)
		if db.IsNotFound(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		people[role] = user.Name
	}
	if request.SubmittedName != nil {
		people["submitted_by"] = *request.SubmittedName + " (through a link)"
	}

	return people, nil
}

func reopenRequest(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), sendRequests); err != nil {
		return web.Fail(err)
	}

	request, err := staffRequest(r, sendRequests)
	if err != nil {
		return web.Fail(err)
	}
	if err := Reopen(r, &request); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Reopened. The client can change their answers and submit again.")

	return web.Back()
}

func destroyRequest(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), sendRequests); err != nil {
		return web.Fail(err)
	}

	request, err := staffRequest(r, sendRequests)
	if err != nil {
		return web.Fail(err)
	}
	if err := Delete(r, request); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Request deleted.")

	return web.Redirect(fmt.Sprintf("/clients/%d/forms", request.ClientID))
}

func showFile(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), viewRequests); err != nil {
		return web.Fail(err)
	}

	request, err := staffRequest(r, viewRequests)
	if err != nil {
		return web.Fail(err)
	}

	return download(r, request)
}

func download(r *web.Request, request Request) *web.Response {
	upload, err := model.Query[Upload]().WhereEq("request_id", request.ID).WhereEq("id", r.PathValue("file")).First(r)
	if err != nil {
		return web.Fail(err)
	}
	disk, err := files.Uploads(r)
	if err != nil {
		return web.Fail(err)
	}

	return disk.Download(r, upload.Path, upload.Name)
}

// clientIndex is the Forms tab on a client's page, where staff send forms.
func clientIndex(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, viewRequests); err != nil {
		return web.Fail(err)
	}

	client, err := model.FromRoute[models.Client](r, "client")
	if err != nil {
		return web.Fail(err)
	}
	if allowed, err := access.MayUseForClient(r, user, viewRequests, client.ID); err != nil {
		return web.Fail(err)
	} else if !allowed {
		return web.Fail(&web.Error{Status: http.StatusNotFound})
	}
	visible, err := visibleRequests(r, user, viewRequests)
	if err != nil {
		return web.Fail(err)
	}
	requests, err := model.Query[Request]().Scope(visible).WhereEq("client_id", client.ID).OrderByDesc("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	forms, err := model.Query[Form]().WhereNull("archived_at").OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	records, err := recordChoices(r, client.ID)
	if err != nil {
		return web.Fail(err)
	}
	canSend, err := maySendTo(r, user, client.ID)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Forms/ClientTab", inertia.Props{
		"client":   client,
		"requests": requests,
		"forms":    forms,
		"records":  records,
		"can_send": canSend,
	})
}

// RecordChoice is a record a request can be attached to, as the send form lists it.
type RecordChoice struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Group string `json:"group"`
}

func recordChoices(ctx context.Context, clientID int64) ([]RecordChoice, error) {
	choices := []RecordChoice{}
	for _, target := range targets(ctx) {
		if target.Choices == nil {
			continue
		}
		found, err := target.Choices(ctx, clientID)
		if err != nil {
			return nil, err
		}
		for _, choice := range found {
			choices = append(choices, RecordChoice{Value: fmt.Sprintf("%s:%d", target.Kind, choice.ID), Label: choice.Label, Group: target.Label})
		}
	}

	return choices, nil
}

func requestPath(request Request) string {
	return fmt.Sprintf("/form-requests/%d", request.ID)
}

func fieldError(key, message string) error {
	var invalid validation.Errors
	invalid.Add(key, message)

	return &web.InputError{Fields: invalid}
}

// introOf is the form's description as HTML, shown above its questions.
func introOf(ctx context.Context, request Request) template.HTML {
	form, err := model.Find[Form](ctx, request.FormID)
	if err != nil || form.Description == nil {
		return ""
	}

	return markdown.HTML(*form.Description)
}
