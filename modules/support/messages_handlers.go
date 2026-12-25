package support

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"tradehall/core"
	"tradehall/core/access"
	"tradehall/core/deliveries"
	"tradehall/core/live"
	"tradehall/core/mailers"
	"tradehall/core/models"
)

// messageContact is a contact as the Send a message form offers them: which ways they can be
// reached, and why not when they can't.
type messageContact struct {
	ID       int64               `json:"id"`
	Name     string              `json:"name"`
	Email    string              `json:"email"`
	Phone    string              `json:"phone"`
	CanEmail bool                `json:"can_email"`
	NoEmail  string              `json:"no_email"`
	CanText  bool                `json:"can_text"`
	NoText   string              `json:"no_text"`
	Prefers  models.ReplyChannel `json:"prefers"`
}

// messageThread is one conversation in the Messages list: an email thread (key e12), or every
// text with one contact (key t5).
type messageThread struct {
	Key         string              `json:"key"`
	Kind        models.ReplyChannel `json:"kind"`
	ID          int64               `json:"id"`
	Title       string              `json:"title"`
	ContactID   *int64              `json:"contact_id"`
	ContactName string              `json:"contact_name"`
	LastAt      time.Time           `json:"last_at"`
	Last        string              `json:"last"`
	LastFromUs  bool                `json:"last_from_us"`
	Unread      int                 `json:"unread"`
	TicketID    *int64              `json:"ticket_id"`
}

// listedEmail is an email in an open conversation, with who wrote it and what became of it.
type listedEmail struct {
	EmailMessage
	Author string                 `json:"author"`
	Emails []mailers.TrackedEmail `json:"emails"`
}

// clientThreads lists a client's conversations, latest first: email threads, and the texts with
// each contact.
func clientThreads(ctx context.Context, clientID int64) ([]messageThread, error) {
	threads, err := model.Query[EmailThread]().With("contact").WhereEq("client_id", clientID).OrderByDesc("last_message_at").Get(ctx)
	if err != nil {
		return nil, err
	}
	list := make([]messageThread, 0, len(threads))
	for _, t := range threads {
		last, err := model.Query[EmailMessage]().WhereEq("email_thread_id", t.ID).OrderByDesc("id").First(ctx)
		if err != nil && !db.IsNotFound(err) {
			return nil, err
		}
		unread, err := model.Query[EmailMessage]().WhereEq("email_thread_id", t.ID).WhereEq("direction", Incoming).WhereNull("read_at").Count(ctx)
		if err != nil {
			return nil, err
		}
		item := messageThread{
			Key: fmt.Sprintf("e%d", t.ID), Kind: models.ReplyByEmail, ID: t.ID, Title: t.Subject, ContactID: t.ContactID,
			LastAt: t.LastMessageAt, Last: truncate(last.Body, 120), LastFromUs: last.Direction == Outgoing,
			Unread: int(unread), TicketID: t.TicketID,
		}
		if t.Contact != nil {
			item.ContactName = t.Contact.Name
		}
		list = append(list, item)
	}

	contacts, err := model.Query[models.ClientContact]().WhereEq("client_id", clientID).OrderBy("name").Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range contacts {
		last, err := model.Query[TextMessage]().WhereEq("contact_id", c.ID).OrderByDesc("id").First(ctx)
		if db.IsNotFound(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		unread, err := model.Query[TextMessage]().WhereEq("contact_id", c.ID).WhereEq("outcome", Conversed).WhereNull("resolved_at").Count(ctx)
		if err != nil {
			return nil, err
		}
		body := last.Body
		if body == "" {
			body = "(photo)"
		}
		list = append(list, messageThread{
			Key: fmt.Sprintf("t%d", c.ID), Kind: models.ReplyByText, ID: c.ID, Title: "Texts with " + c.Name,
			ContactID: &c.ID, ContactName: c.Name, LastAt: last.CreatedAt, Last: truncate(body, 120),
			LastFromUs: last.Direction == Outgoing, Unread: int(unread),
		})
	}
	slices.SortStableFunc(list, func(a, b messageThread) int { return b.LastAt.Compare(a.LastAt) })

	return list, nil
}

// threadEmails is an email conversation's messages, oldest first, with their delivery.
func threadEmails(ctx context.Context, threadID int64) ([]listedEmail, error) {
	messages, err := model.Query[EmailMessage]().With("user", "contact").WhereEq("email_thread_id", threadID).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(messages))
	for i, m := range messages {
		ids[i] = m.ID
	}
	tracked, err := mailers.EmailsFor(ctx, TrackedMessage, ids...)
	if err != nil {
		return nil, err
	}
	listed := make([]listedEmail, len(messages))
	for i, m := range messages {
		emails := tracked[m.ID]
		if emails == nil {
			emails = []mailers.TrackedEmail{}
		}
		listed[i] = listedEmail{EmailMessage: m, Author: messageAuthor(m), Emails: emails}
	}

	return listed, nil
}

