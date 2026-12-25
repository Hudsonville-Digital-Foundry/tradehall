package support

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/broadcast"
	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/mail"
	"go.laravel.com/model"
	"go.laravel.com/schema"
	"go.laravel.com/urls"

	"tradehall/core/branding"
	"tradehall/core/deliveries"
	"tradehall/core/mailers"
	"tradehall/core/markdown"
	"tradehall/core/models"
	"tradehall/core/notify"
)

// TrackedMessage is what emails staff send from a client's Messages tab are filed under, for
// delivery, open and click tracking.
const TrackedMessage = "client_message"

// messageReplyKind is the notification staff get when a client answers an email conversation.
const messageReplyKind = "support.message_reply"

// EmailThread is an email conversation staff start with one of a client's contacts outside any
// ticket. Replies to it come back to the client's Messages tab. Once it becomes a ticket, later
// replies go on the ticket.
type EmailThread struct {
	ID            int64     `json:"id"`
	ClientID      int64     `json:"client_id"`
	ContactID     *int64    `json:"contact_id"`
	Subject       string    `json:"subject"`
	TicketID      *int64    `json:"ticket_id"`
	LastMessageAt time.Time `json:"last_message_at"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`

	Contact *models.ClientContact `json:"contact,omitzero" model:"belongs_to"`
}

// EmailMessage is one email in a conversation. Address is who it went to, or who sent it. An
// incoming email stays unread, with no read_at, until someone opens the conversation.
type EmailMessage struct {
	ID            int64      `json:"id"`
	EmailThreadID int64      `json:"email_thread_id"`
	Direction     Direction  `json:"direction"`
	ContactID     *int64     `json:"contact_id"`
	UserID        *int64     `json:"user_id"`
	Address       string     `json:"address"`
	Body          string     `json:"body"`
	ReadAt        *time.Time `json:"read_at"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`

	Contact *models.ClientContact `json:"contact,omitzero" model:"belongs_to"`
	User    *models.User          `json:"user,omitzero" model:"belongs_to"`
}

func createEmailThreadTables(ctx context.Context) error {
	err := schema.Create(ctx, "email_threads", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("client_id").Constrained().CascadeOnDelete()
		table.ForeignID("contact_id").Nullable().References("client_contacts").NullOnDelete()
		table.String("subject")
		table.ForeignID("ticket_id").Nullable().Constrained().NullOnDelete()
		table.Timestamp("last_message_at")
		table.Timestamps()

		table.Index("client_id", "last_message_at")
	})
	if err != nil {
		return err
	}
	err = schema.Create(ctx, "email_messages", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("email_thread_id").Constrained().CascadeOnDelete()
		table.String("direction")
		table.ForeignID("contact_id").Nullable().References("client_contacts").NullOnDelete()
		table.ForeignID("user_id").Nullable().Constrained().NullOnDelete()
		table.String("address")
		table.Text("body")
		table.Timestamp("read_at").Nullable()
		table.Timestamps()

		table.Index("email_thread_id", "id")
		table.Index("direction", "read_at")
	})
	if err != nil {
		return err
	}

	return schema.Alter(ctx, "inbound_emails", func(table *schema.Blueprint) {
		table.ForeignID("email_thread_id").Nullable().Constrained().NullOnDelete()
	})
}

// MessagesChanged is broadcast when an email conversation gains a message or is read, so a
// client's Messages tab reloads.
type MessagesChanged struct{}

func (MessagesChanged) BroadcastOn() []broadcast.Channel { return []broadcast.Channel{textsChannel} }

func (MessagesChanged) BroadcastNow() bool { return true }

// ErrCantEmailContact is why an email to a contact wasn't sent.
type ErrCantEmailContact struct{ Reason string }

func (e *ErrCantEmailContact) Error() string { return e.Reason }

// contactAddress is where email to a contact goes: their own address, else their login's.
func contactAddress(ctx context.Context, contact models.ClientContact) (string, error) {
	if contact.Email != nil && strings.TrimSpace(*contact.Email) != "" {
		return strings.TrimSpace(*contact.Email), nil
	}
	if contact.UserID == nil {
		return "", nil
	}
	user, err := model.Find[models.User](ctx, *contact.UserID)
	if db.IsNotFound(err) || (err == nil && strings.HasSuffix(user.Email, ".invalid")) {
		return "", nil
	}

	return user.Email, err
}

