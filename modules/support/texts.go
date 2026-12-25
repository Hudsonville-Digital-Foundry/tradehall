package support

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/schema"
	"go.laravel.com/str"

	"tradehall/actions"
	"tradehall/core/branding"
	"tradehall/core/deliveries"
	"tradehall/core/models"
)

// Direction says which way a text went.
type Direction string

const (
	Incoming Direction = "in"
	Outgoing Direction = "out"
)

// TextStatus follows Twilio's message statuses, plus received for incoming texts.
type TextStatus string

const (
	TextReceived    TextStatus = "received"
	TextQueued      TextStatus = "queued"
	TextSent        TextStatus = "sent"
	TextDelivered   TextStatus = "delivered"
	TextFailed      TextStatus = "failed"
	TextUndelivered TextStatus = "undelivered"
)

// Triage is an incoming text from a number no contact has, waiting for staff to say who sent it.
const Triage Outcome = "triage"

// Conversed is a text that answers a text staff sent outside any ticket. It stays unread, with no
// resolved_at, until someone opens the client's Messages tab.
const Conversed Outcome = "conversation"

// textThreadWindow is how long after the last text a new one still adds to the same ticket.
const textThreadWindow = 7 * 24 * time.Hour

// TextMessage is one text to or from a client, through Twilio. Incoming texts keep their media
// links until they're imported, so a text held for triage brings its photos along later.
type TextMessage struct {
	ID         int64      `json:"id"`
	Direction  Direction  `json:"direction"`
	Phone      string     `json:"phone"`
	Body       string     `json:"body"`
	Media      string     `json:"-"`
	MediaCount int        `json:"media_count" db:",default"`
	TwilioSID  *string    `json:"twilio_sid" db:"twilio_sid"`
	Status     TextStatus `json:"status"`
	Outcome    Outcome    `json:"outcome" db:",default"`
	Detail     string     `json:"detail" db:",default"`
	TicketID   *int64     `json:"ticket_id"`
	ContactID  *int64     `json:"contact_id"`
	UserID     *int64     `json:"user_id"`
	ResolvedAt *time.Time `json:"resolved_at"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`

	Contact *models.ClientContact `json:"contact,omitzero" model:"belongs_to"`
	User    *models.User          `json:"user,omitzero" model:"belongs_to"`
}

