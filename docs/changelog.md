# Changelog

What changed in each release, for the people running Tradehall. Each section opens that release's notes on GitHub and under Settings > About and updates.

## 0.13.0

Talk with clients outside tickets, and keep their billing addresses. A client's Texts tab becomes Messages, where staff email or text a contact and the answers come back to the same conversation. Clients now have a billing address, which goes on printed invoices and to Stripe for sales tax.

### New

- **Messages.** Under a client's Support tabs, **Send a message** emails or texts one of their contacts, starting on the contact's preferred channel and saying why a channel is off (no address, a bounce, no mobile, a STOP reply, or Twilio not connected). The client sees an ordinary email from the staff member, signed with your business name, or an ordinary text. Their answer joins the same conversation, unread until someone opens it, and the staff member who last wrote gets an email they can answer from and a phone notification. **Make a ticket** turns an answered conversation into a ticket with the conversation so far as an internal note. Emails are tracked like ticket replies, so delivered, opened, and bounced show under each one. Answers only come back once [email-to-ticket](email-to-ticket.md) is set up; until then they go to your sending address and the form says so. `support_list_messages`, `support_get_email_thread`, `support_send_message`, `support_reply_email`, and `support_open_ticket_from_email` let Claude do the same, and the ones that send ask the model to check the wording with you first. See [Messages](messages.md).
- **Billing addresses.** Add a client's street, city, state, postal code, and two-letter country when you add or edit them. It shows on the client page and under the client's name on printed invoices and quotes. A sub-brand without its own address is billed at its main client's. Tradehall sends the address to the client's Stripe customer when it creates one and whenever the client is saved, so Stripe Tax can work out sales tax. `clients_create` and `clients_update` take `address`, and `clients_get` returns `billing_address`. See [Clients and contacts](clients-and-contacts.md#billing-address) and [Stripe](stripe.md).

### Changed

- **Texts tab is now Messages.** Texts with a contact work as before, beside email conversations. Old links to a client's Texts tab open Messages.

### After you update

- If you use Stripe Tax, add each client's billing address in Tradehall. Saving a client with an address replaces the one on its Stripe customer, so keep addresses in Tradehall from now on. A client with no address in Tradehall keeps the one Stripe has.
- For clients' answers to come back, set up [email-to-ticket](email-to-ticket.md) if you haven't: `SUPPORT_INBOUND_ADDRESS` plus the webhook or IMAP. The phone notification for answers starts on for staff who already get notifications; turn it off under Settings > Notifications if you don't want it.

## 0.12.1

Links to your Tradehall now preview with your business name.

### Fixed

- **Page titles and link previews.** Every page used to reach the browser titled "Tradehall", so a login link, public form, or booking page shared by text, email, or chat previewed as "Tradehall" instead of your business. Every page now starts with the name under Settings > Branding, and the login page, public forms, and booking pages carry their own title and description for previews and search engines. Password reset, invitation, two-factor, setup, booking manage links, and error pages ask search engines to leave them out. Titles in the browser tab look the same as before.

## 0.12.0

Forms can now be public. Link one from your website, and each person who fills it in becomes a lead. If you publish software, security reports can now come in by email and stay private. Unbilled work also gets its own page, and you can cap the markup on domain renewals.

### New

- **Public forms.** Give a form a public address under Forms and anyone can fill it in without signing in, at `/inquire/` followed by the name you pick. Each one is saved as a lead with the answers, or as a note on the open lead with the same email, and Tradehall emails the address you choose. A hidden field and a limit of five an hour from one address keep spam down. `forms_create` and `forms_update` let Claude build and change forms. Forms you already have stay private. See [Intake forms](intake-forms.md).
- **Security reports.** Email sent to an address such as `security@example.com` can now land in Tradehall as a private report, apart from client tickets. You can give each one a product and severity, keep notes, and follow it through to fixed. Only owners see reports until you give another role access, and notifications mention just the report's number. Nothing comes in until you connect the address through Cloudflare, and the guide walks you through it. Tradehall doesn't reply to the reporter or scan files for viruses. `security_list`, `security_get`, `security_update`, and `security_add_note` let Claude help, and an agent only gets them if you tick them. See [Security reports](security-reports.md).
- **Unbilled work.** Invoices > Unbilled work lists each client's waiting work, largest total first, and the dashboard number now opens it. Invoicing a client from there starts with a filled-in invoice you can edit, and work can't be billed twice. `invoicing_list_unbilled` and `invoicing_invoice_unbilled` do the same for Claude.
- **Cap on domain markup.** Settings > Domains has a "Most markup a year" amount, so a percentage markup doesn't overcharge for an expensive domain. Blank means no cap. `domains_set_billing` sets how one domain is billed. See [Domains](domains.md).
- **Counts on tabs.** When a sidebar entry shows a count, the tab that holds those records shows it too. Back office, Websites, and Website changes counts now update while the page is open.

### Fixed

- **Booking limit.** The public booking page was meant to take at most five bookings an hour from one address, but never counted them. Now it does.
- **Field icons.** Icons inside form fields are spaced evenly.

### Changed

- **Brand guidelines.** The docs site has the Tradehall logo files and how to use them.
- **Hosted demo.** The public demo is gone. You can still run [demo mode](demo.md) yourself.

## 0.11.0

Tradehall reaches you on your phone. It installs as a Home Screen app and sends notifications when a client needs you, open pages update on their own, and urgent problems can page a phone that rings through Do Not Disturb.

### New

- **Phone notifications.** Each staff member turns them on under Settings > Notifications on every phone, tablet, or browser they want them on, and picks what they hear about: new tickets and client replies, payments, signed contracts, accepted quotes and proposals, forms, bookings, website changes, a site going down, an agent asking for approval, and more. Reminders that email already covers start off. Tapping one opens its page. Tradehall sends them with Web Push and its own key, so there's no outside account. On an iPhone, add Tradehall to the Home Screen from Safari first, and if it was already there, remove the old icon and add it again. Five tools let Claude and agents change your choices, send a test, or send staff a note. See [Phone notifications](notifications.md).
- **Install as an app.** Tradehall has a web app manifest and icons, so phones and computers can install it and open it full screen.
- **Live updates.** Tickets, texts, calls, agents and their runs, chat, monitoring, and sidebar badges update while the page is open, without a reload, and anything new flashes briefly. See [Live updates](live-updates.md).
- **Page a phone for urgent problems.** Connect Pushover under Settings > Integrations and a failed backup or a backed-up queue pages your phone with an emergency alert that repeats until acknowledged. Settings > Monitoring can also ping an outside watchdog, such as Healthchecks.io, after each check, so you hear when Tradehall itself stops. `monitoring_status` and `monitoring_test_page` do the same for Claude. See [Monitoring](monitoring.md).

### Changed

- **README.** Leads with a screenshot and a summary of what Tradehall does and how it's built.
- **Dependencies.** Current frontend types and Pages actions.

## 0.10.1

The phone menu holds still.

### Fixed

- **Scrolling with the phone menu open.** Scrolling the menu past its end, or swiping on its header or the dimmed page, scrolled the page behind it. On iPhones that also slid Safari's toolbar, which could leave the bottom tab bar halfway up the screen. The page behind the menu, dialogs, and the attachment viewer now stays put while they're open.

## 0.10.0

The hardening release on the way to 1.0. Tradehall keeps an audit log of sensitive changes, staff can sign in with Pocket ID or another OpenID Connect provider, and the public endpoints that had no rate limit now do. Outbound requests stay on the public internet, and the code is checked for known vulnerabilities on every change. The client page, sidebar, dashboard, and portal home are easier to find your way around, and every staff list fits on a phone.

### New

- **Audit log.** Settings > System > Audit log records who changed what, how (web, MCP client, agent, automation, or Tradehall itself), and when: settings pages, integrations, people and roles, portal views, archived clients, issued and voided invoices, payments recorded by hand, contracts sent and withdrawn, agent approvals, and every write tool call from Claude, agents, and automations. Secrets are never written to it. Filter by kind, who, client, and date; `audit_list` does the same for Claude. Entries are kept for a year by default. See [Audit log](audit-log.md).
- **Single sign-on.** Staff can sign in with Pocket ID, Google, Microsoft, or another OpenID Connect provider from a button on the login page. Connect it under Settings > Integrations. It only signs in people who already have a staff account, and Tradehall's two-factor is still asked unless you mark the provider as handling it. Settings > Users can unlink a person. See [Single sign-on](single-sign-on.md).
- **Client page groups.** The client page's tabs sit under Overview, Support, Work, Services, and Billing, with the group's tabs in a row beneath. Each tab shows a count, empty optional tabs fold behind "+N empty", and Overview has an "At a glance" card per group, such as "1 waiting for a signature". Shopify gets a client tab under Services.
- **Arrange your dashboard and sidebar.** Arrange on the dashboard moves and hides numbers and lists, and "Arrange the sidebar" moves headings and pages and hides pages. Both are per person. Hidden pages still open from search, shortcuts, and links.
- **Sidebar Services group.** Websites, website changes, Microsoft 365, Google Workspace, 1Password, Assets, Shopify, and Domains move from Work to a new Services group. Group headings fold away, and a folded group shows its badge total.
- **Waiting on you in the portal.** The portal home leads with what a client needs to do: invoices to pay (overdue first), quotes and proposals to review, contracts to sign, forms to fill in, and website changes to approve.
- **Lists on phones.** Staff lists show each row as a card on phones, with a Sort by menu and row actions kept, and status tabs scroll on one line.
- **Shorter welcome tour.** Staff pages fold into one stop per sidebar heading, so an owner's tour has 9 stops instead of about 30.
- **Rate limits.** Forgot password, password reset, `/mcp`, wrong MCP tokens, and OAuth client registration and tokens are limited per address, and each email address gets at most three reset links an hour. Past 15 texts from one number in 10 minutes, the rest are kept but open no ticket and get no reply or screening, so a runaway sender can't run up Twilio or Claude costs. STOP and HELP always work. See [Connecting Claude with MCP](ai-and-mcp.md#connecting-claude-with-mcp) and [How texts are routed](text-messages.md#how-texts-are-routed).
- **Outbound requests stay on the public internet.** Booking calendar feeds, MCP client documents, website checks, and automation fetches refuse loopback, private, and cloud metadata addresses, checked after DNS. A website on a private address now fails its check with "Tradehall only checks websites on the public internet."
- **Security headers.** HTTPS responses send `Strict-Transport-Security` for a year (without subdomains), and every response sends `Referrer-Policy: strict-origin-when-cross-origin`.
- **Security policy and vulnerability checks.** `SECURITY.md` explains how to report a vulnerability privately and how fast we answer. Every change is checked with `govulncheck` and `npm audit`, and Dependabot proposes dependency updates weekly.
- **Restore drill.** A runbook for checking that a backup restores without touching production, with the first timed results. See [Restore drill](restore-drill.md).

### Changed

- **Laravel for Go v0.3.0.** Sessions and remember-me cookies carry over. A form whose session expired goes back to the form with "The page expired. Please try again." instead of an error page.
- **Settings moves.** Calendars is now a tab of Settings > Booking, and Phone calls a tab of Settings > Integrations.
- **One tab style.** The client page, Settings, Monitoring, and Back office share the same underline tabs; a row too wide for the screen fades at its edge and keeps the current tab in view.
- **Dependencies.** Inertia 3.11, React 19.3, TypeScript 7, and current Go, site, and Actions dependencies, including golang.org/x/net 0.64.0 for GO-2026-7051 (international domain names in email addresses).

### Fixed

- **Client tabs** no longer run off the side of the page on desktop or phone.
- **Invoices, quotes, proposals, and contracts lists** fit on phones: the client shows under the number.
- **Unbilled work** on a client's Invoices tab names the module, such as Timesheets, instead of its ID.

### After you update

1. **Audit log.** Owners can open it under Settings > System > Audit log. Give `system.audit` to any other role that should read it under Settings > Roles. Pick how long to keep entries there (90 days to forever; the default is a year).
2. **Single sign-on** (optional). It stays off until you connect a provider under Settings > Integrations > Single sign-on. Register your Tradehall address followed by `/login/sso/callback` as the callback URL at the provider; the card shows the exact address. Each person links on their first sign-in by matching their staff email. See [Setting it up with Pocket ID](single-sign-on.md#setting-it-up-with-pocket-id).
3. **Check `TRUSTED_PROXIES`.** Rate limits count by address. Behind a proxy or load balancer, set `TRUSTED_PROXIES` so each person is counted by their own address rather than the proxy's. Installs from `install.sh`, Coolify, Dokploy, and Fly already set it.
4. **Private addresses.** If a client website, booking calendar feed, or automation fetch points at a private address (a server on your own network), it now fails. Use a public address, or move that check elsewhere. Servers that only reach the internet through an `HTTP_PROXY` can't make these requests.
5. **HTTPS only.** Once a browser has seen Tradehall over HTTPS, it refuses plain HTTP on that address for a year. Setting up by IP over plain HTTP is unaffected.
6. **Arrange.** Try Arrange on the dashboard and "Arrange the sidebar" at the bottom of the sidebar to set up your own view.

### Before you update

- Two migrations run on start: the audit log table and the single sign-on link on staff accounts. Both only add, so rolling back to 0.9.0 works; the audit log stops recording until you roll forward again.

## 0.9.0

Every staff list gets filters, sorting, and row actions, and clients can be archived. Google Workspace and 1Password accounts join Microsoft 365 with seats that bill agreements. Clients can ask for website changes from the portal. Emails about invoices, quotes, proposals, contracts, and ticket replies show when they were opened. Claude's spend is tracked and capped, agents can run every day, and Shopify revenue shares are billed only under a signed contract.

### New

- **Lists you can filter.** Clients, tickets, invoices, quotes, projects, agreements, and about twenty other staff lists share one table: search, filter menus, tabs with counts, sortable columns, paging, and a "..." menu of row actions such as close a ticket, withdraw a quote, sync an account, or call back. Filters stay in the address, so a filtered view can be bookmarked.
- **Archiving clients.** Archive a client from its row or page. Archived clients and their sub-brands leave pickers and the dashboard count and sit under an Archived tab, where Restore brings them back. `clients_archive` and `clients_restore` do the same for Claude and agents. See [Archiving a client](clients-and-contacts.md#archiving-a-client).
- **Client email and phone live on contacts.** The new client form takes a main contact, and a client's email and phone are now its contacts'. Emails go to the primary contact, or the first contact with an email. Invoices, quotes, and contracts print the billing or primary contact. `clients_create` takes `contact`, and `clients_update` no longer takes `email` or `phone`.
- **Google Workspace.** Client Workspace accounts and license subscriptions, with annual renewal reminders. A subscription's seats can set an agreement's user count or add-on, from the next bill. With a Google Cloud service account under Settings > Integrations and domain-wide delegation in each client's Admin console, a daily read-only sync fills in licenses in use, users, and 2-Step Verification. See [Google Workspace](google-workspace.md).
- **1Password.** Client 1Password accounts with seats paid for and cost per seat. An account's seats can set an agreement's user count or add-on, from the next bill, and the page compares what the seats cost with what the client is billed. With an OAuth application in a Business or Enterprise account, a daily read-only sync reads active and suspended users, and can keep seats at the active count. See [1Password](1password.md).
- **Website change requests.** Clients ask for a change under Website changes in the portal. Small changes run on plan hours, so the agreement's included hours cover them first; bigger ones get a quote, and accepting it starts the work. Staff share a preview, the client approves it or asks for revisions, and only an approved change can go live. Ten new tools cover every step but the client's approval. See [Change requests](websites.md#change-requests).
- **Email opens and clicks.** Invoices and their reminders, quotes, proposals, contracts, and emailed ticket replies list each email they sent, whether SendGrid delivered it, and, with tracking on, when it was first opened and clicked. Opens by Apple Mail's privacy protection are shown apart, since they may not mean anyone read it. Sign-in emails are never tracked. Off by default. See [Open and click tracking](sending-email.md#open-and-click-tracking).
- **Claude spend and budgets.** Every Claude call, including the phone attendant and text screening, is priced and shown on the Agents page by agent and feature. Set a monthly budget there: people who manage agents get an email at 80%, and at 100% AI pauses until the 1st (calls are forwarded or take a message, and texts wait unscreened). Each agent can have its own budget under Advanced. Text screening now runs on Claude Haiku 5.5. See [Claude spend and budgets](ai-and-mcp.md#claude-spend-and-budgets).
- **Daily agent runs.** An agent can run every day at a set time with its own task, and its summary is emailed to people who manage agents. Good for a morning digest. See [Daily runs](ai-and-mcp.md#daily-runs).
- **Shopify shares need a signed contract.** Link a store to a contract for the same client; Approve stays off until that contract is signed, while drafts are still worked out each month. When Shopify refuses to read sales for lack of protected customer data access, the store now says how to request it. See [Revenue share](shopify.md#revenue-share).
- **Bank link in Back office** (shipped in 0.8.3, left out of its notes). Link a bank or card account through Stripe Financial Connections under Back office > Bank. Charges sync hourly, file themselves against running costs or by your rules, and the budget page compares budgeted with spent for six months. Live mode needs Financial Connections turned on in Stripe and a publishable key under Settings > Back office. See [Linking a bank](back-office.md#linking-a-bank).

### Fixed

- **Settings > Integrations links.** Hints such as "connect Twilio on Settings > Integrations" on client texts, Microsoft 365, Google Workspace, and other pages now link only for people who can open that page, instead of leading others to a "Forbidden" page.

### After you update

1. **Check roles.** Owners have everything. Give other roles the new permissions they need under Settings > Roles: Google Workspace, 1Password, and website changes (quoting a change also needs invoices, and plan-hours time needs logging time). Portal access has a new Website changes part.
2. **Set a Claude budget.** On the Agents page, set the monthly budget (for example $25 for all of Tradehall's Claude use). Until you do, spend is tracked but not capped.
3. **Ops desk agent** (optional). Create an agent on `claude-haiku-5-5` at low effort, started when a client opens a ticket or replies, and every day at 7:00 with a morning digest task. Give it the read tools, `support_update_ticket`, and `support_reply` waiting for your approval, and its own budget under Advanced.
4. **Phone attendant on Haiku** (optional). If the attendant is on, pick Claude Haiku 5.5 under Settings > Phone calls. It answers sooner and costs a fraction of Opus per call.
5. **Email tracking** (optional). Tick opens, clicks, or both under Settings > Email > Open and click tracking. Tradehall adds Opened and Clicked to the SendGrid webhook it created; if you made the webhook yourself, tick them in SendGrid. Tracking needs SendGrid, by API or `smtp.sendgrid.net`.
6. **Google Workspace** (optional). Make a Google Cloud service account, paste its JSON key under Settings > Integrations > Google Workspace, then in each client's Admin console allow its client ID with the scopes the account page shows. See [Syncing from Google](google-workspace.md#syncing-from-google).
7. **1Password** (optional). For each Business or Enterprise client, add an OAuth application with only the View users scope and enter its account ID, client ID, and secret on the account. Teams accounts work with seats entered by hand. See [Connecting an account](1password.md#connecting-an-account).
8. **Shopify stores.** In each store's app, request protected customer data access (Settings > Access requests > Protected customer data access > Manage, then name, email, phone, and address), then choose Read sales now. Link each store to its signed revenue share contract before approving shares. See [Setting up a store](shopify.md#setting-up-a-store).
9. **Check client contacts.** Clients that had their own email or phone now have a "Main line" contact holding it. Rename it, or move the details to the right person, where that reads better.

### Before you update

- Eight migrations run on start: client archiving, moving client email and phone to contacts, email tracking, agent budgets and daily runs, Google Workspace, 1Password, website change requests, and the Shopify store's contract. Moving email and phone empties the clients' old columns, so **after a rollback to 0.8.3 clients show no email or phone of their own** until you roll forward again; contacts keep theirs. The rest only add tables and columns.

## 0.8.3

Domains registered at Namecheap now sync too.

### New

- **Namecheap.** Connect a Namecheap account on Settings > Integrations, for the extensions Cloudflare Registrar doesn't sell. Its domains sync every six hours with their expiry dates, auto-renew, and WHOIS privacy, and each extension's renewal price from Namecheap becomes the domain's yearly cost, so renewal billing and its markup work without typing prices in. Namecheap's API needs access turned on and this server's IPv4 address whitelisted first; the card walks through it. `domains_get_prices` looks up Namecheap's renewal price for quoting, and `domains_sync` syncs Namecheap too. See [Connecting Namecheap](domains.md#connecting-namecheap).

## 0.8.2

Domains you don't manage through Tradehall can now be left out of it.

### New

- **Exclude a domain.** A domain's page has an Exclude button for domains in a connected Cloudflare account that you don't manage for a client. Syncs stop updating an excluded domain, and it gets no renewal reminders, renewal billing, dashboard entry, or portal page. Excluded domains are listed under a new Excluded view on the Domains page, where Include again undoes it. `domains_exclude` and `domains_include` let Claude and agents do the same. See [Excluding a domain](domains.md#excluding-a-domain).

## 0.8.1

A patch release for the Cloudflare domain sync.

### Fixed

- **Domain syncs** read registrations from Cloudflare again. 0.8.0 asked the Registrar API for 100 domains at a time, which it refuses ("per_page must be between 1 and 50"), so syncs warned and skipped every registered domain. Tradehall now asks for 50 at a time and follows Cloudflare's cursor to the next page. Run a sync from Domains or wait for the next one every six hours.

## 0.8.0

Tradehall now covers the agency and MSP side of the work: client websites with uptime checks, traffic, and errors; Microsoft 365 tenants that sync from Microsoft and bill their seats; client sites and equipment; and a monthly report for each client built from all of it. The support number gets a phone attendant, booking skips the times you're busy, and the business's own costs have a home in Back office.

### New

- **Websites.** Each client's sites, checked every five minutes, with outage and certificate emails, 30-day uptime, and a portal page. See [Websites](websites.md).
- **Cloudflare is its own module.** Tokens move from Domains to Settings > Cloudflare (existing tokens move over by themselves), and each website shows its Cloudflare traffic and speed. Traffic needs two more token permissions; the page says which. See [Cloudflare](cloudflare.md).
- **Umami and Bugsink.** Connect them under Settings > Integrations, then link or create a site and project for each website. Website pages show visitors, top pages, and open errors, and clients see visitor totals. See [Analytics and errors](analytics-and-errors.md).
- **Microsoft 365.** Tenants and license subscriptions per client, with renewal and GDAP reminders. A subscription's seats can set an agreement's user count or add-on, from the next bill. With an Entra app under Settings > Integrations, a daily read-only sync fills in licenses, users, and MFA. See [Microsoft 365](microsoft-365.md).
- **Assets.** Client sites and equipment on a new Assets tab, with CSV import, warranty reminders, and an Equipment page in the portal. See [Assets](assets.md).
- **Monthly client reports.** On the 1st Tradehall drafts last month's report for each client from support, websites, Microsoft 365, equipment, and hours. You review it, add a note, and send it; clients read sent reports in the portal. See [Client reports](client-reports.md).
- **Ticket attachment previews.** Pictures show as thumbnails and open in a lightbox, PDFs open in place, on both the staff and portal ticket pages. `support_get_attachment` lets Claude and agents look at screenshots, PDFs, and logs. See [Attachments](support-tickets.md#attachments).
- **Booking skips busy times.** Connect your Google, Outlook, or iCloud calendars by their secret iCal address under Settings > Calendars, and block whole days (US holidays in one click) under Settings > Booking. See [Your own calendars](booking.md#your-own-calendars).
- **Phone attendant.** Off by default. Under Settings > Phone calls, Claude can answer the support number, forward calls to you inside your hours, turn the rest into tickets, and screen spam. Staff can call clients back from the support number, the Texts page is now one conversation per number, and each client has a Texts tab for texting outside tickets. Staff set a phone passcode under Settings > Profile. See [Phone calls](phone-calls.md).
- **Simpler agent setup.** The new agent page is three steps, with triggers, tools, and advanced options folded away. Agents now have a personality: tone, length, sign-off, and notes. See [Agents](ai-and-mcp.md#agents).
- **Back office.** The business's own accounts and costs, a budget page with run rate, recurring revenue, a revenue goal, and a 24-month forecast, plus reminders before yearly charges. Owners only by default. See [Back office](back-office.md).
- **Shopify revenue share.** Connect a client's store through a custom app, read its sales and gross profit, and bill a monthly share after you approve it. See [Shopify](shopify.md).
- **Settings is easier to get around.** Pages sit in six groups, related pages share one entry with tabs, and a search box (and Ctrl+K) finds any setting.
- **New AI tools** for every module above, following assigned clients like the rest. Tools that email or bill a client ask the model to confirm first.

### After you update

1. **Check roles.** Owners have everything. Give other roles the new permissions they need under Settings > Roles: websites, Cloudflare connections, Microsoft 365, assets, reports, Shopify, and back office. Roles that could manage Domains' Cloudflare tokens can manage them under Settings > Cloudflare.
2. **Cloudflare traffic** (optional). Add **Zone > Analytics > Read** and **Account > Account Analytics > Read** to your tokens. Settings > Cloudflare lists what each token is missing.
3. **Websites.** Add your clients' sites, then link them to Umami and Bugsink if you use them.
4. **Microsoft 365** (optional). Register one multi-tenant Entra app, fill in the card under Settings > Integrations, then connect each client's tenant from its page. See [Microsoft 365](microsoft-365.md).
5. **Calendars** (optional). Connect your calendars under Settings > Calendars and add blocked dates under Settings > Booking.
6. **Phone calls** (optional). Set a passcode under Settings > Profile, then turn on the attendant under Settings > Phone calls. Saving points the Twilio number's voice address at Tradehall; turning it off puts the old one back. Twilio charges per minute, and a callback bills two legs.
7. **Existing agents.** Add `support_get_attachment` on an agent's form if you want it to look at attachments. New agents from the presets have it already.

### Before you update

- Fifteen migrations run on start: websites, Cloudflare connections and traffic, Umami sites, Bugsink projects, Microsoft 365 (tenants, then Graph columns), assets, booking calendars, client reports, agent personality, phone calls, the staff phone passcode, back office, and Shopify. One of them renames Domains' `domain_connections` table to `cloudflare_connections`, so **rolling back to 0.7.0 breaks Domains** (it can't find its tokens) until you roll forward again. The rest only add tables and columns.

## 0.7.0

Every module now follows a role's assigned clients, the portal can be narrowed to billing or primary contacts and rolled up across sub-brands, agents can be kept to their own clients, and Settings > Check access explains why someone can or can't do something. Booking invites sent through SendGrid go out again.

### New

- **Assigned clients reach every module.** A role limited to assigned clients now covers tickets, invoices, quotes, recurring invoices, projects, proposals, contracts, agreements, form requests, checkups, domains, and logged time, on each list, record page, client tab, search, dashboard widget, total, and tool. On Settings > Roles each of these permissions offers **All clients** or **Assigned clients**. Agreement plans, forms, checkup checklists, and Cloudflare connections belong to no client and follow the role alone; a lead's checkup and a domain no client has yet need All clients. See [Assigned staff](clients-and-contacts.md#assigned-staff).
- **Portal access.** Settings > Portal access picks who among a client's contacts sees each part of the portal: Every contact (the default, as before), Billing contacts, Primary contact, or No one. **With sub-brands** lets a main client's contacts see that part for its sub-brands too, with each record labelled by brand. Hidden parts leave the portal menu and home page. Emails still go where they did. Claude can read and change it with `clients_get_portal_access` and `clients_set_portal_access`. See [Portal access](clients-and-contacts.md#portal-access).
- **Agents kept to their clients.** The agent form has a Clients panel: assign the agent to clients and choose **Any client its role allows** or **Only the clients it's assigned to**. Kept to its clients, an agent's tools can't find or change another client's records, whatever its role allows. See [Agents](ai-and-mcp.md#agents).
- **Check access.** Settings > Check access takes a person, agent, or contact, a permission (portal parts included), and optionally a client, and answers Allowed or Not allowed with every grant behind it: where it comes from, its conditions in words, whether it applies, and which one decides. `users_check_access` gives Claude the same answer and now takes `client_id`. See [Checking someone's access](clients-and-contacts.md#checking-someones-access).

### Fixed

- **Booking emails through SendGrid.** With email going through SendGrid's API (Settings > Integrations), booking confirmations, changes, cancellations, and reminders failed with "The attachment type cannot contain ';', or CRLF characters" because of their calendar invite, so the person who booked got nothing. Attachments now send with a plain type such as `text/calendar`. SMTP wasn't affected.
- **Conditions on a ticket's assignee.** A grant condition on `record.assignee_id` (a Custom scope, or one tried in Check access) compared the ticket's assignee by its memory address, so it never matched. Checks now read through nullable values, and an unassigned ticket counts as null.

### After you update

1. **Resend failed booking invites.** If you send email through SendGrid, look under Monitoring > History for failed booking emails. Those people didn't get their confirmation or calendar invite, so send them their time yourself (the staff notice and the lead have their details). Reminders send normally from now on.
2. **Narrow roles** (optional). Roles already limited to assigned clients keep covering clients only. To limit their tickets, invoices, projects, and the rest too, set each permission to Assigned clients under Settings > Roles. Use Check access to confirm.
3. **Portal access** (optional). Nothing changes until you edit Settings > Portal access. Mark billing and primary contacts on each client's Contacts tab before narrowing a part to them.
4. **Agents** (optional). To keep an agent to some clients, open it, tick its clients, and choose Only the clients it's assigned to.

### Before you update

- Two migrations run on start: the portal access table and the agents' client limit on accounts. Rolling back to 0.6.0 is safe until you narrow portal access, keep an agent to its clients, or limit a module permission to assigned clients: 0.6.0 ignores all three, so every contact would see the whole portal, the agent would reach every client its role allows, and the role would see every client's tickets, invoices, and other records.

## 0.6.0

Staff can now see the portal the way a client contact does, roles can be limited to the clients their staff are assigned to, and every ticket replies on one channel, text or email. Claude and agents can do nearly everything staff do on a page, and errors can go to a Sentry-compatible tracker.

### New

- **Viewing the portal as a contact.** Each contact with a portal login has **View as** on the client page. Give a reason and confirm your password to see their portal, read-only. Roles holding `users.impersonate.write` can switch to **Act as them** to reply to tickets, comment on projects, or fill in forms for the contact. Paying, signing, accepting, and their settings always stay off. A view ends after 60 minutes, and every view, its reason, and what was changed is logged under Settings > Portal views. The contact isn't emailed. See [Viewing the portal as a contact](portal-views.md).
- **Assigned staff and assigned-clients roles.** The client page has an Assigned staff panel, and assigning a client covers its sub-brands. On Settings > Roles, View clients and Add and edit clients can each cover **All clients** or **Assigned clients**. A role limited to assigned clients sees only those in the client list, client pages, contacts, the CSV export, Ctrl+K search, the dashboard, and the client tools; anyone it adds a client for is assigned to it. Tickets, invoices, projects, and other module records don't follow this scope yet. See [Assigned staff](clients-and-contacts.md#assigned-staff).
- **One reply channel per ticket.** A ticket replies by text or by email, never both. Texted-in tickets stay on text and emailed-in tickets on email; portal and staff tickets start on the contact's preference, set in the contact dialog ("Ticket replies by") or by the client under Settings > Profile, which now has a Mobile number. Staff can switch it on the ticket, clients can press **Text me instead** or **Email me instead**, and a message that only asks to switch does it. A text ticket whose number sent STOP goes to email, and an email ticket whose address bounced goes to text when there's a mobile. The reply box says who gets the reply and how. See [Replies](text-messages.md#replies).
- **AI tools for staff actions.** 37 new MCP and agent tools cover contacts and sub-brands, text triage, projects and milestones, recurring invoices, withdrawing quotes, contracts, and proposals, leads, agreements, checkups from start to proposal, and more, plus `users_list`, `integrations_list`, `impersonations_list`, `users_check_access`, `clients_assign_staff`, and `support_set_channel`. Tools that email, text, or invoice a client ask the model to confirm with you first. See [AI agents and MCP](ai-and-mcp.md).
- **Error tracking.** Set `SENTRY_DSN` to send server and browser errors to Sentry or a tracker you host that takes Sentry's SDKs, such as Bugsink or GlitchTip. Without it, nothing is sent and pages load no tracking script. See [Error tracking](monitoring.md#error-tracking).
- **Grants with conditions.** Role grants can now deny a permission or carry conditions, and a person can hold grants of their own on top of their role. Assigned clients is the first use; see [Grants and conditions](modules.md#grants-and-conditions).

### Fixed

- **Cloudflare tokens for Domains** connect and sync without the Account Settings Read permission. A token with only the documented zone, DNS, and registrar permissions used to fail with "can't see any Cloudflare account" or "Unauthorized". When a token really can't reach anything, the message now says whether Cloudflare refused it or which permission to add.

### After you update

1. **Check roles.** Owners have everything. To let others view the portal as a contact, give their role `users.impersonate` (read-only) or `users.impersonate.write` (can act as them); they also need `clients.view`. The Portal views log needs `users.manage`.
2. **Assign staff** (optional). To limit a role to some clients, assign staff on each client page first, then set the role's View clients and Add and edit clients to Assigned clients under Settings > Roles.
3. **Error tracking** (optional). Set `SENTRY_DSN` in `.env` (and `SENTRY_ENVIRONMENT` if you run more than one install), then restart. An invalid DSN stops Tradehall from starting.
4. **Reply channels.** Existing tickets with incoming texts now reply by text only, and every other ticket by email. Contacts default to email; set "Ticket replies by" on contacts who'd rather get texts.
5. **Cloudflare** (optional). If you added Account Settings Read to your Domains token only to get it connected, you can remove it.

### Before you update

- Five migrations run on start: the ticket channel (with its backfill), the contact reply preference, grant conditions with personal grants, the portal view log, and assigned staff. Rolling back to 0.5.1 is safe until you limit a role to assigned clients: 0.5.1 ignores grant conditions, so that role would see every client again.

## 0.5.1

A small release for branding: a separate logo for dark mode, and Tradehall's own icon in the browser tab until you upload a favicon.

### New

- **Dark mode logo.** Settings > Branding has an optional Dark mode logo beside the logo. The login, booking, and checkup report pages show it in dark mode and the regular logo in light mode. The sidebar shows it without the white backing, and a wide logo (2:1 or wider) replaces the business name there instead of shrinking. Emails and printed pages keep the regular logo.

### Improved

- **Default favicon.** Browser tabs and home screen shortcuts show the Tradehall icon instead of a generic one when no favicon is uploaded. An uploaded favicon still replaces it.

### After you update

- If your logo is dark text on a transparent background, upload a light version as the Dark mode logo under Settings > Branding so it stays readable in dark mode and in the sidebar.

## 0.5.0

Connect Stripe, Twilio, SendGrid, and Claude from one page instead of editing `.env`. Paste a key, and Tradehall checks it and sets up the webhooks for you.

### New

- **Integrations.** Settings > Integrations has a card for Stripe, Twilio, SendGrid, and Claude. Each card shows whether it's connected and to which account, with a short setup guide, Test, Disconnect, and a history of every change. Keys are encrypted with `APP_KEY` and never shown again after saving. See [Integrations](integrations.md).
  - **Stripe:** paste a restricted or secret key. Tradehall creates the webhook endpoint and saves its signing secret, and the card holds the currency and Stripe Tax settings.
  - **Twilio:** connecting points the number's "A message comes in" webhook (and its messaging service's, if it has one) at Tradehall. Test can send a text.
  - **SendGrid:** connecting switches outgoing email to SendGrid and creates a signed delivery event webhook.
  - **Claude:** paste an Anthropic API key to turn on agents, automation drafts, and chat.
- **Importing past invoices.** The `invoicing_import_invoice` MCP and agent tool brings invoice history over from another system, such as PayPal, with the original numbers, dates, and status. It emails nobody and refuses a number already on record, so an import can run again safely. See [AI agents and MCP](ai-and-mcp.md#importing-past-invoices).
- **Key rotation.** `secrets:reencrypt` re-encrypts saved keys and two-factor secrets with a new `APP_KEY` while the old one sits in `APP_PREVIOUS_KEYS`. See [Rotating APP_KEY](integrations.md#rotating-app_key).

### Improved

- Fields that sit beside a field with a hint or an error now line up with it instead of with the error text.
- Settings > Text messages moved into the Twilio card; the old address redirects there. Settings > Email keeps the SMTP server, sender, and test email, and its SendGrid key and delivery events moved to the SendGrid card.

### After you update

1. **Check roles.** Owners get it automatically. Give `system.integrations` to any other role that should manage integrations; each card also needs its own permission (`support.texts.manage` for Twilio, `system.email` for SendGrid, `agents.manage` for Claude).
2. **Move keys out of `.env`** (optional). Keys set in the environment still win and lock their card, so nothing changes if you leave them. To manage a service from the page, remove its variables (such as `STRIPE_SECRET`, `TWILIO_ACCOUNT_SID`, or `ANTHROPIC_API_KEY`), restart, and connect it on the card.
3. **Stripe:** connecting from the card replaces any webhook endpoint that already posts to `/stripe/webhook`, so you don't end up with two.

### Before you update

- One migration runs on start: the integration history table. Rolling back to 0.4.1 leaves it unused, but 0.4.1 doesn't read Stripe or Claude keys saved on their cards, so set those in `.env` again first.

## 0.4.1

A patch release that shows Markdown as formatted text wherever people or agents write it.

### Fixed

- **Release notes** under Settings > About and updates show headings, lists, bold text, and links instead of raw Markdown.
- **Notes and messages** show formatted, keeping each line break as typed: notes on clients, contacts, invoices, quotes, agreements, leads, and referral partners; agreement plan descriptions; project descriptions and staff messages in project discussions; checkup summaries and reports; agent instructions; automation drafts; chat messages; messages sent with a form; the portal welcome; and the booking page description.
- **Ticket replies** from staff and agents show formatted on the ticket and in the client's email. Clients' own replies, often sent by email or text message, stay exactly as written.
- Printed invoices and quotes, project message emails, form request emails, and emails automations send show their notes formatted too.

## 0.4.0

This release covers the whole path from a referral to a signed client: leads, a booking page for Tech Checkups, checkups run on your phone, a report and proposal from what you found, and monthly agreements. It also adds client contacts and sub-brands, support by text message, and delivery status for email and texts.

### New

- **Leads and referral partners.** Track businesses that might become clients from New through Checkup booked, Checkup done, and Proposal sent to Won or Lost, with follow-up dates, a history of every move, and the partner who referred them. Make a client from a lead when they say yes. See [Leads](leads.md).
- **Tech Checkup booking.** A public page at `/book` where people pick a time inside your hours. Each booking files under a lead (an existing one when the email matches), sends a calendar invite and a reminder, and shows in a private calendar feed you can subscribe to. It's off until you turn it on. See [Booking](booking.md).
- **Checkups.** Run a Tech Checkup from your phone on site with the included 60-question checklist: network, computers, endpoint protection, MFA, email, backups, policies, and cyber insurance. Every no or unsure answer becomes a finding rated by risk, and you can add notes and camera photos. Finishing moves the lead to Checkup done. Edit the checklist under Settings > Checkup checklists. See [Checkups](checkups.md).
- **Checkup reports.** A finished checkup has a client report with findings grouped by risk, recommendations, and cyber insurance readiness. Print it or save it as a PDF, or share it in a client's portal. Notes, tips, and photos stay with staff.
- **Proposals from findings.** Write the proposal on a finished checkup drafts one from the findings with the plan you pick, priced for the users or devices the checkup counted, plus one-time work like onboarding. Sending it moves the lead to Proposal sent, and when the client accepts, the lead is won and the plan starts as an agreement that day.
- **Agreements.** Sell monthly plans priced flat, per user, or per device, with included support hours and add-ons. Each agreement bills once a month on one invoice with the plan, add-ons, and the support time you logged, less the hours it includes. Clients see Your plan in the portal. See [Agreements](agreements.md).
- **Client contacts and sub-brands.** A client can have several contacts with roles, a primary contact, and billing contacts, and portal access is a per-contact switch. A client can sit under another as a sub-brand. Invoices and receipts go to billing contacts. See [Clients and contacts](clients-and-contacts.md).
- **Support by text message.** Clients text a Twilio number and the text opens or continues a ticket; staff replies go back by text. Unknown numbers wait on a new Texts page to be matched to a contact, STOP is honored, and photos come in as attachments. See [Text messages](text-messages.md).
- **Sign-in codes by text.** Client contacts can get their two-factor code by text once Twilio is set up. See [Two-factor sign-in](two-factor.md).
- **Delivery status.** With SendGrid's event webhook and Twilio's status callbacks, each contact shows whether their email address and phone still take messages, and why not when they don't. See [Sending email](sending-email.md#delivery-events).

### Improved

- Tradehall is now open source under the AGPL-3.0.
- Releases publish themselves when a version bump merges, with these notes.

### After you update

1. **Turn on booking** under Settings > Booking: check Let people book, pick your time zone and hours, then link to `/book/tech-checkup` from your website.
2. **Add your plans** under Settings > Agreement plans, so agreements and checkup proposals can use them.
3. **Look over the checkup checklist** under Settings > Checkup checklists, and copy or change it as you like.
4. **Set up texting** (optional). Register the Twilio number for A2P 10DLC first, since carriers block unregistered business texts. Then enter the account SID, auth token, and number under Settings > Text messages, set the number's "A message comes in" webhook in Twilio to `https://your-portal/support/twilio/sms` (HTTP POST, shown on the settings page), and send a test text. `APP_URL` must be the address Twilio uses.
5. **Turn on SendGrid delivery events** (optional). In SendGrid, add a signed Event Webhook that posts to `https://your-portal/email/sendgrid/events` with Delivered, Deferred, Bounced, Dropped, Spam Reports, and the unsubscribe events, then paste its verification key under Settings > Email, Delivery events.
6. **Check roles.** Owners get the new permissions automatically. Give other roles what they need under Settings > Roles: `leads.leads.*`, `booking.appointments.*`, `agreements.agreements.*`, `assessments.assessments.*`, `assessments.templates.manage`, and `support.texts.manage`.

### Before you update

- Thirteen migrations run on start: leads, booking (with a Tech Checkup service), agreements, checkups (with the default checklist), client contacts and sub-brands, text messages, texted sign-in codes, and delivery statuses. Every existing portal user becomes a contact of their client. Rolling back to 0.3.0 leaves the new tables unused.
- New scheduled tasks: `agreements:bill` daily at 06:30 UTC and the booking reminders, so keep the scheduler running.
- Twilio and SendGrid webhooks need Tradehall on a public HTTPS address.

## 0.3.0

### New

- **Welcome tour.** Everyone gets a short tour on their first sign-in: staff see a stop for each page in their sidebar, and client contacts a tour of the portal. Close it at any point and pick it up from Take the tour at the bottom of the sidebar or with Ctrl+K. The card can shrink to a small bar, and pages leave room for it so nothing ends up underneath. See [Themes and keyboard shortcuts](themes-and-shortcuts.md#the-welcome-tour).
- **Sent email.** Settings > Sent email lists every email Tradehall sent, logged, or couldn't send in the last 30 days, with a preview of each as the client saw it and the server's answer when one failed. Emails that hold a sign-in link keep only their subject and recipients. See [Sending email](sending-email.md#sent-email).
- **Public demo mode.** `TRADEHALL_DEMO=true` turns an install into a public demo with one-click sign-in for an owner, a technician, and a client, hourly resets, per-visitor limits, optional Claude moderation of what visitors save, and nothing sent to email, Stripe, or any other service. It's meant for a server of its own. See [Running a public demo](demo.md).

### Improved

- The Outstanding total on the Invoices page now subtracts partial payments, so it matches the dashboard.
- When email doesn't arrive, the troubleshooting steps now start at Settings > Sent email.

### Before you update

- One migration runs on start: the sent email table. Rolling back to 0.2.0 leaves it unused.
- People who already use Tradehall see the welcome tour once after updating. Choose Not now to skip it; it stays under Take the tour.
- `mail:prune-sent` deletes sent email older than 30 days every night at 04:30 UTC, so keep the scheduler running.
- The permission to set up email now also lets someone read every email Tradehall sent. Check which roles hold it under Settings > Roles.

## 0.2.0

### New

- **Domains.** Connect Cloudflare accounts with read-only tokens under Settings > Domains, and Tradehall syncs every registration and zone every 6 hours. Assign each domain to a client, choose what the client sees in the portal, and get reminders before a domain that won't renew on its own expires. Renewals can be billed on the client's next invoice; this is off until you turn it on. See [Domains](domains.md).
- **Intake forms and project discussion.** Build forms with text, choices, tables, and file uploads, send them from a client or a project, and let clients save and finish later in the portal. Every project gets a discussion and a file list shared with the client, with staff-only notes. Two templates are included. See [Intake forms and client projects](intake-forms.md).
- **Checks, cash, and bank transfers.** Record a payment on any invoice with how it was paid, a reference, and a staff-only memo. Partial payments leave the rest due, are attached to the Stripe invoice so Stripe asks only for the rest, and clients see their payment history in the portal. See [Invoices, quotes, and payments](invoices-and-payments.md).
- **Paste a theme.** Paste shadcn or tweakcn CSS, JSON, or a tweakcn link under Settings > Theme to preview it in light and dark before applying it.
- **Keyboard shortcuts and quick actions.** `?` lists them, `G` then a letter opens a page, `N` then a letter starts something, and every shortcut can be changed under Settings > Keyboard shortcuts. See [Themes and keyboard shortcuts](themes-and-shortcuts.md).
- **SQLite.** New installs can pick SQLite instead of PostgreSQL for a single small server. Existing installs stay on PostgreSQL. See [SQLite](sqlite.md).
- **Staff open tickets.** New ticket (`N T`) on the Tickets page or a client's Tickets tab logs a request that came in by phone, and emails the client the first message.
- **Client tabs for sales.** A client's page now has Proposals and Contracts tabs, and its Invoices tab lists the client's quotes.
- **Invoice reminders without Stripe.** Tradehall emails clients before and after an invoice's due date when Stripe isn't set up. Pick the days under Settings > Invoicing. With Stripe set up, Stripe's reminders stay in charge. See [Invoices, quotes, and payments](invoices-and-payments.md).
- **More triggers.** Agents can act when an invoice is paid or overdue and when a client accepts or declines a quote. Automations can run when an invoice goes overdue, a project is created or completed, a task is added or moved, a milestone is completed, or time is logged.

### Improved

- Toasts, dialogs, and small animations across the app, all turned off when your device asks for reduced motion.
- Ctrl+K search finds sent forms.
- Automations can run on `support.ticket_updated` when a ticket's status, priority, or assignee changes, for example to follow up on closed tickets.
- Client tabs and portal pages follow the same order as the sidebar.
- Fixed pages that scrolled sideways on phones: writing an automation, a form's answers, and monitoring history.
- Technicians no longer see a link to write an invoice on the dashboard when they can't.
- Status badges on agents, automations, and monitoring read the same way as everywhere else.
- New documentation pages for support tickets, invoices and payments, projects and time, monitoring, and this changelog.

### Before you update

- `TRADEHALL_METRICS_TOKEN` and `AGENTS_KEEP_DAYS` are now listed in `.env.example`. Nothing changes unless you set them.
- Some agent and MCP tools were renamed so every module names them the same way: `contracts_draft`, `contracts_get`, `contracts_list`, `contracts_send`, `proposals_draft`, `proposals_get`, `proposals_list`, `proposals_send`, and `forms_list` (each used to repeat the record's name, such as `contracts_list_contracts`). Saved agents and automation scripts are updated on start. MCP clients pick up the new names when they reconnect; update any prompts or saved instructions that name the old ones.
- Without Stripe, reminders are on by default, so invoices that are already overdue get one reminder each at the first run, 14:00 UTC. To skip that, turn reminders off under Settings > Invoicing right after updating.
- Eight migrations run on start: domains, user preferences, project discussion, forms, invoice payments, invoice reminders, and the two tool renames. Each already-paid invoice gets one payment record so its history isn't empty. Rolling back to 0.1.0 leaves the new tables unused.

## 0.1.0

The first release: clients and the client portal, invoices, recurring invoices and quotes on Stripe Invoicing, support tickets with email-to-ticket, proposals and contracts with e-signatures, projects and timesheets, custom fields, automations, Claude agents and an MCP server, team chat, two-factor sign-in, monitoring, backups to S3-compatible storage, SMTP and SendGrid email, white labeling, and updates from the settings page.
