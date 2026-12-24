package feature_test

import (
	"fmt"
	"net"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/backend/memory"
	"github.com/emersion/go-imap/server"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"

	"tradehall/core/inmail"
	"tradehall/core/models"
	"tradehall/modules/support"
	"tradehall/tests"
)

const (
	supportAddress = "support@hdf.test"
	inboundToken   = "inbound-secret"
)

func withInboundEmail(t *testing.T, extra ...map[string]string) *laraveltest.Client {
	env := map[string]string{
		"SUPPORT_INBOUND_ADDRESS": supportAddress,
		"SUPPORT_INBOUND_TOKEN":   inboundToken,
	}
	for _, vars := range extra {
		for key, value := range vars {
			env[key] = value
		}
	}

	return tests.New(t, laraveltest.Env(env))
}

type message struct {
	id, from, to, subject, body string
	headers                     []string
}

func (m message) raw() []byte {
	if m.id == "" {
		m.id = fmt.Sprintf("%d@mail.test", time.Now().UnixNano())
	}
	if m.to == "" {
		m.to = supportAddress
	}
	lines := []string{
		"From: " + m.from,
		"To: " + m.to,
		"Subject: " + m.subject,
		"Message-ID: <" + m.id + ">",
		"Date: Sun, 6 Dec 2026 06:00:00 +0000",
		"Authentication-Results: mx.hdf.test; spf=pass smtp.mailfrom=client.test; dkim=pass",
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=utf-8",
	}
	lines = append(lines, m.headers...)

	return []byte(strings.Join(lines, "\r\n") + "\r\n\r\n" + strings.ReplaceAll(m.body, "\n", "\r\n"))
}

func postEmail(c *laraveltest.Client, m message) support.InboundEmail {
	c.WithToken(inboundToken).PostBody("/support/inbound-email", "message/rfc822", m.raw()).AssertOK()

	record, err := model.Query[support.InboundEmail]().OrderByDesc("id").First(c.Context())
	if err != nil {
		panic(err)
	}

	return record
}

func TestAContactsEmailOpensATicketAndTheyGetAReplyAddress(t *testing.T) {
	c := withInboundEmail(t)
	mails := mailtest.New(c)
	client := tests.Client(c)
	contact := tests.ContactOf(c, client)

	record := postEmail(c, message{from: "Pat <" + strings.ToUpper(contact.Email) + ">", subject: "Printer jammed", body: "The upstairs printer is jammed again."})
	if record.Outcome != support.Opened || record.TicketID == nil {
		t.Fatalf("outcome %q (%s), want opened", record.Outcome, record.Detail)
	}

	ticket, err := model.Find[support.Ticket](c.Context(), *record.TicketID)
	if err != nil {
		t.Fatal(err)
	}
	if ticket.ClientID != client.ID || ticket.UserID != contact.ID || ticket.Subject != "Printer jammed" {
		t.Errorf("ticket %+v", ticket)
	}
	c.AssertDatabaseHas("ticket_replies", db.Values{"ticket_id": ticket.ID, "body": "The upstairs printer is jammed again."})

	want, _ := support.ReplyAddress(c.Context(), supportAddress, ticket.ID, contact.ID)
	mails.AssertQueued(func(_ support.TicketReceivedMail, email mail.QueuedEmail) bool {
		return len(email.ReplyTo) == 1 && email.ReplyTo[0].Email == want
	})
}

func TestARepliedEmailThreadsOntoTheTicketWithoutTheQuote(t *testing.T) {
	c := withInboundEmail(t)
	mailtest.New(c)
	staff := tests.Owner(c)
	_, contact, ticket := openTicket(t, c)
	if _, err := support.Reply(c.Context(), &ticket, staff, "Try turning it off and on.", false); err != nil {
		t.Fatal(err)
	}

	to, _ := support.ReplyAddress(c.Context(), supportAddress, ticket.ID, contact.ID)
	record := postEmail(c, message{
		from: contact.Email, to: "Support <" + to + ">", subject: "Re: Wi-Fi drops [#" + itoa(ticket.ID) + "]",
		body: "That fixed it, thanks!\n\nOn Sun, Dec 6, 2026 at 1:00 AM Support <" + supportAddress + "> wrote:\n> Reply above this line to answer by email.\n> Try turning it off and on.",
	})
	if record.Outcome != support.Replied {
		t.Fatalf("outcome %q (%s), want replied", record.Outcome, record.Detail)
	}
	c.AssertDatabaseHas("ticket_replies", db.Values{"ticket_id": ticket.ID, "user_id": contact.ID, "body": "That fixed it, thanks!"})
	if status := ticketStatus(t, c, ticket.ID); status != support.StatusOpen {
		t.Errorf("status %q, want open", status)
	}
}