// messageContacts are a client's contacts with how each can be reached.
func messageContacts(ctx context.Context, clientID int64) ([]messageContact, error) {
	contacts, err := model.Query[models.ClientContact]().WhereEq("client_id", clientID).OrderByDesc("is_primary").OrderBy("name").Get(ctx)
	if err != nil {
		return nil, err
	}
	canText, err := servicesOf(ctx).CanText(ctx)
	if err != nil {
		return nil, err
	}
	list := make([]messageContact, 0, len(contacts))
	for _, c := range contacts {
		item := messageContact{ID: c.ID, Name: c.Name, Prefers: c.ReplyChannel}
		if item.Prefers == "" {
			item.Prefers = models.ReplyByEmail
		}
		if item.Email, err = contactAddress(ctx, c); err != nil {
			return nil, err
		}
		switch item.Email {
		case "":
			item.NoEmail = "No email address"
		default:
			standing, err := deliveries.For(ctx, deliveries.Email, item.Email)
			if err != nil {
				return nil, err
			}
			if status, known := standing[deliveries.Normalize(deliveries.Email, item.Email)]; known && !status.Subscribed {
				item.NoEmail = "Email can't be delivered"
				if status.Reason != nil {
					item.NoEmail = "Email " + *status.Reason
				}
			} else {
				item.CanEmail = true
			}
		}
		phone, mobile := c.Mobile()
		switch {
		case !mobile:
			item.NoText = "No mobile number"
		case !canText:
			item.Phone = models.FormatPhone(phone)
			item.NoText = "Texting is off"
		default:
			item.Phone = models.FormatPhone(phone)
			out, err := optedOut(ctx, phone)
			if err != nil {
				return nil, err
			}
			if out {
				item.NoText = "Replied STOP"
			} else {
				item.CanText = true
			}
		}
		list = append(list, item)
	}

	return list, nil
}

type MessagesQuery struct {
	Thread string `query:"thread"`
}

func clientMessagesIndex(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, manageTickets); err != nil {
		return web.Fail(err)
	}
	client, err := model.FromRoute[models.Client](r, "client")
	if err != nil {
		return web.Fail(err)
	}
	query, err := r.Query[MessagesQuery]()
	if err != nil {
		return web.Fail(err)
	}
	threads, err := clientThreads(r, client.ID)
	if err != nil {
		return web.Fail(err)
	}
	contacts, err := messageContacts(r, client.ID)
	if err != nil {
		return web.Fail(err)
	}

	open := query.Thread
	if open == "" && len(threads) > 0 {
		open = threads[0].Key
	}
	var thread any
	if open != "" {
		if thread, err = loadConversation(r, client.ID, open); err != nil {
			return web.Fail(err)
		}
		if thread == nil {
			open = ""
		}
	}
	// Opening a conversation reads it, so the list's unread marks catch up.
	for i := range threads {
		if threads[i].Key == open {
			threads[i].Unread = 0
		}
	}

	ready, err := servicesOf(r).CanText(r)
	if err != nil {
		return web.Fail(err)
	}
	calls, err := CurrentCallSettings(r)
	if err != nil {
		return web.Fail(err)
	}
	tracking, err := mailers.CurrentTracking(r)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Support/ClientMessages", inertia.Props{
		"client":         client,
		"threads":        live.Prop(threads, textsChannel, TextsChanged{}, MessagesChanged{}),
		"open":           open,
		"thread":         live.Prop(thread, textsChannel, TextsChanged{}, MessagesChanged{}),
		"contacts":       live.Prop(contacts, textsChannel, TextsChanged{}),
		"can_text":       ready,
		"replies_back":   servicesOf(r).inbound.enabled(),
		"can_call":       calls.ForwardTo != "",
		"email_tracking": tracking,
	})
}