// TextOptOut is a number that replied STOP. Twilio blocks texts to it too; keeping it here lets
// Tradehall say why a reply wasn't texted instead of failing.
type TextOptOut struct {
	ID        int64     `json:"id"`
	Phone     string    `json:"phone"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func createTextTables(ctx context.Context) error {
	err := schema.Create(ctx, "text_messages", func(table *schema.Blueprint) {
		table.ID()
		table.String("direction")
		table.String("phone")
		table.Text("body")
		table.Text("media").Default("")
		table.Integer("media_count").Default(0)
		table.String("twilio_sid").Nullable().Unique()
		table.String("status")
		table.String("outcome").Default("")
		table.String("detail").Default("")
		table.ForeignID("ticket_id").Nullable().Constrained().NullOnDelete()
		table.ForeignID("contact_id").Nullable().References("client_contacts").NullOnDelete()
		table.ForeignID("user_id").Nullable().Constrained().NullOnDelete()
		table.Timestamp("resolved_at").Nullable()
		table.Timestamps()

		table.Index("phone", "created_at")
		table.Index("outcome", "resolved_at")
		table.Index("ticket_id")
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "text_opt_outs", func(table *schema.Blueprint) {
		table.ID()
		table.String("phone").Unique()
		table.Timestamps()
	})
}

// IncomingText is a text Twilio passed to the webhook.
type IncomingText struct {
	SID   string
	From  string
	Body  string
	Media []string
	// OptOutType is STOP, START, or HELP when Twilio's opt-out handling recognised a keyword.
	OptOutType string
}

var (
	stopWords  = []string{"STOP", "STOPALL", "UNSUBSCRIBE", "CANCEL", "END", "QUIT", "REVOKE", "OPTOUT"}
	startWords = []string{"START", "UNSTOP", "YES", "OPTIN"}
	helpWords  = []string{"HELP", "INFO"}
)

// ReceiveText records an incoming text and turns it into a ticket or a reply, or holds it for
// triage. Twilio retries a webhook it didn't hear back from, so each message SID is handled once.
func ReceiveText(ctx context.Context, in IncomingText) (TextMessage, error) {
	phone, ok := models.PhoneNumber(in.From)
	if !ok {
		phone = in.From
	}

	var record TextMessage
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if in.SID != "" {
			seen, err := model.Query[TextMessage]().WhereEq("twilio_sid", in.SID).First(ctx)
			if err == nil {
				record = seen
				return nil
			}
			if !db.IsNotFound(err) {
				return err
			}
		}

		record = TextMessage{
			Direction:  Incoming,
			Phone:      phone,
			Body:       truncate(strings.TrimSpace(in.Body), 5000),
			Media:      strings.Join(in.Media, "\n"),
			MediaCount: len(in.Media),
			Status:     TextReceived,
		}
		if in.SID != "" {
			record.TwilioSID = &in.SID
		}

		keyword := strings.ToUpper(in.OptOutType)
		if keyword == "" {
			keyword = strings.ToUpper(strings.Trim(record.Body, " .!"))
		}
		switch {
		case slices.Contains(stopWords, keyword):
			record.Outcome, record.Detail = Ignored, "Opted out of texts. Replies won't be texted until they send START."
			if err := optOut(ctx, phone); err != nil {
				return err
			}
			return model.Create(ctx, &record)
		// A bare "yes" is usually an answer, so it only opts back in when Twilio says it did.
		case keyword == "START" || keyword == "UNSTOP" || (in.OptOutType != "" && slices.Contains(startWords, keyword)):
			record.Outcome, record.Detail = Ignored, "Opted back in to texts."
			if _, err := model.Query[TextOptOut]().WhereEq("phone", phone).Delete(ctx); err != nil {
				return err
			}
			if err := deliveries.Resubscribe(ctx, deliveries.Text, phone); err != nil {
				return err
			}
			return model.Create(ctx, &record)
		case slices.Contains(helpWords, keyword):
			record.Outcome, record.Detail = Ignored, "Asked for help. Twilio answers HELP with the campaign's help message."
			return model.Create(ctx, &record)
		}

		if err := model.Create(ctx, &record); err != nil {
			return err
		}
		if blocked, err := IsBlocked(ctx, phone); err != nil {
			return err
		} else if blocked {
			return settle(ctx, &record, Ignored, "The number is blocked.")
		}
		if flood, err := textedTooOften(ctx, phone); err != nil {
			return err
		} else if flood {
			return settle(ctx, &record, Ignored, fmt.Sprintf("Sent more than %d texts in %d minutes, so it wasn't answered.", textFloodLimit, int(textFloodWindow.Minutes())))
		}

		return routeText(ctx, &record, nil)
	})

	return record, err
}

// textFloodLimit is how many texts one number may send in textFloodWindow before the rest are
// kept but not answered: no ticket, no reply, no screening. STOP and HELP still work past it.
const (
	textFloodLimit  = 15
	textFloodWindow = 10 * time.Minute
)

func textedTooOften(ctx context.Context, phone string) (bool, error) {
	count, err := model.Query[TextMessage]().WhereEq("phone", phone).WhereEq("direction", Incoming).
		WhereGe("created_at", date.Now(ctx).Add(-textFloodWindow)).Count(ctx)

	return count > textFloodLimit, err
}

func optOut(ctx context.Context, phone string) error {
	if _, _, err := model.FirstOrCreate[TextOptOut](ctx, db.Values{"phone": phone}, db.Values{}); err != nil {
		return err
	}

	return deliveries.Unsubscribe(ctx, deliveries.Text, phone, "replied STOP")
}

func optedOut(ctx context.Context, phone string) (bool, error) {
	return model.Query[TextOptOut]().WhereEq("phone", phone).Exists(ctx)
}

var ticketMention = regexp.MustCompile(`#(\d+)\b`)

// routeText finds who sent a text and puts it on a ticket. contact is the contact staff chose for
// a text from an unknown number; nil matches the number against every contact's phone.
func routeText(ctx context.Context, record *TextMessage, contact *models.ClientContact) error {
	if contact == nil {
		matches, err := contactsWithPhone(ctx, record.Phone)
		if err != nil {
			return err
		}
		switch clients := clientsOf(matches); {
		case len(matches) == 0:
			if err := settle(ctx, record, Triage, "No contact has this number. Choose who sent it."); err != nil {
				return err
			}
			return queueScreen(ctx, record)
		case len(clients) > 1:
			return settle(ctx, record, Triage, fmt.Sprintf("Contacts at %d clients have this number. Choose who sent it.", len(clients)))
		default:
			contact = &matches[0]
		}
	}
	record.ContactID = &contact.ID

	author, err := authorFor(ctx, contact)
	if err != nil {
		return err
	}
	record.UserID = &author.ID

	if !ticketMention.MatchString(record.Body) {
		conversing, err := inConversation(ctx, record)
		if err != nil {
			return err
		}
		if conversing {
			detail := ""
			if record.MediaCount > 0 {
				detail = fmt.Sprintf("Sent %d photos or files, which only tickets keep. Make it a ticket to keep them.", record.MediaCount)
			}
			return settle(ctx, record, Conversed, detail)
		}
	}

	body := record.Body
	attachments, skipped, err := textMedia(ctx, record.Media)
	if err != nil {
		return err
	}
	if len(skipped) > 0 {
		body = strings.TrimSpace(body + fmt.Sprintf("\n\n[%d photos or files couldn't be imported from the text.]", len(skipped)))
	}
	if body == "" {
		body = "(Sent a photo without a message.)"
	}

	ticket, err := textTicket(ctx, record, contact.ClientID)
	if err != nil {
		return err
	}
	if ticket != nil {
		if _, err := Reply(ctx, ticket, author, body, false, attachments...); err != nil {
			return err
		}
		record.TicketID = &ticket.ID

		return settle(ctx, record, Replied, "")
	}

	opened, err := openTicket(ctx, models.ReplyByText, contact.ClientID, author, textSubject(record.Body), body, Normal, attachments...)
	if err != nil {
		return err
	}
	record.TicketID = &opened.ID
	if err := settle(ctx, record, Opened, ""); err != nil {
		return err
	}

	// Asking for email in the very text that opened the ticket moves it before this answer.
	if opened, err = model.Find[Ticket](ctx, opened.ID); err != nil {
		return err
	}
	ack, err := acknowledgement(ctx, record.Phone, contact.Name, opened)
	if err != nil {
		return err
	}
	return queueText(ctx, record.Phone, &opened.ID, nil, ack)
}

// acknowledgement confirms a new ticket by text. Carriers expect the first text a number gets to
// name the business and say how to stop, so that one carries the disclosures.
func acknowledgement(ctx context.Context, phone, name string, ticket Ticket) (string, error) {
	brand, err := branding.Current(ctx)
	if err != nil {
		return "", err
	}
	first, _, _ := strings.Cut(name, " ")
	text := fmt.Sprintf("%s: Thanks %s, we got it. This is ticket #%d, and we'll answer you here.", brand.Name, first, ticket.ID)
	if ticket.Channel == models.ReplyByEmail {
		text = fmt.Sprintf("%s: Thanks %s, we got it. This is ticket #%d, and we'll answer you by email.", brand.Name, first, ticket.ID)
	}

	texted, err := model.Query[TextMessage]().WhereEq("phone", phone).WhereEq("direction", Outgoing).Exists(ctx)
	if err != nil {
		return "", err
	}
	if !texted {
		text += " Msg & data rates may apply. Reply STOP to opt out, HELP for help."
	}

	return text, nil
}

func settle(ctx context.Context, record *TextMessage, outcome Outcome, detail string) error {
	record.Outcome, record.Detail = outcome, detail
	values := db.Values{"outcome": outcome, "detail": detail, "ticket_id": record.TicketID, "contact_id": record.ContactID, "user_id": record.UserID, "updated_at": date.Now(ctx)}
	if outcome != Triage && outcome != Conversed {
		now := date.Now(ctx)
		record.ResolvedAt = &now
		values["resolved_at"] = now
		values["media"] = ""
	}
	_, err := db.Table("text_messages").WhereEq("id", record.ID).Update(ctx, values)

	return err
}

// contactsWithPhone finds the contacts whose phone is this number however it was typed. Phones
// are free text, so they're compared in Go; a business has hundreds of contacts, not millions.
func contactsWithPhone(ctx context.Context, phone string) ([]models.ClientContact, error) {
	all, err := model.Query[models.ClientContact]().WhereNotNull("phone").WhereNe("phone", "").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	var found []models.ClientContact
	for _, contact := range all {
		if number, ok := models.PhoneNumber(*contact.Phone); ok && number == phone {
			found = append(found, contact)
		}
	}

	return found, nil
}

func clientsOf(contacts []models.ClientContact) []int64 {
	var ids []int64
	for _, c := range contacts {
		if !slices.Contains(ids, c.ClientID) {
			ids = append(ids, c.ClientID)
		}
	}

	return ids
}

// authorFor returns the account a contact's texts are written as. A ticket needs an author, and
// most people who text have never been invited to the portal, so they get a login that can't
// sign in. Turning on portal access for the contact later reactivates that same account, and
// their texted tickets come with it.
func authorFor(ctx context.Context, contact *models.ClientContact) (*models.User, error) {
	if contact.UserID != nil {
		user, err := model.Find[models.User](ctx, *contact.UserID)
		if err == nil {
			return &user, nil
		}
		if !db.IsNotFound(err) {
			return nil, err
		}
	}

	email := fmt.Sprintf("contact-%d@texts.invalid", contact.ID)
	if contact.Email != nil {
		taken, err := model.Query[models.User]().WhereEq("email", *contact.Email).Exists(ctx)
		if err != nil {
			return nil, err
		}
		if !taken {
			email = *contact.Email
		}
	}
	password, err := hash.Make(ctx, str.Random(48))
	if err != nil {
		return nil, err
	}
	now := date.Now(ctx)
	user := models.User{Name: contact.Name, Email: email, ClientID: &contact.ClientID, Password: password, DeactivatedAt: &now}
	if err := model.Create(ctx, &user); err != nil {
		return nil, err
	}
	if _, err := db.Table("client_contacts").WhereEq("id", contact.ID).Update(ctx, db.Values{"user_id": user.ID}); err != nil {
		return nil, err
	}
	contact.UserID = &user.ID

	return &user, nil
}

// textTicket picks the ticket a text adds to: one it names as #123, else the open ticket this
// number was last texting about in the past week. Nil means the text opens a new ticket.
func textTicket(ctx context.Context, record *TextMessage, clientID int64) (*Ticket, error) {
	if match := ticketMention.FindStringSubmatch(record.Body); match != nil {
		id, _ := strconv.ParseInt(match[1], 10, 64)
		ticket, err := model.Find[Ticket](ctx, id)
		if err == nil && ticket.ClientID == clientID {
			return &ticket, nil
		}
		if err != nil && !db.IsNotFound(err) {
			return nil, err
		}
	}

	recent, err := model.Query[TextMessage]().
		WhereEq("phone", record.Phone).
		WhereNotNull("ticket_id").
		WhereNe("id", record.ID).
		WhereGe("created_at", date.Now(ctx).Add(-textThreadWindow)).
		OrderByDesc("id").
		First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ticket, err := model.Find[Ticket](ctx, *recent.TicketID)
	if db.IsNotFound(err) || (err == nil && (ticket.Status == StatusClosed || ticket.ClientID != clientID)) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	return &ticket, nil
}

func textSubject(body string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(body), "\n")
	line = strings.TrimSpace(line)
	if line == "" {
		return "Text message"
	}
	if len([]rune(line)) > 60 {
		cut := string([]rune(line)[:60])
		if i := strings.LastIndex(cut, " "); i > 30 {
			cut = cut[:i]
		}
		return strings.TrimRight(cut, " ,.;:") + "…"
	}

	return line
}

