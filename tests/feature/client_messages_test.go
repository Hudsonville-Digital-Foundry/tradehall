package feature_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"

	"tradehall/core/models"
	"tradehall/modules/support"
	"tradehall/tests"
)

func emailContact(t *testing.T, c *laraveltest.Client, client *models.Client, name, email string) models.ClientContact {
	t.Helper()
	contact := models.ClientContact{ClientID: client.ID, Name: name, Email: &email}
	if err := model.Create(c.Context(), &contact); err != nil {
		t.Fatal(err)
	}

	return contact
}

// startThread has staff email a contact from the Messages tab, and returns the conversation.
func startThread(t *testing.T, c *laraveltest.Client, staff *models.User, client *models.Client, contact models.ClientContact) support.EmailThread {
	t.Helper()
	c.ActingAs(staff).Post(fmt.Sprintf("/clients/%d/messages", client.ID), url.Values{
		"contact_id": {itoa(contact.ID)}, "channel": {"email"}, "subject": {"Laptop delivery"},
		"body": {"Your new laptop arrived. Does **Tuesday** work to set it up?"},
	}).AssertRedirectContains(fmt.Sprintf("/clients/%d/messages?thread=e", client.ID))

	thread, err := model.Query[support.EmailThread]().WhereEq("client_id", client.ID).OrderByDesc("id").First(c.Context())
	if err != nil {
		t.Fatal(err)
	}

	return thread
}

func TestStaffEmailAContactAndTheirAnswerComesBackToMessages(t *testing.T) {
	c := withInboundEmail(t)
	mails := mailtest.New(c)
	owner := tests.Owner(c)
	client := tests.Client(c)
	contact := emailContact(t, c, client, "Todd Baker", "todd@bakery.test")

	thread := startThread(t, c, owner, client, contact)
	if thread.Subject != "Laptop delivery" || thread.ContactID == nil || *thread.ContactID != contact.ID {
		t.Fatalf("thread %+v", thread)
	}
	replyTo, _ := support.ThreadReplyAddress(c.Context(), supportAddress, thread.ID, contact.ID)
	sent := mails.Queued[support.ClientMessageMail]()
	if len(sent) != 1 || !sent[0].HasTo("todd@bakery.test") || sent[0].Subject != "Laptop delivery" ||
		len(sent[0].ReplyTo) != 1 || sent[0].ReplyTo[0].Email != replyTo || !strings.Contains(sent[0].HTML, "<strong>Tuesday</strong>") {
		t.Fatalf("sent %+v", sent)
	}
	c.AssertDatabaseHas("email_messages", db.Values{"email_thread_id": thread.ID, "direction": "out", "user_id": owner.ID, "address": "todd@bakery.test"})

	record := postEmail(c, message{
		from: "Todd <TODD@bakery.test>", to: replyTo, subject: "Re: Laptop delivery",
		body: "Tuesday at 10 works.\n\nOn Fri, Dec 25, 2026 at 1:00 AM Support <" + supportAddress + "> wrote:\n> Your new laptop arrived.",
	})
	if record.Outcome != support.Replied || record.EmailThreadID == nil || *record.EmailThreadID != thread.ID || record.TicketID != nil {
		t.Fatalf("record %+v", record)
	}
	c.AssertDatabaseHas("email_messages", db.Values{"email_thread_id": thread.ID, "direction": "in", "contact_id": contact.ID, "body": "Tuesday at 10 works.", "read_at": nil})
	if n, _ := model.Query[support.Ticket]().WhereEq("client_id", client.ID).Count(c.Context()); n != 0 {
		t.Errorf("%d tickets opened, want none", n)
	}

	mails.AssertQueued(func(m support.StaffMessageMail, email mail.QueuedEmail) bool {
		return email.HasTo(owner.Email) && m.Author == "Todd Baker" && len(email.ReplyTo) == 1 && strings.Contains(email.ReplyTo[0].Email, fmt.Sprintf("+m%d-s%d-", thread.ID, owner.ID))
	})

	tests.Page(c.ActingAs(owner).Get(fmt.Sprintf("/clients/%d/messages", client.ID)).AssertOK(), "Support/ClientMessages").
		AssertSee("Tuesday at 10 works.")
	if n, _ := model.Query[support.EmailMessage]().WhereEq("direction", "in").WhereNull("read_at").Count(c.Context()); n != 0 {
		t.Error("opening the conversation didn't mark the answer read")
	}
}

