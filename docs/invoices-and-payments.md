# Invoices, quotes, and payments

Invoicing holds everything a client pays for: quotes they accept, one-off and recurring invoices, and the payments recorded against them. Staff find it under Sales in the sidebar and on each client's Invoices tab. Clients see their quotes and invoices in the portal.

## Unbilled work

Other modules hand billable work to invoicing instead of writing invoices themselves: logged time, completed project milestones, domain renewals, and approved revenue shares all land as unbilled items on the client. The client's Invoices tab lists them with an "Invoice" button that bills everything waiting in one invoice.

**Invoices > Unbilled work** (`/invoices/unbilled`) lists what's waiting for every client, largest total first, with what each item is, which module recorded it, and when. The dashboard's "Unbilled work" total links there. **Invoice** on a client opens a new invoice already filled in with that client's work, so you can change prices, add lines, or remove work to bill later before issuing it. Work you remove stays unbilled, and work on an invoice is marked billed so no other invoice picks it up.

Claude and agents use `invoicing_list_unbilled` to see the same list and `invoicing_invoice_unbilled` to invoice a client's work, all of it or chosen items. Issuing emails the client, so the tool asks for confirmation first.

## Invoices

Write one from Invoices, New invoice (`N I`), or from a client's Invoices tab. An invoice gets the next number, such as `INV-00012`, and the client gets an email with a link to it in the portal. With Stripe set up, Stripe sends that email and collects payment instead (see [Finance on Stripe](stripe.md)).

An open invoice past its due date shows as Overdue on the invoice list, the client's tab, and the dashboard. Staff can void an open invoice issued by mistake. It keeps its number, shows as void to the client, and its billed work goes back to unbilled. Paid invoices can't be voided.

Every invoice has a print page for a paper copy or a PDF from the browser. When Stripe made a PDF, "Download PDF" opens that instead.

### Recurring invoices

A recurring plan issues the same invoice monthly, quarterly, or yearly, such as a managed services fee. Start one from the client's Invoices tab. `invoicing:recur` runs every day at 06:00 UTC, issues anything due, and catches up on periods missed while the server was down. Stopping a plan leaves the invoices it already issued alone. The Invoices page shows monthly recurring revenue from active plans.

## Quotes

A quote is an estimate the client accepts or declines in the portal. Write one from Quotes, New quote (`N Q`), or from a client's Invoices tab. Accepting a quote issues an invoice for it. Staff can withdraw a quote the client hasn't answered, and a quote past its "valid until" date can no longer be accepted. For a scope with a contract to sign, use a proposal instead (see [Proposals and contracts](proposals-and-contracts.md)).

## Recording payments

Online payments through Stripe record themselves. For a check, cash, or an ACH or bank transfer, open the invoice and choose Record payment. Enter the amount, how it was paid, the date it arrived, an optional reference such as the check number, and an optional memo that only staff see.

An amount less than the balance leaves the invoice open and marked Partly paid, with the rest still due. The payment that clears the balance marks the invoice paid and emails the client a receipt. A payment larger than the balance is refused. Each invoice lists its payments, and clients see the same history in the portal without the memo.

With Stripe set up, each partial payment is attached to the Stripe invoice as a payment record, so Stripe's hosted page and reminders ask only for the rest. The payment that clears the balance marks the Stripe invoice paid outside Stripe, which stops its reminders.

## Reminders

Without Stripe, Tradehall emails the client about unpaid invoices itself. By default it sends one reminder 3 days before the due date and one 1, 7, 14, and 30 days after it, each with the balance and a link to the invoice. Change the days or turn reminders off under Settings > Invoicing. `invoicing:remind` runs every day at 14:00 UTC and sends at most one reminder per invoice per run, so an invoice that was already late when it was issued doesn't get a pile of them. Each reminder sent shows on the client's activity, visible only to staff.

With Stripe set up, Stripe's own reminders take over and Tradehall sends none, but the overdue event and agent signal below still fire.

## For agents and automations

MCP clients and agents can list, read, create, and void invoices, record payments, list and send quotes, and get a summary of what's owed, each with the permission a person would need (see [AI agents and MCP](ai-and-mcp.md)). Agents can be set to act when an invoice is paid in full, an invoice passes a reminder day after its due date, or a client accepts or declines a quote. Automations can run on these events (see [Automations](automations.md)):

| Event | When |
| --- | --- |
| `invoicing.invoice_issued` | An invoice was issued |
| `invoicing.payment_recorded` | Any payment was recorded, partial or final |
| `invoicing.invoice_paid` | An invoice was paid in full |
| `invoicing.invoice_voided` | An open invoice was voided |
| `invoicing.invoice_overdue` | An open invoice passed one of the reminder days after its due date, with `days_overdue` |
| `invoicing.quote_sent` | A quote was sent to the client |
| `invoicing.quote_accepted` | The client accepted a quote, after its invoice was issued |
| `invoicing.quote_declined` | The client declined a quote |

## Permissions

| Permission | Lets a person |
| --- | --- |
| `invoicing.invoices.view` | See invoices, quotes, and a client's Invoices tab |
| `invoicing.invoices.manage` | Write invoices and quotes, record payments, void invoices, start or stop recurring plans, and change reminders |
