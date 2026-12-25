# Text messages

Clients can text a Twilio number about work instead of a staff member's own phone. A text from a client contact opens a ticket or adds to the one they're texting about, and staff replies on that ticket go back by text. Texts from numbers Tradehall doesn't know wait on the Texts page until someone says who sent them.

## Before you start: register the number

US carriers block business texts from local numbers that aren't registered for A2P 10DLC, so start registration first. It usually takes a few days and can take longer if a carrier sends it back.

1. Buy a local number in Twilio (about $1.15 a month).
2. Under Messaging, Regulatory compliance, register a brand and a campaign:
   - A business with an EIN registers as **Low Volume Standard**: $4 for the brand and $15 for campaign vetting, one time, then $1.50 to $10 a month for the campaign.
   - A business without an EIN registers as **Sole Proprietor**: the same one-time fees and $2 a month, limited to one number and about 1,000 texts a day.
   - Pick the **Customer Care** use case. Describe opt-in honestly, for example "Clients opt in by texting our support number first, or by giving us their mobile number for support and asking us to text them."
3. Put a privacy policy on your website that says how people opt in, what you send, that STOP stops texts and HELP gets help, and that mobile numbers and opt-in consent aren't shared with third parties for marketing. Campaigns are most often turned down for missing this.

Texting also costs about a cent per text, with carrier fees. Twilio's [10DLC page](https://www.twilio.com/en-us/phone-numbers/a2p-10dlc) has current prices.

## Set up Tradehall

1. Under **Settings > Integrations** (permissions `system.integrations` and `support.texts.manage`), enter the account SID and auth token from the Twilio console, and the number, on the Twilio card. If your campaign is on a messaging service, add its SID (it starts with `MG`) and replies go through it. Tradehall signs in to Twilio before it saves, and keeps the auth token encrypted with `APP_KEY`. See [Integrations](integrations.md).
2. Connecting also sets the number's "A message comes in" webhook to `https://your-portal/support/twilio/sms` (HTTP POST), and the messaging service's incoming webhook when you gave one, so there's nothing to set in Twilio. Tradehall asks for delivery updates at `/support/twilio/status` with each text it sends. With `TWILIO_*` in the environment instead, set the webhook in Twilio yourself.
3. Press **Test** on the card with your own phone to get a test text.
3. Send a test text from the settings page.
4. Put a mobile phone on each client contact who will text (Clients, a client, Contacts). Phones are matched however they're typed: `(616) 555-0100`, `616.555.0100`, and `+16165550100` are the same number. Numbers without a country code are read as US or Canadian.

Twilio has to reach the webhook, so Tradehall needs a public HTTPS address. Webhooks are checked against Twilio's `X-Twilio-Signature`, built from the URL Twilio was given. That's `APP_URL` plus the path, so set `APP_URL` to the address Twilio uses.

To set the account in the environment instead, set `TWILIO_ACCOUNT_SID`, `TWILIO_AUTH_TOKEN`, and `TWILIO_FROM` or `TWILIO_MESSAGING_SERVICE_SID`. The settings page then shows the account but can't change it.

## How texts are routed