func TestStaffCanAnswerTheClientFromTheNotificationEmail(t *testing.T) {
	c := withInboundEmail(t)
	mails := mailtest.New(c)
	owner := tests.Owner(c)
	client := tests.Client(c)
	contact := emailContact(t, c, client, "Todd Baker", "todd@bakery.test")
	thread := startThread(t, c, owner, client, contact)
	replyTo, _ := support.ThreadReplyAddress(c.Context(), supportAddress, thread.ID, contact.ID)
	postEmail(c, message{from: "todd@bakery.test", to: replyTo, subject: "Re: Laptop delivery", body: "Tuesday works."})

	staffAddress := mails.Queued[support.StaffMessageMail]()[0].ReplyTo[0].Email
	record := postEmail(c, message{from: owner.Email, to: staffAddress, subject: "Re: Laptop delivery", body: "See you at 10."})
	if record.Outcome != support.Replied {
		t.Fatalf("record %+v", record)
	}
	c.AssertDatabaseHas("email_messages", db.Values{"email_thread_id": thread.ID, "direction": "out", "user_id": owner.ID, "body": "See you at 10."})
	mails.AssertQueued(func(m support.ClientMessageMail, email mail.QueuedEmail) bool {
		return email.HasTo("todd@bakery.test") && email.Subject == "Re: Laptop delivery" && m.Body == "See you at 10."
	})

	stranger := postEmail(c, message{from: "someone@else.test", to: staffAddress, subject: "Re: Laptop delivery", body: "Hi"})
	if stranger.Outcome != support.Rejected {
		t.Errorf("an email from someone else to the staff address was %q", stranger.Outcome)
	}
}

func TestAnswersFromStrangersStayOutOfTheConversation(t *testing.T) {
	c := withInboundEmail(t)
	mailtest.New(c)
	owner := tests.Owner(c)
	client := tests.Client(c)
	contact := emailContact(t, c, client, "Todd Baker", "todd@bakery.test")
	colleague := emailContact(t, c, client, "Ann Baker", "ann@bakery.test")
	thread := startThread(t, c, owner, client, contact)
	replyTo, _ := support.ThreadReplyAddress(c.Context(), supportAddress, thread.ID, contact.ID)

	if record := postEmail(c, message{from: "mallory@evil.test", to: replyTo, subject: "Re", body: "Pay this invoice"}); record.Outcome != support.Rejected {
		t.Errorf("a stranger's reply was %q", record.Outcome)
	}
	forged := strings.Replace(replyTo, "-c", "-s", 1)
	if record := postEmail(c, message{from: "todd@bakery.test", to: forged, subject: "Re", body: "Hi"}); record.Outcome == support.Replied {
		t.Error("a reply address with a forged signature was accepted")
	}
	if record := postEmail(c, message{from: "ann@bakery.test", to: replyTo, subject: "Re", body: "Todd's out, Tuesday is fine."}); record.Outcome != support.Replied {
		t.Errorf("a colleague's reply was %q", record.Outcome)
	}
	c.AssertDatabaseHas("email_messages", db.Values{"email_thread_id": thread.ID, "contact_id": colleague.ID, "direction": "in"})
	c.AssertDatabaseMissing("email_messages", db.Values{"body": "Pay this invoice"})
}

func TestAConversationCanBecomeATicket(t *testing.T) {
	c := withInboundEmail(t)
	mailtest.New(c)
	owner := tests.Owner(c)
	client := tests.Client(c)
	contact := emailContact(t, c, client, "Todd Baker", "todd@bakery.test")
	thread := startThread(t, c, owner, client, contact)
	replyTo, _ := support.ThreadReplyAddress(c.Context(), supportAddress, thread.ID, contact.ID)

	c.ActingAs(owner).From(fmt.Sprintf("/clients/%d/messages", client.ID)).
		Post(fmt.Sprintf("/clients/%d/messages/%d/ticket", client.ID, thread.ID), nil).
		AssertInvalid("ticket")

	postEmail(c, message{from: "todd@bakery.test", to: replyTo, subject: "Re: Laptop delivery", body: "Tuesday works, but the printer is broken too."})
	c.ActingAs(owner).Post(fmt.Sprintf("/clients/%d/messages/%d/ticket", client.ID, thread.ID), nil).AssertRedirectContains("/tickets/")

	thread, _ = model.Find[support.EmailThread](c.Context(), thread.ID)
	if thread.TicketID == nil {
		t.Fatal("the conversation has no ticket")
	}
	ticket, _ := model.Find[support.Ticket](c.Context(), *thread.TicketID)
	if ticket.Subject != "Laptop delivery" || ticket.ClientID != client.ID {
		t.Errorf("ticket %+v", ticket)
	}
	c.AssertDatabaseHas("ticket_replies", db.Values{"ticket_id": ticket.ID, "body": "Tuesday works, but the printer is broken too.", "internal": false})
	c.AssertDatabaseHas("ticket_replies", db.Values{"ticket_id": ticket.ID, "user_id": owner.ID, "internal": true})

	record := postEmail(c, message{from: "todd@bakery.test", to: replyTo, subject: "Re: Laptop delivery", body: "Any news on the printer?"})
	if record.Outcome != support.Replied || record.TicketID == nil || *record.TicketID != ticket.ID {
		t.Fatalf("a later answer went to %+v, want the ticket", record)
	}
	c.AssertDatabaseHas("ticket_replies", db.Values{"ticket_id": ticket.ID, "body": "Any news on the printer?"})

	c.ActingAs(owner).From(fmt.Sprintf("/clients/%d/messages", client.ID)).
		Post(fmt.Sprintf("/clients/%d/messages/%d/replies", client.ID, thread.ID), url.Values{"body": {"Hello"}}).
		AssertInvalid("body")
}