// loadConversation loads the conversation a key names, marking it read. It's nil when the key names
// nothing at the client.
func loadConversation(ctx context.Context, clientID int64, key string) (any, error) {
	if len(key) < 2 {
		return nil, nil
	}
	id, err := strconv.ParseInt(key[1:], 10, 64)
	if err != nil {
		return nil, nil
	}

	switch key[0] {
	case 'e':
		thread, err := model.Query[EmailThread]().With("contact").WhereEq("id", id).WhereEq("client_id", clientID).First(ctx)
		if db.IsNotFound(err) {
			return nil, nil
		} else if err != nil {
			return nil, err
		}
		if err := markThreadRead(ctx, thread.ID); err != nil {
			return nil, err
		}
		emails, err := threadEmails(ctx, thread.ID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"kind": models.ReplyByEmail, "key": key, "email_thread": thread, "emails": emails}, nil
	case 't':
		contact, err := model.Query[models.ClientContact]().WhereEq("id", id).WhereEq("client_id", clientID).First(ctx)
		if db.IsNotFound(err) {
			return nil, nil
		} else if err != nil {
			return nil, err
		}
		if err := markConversationRead(ctx, []int64{contact.ID}); err != nil {
			return nil, err
		}
		texts, err := model.Query[TextMessage]().With("contact", "user").WhereEq("contact_id", contact.ID).OrderByDesc("id").Limit(200).Get(ctx)
		if err != nil {
			return nil, err
		}
		slices.Reverse(texts)
		return map[string]any{"kind": models.ReplyByText, "key": key, "contact": contact, "texts": withFormattedPhones(texts)}, nil
	}

	return nil, nil
}

type MessageForm struct {
	ContactID int64               `json:"contact_id"`
	Channel   models.ReplyChannel `json:"channel"`
	Subject   string              `json:"subject"`
	Body      string              `json:"body"`
}

func (f *MessageForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ContactID, rule.Required, model.Exists[models.ClientContact]()),
		rule.Field(&f.Channel, rule.Required, rule.In(models.ReplyByEmail, models.ReplyByText)),
		rule.Field(&f.Subject, rule.When(f.Channel == models.ReplyByEmail, rule.Required), rule.Max(255)),
		rule.Field(&f.Body, rule.Required, rule.Max(20000)),
	)
}

// SendMessage starts a conversation with a contact by email, or texts them. Their answer comes
// back to the client's Messages tab. It returns the key of the conversation it went to.
func SendMessage(ctx context.Context, contact models.ClientContact, channel models.ReplyChannel, subject, body string, by *models.User) (string, error) {
	if channel == models.ReplyByText {
		if len([]rune(strings.TrimSpace(body))) > textLimit {
			return "", &ErrCantEmailContact{"A text can be up to 1,400 characters. Send a longer message by email."}
		}
		if _, err := SendClientText(ctx, contact, body, by); err != nil {
			var cant *ErrCantTextContact
			if errors.As(err, &cant) {
				return "", &ErrCantEmailContact{cant.Reason}
			}
			return "", err
		}
		return fmt.Sprintf("t%d", contact.ID), nil
	}
	thread, _, err := StartEmailThread(ctx, contact, subject, body, by)
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("e%d", thread.ID), nil
}

func messagesPath(clientID int64, key string) string {
	path := fmt.Sprintf("/clients/%d/messages", clientID)
	if key != "" {
		path += "?thread=" + key
	}

	return path
}

func storeClientMessage(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, manageTickets); err != nil {
		return web.Fail(err)
	}
	client, err := model.FromRoute[models.Client](r, "client")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[MessageForm]()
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
	key, err := SendMessage(r, contact, form.Channel, form.Subject, form.Body, user)
	if err != nil {
		var cant *ErrCantEmailContact
		if errors.As(err, &cant) {
			return web.Back().WithError("body", cant.Reason)
		}
		return web.Fail(err)
	}

	return web.Redirect(messagesPath(client.ID, key))
}