func TestStaffCanAnswerATicketByEmail(t *testing.T) {
	c := withInboundEmail(t)
	mails := mailtest.New(c)
	staff := tests.Owner(c)
	_, _, ticket := openTicket(t, c)
	c.ActingAs(staff).Patch("/tickets/"+itoa(ticket.ID), url.Values{"status": {"open"}, "priority": {"normal"}, "assignee_id": {itoa(staff.ID)}})
	ticket, _ = model.Find[support.Ticket](c.Context(), ticket.ID)

	if _, err := support.Reply(c.Context(), &ticket, tests.ContactOf(c, &models.Client{ID: ticket.ClientID}), "Any news?", false); err != nil {
		t.Fatal(err)
	}
	to, _ := support.ReplyAddress(c.Context(), supportAddress, ticket.ID, staff.ID)
	mails.AssertQueued(func(_ support.StaffUpdateMail, email mail.QueuedEmail) bool {
		return len(email.ReplyTo) == 1 && email.ReplyTo[0].Email == to
	})

	record := postEmail(c, message{from: staff.Email, to: to, subject: "Re: [#1] Wi-Fi drops", body: "A tech is on the way."})
	if record.Outcome != support.Replied {
		t.Fatalf("outcome %q (%s), want replied", record.Outcome, record.Detail)
	}
	if status := ticketStatus(t, c, ticket.ID); status != support.StatusWaiting {
		t.Errorf("status %q, want waiting", status)
	}
}

func TestEmailThatCantBeTrustedIsTurnedAway(t *testing.T) {
	c := withInboundEmail(t)
	mailtest.New(c)
	_, contact, ticket := openTicket(t, c)
	outsider := tests.ContactOf(c, tests.Client(c))
	to, _ := support.ReplyAddress(c.Context(), supportAddress, ticket.ID, contact.ID)

	cases := map[string]message{
		"a stranger":                 {from: "stranger@else.test", subject: "Hello", body: "Buy my product."},
		"someone else using a token": {from: outsider.Email, to: to, subject: "Re: hi", body: "I'm in."},
		"a forged token":             {from: contact.Email, to: strings.Replace(to, "-u", "-u9", 1), subject: "x", body: "y"},
		"another client's ticket":    {from: outsider.Email, subject: "Re: [#" + itoa(ticket.ID) + "]", body: "Let me in."},
	}
	for name, m := range cases {
		before := countReplies(t, c, ticket.ID)
		record := postEmail(c, m)
		if after := countReplies(t, c, ticket.ID); after != before {
			t.Errorf("%s: added a reply to the ticket", name)
		}
		switch name {
		case "a stranger", "someone else using a token":
			if record.Outcome != support.Rejected {
				t.Errorf("%s: outcome %q, want rejected", name, record.Outcome)
			}
		default:
			// A bad token or another client's ticket number is just a new message from someone
			// we know, so it opens a ticket for their own client.
			if record.Outcome != support.Opened || *record.TicketID == ticket.ID {
				t.Errorf("%s: outcome %q on ticket %v", name, record.Outcome, record.TicketID)
			}
		}
	}
}

func TestUnauthenticatedMailDoesNotOpenTickets(t *testing.T) {
	c := withInboundEmail(t)
	contact := tests.ContactOf(c, tests.Client(c))

	raw := strings.Replace(string(message{from: contact.Email, subject: "Help", body: "Please"}.raw()), "spf=pass", "spf=fail", 1)
	raw = strings.Replace(raw, "dkim=pass", "dkim=none", 1)
	c.WithToken(inboundToken).PostBody("/support/inbound-email", "message/rfc822", []byte(raw)).AssertOK().AssertJSONPath("outcome", "rejected")
	c.AssertDatabaseCount("tickets", 0)
}

func TestTheSameEmailIsHandledOnceAndAutoRepliesAreIgnored(t *testing.T) {
	c := withInboundEmail(t)
	mailtest.New(c)
	contact := tests.ContactOf(c, tests.Client(c))

	m := message{id: "once@mail.test", from: contact.Email, subject: "Once", body: "Just once."}
	postEmail(c, m)
	postEmail(c, m)
	c.AssertDatabaseCount("tickets", 1)

	record := postEmail(c, message{from: contact.Email, subject: "Out of office", body: "I'm away.", headers: []string{"Auto-Submitted: auto-replied"}})
	if record.Outcome != support.Ignored {
		t.Errorf("outcome %q, want ignored", record.Outcome)
	}
	c.AssertDatabaseCount("tickets", 1)
}

func TestTheWebhookNeedsItsToken(t *testing.T) {
	c := withInboundEmail(t)
	raw := message{from: "a@b.test", subject: "x", body: "y"}.raw()

	c.PostBody("/support/inbound-email", "message/rfc822", raw).AssertUnauthorized()
	c.WithToken("wrong").PostBody("/support/inbound-email", "message/rfc822", raw).AssertUnauthorized()
	c.PostBody("/support/inbound-email?token="+inboundToken, "message/rfc822", raw).AssertOK()

	tests.New(t).WithToken(inboundToken).PostBody("/support/inbound-email", "message/rfc822", raw).AssertNotFound()
}