// textedPhones lists the numbers that texted a ticket, so staff replies go back to them.
func textedPhones(ctx context.Context, ticketID int64) ([]string, error) {
	texts, err := model.Query[TextMessage]().
		WhereEq("ticket_id", ticketID).
		WhereEq("direction", Incoming).
		WhereIn("outcome", []Outcome{Opened, Replied}).
		OrderBy("id").
		Get(ctx)
	if err != nil {
		return nil, err
	}
	var phones []string
	for _, t := range texts {
		if !slices.Contains(phones, t.Phone) {
			phones = append(phones, t.Phone)
		}
	}

	return phones, nil
}

// TextRecipient is someone a staff reply on a ticket will be texted to.
type TextRecipient struct {
	Name      string `json:"name"`
	Phone     string `json:"phone"`
	OptedOut  bool   `json:"opted_out"`
	Formatted string `json:"formatted"`
}

func textRecipients(ctx context.Context, ticketID int64) ([]TextRecipient, error) {
	phones, err := textedPhones(ctx, ticketID)
	if err != nil {
		return nil, err
	}
	recipients := []TextRecipient{}
	for _, phone := range phones {
		out, err := optedOut(ctx, phone)
		if err != nil {
			return nil, err
		}
		name := ""
		last, err := model.Query[TextMessage]().With("contact").WhereEq("ticket_id", ticketID).WhereEq("phone", phone).WhereNotNull("contact_id").OrderByDesc("id").First(ctx)
		if err == nil && last.Contact != nil {
			name = last.Contact.Name
		} else if err != nil && !db.IsNotFound(err) {
			return nil, err
		}
		recipients = append(recipients, TextRecipient{Name: name, Phone: phone, OptedOut: out, Formatted: models.FormatPhone(phone)})
	}

	return recipients, nil
}

