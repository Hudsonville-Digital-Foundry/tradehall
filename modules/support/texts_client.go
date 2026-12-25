package support

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"tradehall/core/access"
	"tradehall/core/branding"
	"tradehall/core/models"
)

// inConversation says whether a text answers one staff sent outside a ticket: the last text to or
// from the number in the past week was such a text, or a reply to one.
func inConversation(ctx context.Context, record *TextMessage) (bool, error) {
	last, err := model.Query[TextMessage]().WhereEq("phone", record.Phone).WhereNe("id", record.ID).
		WhereGe("created_at", date.Now(ctx).Add(-textThreadWindow)).OrderByDesc("id").First(ctx)
	if db.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	return last.TicketID == nil && ((last.Direction == Outgoing && last.UserID != nil) || last.Outcome == Conversed), nil
}

// ErrCantTextContact is why a text to a contact wasn't sent.
type ErrCantTextContact struct{ Reason string }

func (e *ErrCantTextContact) Error() string { return e.Reason }

// SendClientText texts a contact outside any ticket. Their reply comes back to the same
// conversation on the client's Messages tab. A number's first text names the business and says how
// to stop, as carriers expect.
func SendClientText(ctx context.Context, contact models.ClientContact, body string, by *models.User) (TextMessage, error) {
	phone, ok := contact.Mobile()
	if !ok {
		return TextMessage{}, &ErrCantTextContact{contact.Name + " has no mobile number."}
	}
	ready, err := servicesOf(ctx).CanText(ctx)
	if err != nil {
		return TextMessage{}, err
	}
	if !ready {
		return TextMessage{}, &ErrCantTextContact{"Twilio isn't connected under Settings > Integrations."}
	}
	if out, err := optedOut(ctx, phone); err != nil {
		return TextMessage{}, err
	} else if out {
		return TextMessage{}, &ErrCantTextContact{contact.Name + " replied STOP, so they can't be texted until they send START."}
	}

	body = strings.TrimSpace(body)
	texted, err := model.Query[TextMessage]().WhereEq("phone", phone).WhereEq("direction", Outgoing).Exists(ctx)
	if err != nil {
		return TextMessage{}, err
	}
	if !texted {
		brand, err := branding.Current(ctx)
		if err != nil {
			return TextMessage{}, err
		}
		body = brand.Name + ": " + body + " Reply STOP to opt out."
	}

	message := TextMessage{Direction: Outgoing, Phone: phone, Body: body, Status: TextQueued, ContactID: &contact.ID, UserID: &by.ID}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := model.Create(ctx, &message); err != nil {
			return err
		}
		_, err := queue.Dispatch(ctx, SendText{MessageID: message.ID})
		return err
	})

	return message, err
}

// TicketFromText opens a ticket from a reply in a conversation, bringing its photos.
func TicketFromText(ctx context.Context, text TextMessage) (Ticket, error) {
	if text.Outcome != Conversed || text.ContactID == nil {
		return Ticket{}, errors.New("only a reply to a text staff sent can become a ticket")
	}
	contact, err := model.Find[models.ClientContact](ctx, *text.ContactID)
	if err != nil {
		return Ticket{}, err
	}
	author, err := authorFor(ctx, &contact)
	if err != nil {
		return Ticket{}, err
	}
	attachments, skipped, err := textMedia(ctx, text.Media)
	if err != nil {
		return Ticket{}, err
	}
	body := text.Body
	if len(skipped) > 0 {
		body = strings.TrimSpace(body + fmt.Sprintf("\n\n[%d photos or files couldn't be imported from the text.]", len(skipped)))
	}
	if body == "" {
		body = "(Sent a photo without a message.)"
	}

	var ticket Ticket
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if ticket, err = openTicket(ctx, models.ReplyByText, contact.ClientID, author, textSubject(text.Body), body, Normal, attachments...); err != nil {
			return err
		}
		text.TicketID, text.UserID = &ticket.ID, &author.ID
		return settle(ctx, &text, Opened, "Made a ticket from the conversation.")
	})

	return ticket, err
}

// markConversationRead clears unread text replies from contacts, as opening them on Messages does.
func markConversationRead(ctx context.Context, contactIDs []int64) error {
	if len(contactIDs) == 0 {
		return nil
	}
	now := date.Now(ctx)
	read, err := db.Table("text_messages").WhereEq("outcome", Conversed).WhereNull("resolved_at").WhereIn("contact_id", contactIDs).
		Update(ctx, db.Values{"resolved_at": now, "updated_at": now})
	if err != nil || read == 0 {
		return err
	}

	return event.Dispatch(ctx, TextsChanged{})
}

