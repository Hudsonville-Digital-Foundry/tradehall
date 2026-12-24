# Writing a Tradehall module

A module is a Go package that plugs into Tradehall. It can add pages, database tables, permissions, sidebar entries, client tabs, and client portal pages, and it can reuse core's clients, users, permissions, and billing. `modules/timesheets` is the smallest complete example. Read it first. `modules/projects` is a fuller one that also listens for another module's events.

## How modules load

Laravel for Go compiles every package into the application binary; nothing loads at runtime. A module therefore ships as a Go package, and an installation chooses its modules at build time by listing them in `bootstrap/modules.go`:

```go
func modules() []laravel.Package {
	return core.Install(
		invoicing.New(),
		support.New(),
		timesheets.New(),
	)
}
```

A module in another repository is a Go module the app requires in `go.mod`, imported the same way.

Out-of-process apps (a REST API, webhooks, embedded panels) are planned for third parties who can't or shouldn't compile into the binary. They will use the same permission keys and entity IDs.

## The contract

Export a type, usually built by `New()`, that implements `core.Module`:

- `Register(app *laravel.Registrar) error`, from `laravel.Package`, adds what the module runs: routes (`app.Web`, or `app.Bare` for webhooks and public endpoints that take no session or CSRF token), migrations, listeners, jobs, commands, schedules, views, and its own settings read with `app.Env()`. Store settings on the module and call `app.Services(m)`, then read them anywhere with `laravel.ServicesOf[*Module](ctx)`. See the Laravel for Go [package guide](https://laravel.com/go/docs/packages).
- The other methods tell Tradehall how to present the module: its manifest, the permission keys it checks, staff sidebar entries, client portal entries, client tabs, invoice actions, dashboard widgets, search, AI tools, signals, and settings pages. Embed `core.Defaults` and write only the ones you need.

```go
type Timesheets struct {
	core.Defaults
	rate numeric.Decimal
}

func (*Timesheets) Manifest() core.Manifest { /* ID, Name, Version, Description */ }

func (*Timesheets) Permissions() []core.Permission {
	return []core.Permission{{Key: "timesheets.time.log", Label: "Log time"}}
}

func (*Timesheets) ClientTabs() []core.ClientTab {
	return []core.ClientTab{{Label: "Time", Path: "/clients/{client}/time", Group: core.ClientWork, Order: 60, Permission: "timesheets.time.log"}}
}
```

A client tab's `Group` is the heading it sits under on the client page: `core.ClientSupport`, `core.ClientWork`, `core.ClientServices`, or `core.ClientBilling`. The page shows one entry per group, and the group's tabs in a row beneath it, so the page stays readable however many modules add tabs. A tab without a group gets an entry of its own after the groups.

## Rules

- **Permissions.** Name keys `<module>.<thing>.<verb>`, such as `invoicing.invoices.manage`. Check them in every staff handler with `access.Authorize(r, models.CurrentUser(r), "...")`, and check the record itself with `access.AuthorizeRecord` and lists with `access.Scope` (see Grants and conditions). A role holding `*` passes every check.
- **Client portal.** Portal users are `models.User`s with a `ClientID`. Check ownership with `user.BelongsToClient(record.ClientID)` and answer `404`, not `403`, so a contact can't probe for other clients' records.
- **Routes.** Wrap them in `route.Middleware(auth.Authenticate{}).Group(...)`. Put portal routes under `/portal/` and client tabs under `/clients/{client}/`. Go's `net/http` patterns refuse two routes that overlap where neither is more specific, such as `/agents/runs/{run}` and `/agents/{agent}/edit`, so the app fails to start; pick paths that don't overlap.
- **Tables.** Register migrations in `Register` with `app.Migrations(db.Migration{Name: ..., Run: ...})`, written with the schema builder. Name them with a timestamp after core's `2026_12_02_000000` so they run after the tables they reference. A model's field whose name has an initialism other than `ID`, such as `RedirectURIs`, needs an explicit `db:"redirect_uris"` tag.
- **Billing.** Never write to invoicing's tables. Hand billable work to `billing.Record` from `tradehall/core/billing`, and invoicing will pick it up. The `Source` you pass shows on the client's Invoices tab.
- **Sidebar.** A `NavItem` may set `Check`, which runs on each page to hide the entry, such as for a feature the owner turned off, and to give it a badge count. Chat uses it for unread threads. Keep it to one quick query. When the entry's pages have tabs, set `Tabs` instead of returning a badge from `Check`: it returns counts keyed by the link that holds them, such as `{"/backoffice/bank?show=review": 3}`. The sidebar badge is their sum, and the page tabs (`PageTabs`, `SubTabs`) and list tabs (`DataTable`) that lead to each link show its count in the same style, live whenever the sidebar is. A key's query names a list filter's value (`?status=open`); a page tab without a query matches every key on its path.
- **Activity.** Record what happened to a client with `activity.Record`. Staff see every entry on the client page; set `VisibleToClient` for entries the client should see on their portal home.
- **Files.** Store uploads with `files.Uploads(ctx)` from `tradehall/core/files`, under a folder named for your module, and keep the path in your table. It writes to the storage volume or the bucket, whichever the owner chose, and finds files from before a switch. Serve them through a handler that checks access, with `disk.Download`. `modules/support/attachments.go` is the example.
- **Config.** Read environment variables in `Register` with `app.Env().String`, `.Int`, or `.Bool`, and return an error there for a bad value so the app fails at start.

## Audit log

Record a sensitive change, such as money moving, a document sent for signature, or access changing, with `audit.Record` from `tradehall/core/audit`, from the domain function that makes it so the web, tools, and agents all write it:

```go
audit.Record(ctx, audit.Change{
	Action: "contract.sent", Summary: "Sent contract C-00001 (Managed IT) to Acme",
	ClientID: &contract.ClientID, Subject: "contract", SubjectID: contract.ID,
})
```

Name actions `<record>.<past tense verb>`, and add a new first part to `audit.Kinds` so the page can filter by it. `Record` takes who did it and how from the context: the signed-in person on the web, the person or agent behind a tool call, or Tradehall itself for scheduled work. Pass `Actor` only when the context can't say, such as the person approving an agent's action. Put anything else worth keeping in `Details`, which `audit.Redact` cleans of anything named like a secret; never put a secret in `Summary`.

You don't need to record tool calls or settings pages yourself. Every write tool is logged unless the change it made recorded its own line, and a change saved under `/settings/` is logged by the page's name unless its handler recorded one. Call `audit.Unchanged(ctx)` from a settings handler that saved nothing new, so a form saved as it was adds no line. See [Audit log](audit-log.md).

## Grants and conditions

A role holds grants, and a person can hold grants of their own on top of their role. Each grant names a permission, says `allow` or `deny`, and may carry conditions that narrow it. Existing roles hold plain allow grants, so nothing changes until an owner narrows one.

A condition is an attribute, an operator, and a value, stored as JSON on the grant:

```json
{"attribute": "record.client_id", "op": "in", "value": [4, 9]}
{"attribute": "record.assignee_id", "op": "eq", "value": "$subject.id"}
{"attribute": "env.impersonating", "op": "eq", "value": true}
```

- `record.*` reads the record being checked, `subject.*` the person (`id`, `client_id`, `is_staff`), and `env.*` the request (set with `access.WithEnv`). A value starting with `$` reads one of these too.
- Operators: `eq`, `ne`, `in`, `not_in`, `lt`, `le`, `gt`, `ge`, `null`, `not_null`.
- All of a grant's conditions must hold. Grant the same permission twice to allow either of two cases.
- A deny grant whose conditions hold wins over every allow. A deny grant with no conditions takes the permission away.

Checks:

- `access.Authorize` and `user.Can` stay the coarse gate: they pass when the person holds the permission for at least some records.
- `access.AuthorizeRecord(ctx, user, permission, access.Record{"client_id": ticket.ClientID, "assignee_id": ticket.AssigneeID})` checks one record, and answers `404` when it's outside the person's grants.
- `access.Scope[T](ctx, user, permission, resource)` returns a query scope with the same rules, for index pages, search, dashboard widgets, exports, and list tools. Pass it to `model.Query[T]().Scope(...)`. A list that skips it shows records a check would refuse, so scope every list.

A module describes what its conditions can test with `Resources()`, returning an `access.Resource` per kind of record: its `Type` and the column each attribute reads. Set `Resource` on each `core.Permission` that guards that kind of record. A condition on an attribute the resource doesn't map fails closed: an allow grant with one matches nothing, and a deny grant with one hides everything. Name the client column `client_id` wherever a record belongs to a client, so one condition on `record.client_id` covers every module.

### Assigned clients

Staff are assigned to clients on the client page (or with the `clients_assign_staff` tool), and an assignment covers the client's sub-brands. Conditions read the list as `subject.assigned_client_ids`. The Roles page offers each permission whose `Resource` is set a scope: **All clients** (a plain grant) or **Assigned clients**, which stores:

```json
{"attribute": "record.client_id", "op": "in", "value": "$subject.assigned_client_ids"}
```

A grant whose conditions match neither shows as **Custom conditions**, and saving the role leaves it as it is. Set `Resource` on a permission only once the module checks records with `access.AuthorizeRecord` and scopes its lists with `access.Scope`; until then the Roles page doesn't offer a scope for it, because `user.Can` alone would still let the person see every record. For lists of records that belong to a client, `access.ClientOwned` maps `client_id` and nothing else.

### Portal permissions

Contacts hold portal grants the same way staff hold role grants. `PortalPermissions()` declares the module's portal areas, each a key such as `support.portal.tickets`; put the same key on the matching `PortalNavigation()` entries. A key with no saved row grants every contact their own client (`record.client_id eq $subject.client_id`). Settings > Portal access stores presets that add `subject.is_billing` or `subject.is_primary`, or widen the client to `$subject.client_ids` (the client and its sub-brands).

Portal handlers find the client with `access.PortalClient(ctx, user, key)`, scope lists with `access.Scope`, and load single records with `access.AuthorizeRecord`. A module whose activity should leave the portal home when its area is hidden implements `core.PortalActivity`.

## Sidebar

`Navigation()` returns the module's staff sidebar entries and `PortalNavigation()` its client portal entries. Give each staff entry:

- a `Group`: `core.NavWork` (clients and the work done for them), `core.NavServices` (what you look after for clients, such as websites, domains, and accounts), `core.NavSales` (proposals, quotes, contracts, invoices), `core.NavAutomation` (agents and automations), or `core.NavAdmin` (running the installation). A group of your own, such as `core.NavGroup("Inventory")`, shows after Automation and before Admin. Leave `Group` empty in `PortalNavigation`, which has no headings.
- an `Icon`, named from the list in `resources/js/lib/icons.ts` (Lucide names such as `life-buoy`). Add the icon there if your module needs another; an unknown name draws a dot.
- an `Order` within the group, lower first. Core and the bundled modules use multiples of 10, so a new entry can sit between them.

```go
func (*Support) Navigation() []core.NavItem {
	return []core.NavItem{{Label: "Tickets", Href: "/tickets", Group: core.NavWork, Icon: "life-buoy", Order: 20, Permission: viewTickets}}
}
```

Each person can pin sidebar pages. Pins show at the top of the sidebar, and on phones the bottom tab bar holds the first three after Dashboard or Home. A pin only stores the entry's `Href`, so keep hrefs stable once released.

## Search

Staff open the command palette with Ctrl+K or ⌘K, or the search button in the sidebar and on phones. It lists sidebar pages and, as they type, records from every module's `Search()`. Return a `search.Source` from `tradehall/core/search` with the `Permission` needed to see results and a `Find` function that matches the query, with `search.Pattern(query)` for a case-insensitive `WhereLike`, and returns at most `search.Limit` results. Each `search.Result` has a `Kind` ("Ticket"), which groups results, a `Title`, a short `Detail` such as the client's name, and the `Href` to open. Keep `Find` to one indexed query: it runs on every keystroke after a short pause. `modules/support/search.go` is the example.

Quick actions start something new from the palette or a keyboard shortcut. Return `core.QuickAction`s from `QuickActions()` with a stable `Key` such as `invoices.create` (users' custom shortcuts are saved against it), a `Label` ("New invoice"), the `Href` of the page that starts it, an `Icon` from `resources/js/lib/icons.ts`, and the `Permission` needed to see it. Every quick action gets a shortcut users can set in Settings > Keyboard shortcuts ([Themes and keyboard shortcuts](themes-and-shortcuts.md)).

## Welcome tour

New staff get a tour on their first sign-in, with a stop on each page in their sidebar. Return `core.TourStep`s from `Tour()` for the module's staff pages and from `PortalTour()` for its portal pages: a `Key` prefixed with the module's ID (`support.tickets`), a `Title`, a `Body` of two or three plain sentences on what the page is for, an optional `Try` with one thing to do there, and the `Href` of the sidebar entry. The tour shows a step only to people who have that entry in their sidebar, in sidebar order, so permissions and a `NavItem`'s `Check` apply on their own. `modules/support/tour.go` is the example.

## Background runs

A module whose work runs in the background, such as automation or agent runs, offers it to the monitoring page with `Runs()`, returning a `runs.Source` from `tradehall/core/runs`. `List` and `Counts` read the module's own table; `Retry` and `Cancel` change it through the module's own functions, and each run says whether it `CanRetry` (only when running it again can't repeat something it already did) and `CanCancel`. List the queue jobs that carry the runs in `JobNames`, so the queue page sends people to the run instead of deleting its job. Queued jobs and scheduled tasks show on the page without any of this.

## Settings

A module adds pages under Settings with `Settings()`. Pick the group the page belongs in: `core.Account` for the user's own preferences, `core.Team` for logins and access, `core.Workspace` for how the business looks and what its records hold, `core.Services` for how the module's work runs (invoice reminders, plans, booking), `core.Connections` for outside services and secrets, or `core.System` for storage, backups, and monitoring. A group of your own sits before System. Guard every page outside the account group with a permission. Account sections without a permission show to client contacts too, unless you set `StaffOnly`. MCP's AI connections page is the example.

Add `Keywords` with the words people would search for that aren't in the label or description, such as the services a page connects; the settings search box and the Ctrl+K palette both match them. To put a page in tabs beside another instead of in the menu, set `Parent` to the other page's `Href` (Theme and Custom code are tabs of Branding). `SettingsLayout` draws the tabs, and `Tab` names the parent's own tab when its menu label is too long for one. A tab whose parent the user can't open takes the parent's place in the menu.

Register the routes yourself under `/settings/<module>`, and render the page with `@/layouts/SettingsLayout`, which draws the settings menu beside the page on wide screens and a link back to it on phones. To store values an admin changes at runtime, use `settings.Get`, `settings.Put`, and `settings.Forget` from `tradehall/core/settings` with keys named `<module>.<thing>`, rather than a table of your own. A secret such as an API key belongs on an integration card (below), encrypted with `crypt.EncryptString` before it's saved, with an environment variable that wins over it.

## Integrations

A module that connects to an outside service adds a card to Settings > Integrations with `Integrations()`, returning `integrations.Integration`s from `tradehall/core/integrations`. Give each a stable `Key`, the `Fields` the owner fills in (`integrations.Secret` fields are never sent back to the page), short `Guide` steps, the `EnvVar` that overrides it, and four functions: `Status` reads what's connected, `Connect` checks the values with the service, sets up its webhooks, and saves, `Test` checks the saved connection, and `Disconnect` undoes `Connect`. Return `integrations.Refuse(field, message)` to show an error under a field, and `integrations.ErrFromEnv` when the environment locks the card. Core logs every connect, test, and disconnect. Keep the settings with `settings.Put`, encrypting secrets, and read them where the module needs them, environment first. `modules/agents/integration.go` is the smallest example, and `modules/stripe/integration.go` sets up a webhook.

A card for a service whose connections need a page of their own, like Cloudflare's several tokens, sets `ManageHref` and `ManageLabel` instead of `Fields`, `Connect`, and `Disconnect`, and the card links there.

## Website panels

A module adds a section to every website's page by implementing `websites.PanelProvider`: `WebsitePanels()` returns `websites.Panel`s, each with a `Key`, `Title`, `Order` (Cloudflare traffic is 10), and a `Load` function that gets the signed-in user and the website and returns `*websites.PanelData` (a row of `Stat`s with a `Tone`, a list of `Row`s, a note, and a link) or nil to stay hidden. Set `Portal` to show it to clients too; `Load` then runs for contacts, so return only what a client may see when `user.ClientID` is set. Panels also come back from `websites_get`. A panel that fails is logged and left out. `modules/cloudflare/panels.go` is the example.

A module adds a section to every client's monthly report by implementing `reports.SectionProvider`: `ReportSections()` returns `reports.Section`s, each with a `Key`, `Title`, `Order` (support 10, websites 20, Microsoft 365 30, Google Workspace 35, equipment 40, hours 50), and a `Load` function that gets the client ID and the `reports.Period` and returns `*reports.SectionData` or nil to stay out. Everything it returns is sent to the client. See [Client reports](client-reports.md).

Encrypted values in core settings are re-encrypted by `secrets:reencrypt` after a key rotation without help. A module that keeps encrypted values in its own columns lists them in `EncryptedColumns()`.

## Branding

Anything a client sees should read the business's name, logo, colour, and support contacts from `branding.Current(ctx)`, not from `APP_NAME`, so installations can white-label Tradehall. Pages get it as the shared `brand` prop. Show the logo with `BrandLogo` (`@/components/BrandLogo`), which switches to the dark mode logo in dark mode. Emails that render `mail::layout` pick up the logo, name, primary colour, and footer on their own.

The owner styles every page in Settings > Theme, which sets the shadcn/ui theme tokens for light and dark mode. So style pages only with token classes (`bg-background`, `bg-card`, `text-foreground`, `text-muted-foreground`, `border-border`, `bg-primary`, `text-primary`, `text-destructive`, `bg-success/15`, `bg-warning/10`, `bg-info/10`, `bg-sidebar`), never palette classes like `text-stone-500` or `bg-white`, which ignore the theme and break dark mode. `node bin/theme-tokens.mjs <files>` rewrites the old palette classes in a page for you.

Link previews and search engines read the HTML the server sends and never run a page's script, so a React `<Head title>` doesn't reach them. Every page's server HTML already has the business's name as its title and site name. A page people open without signing in, such as a public form, also calls `branding.PageHead(r, title, description)` before it renders, with the same title its `PublicPage` shows and a plain description (`markdown.Plain` turns a Markdown intro into one). A route whose address holds a token gets `.WithHead(head.Head{Robots: "noindex, nofollow"})` so it stays out of search results.

Settings > Custom code (permission `branding.code`) adds the owner's CSS and scripts to the head and end of body of portal and login pages, and markup slots above and below portal pages and under the login form. `TRADEHALL_SAFE_MODE=true` turns all of it off.

## Payment providers

A payment provider is a module that adds `InvoiceActions`, buttons on an unpaid invoice in the client portal. Each button posts to the provider's own route, with `{invoice}` replaced by the invoice's ID. When the money arrives, the provider calls `invoicing.MarkPaid`, which records the balance as an online payment, fires `PaymentRecorded` and `InvoicePaid`, and does nothing if the invoice is already paid, so call it from both a return page and a webhook. Payments staff record by hand (checks, cash, bank transfers, partial or in full) go through `invoicing.RecordPayment`, and only the one that clears the balance fires `InvoicePaid`. `modules/stripe` is the example.

A provider that also sends invoices, such as Stripe Invoicing, implements `invoicing.Courier` so invoicing skips its own invoice and receipt emails, and stores the PDF and any tax it calculated with `invoicing.AttachDocument`. The invoice pages then link to the provider's PDF and show tax and amount due. [Finance on Stripe](stripe.md) describes the split.

## Tools for AI agents and MCP clients

A module offers actions to AI through `Tools()`. The same list backs the MCP server (`modules/mcp`), where Claude or another MCP client works as a signed-in staff member, and the agents module (`modules/agents`), where each agent works as its own staff account. Write each tool once and both get it.

```go
func (*Timesheets) Tools() []tools.Tool {
	return []tools.Tool{{
		Name:        "timesheets_log_time", // prefixed with the module ID, snake_case, 64 characters at most
		Module:      "timesheets",
		Title:       "Log time",
		Description: "Log hours worked for a client...", // written for the model that calls it
		Schema:      map[string]any{"type": "object", "properties": map[string]any{ /* ... */ }},
		Permission:  "timesheets.time.log",
		Effect:      tools.Write, // Read, or Write for anything that changes data
		Run:         logTool,
	}}
}
```

- Name a tool `<module>_<verb>` when it acts on the module's own record (`contracts_send`, `domains_list`), and `<module>_<verb>_<noun>` for anything else (`invoicing_send_quote`, `contracts_list_templates`). Owners save tool names on agents and in scripts, so a rename needs an entry in `tools.Renamed`, which a migration applies to saved agents and scripts.
- `Run` gets a context and an `Invocation` with the calling `User` and the JSON arguments. Read them with `tools.Input[T](call)`.
- Return a value that encodes as JSON, or an error from `tools.InvalidInput`, `tools.NotFound`, or `tools.Denied`. The error reaches the model as a tool error it can read and correct, so write messages for it: "due_on can't be in the past."
- The registry checks `Permission` before `Run`, and only staff ever get tools. Check record-level rules inside `Run`, as a handler would.
- Call the module's own domain functions so events, activity, and email happen as they do from the UI.
- Mark a tool `tools.Write` if it changes anything. Agents can be set to hold write tools for a person's approval.
- Ship a feature's tools with the feature. Anything staff can do in the UI, an assistant should be able to do through a tool, so people can run the business from Claude. `tests/feature/tool_coverage_test.go` lists every staff route that changes something against the tools that do the same (`toolsFor`), and fails on a new route missing from it. Add your tools there, or, for the few actions that should stay with a person (deleting, approving an agent's action, operating the server), say why in `withoutTools`. Give a module that adds a record type tools to list, read, create, and change it, not only the one action you needed first.
- Say in the description when a tool emails, texts, or invoices a client, or makes something visible in their portal, and ask the model to confirm with the user first, as `invoicing_create_invoice` and `support_reply` do. MCP clients show that to the person before running the tool.

## Dashboard widgets

The staff dashboard is built from `Dashboard()`. Return one or more `dashboard.Source`s, each with an `Order` (core's unbilled-work stat is 25; support 10, security reports 12, booking 14, leads 15, invoicing 20, agreements 22, projects 30, forms 35, websites 36, domains 37, Microsoft 365, Google Workspace, and 1Password 38, assets 39, timesheets 40, client reports 41, agents 50), the `Permission` a user needs to see it, and a `Load` function that gets the signed-in user and returns widgets:

- `dashboard.Count`, `dashboard.MoneyStat`, or `dashboard.HoursStat` for a headline number, with `.WithDetail(..)` for one line under it, `.WithHref(..)` to link the card, and `.AttentionIf(..)` when someone should act on it.
- `dashboard.NewList(title, emptyText, items)` for up to five records to act on, each a `dashboard.NewItem(title, detail, href)` with an optional `.WithBadge(..)`. Add `.WithHref(..)` for "View all".

Keep loads quick: they run on every dashboard visit. Show only what a person can act on from the dashboard or one click away. A source that fails is logged and left out, so it can't take the dashboard down. `modules/support/dashboard.go` is a short example.

## Live updates

A page that shows something that changes on its own, such as a reply arriving or a job finishing, should update without a reload. Dispatch a `broadcast.Event` when it changes, say who may follow its channels in `LiveChannels()`, and make the page's props follow it with `live.Prop`. See [Live updates](live-updates.md).

## Catalog events for automations

The event catalog (`tradehall/core/catalog`) is how anything outside a module learns that something happened: automations today, and outgoing webhooks and the REST API later. Unlike signals, catalog events cover every change, including ones staff, agents, and automations make.

- List the events a module publishes in `Events()`, each a `catalog.Kind` with a `Key` of `<module>.<thing>_<past tense verb>` (such as `invoicing.invoice_paid`), a `Label`, a `Description`, and an `Example` payload. Keys never change once released, since owners' scripts depend on them. The example is what the script editor shows, what dry runs replay when nothing real has happened yet, and what the drafting agent reads.
- Publish with `catalog.Publish(ctx, key, clientID, data)`, from a listener of your module's own typed event so every path fires it. Put JSON-ready records in `data` named by kind (`{"invoice": invoice}`). Automations add `key`, `occurred_at`, and `client` before a script sees it.
- Pass the `ctx` you were given. A context from an automation run carries the automation's account, which keeps an automation from triggering itself and stops chains between automations.

`modules/invoicing/catalog.go` is the example.

## Custom fields

The owner adds custom fields to record types in Settings > Custom fields ([Custom fields](custom-fields.md)). Core stores the definitions and values, so a module adds no columns. To let the owner add fields to a module's records, return `fields.Entity`s from `CustomFields()` (from `tradehall/core/fields`):

```go
func (*Support) CustomFields() []fields.Entity {
	return []fields.Entity{{
		Key: "ticket", Label: "Tickets", Module: "support", Table: "tickets",
		ViewPermission: viewTickets, EditPermission: manageTickets, Portal: true,
		Find: fields.FindModel(func(ticket Ticket) *int64 { return &ticket.ClientID }),
	}}
}
```

Make `Key` the record's name in your catalog payloads (`{"ticket": ticket}`), so automations see its `custom_fields`. Then:

- **Record page.** Pass `fields.PanelFor(r, user, "ticket", ticket.ID)` as the `custom_fields` prop and render `<CustomFieldsPanel panel={custom_fields} />` from `@/components/CustomFields`. It saves through core's `PUT /custom-fields/{entity}/{record}`, which checks `EditPermission` and fires `core.custom_fields_changed`.
- **List.** Read `fields.ListFrom(r.URL.Query())`, narrow the query with `fields.Apply` before your own `OrderBy`, and pass `fields.ListPageFor` as `custom_fields`. Render `<CustomFieldFilters list={custom_fields} />` above the table and spread `listColumns(custom_fields)` into its headers and rows.
- **Portal page.** Pass `fields.PortalPanelFor(r, "ticket", ticket.ID)` and render `<PortalCustomFields panel={custom_fields} />`. It holds only the fields marked for clients.
- **Deleting a record.** Call `fields.Forget(ctx, "ticket", id)`.

The `custom_fields_*` tools already cover every registered record type, so a module writes no field tools of its own.

## Intake forms

A request from the forms module can be attached to a module's record, fill the record's own fields from answers, and create a record when a client submits a form, such as a new project request. Implement `FormTargets() []forms.Target` (from `tradehall/modules/forms`) and return the record's `Kind`, which should match its custom fields entity, the own `Fields` answers may fill, and `Choices`, `Find`, `Apply`, and `Create` functions that use your module's own code. `Apply` and `Create` run inside the submission's transaction. List a record's forms on its pages with `forms.ForRecord(ctx, kind, id)`. `modules/projects/intake.go` is the example.

## Signals for agents

A signal is a moment agents can act on, such as `support.ticket_opened`. List the ones a module sends in `Signals()` so the agent form offers them, and send them with `signals.Send(ctx, key, clientID, summary, data)`, usually from a listener of the module's own event. The summary becomes the agent's task, so write it in plain language with the client's own words, and put record IDs in `data`. Don't signal for actions staff or agents took, or an agent can trigger itself.

Every signal also notifies staff phones (see [Phone notifications](notifications.md)). Give each `signals.Kind` a `Path`, the staff page it's about with `{key}` filled from `data` (such as `/tickets/{ticket_id}`), and the `Permission` that page needs, so only people who can open it hear about it. Set `Quiet` on reminders that email already covers, such as a renewal coming up, so they start off.

## Notifications

For a moment that should reach staff phones but isn't something agents act on, such as an agent waiting for approval, list a `notify.Kind` in `Notifications()` and send it with `notify.Send(ctx, notify.Note{Kind, Title, Body, Path, ClientID})` from `tradehall/core/notify`. Set `UserIDs` to reach only certain people. Keep the title to a few words, such as the client's name, and the body to a sentence or two. `modules/agents/notify.go` is the example.

## Events

Modules talk to each other through events, never through each other's tables. A module exports its event types and dispatches them with `event.Dispatch` from its domain functions, not its handlers, so every path that changes the data fires them:

| Module | Events |
| --- | --- |
| Invoicing | `invoicing.InvoiceIssued`, `invoicing.InvoicePaid`, `invoicing.InvoiceVoided`, `invoicing.QuoteSent`, `invoicing.QuoteAccepted`, `invoicing.QuoteDeclined` |
| Support | `support.TicketOpened`, `support.TicketReplied` (not fired for internal notes) |
| Contracts | `contracts.ContractSent`, `contracts.ContractSigned`, `contracts.ContractDeclined` |
| Agents | `agents.RunFinished`, `agents.ActionsRequested` (a chat run paused for approval), `agents.ActionDecided` |
| Proposals | `proposals.ProposalSent`, `proposals.ProposalAccepted` (with the signed contract and the issued invoice), `proposals.ProposalDeclined` |
| Projects | `projects.CommentPosted` (internal notes included; check `Comment.Internal`) |
| Forms | `forms.RequestSent`, `forms.FormSubmitted` (with `Created` when the submission made its record), `forms.InquiryReceived` (a public form, with the lead it's on) |
| Booking | `booking.AppointmentBooked` (with `Moved` set to the old start when it was moved), `booking.AppointmentCancelled` (with `ByStaff`) |
| Leads | `leads.LeadCreated`, `leads.LeadMoved` (with the stage it left), `leads.LeadConverted` (with the client) |
| Domains | `domains.DomainFound`, `domains.DomainChanged`, `domains.DomainExpiring`, `domains.DomainExpired`, `domains.DomainRenewed`, `domains.DomainAssigned` |
| Cloudflare | `cloudflare.ConnectionAdded`, `cloudflare.ConnectionChanged` |
| Websites | `websites.WebsiteAdded`, `websites.WebsiteDown`, `websites.WebsiteUp`, `websites.CertificateExpiring`, `websites.ChangeRequested`, `websites.ChangeQuoted`, `websites.ChangeStarted`, `websites.PreviewShared`, `websites.ChangeApproved`, `websites.RevisionsRequested`, `websites.ChangeLive`, `websites.ChangeCommented`, `websites.ChangeCancelled` |

To react to another module's event, import its package and register a listener in `Register`. Projects does this to mark milestones paid when their invoice is paid:

```go
app.Listeners(laravel.Listen(markMilestonesPaid))

func markMilestonesPaid(ctx context.Context, e invoicing.InvoicePaid) error {
	return MarkPaid(ctx, e.Invoice.Number)
}
```

Importing another module makes that module required, so only do it when your module has no reason to exist without it.

Events dispatched inside a database transaction run their listeners after it commits. Queue slow or fallible work such as email (`mail.To(..).Queue(..)`) rather than sending it inline.

## Email, printable pages, and schedules

- **Email.** Write a mailable whose view lives in your package's `resources/views/mail/`. Embed the views with `//go:embed resources/views`, register them with `app.Views("<id>", ...)`, and name the view `<id>::mail.<name>`. Mail views are `html/template` files that start with `{{template "mail::layout" .}}` and fill `{{define "content"}}`. `models.Recipients(ctx, clientID)` gives the addresses for a client: its active portal users, else its primary contact, else the client's own email. Use `models.BillingRecipients` for invoices and other billing email: the client's billing contacts, then its parent's when it's a sub-brand, then `Recipients`. See [Clients, contacts, and sub-brands](clients-and-contacts.md).
- **Standalone pages.** For something that isn't an Inertia page, such as invoicing's print view, return `web.View("<id>::<name>", data)`.
- **Schedules.** Write a console command, register it with `app.Commands`, and schedule it with `app.Schedule`, such as invoicing's daily `invoicing:recur` at 06:00. Keep the work in a plain exported function so tests call it directly, as `invoicing.IssueDue` does.

## Pages

Pages are React components rendered through Inertia. Put them in `modules/<id>/resources/js/pages/<Name>/`, and render them by that path, such as `inertia.Render("Timesheets/ClientTab", ...)`. The app's Vite build finds module pages on its own.

Import the shared building blocks with the `@/` alias:

- `@/layouts/AppLayout` for a normal page, or `@/layouts/ClientLayout` for a client tab (it draws the client header and every module's tabs).
- `@/components/ui` for panels, tables, buttons, fields, and badges. These are shadcn/ui components (`Button`, `Input`, `Select`, `Textarea`, `Card`, `Badge`, table parts) plus `PageHeader`, `Panel`, `Field`, `Table`, and `Cell`. To put `Field`s side by side, align the row to the top (`items-start`, never `items-end`) and give a button or checkbox in the row `field-offset` (with the row's breakpoint, such as `sm:field-offset`), so it lines up with the inputs however many hint or error lines a field has.
- `@/lib/format` for money and dates.

### Lists

Every list page uses `DataTable` from `@/components/DataTable`, which draws a search box, filters (dropdowns, or tabs with counts for a list's main views), sortable headers, a "..." actions menu on each row, and a pager. It filters, sorts, and pages on the server: it only writes the query string (`q`, each filter's key, `sort`, `direction`, `page`), so a filtered list can be bookmarked.

On the server, describe what the list can do with a `lists.Spec` (`core/lists`) and read a page with `lists.Get(r, query, spec)`, which returns the rows and the `list` prop the table needs. Give every sort key a column or SQL expression, and every filter its options and an `Apply` that narrows the query; values that aren't one of the options are ignored. A list with custom fields applies `fields.Apply` to the query first and passes its `fields.ListPageFor` page to `DataTable` as `customFields`, so the fields marked "Show in lists" become sortable columns and their filters join the others. `lists.Apply` gives an export the same rows the page shows.

Row actions are `MenuItem`s (`@/components/ui/menu`): a link, a request (`method` and `href`, sent with Inertia), or a callback. A request that's hard to take back gets `confirm`, which asks in a dialog first. A new action that changes something needs a route and an AI tool like any other (see "Tools for AI agents and MCP clients").

Known gap: Laravel for Go's `AssertInertia` checks that the page file exists in `resources/js/pages`, so tests check module pages with `tests.Page(res, "Component")`, which compares the component name only. A module published in its own repository will also need a step that copies its pages into the app's build. Both are fine for modules that live in this repository.

## Tests

Feature tests live in `tests/feature`, because they need the whole application. `tests` has helpers: `tests.New(t)`, `tests.Owner(c)`, `tests.StaffWith(c, "perm")`, `tests.Client(c)`, and `tests.ContactOf(c, client)`. Fake the Claude API, Stripe, and GitHub with `httpclienttest.New(c)`. Cover the unauthenticated, forbidden, invalid, and happy paths for each route.
