package support

import (
	"context"
	"errors"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"tradehall/core/models"
	"tradehall/core/tools"
)

// callTools let an assistant do what the Calls page and a client's Messages tab do.
func callTools() []tools.Tool {
	callID := map[string]any{"type": "integer"}
	object := func(properties map[string]any, required ...string) map[string]any {
		schema := map[string]any{"type": "object", "properties": properties}
		if len(required) > 0 {
			schema["required"] = required
		}
		return schema
	}

	return []tools.Tool{
		{
			Name: "support_list_calls", Module: "support", Title: "List phone calls",
			Description: "Calls the phone attendant took: those waiting in triage (a request from a number no contact has), " +
				"oldest first, then recent calls with what became of each (ticket, forwarded, spam, blocked, ended, " +
				"callback) and the attendant's summary. Use support_get_call for the transcript.",
			Schema: object(map[string]any{
				"waiting_only": map[string]any{"type": "boolean", "default": false},
				"limit":        map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "description": "Recent calls to include. Defaults to 25."},
			}),
			Permission: manageTickets, Effect: tools.Read, Run: listCallsTool,
		},
		{
			Name: "support_get_call", Module: "support", Title: "Get a phone call",
			Description: "One call with its transcript, the attendant's summary, and the ticket it went to.",
			Schema:      object(map[string]any{"call_id": callID}, "call_id"),
			Permission:  manageTickets, Effect: tools.Read, Run: getCallTool,
		},
		{
			Name: "support_assign_call", Module: "support", Title: "Say who left a call",
			Description: "Assign a waiting call to the contact who made it, or add them as a new contact (name) at a client. " +
				"The number is saved on the contact and the request becomes a ticket, which emails or texts them, so be sure " +
				"who called first.",
			Schema: object(map[string]any{
				"call_id":    callID,
				"contact_id": map[string]any{"type": "integer", "description": "An existing contact, from clients_get."},
				"client_id":  map[string]any{"type": "integer", "description": "With name, adds a new contact at this client."},
				"name":       map[string]any{"type": "string"},
			}, "call_id"),
			Permission: manageTickets, Effect: tools.Write, Run: assignCallTool,
		},
		{
			Name: "support_dismiss_call", Module: "support", Title: "Dismiss a call",
			Description: "Set aside a waiting call, such as a wrong number, without opening a ticket.",
			Schema:      object(map[string]any{"call_id": callID}, "call_id"),
			Permission:  manageTickets, Effect: tools.Write, Run: dismissCallTool,
		},
		{
			Name: "support_block_number", Module: "support", Title: "Block a phone number",
			Description: "Refuse the number's calls and set aside its texts from now on, such as a spammer. Waiting calls " +
				"and texts from it are set aside too.",
			Schema: object(map[string]any{
				"phone":  map[string]any{"type": "string"},
				"reason": map[string]any{"type": "string"},
			}, "phone"),
			Permission: manageTickets, Effect: tools.Write, Run: blockNumberTool,
		},
		{
			Name: "support_unblock_number", Module: "support", Title: "Unblock a phone number",
			Description: "Let a blocked number call and text again.",
			Schema:      object(map[string]any{"phone": map[string]any{"type": "string"}}, "phone"),
			Permission:  manageTickets, Effect: tools.Write, Run: unblockNumberTool,
		},
		{
			Name: "support_call_back", Module: "support", Title: "Call a client back",
			Description: "Ring the staff phone set under Settings > Integrations > Phone calls and, once answered, call the number from the " +
				"support line. This places a real phone call, so confirm with the user first.",
			Schema: object(map[string]any{
				"phone":      map[string]any{"type": "string"},
				"contact_id": map[string]any{"type": "integer"},
			}, "phone"),
			Permission: manageTickets, Effect: tools.Write, Run: callBackTool,
		},
		{
			Name: "support_list_client_texts", Module: "support", Title: "List a client's texts",
			Description: "Texts to and from a client's contacts, oldest first, including those outside any ticket.",
			Schema: object(map[string]any{
				"client_id": map[string]any{"type": "integer"},
				"limit":     map[string]any{"type": "integer", "minimum": 1, "maximum": 200, "description": "Defaults to 50."},
			}, "client_id"),
			Permission: manageTickets, Effect: tools.Read, Run: listClientTextsTool,
		},
		{
			Name: "support_send_text", Module: "support", Title: "Text a contact",
			Description: "Text a client contact outside any ticket. Their reply comes back to the client's Messages tab. This " +
				"texts the client, so confirm the wording with the user first. Not for marketing.",
			Schema: object(map[string]any{
				"contact_id": map[string]any{"type": "integer"},
				"body":       map[string]any{"type": "string", "maxLength": textLimit},
			}, "contact_id", "body"),
			Permission: manageTickets, Effect: tools.Write, Run: sendTextTool,
		},
		{
			Name: "support_open_ticket_from_text", Module: "support", Title: "Make a ticket from a text",
			Description: "Turn a contact's reply in a text conversation into a ticket, with its photos. Staff replies on " +
				"the ticket are texted to them.",
			Schema:     object(map[string]any{"text_id": map[string]any{"type": "integer"}}, "text_id"),
			Permission: manageTickets, Effect: tools.Write, Run: ticketFromTextTool,
		},
	}
}