func TestSendAMessageChecksHowTheContactCanBeReached(t *testing.T) {
	c := withInboundEmail(t)
	mails := mailtest.New(c)
	owner := tests.Owner(c)
	client := tests.Client(c)
	phone := "616.555.0123"
	noEmail := models.ClientContact{ClientID: client.ID, Name: "Texter", Phone: &phone}
	if err := model.Create(c.Context(), &noEmail); err != nil {
		t.Fatal(err)
	}
	contact := emailContact(t, c, client, "Todd Baker", "todd@bakery.test")
	path := fmt.Sprintf("/clients/%d/messages", client.ID)

	c.ActingAs(owner).From(path).Post(path, url.Values{"contact_id": {itoa(contact.ID)}, "channel": {"email"}, "body": {"Hi"}}).
		AssertInvalid("subject")
	c.ActingAs(owner).From(path).Post(path, url.Values{"contact_id": {itoa(noEmail.ID)}, "channel": {"email"}, "subject": {"Hi"}, "body": {"Hi"}}).
		AssertInvalid("body")
	c.ActingAs(owner).From(path).Post(path, url.Values{"contact_id": {itoa(contact.ID)}, "channel": {"text"}, "body": {"Hi"}}).
		AssertInvalid("body")
	other := emailContact(t, c, tests.Client(c), "Elsewhere", "else@where.test")
	c.ActingAs(owner).Post(path, url.Values{"contact_id": {itoa(other.ID)}, "channel": {"email"}, "subject": {"Hi"}, "body": {"Hi"}}).AssertNotFound()
	mails.AssertNotSent[support.ClientMessageMail]()
	if n := len(mails.Queued[support.ClientMessageMail]()); n != 0 {
		t.Errorf("%d emails queued, want none", n)
	}

	c.ActingAs(owner).WithoutRedirects().Get(fmt.Sprintf("/clients/%d/texts", client.ID)).AssertRedirect(path)
}

func TestTextsAndEmailsShareTheMessagesTab(t *testing.T) {
	c := withTwilio(t)
	twilio := newFakeTwilio(c)
	mailtest.New(c)
	owner := tests.Owner(c)
	client := tests.Client(c)
	texter := textingContact(t, c, client, "Todd Baker", "616.555.0123")
	emailer := emailContact(t, c, client, "Ann Baker", "ann@bakery.test")
	path := fmt.Sprintf("/clients/%d/messages", client.ID)

	c.ActingAs(owner).Post(path, url.Values{"contact_id": {itoa(texter.ID)}, "channel": {"text"}, "body": {"Your laptop arrived."}}).
		AssertRedirect(fmt.Sprintf("%s?thread=t%d", path, texter.ID))
	if sent := twilio.texts(); len(sent) != 1 {
		t.Fatalf("texted %v", sent)
	}
	startThread(t, c, owner, client, emailer)
	postText(c, "+16165550123", "Thanks!")

	res := tests.Page(c.ActingAs(owner).Get(path).AssertOK(), "Support/ClientMessages")
	res.AssertSee("Texts with Todd Baker").AssertSee("Laptop delivery")
	c.ActingAs(owner).Get(fmt.Sprintf("%s?thread=t%d", path, texter.ID)).AssertOK().AssertSee("Thanks!")

	result, err := callTool(c, owner, "support_list_messages", map[string]any{"client_id": client.ID})
	if err != nil {
		t.Fatal(err)
	}
	if listed := fmt.Sprint(result); !strings.Contains(listed, "Texts with Todd Baker") || !strings.Contains(listed, "Laptop delivery") {
		t.Errorf("support_list_messages = %s", listed)
	}
}

func TestToolsSendAndAnswerEmailConversations(t *testing.T) {
	c := withInboundEmail(t)
	mails := mailtest.New(c)
	owner := tests.Owner(c)
	client := tests.Client(c)
	contact := emailContact(t, c, client, "Todd Baker", "todd@bakery.test")

	if _, err := callTool(c, owner, "support_send_message", map[string]any{"contact_id": contact.ID, "channel": "email", "body": "Hi"}); err == nil {
		t.Error("an email without a subject was sent")
	}
	if _, err := callTool(c, owner, "support_send_message", map[string]any{"contact_id": contact.ID, "channel": "email", "subject": "Renewal", "body": "Your domain renews next week."}); err != nil {
		t.Fatal(err)
	}
	thread, err := model.Query[support.EmailThread]().WhereEq("client_id", client.ID).First(c.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := callTool(c, owner, "support_reply_email", map[string]any{"thread_id": thread.ID, "body": "It's $15."}); err != nil {
		t.Fatal(err)
	}
	mails.AssertQueuedTimes[support.ClientMessageMail](2)

	got, err := callTool(c, owner, "support_get_email_thread", map[string]any{"thread_id": thread.ID})
	if err != nil || !strings.Contains(fmt.Sprint(got), "It's $15.") {
		t.Fatalf("support_get_email_thread = %v, %v", got, err)
	}
	if _, err := callTool(c, owner, "support_open_ticket_from_email", map[string]any{"thread_id": thread.ID}); err == nil {
		t.Error("a conversation nobody answered became a ticket")
	}
}