// StartEmailThread emails a contact outside any ticket, starting a conversation that their
// replies come back to.
func StartEmailThread(ctx context.Context, contact models.ClientContact, subject, body string, by *models.User) (EmailThread, EmailMessage, error) {
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return EmailThread{}, EmailMessage{}, &ErrCantEmailContact{"Give the email a subject."}
	}
	thread := EmailThread{ClientID: contact.ClientID, ContactID: &contact.ID, Subject: truncate(subject, 255)}
	var message EmailMessage
	err := db.Transaction(ctx, func(ctx context.Context) error {
		thread.LastMessageAt = date.Now(ctx)
		if err := model.Create(ctx, &thread); err != nil {
			return err
		}
		var err error
		message, err = emailContact(ctx, &thread, contact, body, by)
		return err
	})

	return thread, message, err
}

// ReplyInThread emails the thread's contact again. A thread that became a ticket takes replies on
// the ticket instead.
func ReplyInThread(ctx context.Context, thread *EmailThread, body string, by *models.User) (EmailMessage, error) {
	if thread.TicketID != nil {
		return EmailMessage{}, &ErrCantEmailContact{fmt.Sprintf("This conversation is ticket #%d now. Reply there.", *thread.TicketID)}
	}
	if thread.ContactID == nil {
		return EmailMessage{}, &ErrCantEmailContact{"The contact this conversation was with was removed."}
	}
	contact, err := model.Find[models.ClientContact](ctx, *thread.ContactID)
	if err != nil {
		return EmailMessage{}, err
	}

	var message EmailMessage
	err = db.Transaction(ctx, func(ctx context.Context) error {
		message, err = emailContact(ctx, thread, contact, body, by)
		return err
	})

	return message, err
}

func emailContact(ctx context.Context, thread *EmailThread, contact models.ClientContact, body string, by *models.User) (EmailMessage, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return EmailMessage{}, &ErrCantEmailContact{"Write a message."}
	}
	address, err := contactAddress(ctx, contact)
	if err != nil {
		return EmailMessage{}, err
	}
	if address == "" {
		return EmailMessage{}, &ErrCantEmailContact{contact.Name + " has no email address."}
	}
	standing, err := deliveries.For(ctx, deliveries.Email, address)
	if err != nil {
		return EmailMessage{}, err
	}
	if status, known := standing[deliveries.Normalize(deliveries.Email, address)]; known && !status.Subscribed {
		reason := "can't take email"
		if status.Reason != nil {
			reason = *status.Reason
		}
		return EmailMessage{}, &ErrCantEmailContact{fmt.Sprintf("%s %s.", address, reason)}
	}

	earlier, err := model.Query[EmailMessage]().WhereEq("email_thread_id", thread.ID).Exists(ctx)
	if err != nil {
		return EmailMessage{}, err
	}
	message := EmailMessage{EmailThreadID: thread.ID, Direction: Outgoing, ContactID: &contact.ID, UserID: &by.ID, Address: address, Body: body}
	if err := model.Create(ctx, &message); err != nil {
		return message, err
	}
	if err := model.Update(ctx, thread, db.Values{"last_message_at": date.Now(ctx)}); err != nil {
		return message, err
	}

	brand, err := branding.Current(ctx)
	if err != nil {
		return message, err
	}
	subject := thread.Subject
	if earlier {
		subject = "Re: " + subject
	}
	m := ClientMessageMail{
		MessageID: message.ID,
		ThreadID:  thread.ID,
		Subject:   subject,
		Author:    by.Name,
		Business:  brand.Name,
		Body:      body,
	}
	if config := servicesOf(ctx).inbound; config.enabled() {
		if m.ReplyTo, err = threadReplyAddress(ctx, config.Address, thread.ID, contactParty, contact.ID); err != nil {
			return message, err
		}
	}
	if err := mail.To(mail.Address{Name: contact.Name, Email: address}).Queue(ctx, m); err != nil {
		return message, err
	}

	return message, event.Dispatch(ctx, MessagesChanged{})
}

// ClientMessageMail is a message staff wrote to a contact. It reads as a plain note from them,
// and answering it threads back onto the conversation.
type ClientMessageMail struct {
	MessageID int64
	ThreadID  int64
	Subject   string
	Author    string
	Business  string
	Body      string
	ReplyTo   string
}

// BodyHTML is the message rendered from Markdown for the email.
func (m ClientMessageMail) BodyHTML() template.HTML {
	return markdown.Note(m.Body)
}

// ReplyAbove prints the marker that tells a reply's new text from the quoted email.
func (m ClientMessageMail) ReplyAbove() bool {
	return m.ReplyTo != ""
}

