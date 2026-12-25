package support

import (
	"context"
	"errors"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"tradehall/core/models"
	"tradehall/core/tools"
)

// messageTools let an assistant do what a client's Messages tab does.
func messageTools() []tools.Tool {
	object := func(properties map[string]any, required ...string) map[string]any {
		return map[string]any{"type": "object", "properties": properties, "required": required}
	}
	threadID := map[string]any{"type": "integer", "description": "An email conversation, from support_list_messages."}

	return []tools.Tool{
		{
			Name: "support_list_messages", Module: "support", Title: "List a client's conversations",
			Description: "A client's conversations outside tickets, latest first: email threads staff started (kind email, " +
				"read them with support_get_email_thread) and the texts with each contact (kind text, read them with " +
				"support_list_client_texts). Unread counts answers nobody has opened yet.",
			Schema:     object(map[string]any{"client_id": map[string]any{"type": "integer"}}, "client_id"),
			Permission: manageTickets, Effect: tools.Read, Run: listMessagesTool,
		},
		{
			Name: "support_get_email_thread", Module: "support", Title: "Read an email conversation",
			Description: "Every email in a conversation on a client's Messages tab, oldest first, with who wrote it and " +
				"whether it was delivered and opened.",
			Schema:     object(map[string]any{"thread_id": threadID}, "thread_id"),
			Permission: manageTickets, Effect: tools.Read, Run: getEmailThreadTool,
		},
		{
			Name: "support_send_message", Module: "support", Title: "Message a contact",
			Description: "Start a conversation with a client contact outside any ticket, by email (needs a subject) or " +
				"text (up to 1,400 characters). Their answer comes back to the client's Messages tab. This emails or " +
				"texts the client, so confirm the wording with the user first. Not for marketing.",
			Schema: object(map[string]any{
				"contact_id": map[string]any{"type": "integer"},
				"channel":    map[string]any{"type": "string", "enum": []string{"email", "text"}},
				"subject":    map[string]any{"type": "string", "maxLength": 255, "description": "For email."},
				"body":       map[string]any{"type": "string", "maxLength": 20000, "description": "Markdown for email."},
			}, "contact_id", "channel", "body"),
			Permission: manageTickets, Effect: tools.Write, Run: sendMessageTool,
		},
		{
			Name: "support_reply_email", Module: "support", Title: "Answer an email conversation",
			Description: "Email the contact again in an existing conversation on the Messages tab. This emails the " +
				"client, so confirm the wording with the user first.",
			Schema: object(map[string]any{
				"thread_id": threadID,
				"body":      map[string]any{"type": "string", "maxLength": 20000},
			}, "thread_id", "body"),
			Permission: manageTickets, Effect: tools.Write, Run: replyEmailTool,
		},
		{
			Name: "support_open_ticket_from_email", Module: "support", Title: "Make a ticket from an email conversation",
			Description: "Turn an email conversation the client has answered into a ticket. Their last answer opens it, " +
				"the conversation so far goes on as an internal note, and later replies to the emails land on the ticket.",
			Schema:     object(map[string]any{"thread_id": threadID}, "thread_id"),
			Permission: manageTickets, Effect: tools.Write, Run: ticketFromEmailTool,
		},
	}
}

type clientRef struct {
	ClientID int64 `json:"client_id"`
}

func listMessagesTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[clientRef](call)
	if err != nil {
		return nil, err
	}
	if _, err := model.Find[models.Client](ctx, input.ClientID); db.IsNotFound(err) {
		return nil, tools.NotFound("client")
	} else if err != nil {
		return nil, err
	}
	threads, err := clientThreads(ctx, input.ClientID)
	if err != nil {
		return nil, err
	}
	contacts, err := messageContacts(ctx, input.ClientID)
	if err != nil {
		return nil, err
	}

	return map[string]any{"conversations": threads, "contacts": contacts}, nil
}

type threadRef struct {
	ThreadID int64 `json:"thread_id"`
}

func emailThreadFor(ctx context.Context, call tools.Invocation) (EmailThread, error) {
	input, err := tools.Input[threadRef](call)
	if err != nil {
		return EmailThread{}, err
	}
	thread, err := model.Query[EmailThread]().With("contact").WhereEq("id", input.ThreadID).First(ctx)
	if db.IsNotFound(err) {
		return thread, tools.NotFound("email conversation")
	}

	return thread, err
}

func getEmailThreadTool(ctx context.Context, call tools.Invocation) (any, error) {
	thread, err := emailThreadFor(ctx, call)
	if err != nil {
		return nil, err
	}
	emails, err := threadEmails(ctx, thread.ID)
	if err != nil {
		return nil, err
	}

	return map[string]any{"conversation": thread, "emails": emails}, nil
}

type sendMessageInput struct {
	ContactID int64               `json:"contact_id"`
	Channel   models.ReplyChannel `json:"channel"`
	Subject   string              `json:"subject"`
	Body      string              `json:"body"`
}

func cantMessage(err error) error {
	var cant *ErrCantEmailContact
	if errors.As(err, &cant) {
		return tools.InvalidInput(cant.Reason)
	}

	return err
}

func sendMessageTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[sendMessageInput](call)
	if err != nil {
		return nil, err
	}
	if !input.Channel.Valid() {
		return nil, tools.InvalidInput("Give channel email or text.")
	}
	contact, err := model.Find[models.ClientContact](ctx, input.ContactID)
	if db.IsNotFound(err) {
		return nil, tools.NotFound("contact")
	} else if err != nil {
		return nil, err
	}
	key, err := SendMessage(ctx, contact, input.Channel, input.Subject, input.Body, call.User)
	if err != nil {
		return nil, cantMessage(err)
	}

	return map[string]any{"conversation": key, "channel": input.Channel, "status": "queued"}, nil
}

type replyEmailInput struct {
	ThreadID int64  `json:"thread_id"`
	Body     string `json:"body"`
}

func replyEmailTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[replyEmailInput](call)
	if err != nil {
		return nil, err
	}
	thread, err := emailThreadFor(ctx, call)
	if err != nil {
		return nil, err
	}
	message, err := ReplyInThread(ctx, &thread, input.Body, call.User)
	if err != nil {
		return nil, cantMessage(err)
	}

	return map[string]any{"email_id": message.ID, "to": message.Address, "status": "queued"}, nil
}

func ticketFromEmailTool(ctx context.Context, call tools.Invocation) (any, error) {
	thread, err := emailThreadFor(ctx, call)
	if err != nil {
		return nil, err
	}
	ticket, err := TicketFromThread(ctx, &thread, call.User)
	if err != nil {
		return nil, cantMessage(err)
	}

	return map[string]any{"ticket_id": ticket.ID}, nil
}
