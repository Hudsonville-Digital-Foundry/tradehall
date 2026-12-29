package forms

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/urls"

	"tradehall/core"
	"tradehall/core/access"
	"tradehall/core/models"
	"tradehall/core/tools"
)

func allTools() []tools.Tool {
	formFields := map[string]any{
		"name":        map[string]any{"type": "string"},
		"description": map[string]any{"type": "string", "description": "The introduction above the questions, in Markdown"},
		"questions": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"key":     map[string]any{"type": "string", "description": "Leave out for a new question. Keep an existing question's key"},
					"label":   map[string]any{"type": "string"},
					"type":    map[string]any{"type": "string", "enum": Types},
					"options": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "A select's choices, or a table's columns"},
					"rows": map[string]any{"type": "array", "description": "A table's starting rows",
						"items": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}},
					"help":     map[string]any{"type": "string", "description": "A hint, or a section's text, in Markdown"},
					"required": map[string]any{"type": "boolean"},
					"maps_to": map[string]any{"type": "string", "description": "The field the answer fills in: lead.company, lead.contact_name, " +
						"lead.email, or lead.phone on a public form; client.custom.<key>, record.<field>, or record.custom.<key> on one sent to a client"},
				},
				"required": []string{"label", "type"},
			},
		},
		"clients_can_start": map[string]any{"type": "boolean", "description": "List it in the portal for clients to start themselves"},
		"creates":           map[string]any{"type": "string", "description": "The record a client's submission makes, such as project"},
		"public_slug": map[string]any{"type": "string", "description": "Puts the form on a public page at /inquire/<public_slug>, where anyone can " +
			"send it and each one becomes a lead. It needs a required email question mapped to lead.email, a required text question mapped to " +
			"lead.company or lead.contact_name, and no file questions. Empty takes the page down"},
		"notify_email": map[string]any{"type": "string", "description": "Gets an email for each public form sent"},
	}
	updateFields := maps.Clone(formFields)
	updateFields["form_id"] = map[string]any{"type": "integer"}

	return []tools.Tool{
		{
			Name: "forms_list", Module: "forms", Title: "List intake forms",
			Description: "List the intake forms staff built, with their questions. Send one with forms_send. One with a public_slug is also a public page at /inquire/<public_slug>.",
			Schema:      map[string]any{"type": "object", "properties": map[string]any{}},
			Permission:  viewRequests, Effect: tools.Read, Run: listFormsTool,
		},
		{
			Name: "forms_create", Module: "forms", Title: "Build a form",
			Description: "Build an intake form to send to clients, or a public one that files leads. Setting public_slug puts it on the " +
				"internet at once, so confirm with the user first.",
			Schema:     map[string]any{"type": "object", "properties": formFields, "required": []string{"name", "questions"}},
			Permission: manageForms, Effect: tools.Write, Run: createFormTool,
		},
		{
			Name: "forms_update", Module: "forms", Title: "Change a form",
			Description: "Change a form. Leave out what shouldn't change. questions replaces the whole list, so read it with forms_list " +
				"first and send every question back with its key. Forms already sent keep their questions. A public form changes at once, " +
				"so confirm with the user first.",
			Schema:     map[string]any{"type": "object", "properties": updateFields, "required": []string{"form_id"}},
			Permission: manageForms, Effect: tools.Write, Run: updateFormTool,
		},
		{
			Name: "forms_send", Module: "forms", Title: "Send a form to a client",
			Description: "Email a client's contacts a link to fill in a form in the portal. Attach it to one of the " +
				"client's records, such as a project, with record_type and record_id so answers can fill its fields. " +
				"With delivery \"link\", nobody is emailed: it returns a link anyone can open without signing in, for a client " +
				"with no portal login or email yet, or someone they hand the form to. The link works until the form is sent " +
				"(drafts can be saved and finished later), for 30 days, or until turned off. Text it with forms_text_link.",
			Schema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"form_id":     map[string]any{"type": "integer"},
					"client_id":   map[string]any{"type": "integer"},
					"record_type": map[string]any{"type": "string", "description": "Such as project"},
					"record_id":   map[string]any{"type": "integer"},
					"due_on":      map[string]any{"type": "string", "description": "YYYY-MM-DD"},
					"message":     map[string]any{"type": "string", "description": "A note shown with the form and in the email"},
					"delivery":    map[string]any{"type": "string", "enum": []string{"email", "link"}, "description": "email (the default) or link"},
					"link_for":    map[string]any{"type": "string", "description": "With delivery link: who'll fill it in, such as Mary Kasa"},
				},
				"required": []string{"form_id", "client_id"},
			},
			Permission: sendRequests, Effect: tools.Write, Run: sendTool,
		},
		{
			Name: "forms_create_link", Module: "forms", Title: "Make a link to fill in a sent form",
			Description: "Make a link anyone can open without signing in to fill in one sent form, and return it. Any earlier link " +
				"for the form stops working. The link works until the form is sent, until it expires, or until turned off with " +
				"forms_revoke_link. Nothing is sent; give it to the user, or text it with forms_text_link.",
			Schema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"request_id": map[string]any{"type": "integer"},
					"for":        map[string]any{"type": "string", "description": "Who'll fill it in, such as Mary Kasa"},
					"days":       map[string]any{"type": "integer", "description": "How long it works, 1 to 90 days. Default 30"},
				},
				"required": []string{"request_id"},
			},
			Permission: sendRequests, Effect: tools.Write, Run: createLinkTool,
		},
		{
			Name: "forms_text_link", Module: "forms", Title: "Text a form's link",
			Description: "Text a sent form's link to a phone number from the business's texting number. The number needn't belong to " +
				"one of the client's contacts. This texts a person, so confirm the number with the user first, and only text " +
				"someone who expects it. Make the link first with forms_create_link or forms_send (delivery link).",
			Schema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"request_id": map[string]any{"type": "integer"},
					"phone":      map[string]any{"type": "string", "description": "A US number with its area code"},
				},
				"required": []string{"request_id", "phone"},
			},
			Permission: sendRequests, Effect: tools.Write, Run: textLinkTool,
		},
		{
			Name: "forms_revoke_link", Module: "forms", Title: "Turn off a form's link",
			Description: "Turn off a sent form's link, so nobody can open it any more. Answers saved so far stay.",
			Schema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"request_id": map[string]any{"type": "integer"}},
				"required":   []string{"request_id"},
			},
			Permission: sendRequests, Effect: tools.Write, Run: revokeLinkTool,
		},
		{
			Name: "forms_list_requests", Module: "forms", Title: "List sent forms",
			Description: "List forms sent to or started by clients, newest first. Filter by client, by status (open or " +
				"submitted), or by an attached record.",
			Schema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"client_id":   map[string]any{"type": "integer"},
					"status":      map[string]any{"type": "string", "enum": []Status{Open, Submitted}},
					"record_type": map[string]any{"type": "string"},
					"record_id":   map[string]any{"type": "integer"},
				},
			},
			Permission: viewRequests, Effect: tools.Read, Run: listRequestsTool,
		},
		{
			Name: "forms_get_request", Module: "forms", Title: "Read a form's answers",
			Description: "A sent form with its questions and the client's answers by question key. A file " +
				"question's answer lists file names and sizes; table answers are rows of cells under the question's options. " +
				"link is its link to fill in without signing in, if it has one.",
			Schema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"request_id": map[string]any{"type": "integer"}},
				"required":   []string{"request_id"},
			},
			Permission: viewRequests, Effect: tools.Read, Run: getRequestTool,
		},
		{
			Name: "forms_reopen_request", Module: "forms", Title: "Reopen a submitted form",
			Description: "Let the client change a form they already submitted, such as when an answer is missing. " +
				"Their answers stay filled in until they submit again. Nothing is emailed; tell them yourself.",
			Schema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"request_id": map[string]any{"type": "integer"}},
				"required":   []string{"request_id"},
			},
			Permission: sendRequests, Effect: tools.Write, Run: reopenRequestTool,
		},
	}
}

