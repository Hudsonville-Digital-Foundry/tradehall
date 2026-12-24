# Leads and referral partners

The leads module tracks every business that might become a client, from the first call to a signed plan, and the referral partners who send them: the insurance agents, accountants, and others who know businesses that need help. It answers two questions every week: who do I call next, and who is sending me work.

## Leads

A [public form](intake-forms.md#public-forms) or a [booking](booking.md) adds one on its own. Add a lead from Leads > New lead, the command palette (`N` then `L`; `G` then `L` opens Leads), or a referral partner's page. A lead holds the business, a contact, how they found you, who referred them, a follow-up date, and what they need, in their words where you can get them.

Each lead sits at one stage:

| Stage | Meaning |
| --- | --- |
| New | They reached out or were referred, and nothing is booked yet |
| Checkup booked | A Tech Checkup or first visit is on the calendar |
| Checkup done | You've been on site and owe them findings |
| Proposal sent | They have a proposal to answer |
| Won | They became a client |
| Lost | They went another way; the reason is kept |

Move a lead from its page. Every move, note, and follow-up lands on the lead's history with who did it, so the story of how a client came in stays in one place. The Leads page lists open leads by default and filters by stage, and leads take [custom fields](custom-fields.md) like clients do.

## Follow-ups

Set a follow-up date when you add a lead or a note. Leads due today or earlier show a count on the Leads entry in the sidebar and on the dashboard under Leads to follow up, beside a count of checkups booked this month. Winning or losing a lead clears its follow-up.

## Making a lead a client

When a lead says yes, choose Make a client on its page. Tradehall creates the client from the lead's name, email, and phone, or links the lead to a client you already added. The lead moves to Won and keeps its history, and the client's timeline notes where they came from and who referred them. Making a client needs the permission to manage clients as well as leads.

A lead can also get a client record before it's won, when you write a proposal from its [checkup](checkups.md): the proposal needs a client to go to. The lead stays open. Sending a proposal to a lead's client moves the lead to Proposal sent, and when the client accepts, the lead is won as that same client.

A won lead can't be deleted, since it's part of its client's history. Deleting a referral partner keeps their leads and drops only the referral.

## Referral partners

Referral partners lists each partner with how many leads they referred, how many are still open, how many became clients, and when they last sent someone. A partner's page lists their referrals, and New referral there starts a lead with the partner filled in.

## Permissions

| Permission | Allows |
| --- | --- |
| `leads.leads.view` | Seeing leads, referral partners, and the dashboard counts |
| `leads.leads.manage` | Adding, editing, moving, and deleting leads and partners |

## Automations, agents, and MCP

Automations can run when a lead is added (`leads.lead_created`), moves stage (`leads.lead_stage_changed`), or becomes a client (`leads.lead_converted`). Agents and MCP clients get `leads_list`, `leads_get`, `leads_create`, `leads_move`, `leads_add_note`, `leads_convert`, `leads_list_partners`, and `leads_add_partner`, checked against the same permissions as the pages.