type callsFilter struct {
	WaitingOnly bool `json:"waiting_only"`
	Limit       *int `json:"limit"`
}

// briefCall leaves out the transcript, which support_get_call gives.
func briefCall(c PhoneCall) map[string]any {
	return map[string]any{
		"id": c.ID, "direction": c.Direction, "phone": models.FormatPhone(c.Phone), "caller_name": c.CallerName,
		"business": c.Business, "subject": c.Subject, "summary": c.Summary, "urgency": c.Urgency, "outcome": c.Outcome,
		"detail": c.Detail, "seconds": c.Seconds, "ticket_id": c.TicketID, "contact_id": c.ContactID, "created_at": c.CreatedAt,
	}
}

func listCallsTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[callsFilter](call)
	if err != nil {
		return nil, err
	}
	waiting, err := model.Query[PhoneCall]().WhereEq("outcome", CallTriage).WhereNull("resolved_at").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	brief := func(calls []PhoneCall) []map[string]any {
		out := make([]map[string]any, 0, len(calls))
		for _, c := range calls {
			out = append(out, briefCall(c))
		}
		return out
	}
	result := map[string]any{"waiting": brief(waiting)}
	if input.WaitingOnly {
		return result, nil
	}
	limit := 25
	if input.Limit != nil {
		limit = min(max(*input.Limit, 1), 100)
	}
	recent, err := model.Query[PhoneCall]().WhereRaw("(outcome <> ? or resolved_at is not null)", CallTriage).OrderByDesc("id").Limit(limit).Get(ctx)
	if err != nil {
		return nil, err
	}
	result["recent"] = brief(recent)

	return result, nil
}

type callRef struct {
	CallID int64 `json:"call_id"`
}

func findCall(ctx context.Context, id int64) (PhoneCall, error) {
	call, err := model.Find[PhoneCall](ctx, id)
	if db.IsNotFound(err) {
		return call, tools.NotFound("call")
	}
	return call, err
}

func getCallTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[callRef](call)
	if err != nil {
		return nil, err
	}
	found, err := findCall(ctx, input.CallID)
	if err != nil {
		return nil, err
	}
	result := briefCall(found)
	result["transcript"] = found.Transcript.V

	return result, nil
}

func waitingCall(ctx context.Context, id int64) (PhoneCall, error) {
	call, err := findCall(ctx, id)
	if err != nil {
		return call, err
	}
	if call.Outcome != CallTriage || call.ResolvedAt != nil {
		return call, tools.InvalidInput("That call isn't waiting in triage.")
	}
	return call, nil
}

type callAssignment struct {
	CallID         int64 `json:"call_id"`
	TextAssignment `json:",inline"`
}

func assignCallTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[callAssignment](call)
	if err != nil {
		return nil, err
	}
	waiting, err := waitingCall(ctx, input.CallID)
	if err != nil {
		return nil, err
	}
	if err := checkAssignment(ctx, &input.TextAssignment); err != nil {
		return nil, err
	}
	contact, ticket, err := AssignCall(ctx, waiting, input.TextAssignment, call.User)
	if err != nil {
		return nil, err
	}

	return map[string]any{"contact_id": contact.ID, "contact": contact.Name, "ticket_id": ticket.ID}, nil
}

// checkAssignment checks a contact or a new contact's client exists, as the page's form does.
func checkAssignment(ctx context.Context, to *TextAssignment) error {
	switch {
	case to.ContactID != nil:
		if _, err := model.Find[models.ClientContact](ctx, *to.ContactID); db.IsNotFound(err) {
			return tools.NotFound("contact")
		} else if err != nil {
			return err
		}
	case to.ClientID != nil && strings.TrimSpace(to.Name) != "":
		if _, err := model.Find[models.Client](ctx, *to.ClientID); db.IsNotFound(err) {
			return tools.NotFound("client")
		} else if err != nil {
			return err
		}
		to.Name = strings.TrimSpace(to.Name)
	default:
		return tools.InvalidInput("Give contact_id, or client_id and name for a new contact.")
	}
	return nil
}

func dismissCallTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[callRef](call)
	if err != nil {
		return nil, err
	}
	waiting, err := waitingCall(ctx, input.CallID)
	if err != nil {
		return nil, err
	}
	if err := DismissCall(ctx, waiting, call.User); err != nil {
		return nil, err
	}

	return map[string]any{"call_id": waiting.ID, "outcome": CallDismissed}, nil
}

type numberInput struct {
	Phone  string `json:"phone"`
	Reason string `json:"reason"`
}

func blockNumberTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[numberInput](call)
	if err != nil {
		return nil, err
	}
	block, err := BlockNumber(ctx, input.Phone, input.Reason, call.User)
	if err != nil {
		return nil, tools.InvalidInput("Give a phone number with its area code.")
	}

	return map[string]any{"blocked": models.FormatPhone(block.Phone)}, nil
}

func unblockNumberTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[numberInput](call)
	if err != nil {
		return nil, err
	}
	phone, ok := models.PhoneNumber(input.Phone)
	if !ok {
		return nil, tools.InvalidInput("Give a phone number with its area code.")
	}
	blocked, err := IsBlocked(ctx, phone)
	if err != nil {
		return nil, err
	}
	if !blocked {
		return nil, tools.InvalidInput("That number isn't blocked.")
	}
	if err := UnblockNumber(ctx, phone); err != nil {
		return nil, err
	}

	return map[string]any{"unblocked": models.FormatPhone(phone)}, nil
}

type callbackInput struct {
	Phone     string `json:"phone"`
	ContactID *int64 `json:"contact_id"`
}

func callBackTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[callbackInput](call)
	if err != nil {
		return nil, err
	}
	if input.ContactID != nil {
		if _, err := model.Find[models.ClientContact](ctx, *input.ContactID); db.IsNotFound(err) {
			return nil, tools.NotFound("contact")
		} else if err != nil {
			return nil, err
		}
	}
	placed, err := CallBack(ctx, input.Phone, input.ContactID, call.User)
	if err != nil {
		return nil, tools.InvalidInput("The call wasn't placed: " + err.Error() + ".")
	}

	return map[string]any{"call_id": placed.ID, "status": "Ringing the staff phone first, then the client."}, nil
}

type clientTextsInput struct {
	ClientID int64 `json:"client_id"`
	Limit    *int  `json:"limit"`
}

func listClientTextsTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[clientTextsInput](call)
	if err != nil {
		return nil, err
	}
	if _, err := model.Find[models.Client](ctx, input.ClientID); db.IsNotFound(err) {
		return nil, tools.NotFound("client")
	} else if err != nil {
		return nil, err
	}
	limit := 50
	if input.Limit != nil {
		limit = min(max(*input.Limit, 1), 200)
	}
	_, texts, err := clientTexts(ctx, input.ClientID, limit)
	if err != nil {
		return nil, err
	}

	return map[string]any{"texts": texts}, nil
}

type sendTextInput struct {
	ContactID int64  `json:"contact_id"`
	Body      string `json:"body"`
}

func sendTextTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[sendTextInput](call)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.Body) == "" || len([]rune(input.Body)) > textLimit {
		return nil, tools.InvalidInput("Give a text of 1 to 1,400 characters.")
	}
	contact, err := model.Find[models.ClientContact](ctx, input.ContactID)
	if db.IsNotFound(err) {
		return nil, tools.NotFound("contact")
	} else if err != nil {
		return nil, err
	}
	sent, err := SendClientText(ctx, contact, input.Body, call.User)
	var cant *ErrCantTextContact
	if errors.As(err, &cant) {
		return nil, tools.InvalidInput(cant.Reason)
	}
	if err != nil {
		return nil, err
	}

	return map[string]any{"text_id": sent.ID, "to": models.FormatPhone(sent.Phone), "status": "queued"}, nil
}

type textRef struct {
	TextID int64 `json:"text_id"`
}

func ticketFromTextTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[textRef](call)
	if err != nil {
		return nil, err
	}
	text, err := model.Find[TextMessage](ctx, input.TextID)
	if db.IsNotFound(err) {
		return nil, tools.NotFound("text")
	} else if err != nil {
		return nil, err
	}
	if text.Outcome != Conversed {
		return nil, tools.InvalidInput("Only a contact's reply in a text conversation can become a ticket.")
	}
	ticket, err := TicketFromText(ctx, text)
	if err != nil {
		return nil, err
	}

	return map[string]any{"ticket_id": ticket.ID}, nil
}