func (m ClientMessageMail) Build() mail.Message {
	message := mail.Message{
		Subject: m.Subject,
		View:    "support::mail.client-message",
		Data:    m,
		// Mail apps that thread by reference keep every message of the conversation together.
		Headers: map[string]string{"References": fmt.Sprintf("<thread-%d@tradehall>", m.ThreadID)},
	}
	if m.ReplyTo != "" {
		message.ReplyTo = []mail.Address{{Name: m.Business, Email: m.ReplyTo}}
	}

	return mailers.Track(message, TrackedMessage, m.MessageID)
}

// A thread's reply address names who it was for: a contact (c) or a staff member (s), as in
// support+m12-c5-0f1e2d3c4b5a6978@example.com.
const (
	contactParty = 'c'
	staffParty   = 's'
)

var threadTokenPattern = regexp.MustCompile(`^m(\d+)-([cs])(\d+)-([0-9a-f]{16})$`)

func threadSignature(ctx context.Context, threadID int64, party byte, id int64) (string, error) {
	encrypter, err := crypt.From(ctx)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, encrypter.Keys()[0])
	fmt.Fprintf(mac, "support.message:%d:%c:%d", threadID, party, id)

	return hex.EncodeToString(mac.Sum(nil))[:16], nil
}

// threadReplyAddress is the address an email about a conversation is answered at.
func threadReplyAddress(ctx context.Context, inbound string, threadID int64, party byte, id int64) (string, error) {
	local, domain, ok := strings.Cut(inbound, "@")
	if !ok {
		return "", fmt.Errorf("support: SUPPORT_INBOUND_ADDRESS %q isn't an email address", inbound)
	}
	signature, err := threadSignature(ctx, threadID, party, id)
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("%s+m%d-%c%d-%s@%s", local, threadID, party, id, signature, domain), nil
}

// ThreadReplyAddress is the address a contact answers a conversation's emails at.
func ThreadReplyAddress(ctx context.Context, inbound string, threadID, contactID int64) (string, error) {
	return threadReplyAddress(ctx, inbound, threadID, contactParty, contactID)
}

// threadTokenIn finds a valid conversation reply address among the recipients.
func threadTokenIn(ctx context.Context, inbound string, recipients []string) (threadID int64, party byte, id int64, found bool, err error) {
	local, domain, _ := strings.Cut(strings.ToLower(inbound), "@")
	for _, recipient := range recipients {
		rLocal, rDomain, ok := strings.Cut(strings.ToLower(strings.TrimSpace(recipient)), "@")
		if !ok || rDomain != domain {
			continue
		}
		tag, ok := strings.CutPrefix(rLocal, local+"+")
		if !ok {
			continue
		}
		parts := threadTokenPattern.FindStringSubmatch(tag)
		if parts == nil {
			continue
		}
		thread, _ := strconv.ParseInt(parts[1], 10, 64)
		who, _ := strconv.ParseInt(parts[3], 10, 64)
		want, err := threadSignature(ctx, thread, parts[2][0], who)
		if err != nil {
			return 0, 0, 0, false, err
		}
		if hmac.Equal([]byte(want), []byte(parts[4])) {
			return thread, parts[2][0], who, true, nil
		}
	}

	return 0, 0, 0, false, nil
}

