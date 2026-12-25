# Live updates

Pages that change while someone has them open update on their own: a client's reply on a ticket, a text or call coming in, an agent run moving along or asking for approval, a chat message, and jobs and scheduled tasks on the monitoring pages. Sidebar badges for Texts, Calls, and Chat count up the same way.

## What updates live

| Page | Updates when |
| --- | --- |
| Tickets, a client's Tickets tab | Any ticket is opened, changed, or replied to |
| A ticket (staff) | It is changed or replied to, including internal notes |
| A ticket and the ticket list (portal) | It is changed or replied to, without internal notes |
| Texts, a client's Messages tab | A text or email comes in, goes out, changes status, or is sorted |
| Calls | A call comes in, moves along, or is sorted |
| Agents, an agent, an agent run | A run starts, moves along, waits for approval, or finishes, or someone decides on a request |
| Chat and a chat thread | A message arrives, an agent starts or finishes work, or someone decides on a request |
| Monitoring overview, queue, schedule, history | A job or scheduled task starts, finishes, or fails, at most every 5 seconds |
| Sidebar badges | Texts, calls, or chat messages change |

Anything that arrives this way is briefly highlighted, so someone looking at the page notices it: new or changed table rows, replies, texts, calls, agent runs and approvals, chat messages, and monitoring runs. Sidebar and tab bar badges pop when their count goes up. Changing a filter or page doesn't make the list flash.

A page only follows what the person signed in may see: a contact's portal never hears about internal notes or other clients, and staff without a permission don't follow its channels.

## How it works

Tradehall uses the framework's broadcasting and Inertia live props, with a transport of its own in place of a WebSocket server, so a self-hosted install needs nothing extra.

1. A module dispatches an event that implements `broadcast.Event`, such as `support.TicketChanged`, usually from a listener on its model's `model.Created` and `model.Updated` events.
2. Core listens for every `broadcast.Event` and writes it to the `live_events` table after the change commits. That works from the web server, the queue worker, and the scheduler alike.
3. Page props that follow the event, declared with `live.Prop(value, channel, event)` or Inertia's `LiveOn`, are listed in the page.
4. The browser opens one server-sent events stream per tab at `/live` with the channels the page follows. The server checks each channel against the module's rules, sends new broadcasts once a second, and Inertia reloads just the props that follow them.

Streams close after five minutes and the page opens a new one from the last broadcast it saw, so proxy timeouts don't matter. Responses send `X-Accel-Buffering: no`, so nginx passes them straight through. A hidden tab closes its stream and reloads what it follows when it is shown again, so a forgotten tab doesn't keep a server that sleeps when idle awake. Broadcasts are kept for an hour (`live:prune` runs hourly).

`BROADCAST_CONNECTION` can stay `discard`. Setting it to `reverb` also sends the same events to a Reverb server, which Tradehall's pages don't need.

## Adding live updates to a module

1. Define an event in the module with `BroadcastOn` returning private channels, and `BroadcastNow` returning true so it doesn't queue a job:

    ```go
    type InvoiceChanged struct{ InvoiceID int64 }

    func (e InvoiceChanged) BroadcastOn() []broadcast.Channel {
        return []broadcast.Channel{broadcast.Private("invoicing.invoices"), broadcast.Private(fmt.Sprintf("invoicing.invoices.%d", e.InvoiceID))}
    }

    func (InvoiceChanged) BroadcastNow() bool { return true }
    ```

2. Dispatch it when the record changes. Listeners on `model.Created[T]` and `model.Updated[T]` catch most writes; a query update (`model.Query[T]().Update(...)` or `db.Table(...)`) runs no model events, so dispatch after it by hand.
3. Say who may follow each channel with a `LiveChannels() []live.Channel` method on the module. `{name}` in a pattern matches one dot-separated part and reaches `Allow` in its params. Refuse contacts on staff channels and check the same permission as the page.
4. Make the page's props follow it: `"invoices": live.Prop(invoices, broadcast.Private("invoicing.invoices"), InvoiceChanged{})`, or `.LiveOn(channel, InvoiceChanged{})` on a lazy prop. Add `.Throttle(..)` for anything that changes often.
5. For a sidebar badge, return the channel and event from `LiveNavigation(user)`.
6. To highlight what arrived, call `useLiveHighlight(items, keyOf)` from `@/lib/live-highlight` in the list's component and add the class it returns to each item. `DataTable` already does this for its rows.

Keep uncontrolled form fields current by keying the form on the saved values, as the ticket details form does, so a change someone else makes doesn't leave a stale value to be saved back.