- **A known contact's text** opens a ticket for their client, with the first line as the subject. Tradehall texts back the ticket number. The first text a number ever gets starts with the business name and adds "Msg & data rates may apply. Reply STOP to opt out, HELP for help.", as carriers expect. Their next texts within a week go on the same ticket while it's open. A text that names a ticket, such as "any news on #42?", goes on ticket 42 if it belongs to their client.
- **Who wrote it.** A ticket needs an author, so a contact without a portal login gets one that can't sign in. Turning on portal access for the contact later reactivates that same login, and their texted tickets come along.
- **Unknown numbers** are screened for spam first (see [Phone calls](phone-calls.md#spam-texts)), then wait on the Texts page marked Needs a client, and the Texts sidebar entry shows how many. Open the conversation and pick the client and either an existing contact or a new one with their name. The number is saved on the contact (unless they already have a phone), the text and any later ones from the number become a ticket, and the next text goes straight through. Dismiss spam instead.
- **One number at two clients.** A number that belongs to contacts at more than one client waits for staff too, so a text never lands on the wrong client.
- **Photos.** Pictures and files sent by text are added to the ticket, up to 5 per text and 10 MB each.
- **Duplicates.** Each text is handled once, so Twilio retrying a webhook never posts twice.
- **Floods.** After 15 texts from one number in ten minutes, the rest are kept in the number's conversation on the Texts page but not answered: no ticket, no reply, and no spam screening, so a runaway sender can't run up the Twilio or Claude bill. STOP and HELP still work, and texts go through normally again once the ten minutes pass. Delivery updates from Twilio are never limited.

To text a contact about something that isn't a ticket, reply from their conversation on the Texts page or use the client's Messages tab (see [Phone calls](phone-calls.md#texts-outside-tickets)).

The ticket triage agent and automations see texted tickets like any other: `support.ticket_opened` and `support.client_replied` fire as usual.

## Replies

Every ticket has a channel, email or text, and staff replies go out on that one only. A ticket keeps the channel it came in on: texted in, it's answered by text; emailed in, by email. A ticket opened in the portal, or by staff, starts on the contact's own choice ("Ticket replies by" on the contact, or "Hear back on support tickets by" on the client's profile; for a ticket staff open, the primary contact's). Text needs a phone that takes texts.

A text reply goes to every number that texted the ticket, or to the contact's mobile, signed with the replier's first name, the business name, and the ticket number. The reply box says who will get it and how. Internal notes stay with staff.

### Switching

- **Staff** switch under "Replies go by" on the ticket, or with the `support_set_channel` tool. Tradehall refuses a channel nobody on the ticket can be reached on.
- **Clients** press "Text me instead" or "Email me instead" on the ticket in the portal.
- **By asking.** A text that only asks to switch, such as "email me instead" or "can you text me please", moves the ticket and gets a confirming text. An email saying "text me" moves it too. A request inside a longer message ("I'm on site all week so it's easier if you text me") doesn't move it: the ticket shows the request with Switch and Keep buttons for staff. "Email me the invoice" or "text me when you're here" aren't requests to switch.

### When the channel can't reach them

A ticket on text whose number replied STOP, or with Twilio not connected, is emailed instead; a ticket on email whose address bounced, unsubscribed, or reported spam is texted instead, if there's a mobile. The reply box says so. A contact without a portal login can answer an emailed reply by email while they're still a contact. Replies longer than 1,400 characters are cut short, and files attached to a reply aren't sent; the text says how many there were.

Texts are sent from the queue and retried when Twilio is down. The Texts page is an inbox with one conversation per number, newest first. Opening one shows every text both ways, on tickets or not, with links to the tickets, and a failed text says so. A text carriers blocked shows Twilio's error, with a hint for common ones, such as 30034 for a number that isn't registered for 10DLC yet.

## Opting out

A client who replies STOP (or STOPALL, UNSUBSCRIBE, CANCEL, END, QUIT) stops getting texts; START or UNSTOP turns them back on. Twilio confirms both and answers HELP with your campaign's help message. These keywords never land on a ticket. The contact's card on the client page shows "Texts off: replied STOP" until they opt back in, and a text carriers didn't deliver shows there too, from Twilio's status callbacks. While a number is opted out, replies still reach the ticket and the portal, go by email if there's an address, and the reply box says the contact won't get a text.

## Sign-in codes

Client contacts can get their two-factor sign-in codes by text through the same number (see [Two-factor sign-in](two-factor.md)). Codes are a separate use case for carriers: add **2FA** to the campaign (or register a second campaign) with a sample such as "Your Hudsonville Digital Foundry code is 123456. Do not share this code." before turning it on for clients.

The public demo sends no texts and refuses to start with `TWILIO_ACCOUNT_SID` set.