func listFormsTool(ctx context.Context, _ tools.Invocation) (any, error) {
	forms, err := model.Query[Form]().WhereNull("archived_at").OrderBy("name").Get(ctx)
	if err != nil {
		return nil, err
	}

	return map[string]any{"forms": forms}, nil
}

type formInput struct {
	FormID          int64       `json:"form_id"`
	Name            *string     `json:"name"`
	Description     *string     `json:"description"`
	Questions       *[]Question `json:"questions"`
	ClientsCanStart *bool       `json:"clients_can_start"`
	Creates         *string     `json:"creates"`
	PublicSlug      *string     `json:"public_slug"`
	NotifyEmail     *string     `json:"notify_email"`
}

// applyTo puts what the model sent on a form and checks the result.
func (input formInput) applyTo(ctx context.Context, form *Form) error {
	if input.Name != nil {
		form.Name = strings.TrimSpace(*input.Name)
	}
	if input.Description != nil {
		form.Description = input.Description
	}
	if input.Questions != nil {
		form.Questions.V = *input.Questions
	}
	if input.ClientsCanStart != nil {
		form.ClientsCanStart = *input.ClientsCanStart
	}
	if input.Creates != nil {
		form.Creates = *input.Creates
	}
	if input.PublicSlug != nil {
		form.PublicSlug = input.PublicSlug
	}
	if input.NotifyEmail != nil {
		form.NotifyEmail = input.NotifyEmail
	}
	if form.Name == "" || len([]rune(form.Name)) > 255 {
		return tools.InvalidInput("name is required, up to 255 characters.")
	}
	if form.Description != nil && len([]rune(*form.Description)) > 5000 {
		return tools.InvalidInput("Keep description under 5,000 characters.")
	}

	problems, err := check(ctx, form)
	if err != nil {
		return err
	}
	if len(problems) > 0 {
		wrong := make([]string, 0, len(problems))
		for _, key := range slices.Sorted(maps.Keys(problems)) {
			wrong = append(wrong, key+": "+problems[key])
		}

		return tools.InvalidInput(strings.Join(wrong, " "))
	}

	return nil
}