// clientTexts are the texts to and from a client's contacts, newest last, as a conversation.
func clientTexts(ctx context.Context, clientID int64, limit int) ([]models.ClientContact, []listedText, error) {
	contacts, err := model.Query[models.ClientContact]().WhereEq("client_id", clientID).OrderBy("name").Get(ctx)
	if err != nil {
		return nil, nil, err
	}
	ids := make([]int64, 0, len(contacts))
	for _, c := range contacts {
		ids = append(ids, c.ID)
	}
	texts := []TextMessage{}
	if len(ids) > 0 {
		if texts, err = model.Query[TextMessage]().With("contact", "user").WhereIn("contact_id", ids).OrderByDesc("id").Limit(limit).Get(ctx); err != nil {
			return nil, nil, err
		}
	}
	for i, j := 0, len(texts)-1; i < j; i, j = i+1, j-1 {
		texts[i], texts[j] = texts[j], texts[i]
	}

	return contacts, withFormattedPhones(texts), nil
}

type ClientTextForm struct {
	ContactID int64  `json:"contact_id"`
	Body      string `json:"body"`
}

func (f *ClientTextForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ContactID, rule.Required, model.Exists[models.ClientContact]()),
		rule.Field(&f.Body, rule.Required, rule.Max(textLimit)),
	)
}

func storeClientText(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, manageTickets); err != nil {
		return web.Fail(err)
	}
	client, err := model.FromRoute[models.Client](r, "client")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[ClientTextForm]()
	if err != nil {
		return web.Fail(err)
	}
	contact, err := model.Find[models.ClientContact](r, form.ContactID)
	if err != nil {
		return web.Fail(err)
	}
	if contact.ClientID != client.ID {
		return web.Abort(http.StatusNotFound)
	}
	if _, err := SendClientText(r, contact, form.Body, user); err != nil {
		var cant *ErrCantTextContact
		if errors.As(err, &cant) {
			return web.Back().WithError("body", cant.Reason)
		}
		return web.Fail(err)
	}

	return web.Redirect(messagesPath(client.ID, fmt.Sprintf("t%d", contact.ID)))
}

func storeTicketFromText(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), manageTickets); err != nil {
		return web.Fail(err)
	}
	client, err := model.FromRoute[models.Client](r, "client")
	if err != nil {
		return web.Fail(err)
	}
	text, err := model.FromRoute[TextMessage](r, "text")
	if err != nil {
		return web.Fail(err)
	}
	if text.ContactID == nil {
		return web.Abort(http.StatusNotFound)
	}
	contact, err := model.Find[models.ClientContact](r, *text.ContactID)
	if err != nil || contact.ClientID != client.ID {
		return web.Abort(http.StatusNotFound)
	}
	if text.Outcome != Conversed {
		return web.Abort(http.StatusConflict)
	}
	ticket, err := TicketFromText(r, text)
	if err != nil {
		return web.Fail(err)
	}

	return web.Redirect(fmt.Sprintf("/tickets/%d", ticket.ID))
}

// ScreenText asks the attendant whether a text from an unknown number is spam, and sets it aside
// if so. It runs on the queue so the webhook answers Twilio quickly.
type ScreenText struct {
	MessageID int64
}

func (ScreenText) JobName() string { return "support.screen-text" }

func (ScreenText) JobOptions() queue.Options {
	return queue.Options{Tries: 3, Backoff: []time.Duration{time.Minute, 5 * time.Minute}}
}

func (j ScreenText) Handle(ctx context.Context) error {
	text, err := model.Find[TextMessage](ctx, j.MessageID)
	if db.IsNotFound(err) {
		return nil
	} else if err != nil {
		return err
	}
	if text.Outcome != Triage || text.ResolvedAt != nil || strings.TrimSpace(text.Body) == "" {
		return nil
	}
	spam, reason, err := screenText(ctx, text.Body)
	if err != nil || !spam {
		return err
	}
	if reason == "" {
		reason = "looks like spam"
	}

	return settle(ctx, &text, Ignored, "Screened out as spam: "+strings.TrimSuffix(reason, ".")+".")
}

func queueScreen(ctx context.Context, record *TextMessage) error {
	_, err := queue.Dispatch(ctx, ScreenText{MessageID: record.ID})

	return err
}