func TestSendGridParsedFormsOpenTickets(t *testing.T) {
	c := withInboundEmail(t)
	mailtest.New(c)
	contact := tests.ContactOf(c, tests.Client(c))

	c.Post("/support/inbound-email?token="+inboundToken, url.Values{
		"from":     {"Pat <" + contact.Email + ">"},
		"to":       {supportAddress},
		"subject":  {"=?utf-8?q?Caf=C3=A9_Wi-Fi?="},
		"text":     {"Guest Wi-Fi is down.\n\nSent from my iPhone"},
		"headers":  {"Message-ID: <sg-1@mail.test>\nSubject: Café Wi-Fi"},
		"SPF":      {"pass"},
		"envelope": {`{"to":["` + supportAddress + `"],"from":"` + contact.Email + `"}`},
	}).AssertOK().AssertJSONPath("outcome", "opened")

	c.AssertDatabaseHas("tickets", db.Values{"subject": "Café Wi-Fi", "user_id": contact.ID})
	c.AssertDatabaseHas("ticket_replies", db.Values{"body": "Guest Wi-Fi is down."})
}

func TestQuotedTextAndSignaturesAreStripped(t *testing.T) {
	cases := map[string]string{
		"gmail":   "Yes please.\n\nOn Sat, Dec 5, 2026 at 9:14 PM Support <support@hdf.test>\nwrote:\n> Shall we?",
		"outlook": "Yes please.\n\n________________________________\nFrom: Support <support@hdf.test>\nSent: Saturday\nTo: Pat\nSubject: Re: x",
		"headers": "Yes please.\n\nFrom: Support <support@hdf.test>\nSent: Saturday, December 5, 2026 9:14 PM\nTo: Pat\nSubject: Re: x\n\nShall we?",
		"marker":  "Yes please.\n\nReply above this line to answer by email.\nShall we?",
		"sig":     "Yes please.\n-- \nPat\nAcme",
		"mobile":  "Yes please.\n\nSent from my iPhone",
		"bottom":  "Yes please.\n\n> Shall we?\n> Really?",
	}
	for name, text := range cases {
		if got := support.StripQuoted(text); got != "Yes please." {
			t.Errorf("%s: got %q", name, got)
		}
	}

	if got := support.StripQuoted("> I said\n\nAnd I answer inline."); !strings.Contains(got, "And I answer inline.") {
		t.Errorf("inline answers should stay, got %q", got)
	}
}

func TestHTMLOnlyEmailsBecomeText(t *testing.T) {
	raw := "From: pat@client.test\r\nTo: support@hdf.test\r\nSubject: Hi\r\nMIME-Version: 1.0\r\nContent-Type: text/html; charset=utf-8\r\n\r\n" +
		"<html><head><style>p{}</style></head><body><p>Hello&nbsp;there,</p><p>The <b>fax</b> is down.<br>Thanks</p></body></html>"
	email, err := inmail.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(email.Text, "fax is down.") || strings.Contains(email.Text, "<") || strings.Contains(email.Text, "p{}") {
		t.Errorf("text %q", email.Text)
	}
}

func TestTheMailboxIsPolledOverIMAP(t *testing.T) {
	backend := memory.New()
	imapServer := server.New(backend)
	imapServer.AllowInsecureAuth = true
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go imapServer.Serve(listener)
	t.Cleanup(func() { imapServer.Close() })
	host, port, _ := net.SplitHostPort(listener.Addr().String())

	c := withInboundEmail(t, map[string]string{
		"SUPPORT_IMAP_HOST":     host,
		"SUPPORT_IMAP_PORT":     port,
		"SUPPORT_IMAP_USERNAME": "username",
		"SUPPORT_IMAP_PASSWORD": "password",
		"SUPPORT_IMAP_TLS":      "false",
	})
	mailtest.New(c)
	contact := tests.ContactOf(c, tests.Client(c))

	user, _ := backend.Login(nil, "username", "password")
	inbox, _ := user.GetMailbox("INBOX")
	raw := message{id: "imap-1@mail.test", from: contact.Email, subject: "Server down", body: "The file server is down."}.raw()
	if err := inbox.CreateMessage(nil, time.Now(), strings.NewReader(string(raw))); err != nil {
		t.Fatal(err)
	}

	c.Command("support:fetch-mail").AssertSuccessful()
	c.AssertDatabaseHas("tickets", db.Values{"subject": "Server down", "user_id": contact.ID})

	// Everything fetched is marked read, so the next run finds nothing new.
	c.Command("support:fetch-mail").AssertSuccessful()
	c.AssertDatabaseCount("tickets", 1)
}

func countReplies(t *testing.T, c *laraveltest.Client, ticketID int64) int {
	t.Helper()

	n, err := model.Query[support.TicketReply]().WhereEq("ticket_id", ticketID).Count(c.Context())
	if err != nil {
		t.Fatal(err)
	}

	return n
}
