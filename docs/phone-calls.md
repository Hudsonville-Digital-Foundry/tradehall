# Phone calls

The same Twilio number clients text can be answered by a virtual attendant. It greets the caller, finds out who they are and what they need, and then does one of four things: rings you, writes the request up as a ticket, screens out spam and scams, or says goodbye when nothing more is needed. Every call is logged on the Calls page with a summary and what was said.

## What it costs

There's nothing extra to buy in Twilio. A US local number pays about $0.0085 a minute for incoming calls, and a forwarded call or a callback adds about $0.014 a minute for the leg to your phone (a callback has two outgoing legs). Speech recognition and the voice add a few cents a call. Claude reads each thing the caller says, which is a fraction of a cent per turn. Twilio's [voice pricing](https://www.twilio.com/en-us/voice/pricing/us) has current prices.

## Set it up

1. Connect Twilio with a phone number, and Claude, under **Settings > Integrations** (see [Text messages](text-messages.md) and [AI and MCP](ai-and-mcp.md)).
2. Open **Settings > Integrations > Phone calls** (permission `support.texts.manage`).
3. Give the attendant a name, a voice, and a tone, and tell it in plain words when to ring you and anything callers should hear. The greeting is optional: left empty, it greets clients by first name and asks everyone else who they are.
4. Enter **Your phone**: a cell or another line, such as a UniFi Talk number. Tick the days and hours it may ring you. Outside them, or with no phone, every request becomes a ticket.
5. Tick **Answer calls with the attendant** and save. Tradehall points the number's calls at `https://your-portal/support/twilio/voice` and asks Twilio for call status updates at `/support/twilio/voice/status`. Turning it off puts back whatever answered calls before.

Like texts, the webhooks need a public HTTPS `APP_URL` and are checked against Twilio's signature.

## What happens on a call

- **Screening first.** A blocked number is refused without answering. A number that calls four times in ten minutes is refused as an autodialer. A caller ID the carrier marks as failing STIR/SHAKEN verification is treated as unknown, even if it matches a contact, since it may be faked.
- **A client's call.** The caller ID is matched against contacts the same way texts are. The attendant greets them by name and knows their open tickets. When it has what it needs, it opens a ticket for them (or adds to the one they called about in the past day) with a summary and the whole conversation, and tells them the ticket number. Replies on the ticket go by the contact's preferred channel.
- **Ringing you.** When the call needs a person and it's within your hours, the attendant says it's connecting them and rings your phone from the support number. You hear who is calling and why, then enter your phone passcode and # to take it. If you don't enter it or don't answer, the caller is told nobody could pick up and the request becomes a ticket.
- **Unknown callers** who have a real request, such as a possible new client, wait under **Calls, Needs a client**, with the name and business they gave. Say who they are (an existing contact or a new one) and the request becomes a ticket, and the number is saved on the contact. Or dismiss it.
- **Spam and scams.** Sales pitches, robocalls, and scams get a short goodbye and are logged as spam. Block the number from the call's row to refuse it from then on.
- **Hang-ups.** A caller who hangs up partway still leaves their request, with a note that they hung up. A call where nobody said anything is logged as ended.
- **When Claude can't answer**, such as an outage, the attendant rings you if it can, and otherwise takes the request as a ticket.

The attendant says it's a virtual assistant when asked, never asks for passwords, card numbers, or codes, and doesn't promise times or prices.

Each turn waits on Claude, so there's a short pause after the caller speaks. Claude Haiku 5.5, picked under Settings > Integrations > Phone calls, keeps it shortest.

## Phone passcodes

Each staff member sets their own phone passcode, 4 to 8 digits, under Settings > Profile. Once anyone has one, a forwarded call is only put through after someone enters a passcode, and the call log shows who took it. A wrong passcode gets one more try, then the call goes to a ticket. Until anyone sets a passcode, pressing 1 takes the call.

## Calling clients back

**Call back** on a call, a ticket, or a text conversation on a client's Messages tab rings your phone first, then calls the client from the support number once you answer, so clients only ever see one number. It uses the phone set under Settings > Integrations > Phone calls. If you have a phone passcode, you enter it before the client is rung.

## Texts outside tickets

The Texts page and a client's **Messages** tab (see [Messages](messages.md)) show every text with their contacts, and send a one-off text to a contact that isn't about a ticket, such as "Your laptop arrived. Want it Tuesday?". Their reply within a week comes back to the same conversation instead of opening a ticket, and the Texts sidebar entry counts unread replies. **Make a ticket** turns a reply into a ticket, photos included. A reply that names a ticket, such as "#42", still goes on it. Keep these to account and service matters: marketing texts aren't covered by a Customer Care campaign.

## Spam texts

Texts from numbers no contact has are screened by Claude before they wait on the Texts page. Clear spam (fake deliveries, phishing links, sales pitches, wrong-number openers) is set aside with the reason; anything that could be a real person stays for staff. Blocked numbers' texts are set aside too.

## Tools

Claude, over MCP, and agents can do the same work: `support_list_calls`, `support_get_call`, `support_assign_call`, `support_dismiss_call`, `support_block_number`, `support_unblock_number`, `support_call_back`, `support_list_client_texts`, `support_send_text`, and `support_open_ticket_from_text`. Calling back and texting reach the client, so their descriptions ask the model to confirm first.