// copyOptOuts marks numbers that opted out before delivery statuses existed.
func copyOptOuts(ctx context.Context) error {
	outs, err := model.Query[TextOptOut]().Get(ctx)
	if err != nil {
		return err
	}
	for _, out := range outs {
		if err := deliveries.Unsubscribe(ctx, deliveries.Text, out.Phone, "replied STOP"); err != nil {
			return err
		}
	}

	return nil
}

// AssignText says who sent a text from an unknown number. It saves the number on that contact,
// adding them to the client when they're new, so their next text finds them, and puts the text and
// any earlier ones from the number still waiting on a ticket.
func AssignText(ctx context.Context, text TextMessage, to TextAssignment, by *models.User) (models.ClientContact, error) {
	contact, err := contactForAssignment(ctx, text.Phone, "", to, by)
	if err != nil {
		return contact, err
	}

	err = db.Transaction(ctx, func(ctx context.Context) error {
		pending, err := model.Query[TextMessage]().WhereEq("phone", text.Phone).WhereEq("outcome", Triage).WhereNull("resolved_at").OrderBy("id").Get(ctx)
		if err != nil {
			return err
		}
		for i := range pending {
			if err := routeText(ctx, &pending[i], &contact); err != nil {
				return err
			}
		}
		return nil
	})

	return contact, err
}