// replyToThread files an answer to a conversation email. A contact's answer, or a colleague's at
// the same client, joins the conversation, or its ticket once it has one. A staff member's answer
// is emailed on to the contact, as if written on the Messages tab.
func replyToThread(ctx context.Context, email Email, body string, skipped []string, threadID int64, party byte, id int64, record *InboundEmail) (Outcome, string, error) {
	thread, err := model.Find[EmailThread](ctx, threadID)
	if db.IsNotFound(err) {
		return Rejected, "The conversation this replies to was deleted.", nil
	}
	if err != nil {
		return "", "", err
	}
	record.EmailThreadID = &thread.ID

	if party == staffParty {
		staff, err := model.Find[models.User](ctx, id)
		if db.IsNotFound(err) || (err == nil && (!staff.IsStaff() || !staff.IsActive())) {
			return Rejected, "The staff member this reply address was for can't send messages now.", nil
		}
		if err != nil {
			return "", "", err
		}
		if !strings.EqualFold(staff.Email, email.From.Address) {
			return Rejected, "The reply came from a different address than the email was sent to.", nil
		}
		record.UserID = &staff.ID
		if thread.TicketID != nil {
			ticket, err := model.Find[Ticket](ctx, *thread.TicketID)
			if err != nil {
				return "", "", err
			}
			record.TicketID = &ticket.ID
			_, err = Reply(ctx, &ticket, &staff, body, false)
			return Replied, "", err
		}
		if len(skipped) > 0 {
			body = strings.TrimSpace(body + "\n\n[Attachments weren't sent on: " + strings.Join(skipped, ", ") + "]")
		}
		if _, err := ReplyInThread(ctx, &thread, body, &staff); err != nil {
			var cant *ErrCantEmailContact
			if errors.As(err, &cant) {
				return Rejected, cant.Reason, nil
			}
			return "", "", err
		}
		return Replied, "Sent on to the client.", nil
	}

	sender, err := threadSender(ctx, thread, id, email.From.Address)
	if err != nil {
		return "", "", err
	}
	if sender == nil {
		return Rejected, "The reply came from a different address than the email was sent to.", nil
	}
	if len(skipped) > 0 {
		body = strings.TrimSpace(body + "\n\n[Attachments weren't kept: " + strings.Join(skipped, ", ") + ". Make a ticket from the conversation and ask them to send them there.]")
	}

	if thread.TicketID != nil {
		ticket, err := model.Find[Ticket](ctx, *thread.TicketID)
		if err != nil {
			return "", "", err
		}
		author, err := authorFor(ctx, sender)
		if err != nil {
			return "", "", err
		}
		record.TicketID, record.UserID = &ticket.ID, &author.ID
		_, err = Reply(ctx, &ticket, author, body, false)
		return Replied, "", err
	}

	message := EmailMessage{EmailThreadID: thread.ID, Direction: Incoming, ContactID: &sender.ID, Address: email.From.Address, Body: body}
	if err := model.Create(ctx, &message); err != nil {
		return "", "", err
	}
	if err := model.Update(ctx, &thread, db.Values{"last_message_at": date.Now(ctx)}); err != nil {
		return "", "", err
	}
	if sender.UserID != nil {
		record.UserID = sender.UserID
	}
	if err := tellStaffOfAnswer(ctx, thread, *sender, body); err != nil {
		return "", "", err
	}

	return Replied, fmt.Sprintf("Added to the conversation %q.", thread.Subject), event.Dispatch(ctx, MessagesChanged{})
}

// threadSender is the contact who answered: the one the email went to, or a colleague at the same
// client answering a forwarded copy, found by address.
func threadSender(ctx context.Context, thread EmailThread, contactID int64, from string) (*models.ClientContact, error) {
	contacts, err := model.Query[models.ClientContact]().With("user").WhereEq("client_id", thread.ClientID).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	var colleague *models.ClientContact
	for i, c := range contacts {
		matches := c.Email != nil && strings.EqualFold(strings.TrimSpace(*c.Email), from)
		matches = matches || (c.User != nil && strings.EqualFold(c.User.Email, from))
		if !matches {
			continue
		}
		if c.ID == contactID {
			return &contacts[i], nil
		}
		if colleague == nil {
			colleague = &contacts[i]
		}
	}

	return colleague, nil
}

// tellStaffOfAnswer emails the staff member who last wrote in the conversation, with an address
// that answers the client, and notifies their phone.
func tellStaffOfAnswer(ctx context.Context, thread EmailThread, contact models.ClientContact, body string) error {
	last, err := model.Query[EmailMessage]().With("user").WhereEq("email_thread_id", thread.ID).
		WhereEq("direction", Outgoing).WhereNotNull("user_id").OrderByDesc("id").First(ctx)
	if err != nil && !db.IsNotFound(err) {
		return err
	}
	client, err := model.Find[models.Client](ctx, thread.ClientID)
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/clients/%d/messages?thread=e%d", thread.ClientID, thread.ID)

	var staff *models.User
	if err == nil && last.User != nil && last.User.IsStaff() && last.User.IsActive() && !last.User.IsServiceAccount() {
		staff = last.User
	}
	note := notify.Note{
		Kind:     messageReplyKind,
		Title:    contact.Name + " answered your email",
		Body:     truncate(thread.Subject+": "+body, 180),
		Path:     path,
		ClientID: &thread.ClientID,
	}
	if staff != nil {
		note.UserIDs = []int64{staff.ID}
	}
	if err := notify.Send(ctx, note); err != nil {
		return err
	}

	m := StaffMessageMail{
		ThreadID: thread.ID,
		Subject:  thread.Subject,
		Client:   client.Name,
		Author:   contact.Name,
		Body:     body,
		URL:      urls.To(ctx, path),
	}
	if staff == nil {
		address := servicesOf(ctx).notifyAddress
		if address == "" {
			return nil
		}
		return mail.To(mail.Addr(address)).Queue(ctx, m)
	}
	if config := servicesOf(ctx).inbound; config.enabled() {
		if m.ReplyTo, err = threadReplyAddress(ctx, config.Address, thread.ID, staffParty, staff.ID); err != nil {
			return err
		}
	}

	return mail.To(staff.MailAddress()).Queue(ctx, m)
}

