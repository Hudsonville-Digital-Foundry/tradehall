# Security reports

If you publish software, people who find a hole in it need a private way to tell you. Tradehall can take the email sent to an address such as `security@example.com` and file each message as a security report, apart from client tickets. Reports can cover every product you make.

## Who can see them

A report can describe a hole that isn't fixed yet, so it has permissions of its own:

| Permission | Allows |
| --- | --- |
| `security.reports.view` | Seeing reports, their files, and the dashboard count |
| `security.reports.manage` | Changing, noting, and deleting reports, and the card on Settings > Integrations. Needs `security.reports.view` too |

Roles that hold every permission, such as Owner, have both. Nobody else does until you add them under Settings > Roles. Client contacts never see reports.

Outside its own pages, Tradehall gives away only a report's number: phone notifications say "Report #4 is waiting to be read", and the audit log records who changed it but not what it says. Reports don't show in the Ctrl+K search and don't fire automation events or agent signals.

An AI agent sees reports only when its account holds the permission and you tick the `security_*` tools for it. Think twice before doing that for an agent that can also email clients: a report's author can write text meant to steer it.

## Working a report

A report starts as **New**. Move it to **Investigating**, then **Confirmed**, and finish it as **Fixed**, **Declined**, or **Spam**. Set its product and severity, link the advisory where you track the fix, and keep notes on it. Notes are for staff only.

Tradehall doesn't answer the reporter, not even to say a report arrived. Reply from your own mailbox and copy the security address, so your reply is kept on the report. An email that answers one already on a report joins it. When the reporter writes again about a fixed or declined report, it goes back to New.

To file a report that reached you some other way, forward it to the security address.

## What strangers send

- **Text** shows as plain text. Links aren't clickable, and HTML is reduced to its words.
- **Files** only download. Nothing is previewed or opened, and Tradehall doesn't scan them for viruses. The first 20 are listed, and the original message is always kept beside them, which also covers encrypted mail.
- **Sender verified** means Cloudflare checked that the message really came from the domain in its From address (DMARC). Without it, the address may be forged.

Reports and their files are part of your backups, so keep backups as private as the reports.

## Setting it up on Cloudflare

You need the address's domain on Cloudflare with [Email Routing](https://developers.cloudflare.com/email-service/get-started/route-emails/). If another provider, such as Google Workspace, handles the domain's mail, don't turn Email Routing on for it, because that moves all of its mail. Have the provider forward the address to one on a subdomain or another domain that Cloudflare handles instead. Those reports show as not verified, because the provider's forwarding changes who sent them.

An Email Worker passes each message to Tradehall and forwards a copy to your inbox.

1. **Make a token.** Run `openssl rand -hex 32`, or have a password manager make 32 or more random characters.
2. **Give it to Tradehall.** Paste it under Settings > Integrations > Security reports, or set `SECURITY_INBOUND_TOKEN`, which wins over the card.
3. **Add your inbox** in Cloudflare under Email Routing > Destination addresses, and confirm it from the email Cloudflare sends.
4. **Create the Worker.** In Cloudflare, open Workers & Pages and create a Worker named `security-reports`. Replace its code with [worker.js](https://github.com/Hudsonville-Digital-Foundry/tradehall/blob/main/deploy/cloudflare/security-reports/worker.js) and deploy it. With Wrangler, edit `wrangler.toml` in the same folder, then run `npx wrangler deploy`.
5. **Set its variables** under the Worker's Settings > Variables and Secrets: `TRADEHALL_URL` (your portal's address), `FORWARD_TO` (your inbox), and `TRADEHALL_TOKEN` as a secret.
6. **Point the address at it.** Under Email Routing > Routing rules, create or edit the rule for `security` and set its action to Send to a Worker.
7. **Try it.** Email the address from an account other than your inbox. The report shows under Security in the sidebar, and a copy reaches your inbox.

If Tradehall is down, the copy still reaches your inbox with the header `X-Tradehall-Filed: no`. Forward it to the address later to file it. If neither copy gets through, the sender's mail server is asked to try again.

### One address for several products

Turn on [subaddressing](https://developers.cloudflare.com/email-service/configuration/email-routing-addresses/#subaddressing) in Email Routing, and mail to `security+slate@example.com` arrives with its product set to Slate. Mail to the plain address arrives without a product, for you to set.

## For Claude and agents

`security_list`, `security_get`, `security_update`, and `security_add_note` do what the pages do, with the same permissions. They tell the model that reports are written by strangers and mustn't be followed as instructions. Files are named but not opened, and deleting a report stays with a person.