func formResult(ctx context.Context, form Form) map[string]any {
	result := map[string]any{"form": form}
	if form.PublicSlug != nil {
		result["public_url"] = urls.To(ctx, inquiryPath(form))
	}

	return result
}

func createFormTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[formInput](call)
	if err != nil {
		return nil, err
	}
	form := Form{}
	if err := input.applyTo(ctx, &form); err != nil {
		return nil, err
	}
	if err := model.Create(ctx, &form); err != nil {
		return nil, err
	}

	return formResult(ctx, form), nil
}

func updateFormTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[formInput](call)
	if err != nil {
		return nil, err
	}
	form, err := model.Query[Form]().WhereEq("id", input.FormID).WhereNull("archived_at").First(ctx)
	if db.IsNotFound(err) {
		return nil, tools.NotFound("form")
	} else if err != nil {
		return nil, err
	}
	changed := form
	if err := input.applyTo(ctx, &changed); err != nil {
		return nil, err
	}
	if err := model.Update(ctx, &form, changed.values()); err != nil {
		return nil, err
	}

	return formResult(ctx, form), nil
}

type sendInput struct {
	FormID     int64      `json:"form_id"`
	ClientID   int64      `json:"client_id"`
	RecordType string     `json:"record_type"`
	RecordID   int64      `json:"record_id"`
	DueOn      *date.Date `json:"due_on"`
	Message    string     `json:"message"`
	Delivery   string     `json:"delivery"`
	LinkFor    string     `json:"link_for"`
}

func sendTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[sendInput](call)
	if err != nil {
		return nil, err
	}
	form, err := model.Query[Form]().WhereEq("id", input.FormID).WhereNull("archived_at").First(ctx)
	if db.IsNotFound(err) {
		return nil, tools.NotFound("form")
	} else if err != nil {
		return nil, err
	}

	if _, err := model.Find[models.Client](ctx, input.ClientID); db.IsNotFound(err) {
		return nil, tools.NotFound("client")
	} else if err != nil {
		return nil, err
	}
	if allowed, err := maySendTo(ctx, call.User, input.ClientID); err != nil {
		return nil, err
	} else if !allowed {
		return nil, tools.NotFound("client")
	}

	request := NewRequest{ClientID: input.ClientID, DueOn: input.DueOn, Message: input.Message}
	switch input.Delivery {
	case "", "email":
	case "link":
		request.Link = &NewLink{For: input.LinkFor}
	default:
		return nil, tools.InvalidInput("delivery is email or link.")
	}
	if input.RecordType != "" {
		request.Record = &Destination{Type: input.RecordType, ID: input.RecordID}
	}
	sent, err := Send(ctx, form, request, *call.User)
	if errors.Is(err, ErrNotAttachable) {
		return nil, tools.InvalidInput("record_type and record_id must name one of this client's records.")
	}
	if err != nil {
		return nil, err
	}

	result := map[string]any{"request": sent}
	if request.Link != nil {
		result["link"] = LinkOf(ctx, sent)
	}

	return result, nil
}

type requestFilter struct {
	ClientID   *int64  `json:"client_id"`
	Status     *Status `json:"status"`
	RecordType *string `json:"record_type"`
	RecordID   *int64  `json:"record_id"`
}

func listRequestsTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[requestFilter](call)
	if err != nil {
		return nil, err
	}

	visible, err := visibleRequests(ctx, call.User, viewRequests)
	if err != nil {
		return nil, err
	}
	query := model.Query[Request]().Scope(visible).OrderByDesc("id").Limit(100)
	if input.ClientID != nil {
		query = query.WhereEq("client_id", *input.ClientID)
	}
	if input.Status != nil {
		query = query.WhereEq("status", *input.Status)
	}
	if input.RecordType != nil {
		query = query.WhereEq("record_type", *input.RecordType)
	}
	if input.RecordID != nil {
		query = query.WhereEq("record_id", *input.RecordID)
	}
	requests, err := query.Get(ctx)
	if err != nil {
		return nil, err
	}

	// The list is for finding a request; answers come with forms_get_request.
	summaries := make([]map[string]any, 0, len(requests))
	for _, request := range requests {
		summaries = append(summaries, map[string]any{
			"id": request.ID, "client_id": request.ClientID, "title": request.Title, "status": request.Status,
			"record_type": request.RecordType, "record_id": request.RecordID, "submitted_at": request.SubmittedAt,
		})
	}

	return map[string]any{"requests": summaries}, nil
}

type requestID struct {
	RequestID int64 `json:"request_id"`
}

func getRequestTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[requestID](call)
	if err != nil {
		return nil, err
	}
	request, err := toolRequest(ctx, call.User, input.RequestID, viewRequests)
	if err != nil {
		return nil, err
	}

	result := map[string]any{"request": request}
	// The link lets whoever has it change the answers, so only those who may send forms get it.
	if call.User != nil {
		if canSend, err := access.Allows(ctx, call.User, sendRequests, requestRecord(request)); err != nil {
			return nil, err
		} else if canSend {
			result["link"] = LinkOf(ctx, request)
		}
	}

	return result, nil
}

type linkToolInput struct {
	RequestID int64  `json:"request_id"`
	For       string `json:"for"`
	Days      int    `json:"days"`
	Phone     string `json:"phone"`
}

func createLinkTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[linkToolInput](call)
	if err != nil {
		return nil, err
	}
	if input.Days < 0 || input.Days > MaxLinkDays {
		return nil, tools.InvalidInput("days is 1 to 90.")
	}
	request, err := toolRequest(ctx, call.User, input.RequestID, sendRequests)
	if err != nil {
		return nil, err
	}
	link, err := MakeLink(ctx, &request, NewLink{For: input.For, Days: input.Days})
	if err != nil {
		return nil, err
	}

	return map[string]any{"link": link, "status": request.Status}, nil
}

func textLinkTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[linkToolInput](call)
	if err != nil {
		return nil, err
	}
	request, err := toolRequest(ctx, call.User, input.RequestID, sendRequests)
	if err != nil {
		return nil, err
	}
	err = TextLink(ctx, request, input.Phone, *call.User)
	switch {
	case errors.Is(err, errBadPhone):
		return nil, tools.InvalidInput("phone must be a US number with its area code.")
	case errors.Is(err, ErrNoLink):
		return nil, tools.InvalidInput("This form has no working link. Make one with forms_create_link first.")
	case errors.Is(err, core.ErrOptedOut):
		return nil, tools.InvalidInput("That number replied STOP, so it can't be texted.")
	case errors.Is(err, core.ErrCantText):
		return nil, tools.InvalidInput("Texting isn't set up. Give the user the link to send themselves.")
	case err != nil:
		return nil, err
	}

	return map[string]any{"texted": true, "link": LinkOf(ctx, request)}, nil
}

func revokeLinkTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[requestID](call)
	if err != nil {
		return nil, err
	}
	request, err := toolRequest(ctx, call.User, input.RequestID, sendRequests)
	if err != nil {
		return nil, err
	}
	if err := RevokeLink(ctx, &request); err != nil {
		return nil, err
	}

	return map[string]any{"revoked": true}, nil
}

func reopenRequestTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[requestID](call)
	if err != nil {
		return nil, err
	}
	request, err := toolRequest(ctx, call.User, input.RequestID, sendRequests)
	if err != nil {
		return nil, err
	}
	if request.Status == Open {
		return nil, tools.InvalidInput("That form hasn't been submitted, so it's open already.")
	}
	if err := Reopen(ctx, &request); err != nil {
		return nil, err
	}

	return map[string]any{"request": request}, nil
}
