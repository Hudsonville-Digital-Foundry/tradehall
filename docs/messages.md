# Messages

Each client has a **Messages** tab under Support for conversations that aren't tickets, such as "Your new laptop arrived. Does Tuesday work?". Staff email or text a contact from it, and the contact sees an ordinary email or text. Their answer comes back to the same conversation, with who wrote each message and when. Tickets stay the place for support requests; any conversation can become one.

## Sending a message

**Send a message** picks a contact and how to reach them. Email needs a subject and takes Markdown; a text is up to 1,400 characters. The form starts on the contact's preferred channel (Ticket replies by, on their contact card) and says why a channel is off: no email address, an address that bounced or unsubscribed, no mobile number, a STOP reply, or Twilio not connected.

Emails come from your usual sending address and read as a note from the staff member who wrote them, signed with your business name. Texts work as described in [Phone calls](phone-calls.md#texts-outside-tickets).

## Answers

Every email carries a Reply-To address made for that conversation and that contact, such as `support+m12-c5-0f1e2d3c4b5a6978@example.com`, signed with `APP_KEY` like the ticket addresses in [Email-to-ticket](email-to-ticket.md). So answers only land in the tab once email-to-ticket is set up (`SUPPORT_INBOUND_ADDRESS` plus the webhook or IMAP). Until then, clients' answers go to your sending address and the form says so.

- An answer from the contact, or from a colleague at the same client, joins the conversation, unread until someone opens it. The Messages tab shows how many answers are unread.
- The staff member who last wrote gets an email and a phone notification (Settings > Notifications, "A client answers an email you sent from Messages"). Replying to that email sends the answer on to the client, as if typed on the tab. With nobody to tell, the email goes to `SUPPORT_NOTIFY_ADDRESS`.
- Answers from anyone else are turned away and listed in the Email log.
- Attachments on an answer aren't kept yet; the message lists their names. Make a ticket and ask the client to send them there.

## Making a ticket

**Make a ticket** on a conversation the client has answered opens a ticket from their latest answer, with the conversation so far as an internal note. Later answers to the emails go on the ticket, and replying moves to the ticket.

## For Claude and agents

`support_list_messages` lists a client's conversations, `support_get_email_thread` reads one, `support_send_message` emails or texts a contact, `support_reply_email` answers an email conversation, and `support_open_ticket_from_email` makes a ticket from one. The tools that send ask the model to confirm the wording with you first.
