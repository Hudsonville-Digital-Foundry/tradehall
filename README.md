# Tradehall

Tradehall is a self-hosted portal for service businesses: clients, invoicing, support, and projects in one place, with a client portal, AI agents, and a module system so other developers (or their AI agents) can add the rest of what a service business needs.

![The Tradehall staff dashboard: tickets waiting, money outstanding and collected, proposals out, unbilled work, and recent activity](site/src/assets/shots/dashboard.webp)

- **Website and docs:** https://tradehall.hudsonvilledigital.com
- **Install it:** one line on a Linux server, or a hosting template (see [Deploying it](#deploying-it))

Hudsonville Digital Foundry runs its own IT and web business on Tradehall. It's built on [Laravel for Go](https://laravel.com/go) (`go.laravel.com`), which is in beta, so expect some churn before both reach 1.0. Open source under the AGPL-3.0.

## At a glance

- **Run the business:** clients and contacts, invoices, quotes, recurring billing, proposals with e-signed contracts, projects with milestones, timesheets, and card or bank payments through Stripe.
- **Support clients:** tickets by portal, email, or text message, a phone attendant, attachments, and a client portal with their invoices, projects, sites, and reports.
- **Look after what you manage:** websites with uptime checks, domains, Microsoft 365, Google Workspace, 1Password seats, and equipment, with renewal reminders and monthly client reports.
- **Let AI help:** an MCP server so Claude can work in Tradehall with your permissions, agents that triage tickets and intake forms, and JavaScript automations an agent can draft for you to approve.
- **Run it yourself:** Docker, Postgres or SQLite, backups to any S3-compatible bucket, one-click updates, two-factor sign-in and single sign-on, monitoring, and an audit log.

## What's in it, module by module

- **Core** (`core/`): users, clients, roles and permissions, billing intake, the client activity timeline, the staff dashboard that modules add stats and lists to, and the module contract.
- **Invoicing** (`modules/invoicing`): invoices with line items, recorded payments, voiding, recurring invoices, quotes clients accept in the portal (accepting issues the invoice), a printable invoice and quote page, email to clients when an invoice is issued or paid, and invoicing other modules' unbilled work.
- **Proposals** (`modules/proposals`): proposals with a Markdown scope, optional pricing, and an optional contract. The client reads it in the portal and accepts with a typed-name signature, which signs the contract and accepts the pricing's quote in one step, so invoicing issues the invoice (and Stripe sends it, when installed). Staff see when it was opened, and the dashboard lists proposals to follow up. See [docs/proposals-and-contracts.md](docs/proposals-and-contracts.md).
- **Contracts** (`modules/contracts`): contracts written in Markdown or started from templates (`{client}`, `{business}`, `{date}`), sent for a typed-name electronic signature in the portal. Signing records the signer's name, account, time, IP address, browser, and a SHA-256 fingerprint of the signed text, and emails everyone at the client a link to the printable signing record.
- **Support** (`modules/support`): tickets with threaded replies, file attachments (from the portal, staff, or email), internal notes, status, priority, and assignee. Replies email the other side.
- **Projects** (`modules/projects`): client projects with a task board and fixed-fee milestones. Completing a milestone bills it, and paying that invoice marks it paid.
- **Cloudflare** (`modules/cloudflare`): read-only Cloudflare API tokens, managed in Settings > Cloudflare, that Domains and Websites read through, with a daily check of what each token can read. Websites get a Traffic panel with visitors, page views, a speed rating from Core Web Vitals, requests, cache, and errors, and clients see visitors and speed in the portal. See [docs/cloudflare.md](docs/cloudflare.md).
- **Microsoft 365** (`modules/m365`): client tenants with GDAP end dates and license subscriptions (seats, in use, term, renewal, cost). A subscription can set an agreement's user count or add-on quantity, so billing follows the seats. Renewal and GDAP reminders, a dashboard widget, and a portal page. See [docs/microsoft-365.md](docs/microsoft-365.md).
- **Google Workspace** (`modules/workspace`): client Workspace accounts and license subscriptions (seats, in use, Flexible or Annual plan, renewal, cost) that can set an agreement's user count or add-on. A daily read-only sync through a service account with domain-wide delegation reads users, licenses, and 2-Step Verification. Renewal reminders, a dashboard widget, a portal page, and a report section. See [docs/google-workspace.md](docs/google-workspace.md).
- **1Password** (`modules/onepassword`): client 1Password accounts with seats paid for, cost per seat, and the agreement that bills them, so the client's user count or add-on follows the seats. A daily read-only sync through the 1Password Users API (Business and Enterprise) reads active and suspended users and can set seats to the active count. See [docs/1password.md](docs/1password.md).
- **Assets** (`modules/assets`): client sites and equipment (kind, serial, who uses it, purchase and warranty dates), entered by hand or imported from CSV. Warranty reminders, a dashboard widget, a client tab, and a portal page. No passwords. See [docs/assets.md](docs/assets.md).
- **Back office** (`modules/backoffice`): your own business's vendor accounts, monthly and yearly costs (running, proposed, planned, deferred, cut), renewal reminders, and a budget page with a 24-month forecast against recurring revenue. CSV import. No passwords. See [docs/back-office.md](docs/back-office.md).
- **Client reports** (`modules/reports`): a monthly report per client built from sections other modules add (support, website uptime, Microsoft 365, Google Workspace, equipment, hours). Drafted on the first of the month, reviewed and sent by staff, and kept in the portal. See [docs/client-reports.md](docs/client-reports.md).
- **Domains** (`modules/domains`): client domains synced from one or more Cloudflare accounts with read-only API tokens: Registrar expiry dates, auto-renew, transfer lock, and WHOIS privacy, plus each zone's nameservers, SSL mode, DNSSEC, and DNS records. Staff assign domains to clients and choose what each client sees in the portal. Renewal reminders fire automation events and agent signals, and the dashboard lists upcoming renewals. See [docs/domains.md](docs/domains.md).
- **Websites** (`modules/websites`): the client sites you build and look after, with host, stack, and admin and repository links. Each site is checked every five minutes for uptime and its TLS certificate, staff get an email when one goes down, comes back, or has a certificate near expiry, and clients see their sites and uptime in the portal. See [docs/websites.md](docs/websites.md).
- **Umami** and **Bugsink** (`modules/umami`, `modules/bugsink`): link each website to its Umami analytics site and its Bugsink error project, or create them from Tradehall. The website page shows visitors, top pages, and open errors; clients see visitor totals in the portal. See [docs/analytics-and-errors.md](docs/analytics-and-errors.md).
- **Stripe** (`modules/stripe`): hands collecting invoices to Stripe Invoicing. Stripe emails each invoice, renders its PDF, sends overdue reminders, adds sales tax with Stripe Tax, and takes card or ACH bank payments on its hosted page. Clients save cards in Stripe's customer portal and can turn on autopay so Stripe charges new invoices to their saved card. Card and bank data never touch Tradehall. See [docs/stripe.md](docs/stripe.md).
- **Timesheets** (`modules/timesheets`): a small sample module that logs hours on a client and sends them to billing. It exists to prove a module can plug in without touching core or invoicing.
- **MCP** (`modules/mcp`): an MCP server at `/mcp`, so Claude or any other MCP client can work in Tradehall as a staff member, with that person's permissions. Clients that support OAuth (such as a Claude custom connector) connect with just the address; others use a personal token from AI connections.
- **Agents** (`modules/agents`): AI agents that run on the Claude API with the same tools. Each has instructions, a set of tools, and triggers: by hand, a signal such as a client opening a ticket, or a public intake address for a website form. An agent works as its own staff account, so its role caps what it can do, and tools that change things can wait for a person to approve them. Presets cover support triage, website intake, and a back-office assistant.
- **Automations** (`modules/automations`): business rules written in JavaScript that run when an event in the catalog fires, such as a client being added or an invoice being paid. A script runs sandboxed on the queue worker as the automation's own staff account, and can call Tradehall's tools, send email, and call HTTPS APIs on the domains it allows, using named secrets it never sees. Versions roll back in one click, every run is logged, and an automation that keeps failing pauses itself and emails the owner. Owners who don't write code describe the rule instead: an agent drafts it, Tradehall replays it on recent events with nothing sent, and a person approves it. Tune with `AUTOMATIONS_TIMEOUT_SECONDS` (10), `AUTOMATIONS_MEMORY_MB` (64), `AUTOMATIONS_RUNS_PER_MINUTE` (30), `AUTOMATIONS_PAUSE_AFTER` (5), and `AUTOMATIONS_KEEP_DAYS` (90); set `GOMEMLIMIT` on the worker as the hard memory cap.
- **Monitoring** (`modules/monitoring`): one page for the queue, scheduled tasks, and automation and agent runs: what's waiting and running, every job attempt and task run with its duration and error, retry and cancel where it's safe, a digest email to people with `monitoring.manage` when something fails or the queue backs up, a Pushover page that rings through Do Not Disturb for a failed backup or a stopped worker, and a check-in to an outside watchdog such as Healthchecks.io every five minutes. Settings > Monitoring sets alerts and how long history is kept. Set `TRADEHALL_METRICS_TOKEN` to turn on `/health` (JSON, 503 when the database, worker, or scheduler is down) and Prometheus `/metrics`, sent as a bearer token or `?token=`. A module shows its own runs there by returning `runs.Source`s from `Runs()`. Agent runs are kept `AGENTS_KEEP_DAYS` (180).
- **Settings**: everyone manages their own profile and password (with forgot-password emails). Admins invite staff and client contacts by email, deactivate accounts, edit roles and their permissions, and set the business name, logo, accent colour, and support contacts the portal shows. Modules add their own settings pages.
- **Backups and file storage**: scheduled backups (`pg_dump`, or a copy of the file on SQLite) with a number to keep, to the storage volume or any S3-compatible bucket (S3, R2, B2, MinIO, RustFS), a restore command that rolls back on failure, and uploads in the same bucket. See [docs/backups-and-storage.md](docs/backups-and-storage.md).
- **Client portal**: client contacts log in to see recent activity, their invoices and projects, and to open or reply to tickets.

Read [docs/modules.md](docs/modules.md) before writing a module.

## Deploying it

Tradehall is self-hosted: each business runs its own copy. On a Linux server, one line installs it with Docker, Postgres (or SQLite for a small server with no database to run, see [docs/sqlite.md](docs/sqlite.md)), and HTTPS:

```shell
curl -fsSL https://raw.githubusercontent.com/Hudsonville-Digital-Foundry/Tradehall/main/deploy/install.sh | sudo sh
```

Or deploy it to a hosting platform:

[![Deploy to Render](https://render.com/images/deploy-to-render-button.svg)](https://render.com/deploy?repo=https://github.com/Hudsonville-Digital-Foundry/Tradehall)
[![Deploy to DigitalOcean](https://www.deploytodo.com/do-btn-blue.svg)](https://cloud.digitalocean.com/apps/new?repo=https://github.com/Hudsonville-Digital-Foundry/Tradehall/tree/main)

[docs/deploying.md](docs/deploying.md) covers those, Fly.io, Railway, Coolify, Dokploy, and Compose by hand.

## Running it locally

The quickest way needs only Docker:

```shell
git clone https://github.com/Hudsonville-Digital-Foundry/Tradehall.git && cd Tradehall && docker compose up
```

The first build takes a couple of minutes. Then open http://localhost:8000 and sign in with a demo login below. Compose runs PostgreSQL, the app, a queue worker, and the scheduler. The first start generates an app key, runs migrations, and seeds demo data; the key and database live in Docker volumes, so later starts keep them. Put optional settings such as `ANTHROPIC_API_KEY` or `STRIPE_SECRET` in a `.env` file or your shell before `docker compose up`, and set `APP_PORT` to use another port. `docker compose down -v` deletes everything for a fresh start.

Without Docker, you need Go 1.27 or later, Node.js 22 or later, and PostgreSQL. `bin/setup` checks those, creates `.env`, installs, generates a key, migrates, seeds an empty database, builds assets, and starts the server with a queue worker (`bin/setup --no-run` stops before starting). It's safe to run again. The steps it runs, if you'd rather do them by hand:

```shell
cp .env.example .env
npm install
go run . key:generate
go run . migrate            # add --force to create the database
go run . db:seed            # demo data
npm run build               # or `npm run dev` for the server, a queue worker, and Vite, reloading on changes
go run .                    # http://127.0.0.1:8000
```

`npm run dev` runs the server and a queue worker under air (rebuilding on Go changes) alongside Vite.

To try Stripe, put test-mode keys in `STRIPE_SECRET` and `STRIPE_WEBHOOK_SECRET`, run `stripe listen --forward-to 127.0.0.1:8000/stripe/webhook`, and turn on the customer portal in the Stripe dashboard (Settings, Billing, Customer portal) so clients can manage cards. [docs/stripe.md](docs/stripe.md) lists the invoice settings to turn on.

To connect Claude, open Settings, then AI connections, copy the MCP address, and add it in Claude as a custom connector. Claude registers itself and shows Tradehall's consent screen. MCP clients need to reach the server, so for claude.ai the app has to be on a public HTTPS address. For Claude Code, make a personal token and run `claude mcp add --transport http tradehall https://your-host/mcp --header "Authorization: Bearer <token>"`.

To run agents, set `ANTHROPIC_API_KEY`. The demo seed adds a support triage agent and a website intake agent (intake address `/intake/demo-intake`) under a "Support agent" role. Agent runs go through the queue, so keep a worker running.

To let clients open and answer tickets by email, set `SUPPORT_INBOUND_ADDRESS` and either a webhook token or an IMAP mailbox; see [docs/email-to-ticket.md](docs/email-to-ticket.md).

Anyone can turn on two-factor sign-in under Settings, Two-factor, with an authenticator app and eight single-use recovery codes. Under Settings, Roles and permissions, "Require two-factor" makes everyone with a role set it up before they can do anything else; it works on the owner's role too. Someone with `users.manage` can turn two-factor off for a person who lost their phone and codes.

Email goes through a queue, so run a worker (`go run . queue:work`) to send it. The default `log` mailer writes each email to the log instead of sending it. Recurring invoices are issued by `invoicing:recur`, which the scheduler runs daily at 06:00 UTC; in production, add a cron entry that runs `schedule:run` every minute.

With `SEED_DEMO_DATA=false` (Docker) or an unseeded database, the first visit opens `/setup` to create the owner account. It asks for a one-time setup token that the server writes to its log.

Demo logins (password `password` for all of them):

| Email | Who |
| --- | --- |
| `owner@tradehall.test` | Owner, every permission |
| `tech@tradehall.test` | Technician: tickets, time, projects, read-only invoices |
| `client@tradehall.test` | Portal contact at Lakeshore Insurance Agency |

## The website and docs

`site/` is the marketing and docs site, built with [Astro](https://astro.build) and [Starlight](https://starlight.astro.build) and published to GitHub Pages at https://tradehall.hudsonvilledigital.com by `.github/workflows/site.yml`. The docs pages are the Markdown files in `docs/`, copied in at build time, so edit them there; each file's first `# Heading` is its page title. Add a new doc to the sidebar in `site/astro.config.mjs`.

```shell
cd site && npm install && npm run dev   # http://localhost:4321
```

## Checks

```shell
go test ./...                                      # feature tests, needs PostgreSQL
DATABASE_URL=sqlite:storage/test.sqlite go test ./... # the same on SQLite, in memory
go vet ./...
gofmt -l .                                         # lists files that need formatting
npm run types:check && npm run check
```

## How it's built

Tradehall is written with a lot of help from AI coding agents, mostly [Claude Code](https://claude.com/claude-code). A person decides what gets built, tries each change, and merges every pull request. CI runs the feature tests on PostgreSQL and SQLite, `go vet`, `gofmt`, `govulncheck`, and the frontend checks on each one, and `tests/feature/tool_coverage_test.go` keeps the AI tools in step with the UI. If something in the code looks odd, a pull request that fixes it is welcome.

## Contributing and security

Issues are turned off. Send a pull request for bugs and small changes, written by you or your agent, and start a [discussion](https://github.com/Hudsonville-Digital-Foundry/tradehall/discussions) for anything big enough to talk over first. [CONTRIBUTING.md](CONTRIBUTING.md) explains how, and [docs/modules.md](docs/modules.md) covers writing a module. Report a vulnerability privately as [SECURITY.md](SECURITY.md) describes, never in a public pull request.

## License

Tradehall is open source under the [GNU Affero General Public License v3.0](LICENSE) (AGPL-3.0). Copyright 2026 [Hudsonville Digital Foundry](https://hudsonvilledigital.com).

In short, you can use, copy, change, and host Tradehall, for your own business or for anyone else. If you change it and let people use your changed copy over a network, such as your clients in the portal, you must offer them its source code under the same license. [LICENSE](LICENSE) is the text that applies.