type ThreadReplyForm struct {
	Body string `json:"body"`
}

func (f *ThreadReplyForm) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Body, rule.Required, rule.Max(20000)))
}

// clientThread finds the email conversation in the route at the client in the route.
func clientThread(r *web.Request) (models.Client, EmailThread, *web.Response) {
	if err := access.Authorize(r, models.CurrentUser(r), manageTickets); err != nil {
		return models.Client{}, EmailThread{}, web.Fail(err)
	}
	client, err := model.FromRoute[models.Client](r, "client")
	if err != nil {
		return client, EmailThread{}, web.Fail(err)
	}
	thread, err := model.FromRoute[EmailThread](r, "thread")
	if err != nil {
		return client, thread, web.Fail(err)
	}
	if thread.ClientID != client.ID {
		return client, thread, web.Abort(http.StatusNotFound)
	}

	return client, thread, nil
}

func storeThreadReply(r *web.Request) *web.Response {
	client, thread, fail := clientThread(r)
	if fail != nil {
		return fail
	}
	form, err := r.Validate[ThreadReplyForm]()
	if err != nil {
		return web.Fail(err)
	}
	if _, err := ReplyInThread(r, &thread, form.Body, models.CurrentUser(r)); err != nil {
		var cant *ErrCantEmailContact
		if errors.As(err, &cant) {
			return web.Back().WithError("body", cant.Reason)
		}
		return web.Fail(err)
	}

	return web.Redirect(messagesPath(client.ID, fmt.Sprintf("e%d", thread.ID)))
}

func storeTicketFromThread(r *web.Request) *web.Response {
	_, thread, fail := clientThread(r)
	if fail != nil {
		return fail
	}
	ticket, err := TicketFromThread(r, &thread, models.CurrentUser(r))
	if err != nil {
		var cant *ErrCantEmailContact
		if errors.As(err, &cant) {
			return web.Back().WithError("ticket", cant.Reason)
		}
		return web.Fail(err)
	}

	return web.Redirect(fmt.Sprintf("/tickets/%d", ticket.ID))
}

// The Texts tab became Messages; old links still land there.
func clientTextsRedirect(r *web.Request) *web.Response {
	client, err := model.FromRoute[models.Client](r, "client")
	if err != nil {
		return web.Fail(err)
	}

	return web.Redirect(messagesPath(client.ID, ""))
}

// messagesSummary counts a client's conversations and the answers nobody has read yet.
func messagesSummary(ctx context.Context, _ *models.User, clientID int64) (core.TabSummary, error) {
	threads, err := model.Query[EmailThread]().WhereEq("client_id", clientID).Count(ctx)
	if err != nil {
		return core.TabSummary{}, err
	}
	unreadEmails, err := model.Query[EmailMessage]().
		WhereRaw("email_thread_id in (select id from email_threads where client_id = ?)", clientID).
		WhereEq("direction", Incoming).WhereNull("read_at").Count(ctx)
	if err != nil {
		return core.TabSummary{}, err
	}
	contacts := "select id from client_contacts where client_id = ?"
	texted, err := db.Table("text_messages").WhereRaw("contact_id in ("+contacts+")", clientID).Distinct().Pluck[int64](ctx, "contact_id")
	if err != nil {
		return core.TabSummary{}, err
	}
	unreadTexts, err := model.Query[TextMessage]().WhereRaw("contact_id in ("+contacts+")", clientID).
		WhereEq("outcome", Conversed).WhereNull("resolved_at").Count(ctx)
	if err != nil {
		return core.TabSummary{}, err
	}

	total := int(threads) + len(texted)
	unread := int(unreadEmails + unreadTexts)
	summary := core.TabSummary{Count: total, Badge: unread, Attention: unread > 0, Detail: "No conversations yet"}
	switch {
	case unread == 1:
		summary.Detail = "1 unread answer"
	case unread > 1:
		summary.Detail = fmt.Sprintf("%d unread answers", unread)
	case total == 1:
		summary.Detail = "1 conversation"
	case total > 1:
		summary.Detail = fmt.Sprintf("%d conversations", total)
	}

	return summary, nil
}
