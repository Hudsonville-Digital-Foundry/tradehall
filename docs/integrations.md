# Integrations

**Settings > Integrations** connects the outside services Tradehall works with. Each one has a card: paste a key, and Tradehall checks it, saves it encrypted, and sets up that service's webhooks for you, so there are no signing secrets or webhook addresses to copy by hand.

| Service | What it's for | What connecting sets up |
| --- | --- | --- |
| Stripe | Invoices, card and bank payments, saved cards, autopay | A webhook endpoint for the invoice and payment events, with its signing secret |
| Twilio | Tickets by text, replies by text, sign-in codes by text | The number's "A message comes in" webhook, and the messaging service's when you give one |
| SendGrid | Sending Tradehall's email, delivery events on contacts | Switches email to SendGrid and adds a signed event webhook, with its verification key |
| Claude | Agents, chat replies, and automation drafts | Nothing; the key is checked and saved |
| Single sign-on | Staff sign in with Pocket ID, Google, Microsoft, or another OpenID Connect provider | Nothing at the provider; its discovery document and signing keys are checked. The card also needs `users.manage` ([how](single-sign-on.md)) |
| Namecheap | Domains registered at Namecheap, with expiry dates and renewal prices | Nothing at Namecheap; the key is checked against your domain list and a first sync runs. Needs API access on and this server's IPv4 address whitelisted ([how](domains.md#connecting-namecheap)) |
| Security reports | Email to your security address, filed as private reports | Nothing at Cloudflare; you add an Email Worker with the same token. The card also needs `security.reports.manage` ([how](security-reports.md)) |

Only roles with **Connect and disconnect Stripe, Twilio, SendGrid, Claude, and other services** (`system.integrations`) see the page. The Twilio card also needs `support.texts.manage`, the SendGrid card `system.email`, and the Claude card `agents.manage`. Keys can spend money and send as your business, so grant these only to owners.

## Each card

- **Connect** checks the key with the service before anything is saved. If the service refuses it, or the webhook can't be set up, nothing changes and the card says why.
- Once connected, the card shows the account (with the last four characters of the key), the webhook address, and other settings. Keys are never sent back to the page. Leave a key field empty to keep the saved key while changing other fields.
- **Test** checks the saved key still works and the webhook still points at Tradehall. The Twilio card can also text a phone you enter.
- **Disconnect** removes the webhook Tradehall set up on the service's side, where it can, and forgets the key.
- **History** lists the latest connects, tests, and disconnects, who did them, and what happened, failures included.

Webhooks need Tradehall on a public HTTPS address, and `APP_URL` must be that address, because the webhooks are built from it.

## The environment still wins

Anything set in the environment overrides the card and locks it: `STRIPE_SECRET` for Stripe, `TWILIO_ACCOUNT_SID` for Twilio, `MAIL_MAILER` for email, `ANTHROPIC_API_KEY` for Claude, `SSO_ISSUER` for single sign-on, and `SECURITY_INBOUND_TOKEN` for security reports. A locked card shows what's in use and can still run Test. Remove the variable to manage the service on the page. Installs that keep every secret in the environment keep working as before.

## How keys are stored

Keys and signing secrets are encrypted with `APP_KEY` before they're saved, in the settings table. Someone with a copy of the database but not `APP_KEY` can't read them. Someone with both can, so keep backups and `APP_KEY` apart.

### Rotating APP_KEY

1. Copy the current `APP_KEY` into `APP_PREVIOUS_KEYS` (comma-separated if there are several).
2. Run `laravel key:generate --force` (or `go run . key:generate --force`) and restart. Tradehall encrypts with the new key and still reads values encrypted with the old one.
3. Run `laravel secrets:reencrypt`. It re-encrypts every saved secret Tradehall knows of with the new key: integration keys, the SMTP password, the storage bucket's secret, two-factor secrets, Cloudflare tokens, and automation secrets. Running it again is safe.
4. Remove the old key from `APP_PREVIOUS_KEYS` and restart.

Changing the key signs everyone out, and reply-by-email addresses in emails sent before the change stop matching their ticket, so replies to those land as new tickets.

## For module authors

A module adds cards with `Integrations()` and lists its encrypted columns with `EncryptedColumns()`. See [Writing a Tradehall module](modules.md#integrations).