// contactForAssignment finds or adds the contact staff said a number belongs to, and saves the
// number on them when they have none, so their next call or text finds them.
func contactForAssignment(ctx context.Context, number, name string, to TextAssignment, by *models.User) (models.ClientContact, error) {
	phone := models.FormatPhone(number)
	if to.ContactID == nil {
		if to.Name != "" {
			name = to.Name
		}
		contact := models.ClientContact{ClientID: *to.ClientID, Name: name, Phone: &phone}
		return contact, actions.SaveContact(ctx, &contact, false, by)
	}

	contact, err := model.Find[models.ClientContact](ctx, *to.ContactID)
	if err != nil {
		return contact, err
	}
	if contact.Phone == nil || strings.TrimSpace(*contact.Phone) == "" {
		if _, err := db.Table("client_contacts").WhereEq("id", contact.ID).Update(ctx, db.Values{"phone": phone, "updated_at": date.Now(ctx)}); err != nil {
			return contact, err
		}
		contact.Phone = &phone
	}

	return contact, nil
}

// DismissText sets aside a text waiting in triage, such as spam, without a ticket.
func DismissText(ctx context.Context, text TextMessage, by *models.User) error {
	now := date.Now(ctx)
	_, err := db.Table("text_messages").WhereEq("id", text.ID).Update(ctx, db.Values{
		"outcome": Ignored, "detail": "Dismissed by " + by.Name + ".", "resolved_at": now, "media": "", "updated_at": now,
	})
	if err != nil {
		return err
	}

	return event.Dispatch(ctx, TextsChanged{})
}