// StaffMessageMail tells staff a client answered an email conversation. Answering it emails the
// client back.
type StaffMessageMail struct {
	ThreadID int64
	Subject  string
	Client   string
	Author   string
	Body     string
	URL      string
	ReplyTo  string
}

func (m StaffMessageMail) BodyHTML() template.HTML {
	return markdown.Note(m.Body)
}

func (m StaffMessageMail) ReplyAbove() bool {
	return m.ReplyTo != ""
}

func (m StaffMessageMail) Build() mail.Message {
	message := mail.Message{
		Subject: fmt.Sprintf("Re: %s (%s)", m.Subject, m.Client),
		View:    "support::mail.staff-message",
		Data:    m,
		Headers: map[string]string{"Auto-Submitted": "auto-generated"},
	}
	if m.ReplyTo != "" {
		message.ReplyTo = []mail.Address{{Email: m.ReplyTo}}
	}

	return message
}

// TicketFromThread turns a conversation into a ticket. The client's last answer opens it, the
// conversation so far goes on as an internal note, and later replies to the emails land on the
// ticket.
func TicketFromThread(ctx context.Context, thread *EmailThread, by *models.User) (Ticket, error) {
	if thread.TicketID != nil {
		return Ticket{}, &ErrCantEmailContact{fmt.Sprintf("This conversation is already ticket #%d.", *thread.TicketID)}
	}
	if thread.ContactID == nil {
		return Ticket{}, &ErrCantEmailContact{"The contact this conversation was with was removed."}
	}
	contact, err := model.Find[models.ClientContact](ctx, *thread.ContactID)
	if err != nil {
		return Ticket{}, err
	}
	messages, err := model.Query[EmailMessage]().With("user", "contact").WhereEq("email_thread_id", thread.ID).OrderBy("id").Get(ctx)
	if err != nil {
		return Ticket{}, err
	}
	var opening *EmailMessage
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Direction == Incoming {
			opening = &messages[i]
			break
		}
	}
	if opening == nil {
		return Ticket{}, &ErrCantEmailContact{"Only a conversation the client has answered can become a ticket."}
	}
	if opening.ContactID != nil && *opening.ContactID != contact.ID {
		if contact, err = model.Find[models.ClientContact](ctx, *opening.ContactID); err != nil {
			return Ticket{}, err
		}
	}

	var ticket Ticket
	err = db.Transaction(ctx, func(ctx context.Context) error {
		author, err := authorFor(ctx, &contact)
		if err != nil {
			return err
		}
		if ticket, err = openTicket(ctx, models.ReplyByEmail, thread.ClientID, author, thread.Subject, opening.Body, Normal); err != nil {
			return err
		}
		if _, err := Reply(ctx, &ticket, by, transcript(messages), true); err != nil {
			return err
		}
		now := date.Now(ctx)
		if _, err := db.Table("email_messages").WhereEq("email_thread_id", thread.ID).WhereNull("read_at").
			Update(ctx, db.Values{"read_at": now, "updated_at": now}); err != nil {
			return err
		}
		if err := model.Update(ctx, thread, db.Values{"ticket_id": ticket.ID}); err != nil {
			return err
		}

		return event.Dispatch(ctx, MessagesChanged{})
	})

	return ticket, err
}

func transcript(messages []EmailMessage) string {
	var b strings.Builder
	b.WriteString("Made from an email conversation on the client's Messages tab:\n")
	for _, m := range messages {
		b.WriteString("\n**" + messageAuthor(m) + ", " + m.CreatedAt.Format("Jan 2, 3:04 PM") + "**\n\n")
		b.WriteString(m.Body + "\n")
	}

	return strings.TrimSpace(b.String())
}

func messageAuthor(m EmailMessage) string {
	switch {
	case m.Direction == Outgoing && m.User != nil:
		return m.User.Name
	case m.Direction == Incoming && m.Contact != nil:
		return m.Contact.Name
	}

	return m.Address
}

// markThreadRead clears a conversation's unread answers.
func markThreadRead(ctx context.Context, threadID int64) error {
	now := date.Now(ctx)
	read, err := db.Table("email_messages").WhereEq("email_thread_id", threadID).WhereEq("direction", Incoming).WhereNull("read_at").
		Update(ctx, db.Values{"read_at": now, "updated_at": now})
	if err != nil || read == 0 {
		return err
	}

	return event.Dispatch(ctx, MessagesChanged{})
}
