# Phone notifications

Tradehall can notify staff on their phones and computers when something needs them: a client opens a ticket or replies, an invoice is paid, a contract is signed, an agent waits for approval. It uses Web Push, the standard every current browser supports, and signs each push with a key Tradehall makes for itself. There is no outside account to set up and nothing to pay for.

Notifications are per person and per device. Each staff member turns them on under Settings > Notifications on each phone, tablet, or browser they want them on, and picks what they hear about.

## On an iPhone or iPad

iPhones and iPads (iOS and iPadOS 16.4 or later) only send notifications to websites added to the Home Screen.

1. Open Tradehall in Safari and sign in.
2. Tap the Share button, then Add to Home Screen, then Add.
3. Open Tradehall from the new icon. It opens full screen, without Safari's address bar.
4. Go to Settings > Notifications and tap Turn on notifications, then Allow.
5. Tap Send a test.

If Tradehall was on your Home Screen before this release, remove the old icon and add it again, so the phone opens it as an app.

Sounds, banners, the lock screen, and Focus modes for Tradehall are in the iPhone's own Settings, under Notifications, like any other app.

## On Android and computers

Chrome, Edge, Firefox, and Safari on a Mac can turn notifications on straight from Settings > Notifications. On Android you can also install Tradehall from the browser menu (Install app or Add to Home screen) so it opens like an app.

## What you can be notified about

Every moment agents can act on (a signal) can notify, plus a few that only notify:

- A client opens a ticket, or replies to one
- A client posts on a project, asks for a website change, or approves or asks for revisions to one
- An invoice is paid, a quote or proposal is accepted or declined, a contract is signed or declined
- A client submits a form, someone sends a public form, or someone books time
- A client website stops answering, or a domain expires
- An agent asks for approval
- A security report arrives, without saying what it is about
- Someone or an agent sends you a note (`notifications_send`)

Reminders that email already covers, such as renewals coming up, a warranty ending, or an invoice reaching an overdue reminder, start off. Turn any of them on in the list.

You only hear about what you could open: a kind needs the permission for its page, and a notification about a client only reaches people whose grants cover that client. **Only clients assigned to me** narrows it further to the clients you're assigned to on the client page.

Tapping a notification opens the page it's about.

## Devices

Settings > Notifications lists every device you turned notifications on for, when each was last notified, and the last error. Remove stops one. When a browser drops its subscription, for example after the app is removed from the Home Screen, the push service says so and Tradehall forgets the device on its own.

## For Claude and agents

- `notifications_get_settings` and `notifications_update_settings` read and change what the person is notified about.
- `notifications_remove_device` stops notifications on one device.
- `notifications_send_test` sends a test to each of the person's devices.
- `notifications_send` sends a note to staff members, such as an agent flagging something that needs a person soon.

Turning notifications on for a new device only happens in that device's browser.

## Urgent outage pages

Notifications are for everyday work. Pages about Tradehall itself failing (backups, a stuck queue) still go to Pushover from [Monitoring](monitoring.md), because Pushover's emergency priority rings through silent mode and Do Not Disturb and repeats until someone answers, which web notifications can't do.

## How it works

The browser makes a push subscription for Tradehall's public key and hands it over, and Tradehall keeps it in `push_devices`. To notify, Tradehall encrypts the message for that one browser (RFC 8291) and posts it to the browser's push service (Apple, Google, Mozilla, or Microsoft) with a signed token (VAPID, RFC 8292). The push service can't read the message. Tradehall only posts to those push services' addresses.

The key pair is made the first time someone opens Settings > Notifications, and kept encrypted with `APP_KEY` in the `notifications.vapid` setting. Every subscription is tied to it, so a new key would end them all. Rotating `APP_KEY` with `secrets:reencrypt` keeps it.

The service worker (`public/sw.js`) only shows notifications and opens their page when tapped. It caches nothing, so every page still comes from the server. The app manifest at `/manifest.webmanifest` uses the business name, theme colour, and favicon from Settings > Branding.
