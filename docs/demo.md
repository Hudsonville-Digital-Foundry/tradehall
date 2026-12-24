# Running a public demo

A demo install lets anyone sign in with shared accounts and try Tradehall. Turn it on with `TRADEHALL_DEMO=true`. It's meant for its own small server, apart from any install real clients use.

## What a demo does

- **Starts over on a schedule.** Every hour by default (`TRADEHALL_DEMO_RESET_HOURS`, any number of hours that divides a day), `demo:reset` drops every table, runs the migrations, seeds the demo data again, and deletes every upload. Pages answer "resetting" for the few seconds it takes, and everyone is signed out. Run `tradehall demo:reset` to reset by hand.
- **Offers the demo accounts.** The login page has a button for the owner, a technician, and a client contact, and every page shows a banner with the next reset time.
- **Has Claude read what visitors save.** Before any signed-in save reaches Tradehall, the text in it goes to Claude, which refuses anything a prospective customer shouldn't see: sexual or hateful content, harassment, spam and advertising links, scams, real people's private details, and attempts to break the page. Uploads are checked the same way, including pictures and PDFs. Passwords, tokens, signatures, numbers, dates, and colours are skipped. When Claude can't be reached, or the day's checks run out, the save is refused rather than kept unchecked.
- **Caps what each visitor can do.** By IP address: 20 saves a minute and 200 an hour, and 10 forms with files an hour. Each file is at most 2 MB and must be a picture (PNG, JPEG, GIF, WebP), a PDF, or plain text; a form takes at most 3 files, and the demo keeps at most 200 files until it starts over.
- **Sends nothing out.** Email is never delivered, even if Settings > Email names a server: it goes to the log and shows under Settings > Sent email, so visitors can see what a client would have received. The HTTP client refuses every request except the moderator's, so Stripe, Cloudflare, automation scripts' `fetch`, theme links, and update checks all fail. MCP, OAuth, webhooks, and the intake endpoint answer 404.
- **Switches off what's shared or secret.** Visitors can't change passwords, profiles, two-factor settings, or users, and can't open settings that hold secrets or reach other services: email, file storage, backups, updates, Cloudflare connections, MCP connections, and automation secrets. Custom code, logos, AI agents, and online payments are off too.
- **Stays out of search engines** with `X-Robots-Tag: noindex, nofollow` on every response.

The demo refuses to start when `ANTHROPIC_API_KEY`, `STRIPE_SECRET`, `STRIPE_WEBHOOK_SECRET`, `SENDGRID_API_KEY`, `MAIL_SMTP_HOST`, `SUPPORT_IMAP_HOST`, `SUPPORT_INBOUND_TOKEN`, `SECURITY_INBOUND_TOKEN`, `TWILIO_ACCOUNT_SID`, `TRADEHALL_UPDATE_TOKEN`, or `TRADEHALL_DEPLOY_HOOK` is set, or when `MAIL_MAILER` is anything but `log`, so a copied `.env` can't connect a demo to real accounts.

## Settings

| Variable | Default | What it does |
| --- | --- | --- |
| `TRADEHALL_DEMO` | `false` | Turns demo mode on. |
| `TRADEHALL_DEMO_ANTHROPIC_KEY` | | The Claude API key the moderator uses. Required unless moderation is off. |
| `TRADEHALL_DEMO_MODERATION_MODEL` | `claude-haiku-5-5` | The model that reads submissions. Haiku is fast and costs about a thirtieth of Opus per check; set `claude-opus-5-5` for stricter reading. |
| `TRADEHALL_DEMO_MODERATION_DAILY` | `1000` | Checks a day across all visitors, which caps the bill. Repeated text is answered from memory and doesn't count. |
| `TRADEHALL_DEMO_MODERATION` | | `off` skips moderation and needs no Claude key. Visitors' text then shows as typed until the next reset, so pair it with `TRADEHALL_DEMO_UPLOAD_FILES=0` on a public demo. |
| `TRADEHALL_DEMO_RESET_HOURS` | `1` | Hours between resets, counted from midnight UTC. |
| `TRADEHALL_DEMO_WRITES_PER_MINUTE` | `20` | Saves a minute for each IP address. |
| `TRADEHALL_DEMO_WRITES_PER_HOUR` | `200` | Saves an hour for each IP address. |
| `TRADEHALL_DEMO_UPLOADS_PER_HOUR` | `10` | Forms with files an hour for each IP address. `0` switches uploads off too. |
| `TRADEHALL_DEMO_UPLOAD_KB` | `2048` | Largest file, in KB. |
| `TRADEHALL_DEMO_UPLOAD_FILES` | `200` | Files kept until the next reset. `0` switches uploads off: forms with files are refused before they reach the app. The demo data's own files are still seeded. |

Give the moderator a key of its own with a monthly spend limit set in the Claude Console, so a busy day can't run up a surprise bill.

## Running one

`deploy/demo/compose.yml` runs a demo on one server with SQLite and Caddy. On a fresh server with Docker (1 GB of memory is enough), copy that file next to a `.env` with `TRADEHALL_DOMAIN`, `APP_KEY`, and `TRADEHALL_DEMO_ANTHROPIC_KEY`, point the domain's DNS at the server, and run `docker compose up -d`. The container seeds the demo data on its first start, and the scheduler resets it from then on.

The server, worker, and scheduler must share the storage volume, because a reset marks itself there so pages can say it's running. The compose file runs all three in one container (`command: all`).

Behind a proxy such as Cloudflare's, set `TRUSTED_PROXIES` to the proxy's addresses so each visitor is counted by their own IP address rather than the proxy's.
