# Clients, contacts, and sub-brands

A client is a business you work for. Its page lists the people you deal with there, the businesses it owns that you also look after, and everything every module has done for it.

A client has a name, notes, a billing address, and custom fields. Email addresses and phone numbers belong to its contacts, so a business's main line is a contact too. Adding a client asks for a main contact, who becomes its primary and billing contact (without a portal login), and `clients_create` takes the same as `contact`. Making a lead a client turns the lead's contact into the primary contact. Updating to this release moves each client's old email and phone onto a new "Main line" contact named for the business, unless a contact already had them. It becomes the primary contact when the client had none.

## Billing address

A client's billing address goes under its name on printed invoices and quotes, and to its Stripe customer, where Stripe Tax uses it to work out sales tax. Add it when you add or edit the client: street, city, state, ZIP or postal code, and a two-letter country code such as US. The street, city, postal code, and country are needed once any part is filled in, plus a state in the US and Canada. Leave it all blank if you don't have it yet.

A sub-brand without an address of its own is billed at its main client's address, and its page says so. Give it its own address when it pays its own bills.

Saving a client updates its Stripe customer, and the Stripe customers of its sub-brands, shortly after. Invoices Stripe already finalized keep the address they were made with. Claude and agents set the address with `address` on `clients_create` and `clients_update` (null removes it), and `clients_get` returns the address the client is billed at as `billing_address`.

## The clients list

Clients lists every client you can see, 25 to a page. Search finds a client by its name, or by one of its contacts' names, email addresses, or phone numbers. The tabs switch between active and archived clients, and the filters narrow it to main clients or sub-brands, clients assigned to you or to nobody, and clients with or without portal sign-ins. Click a column heading to sort by it. Custom fields marked "Show in lists" add their own columns and filters. Export CSV downloads what the list shows.

The "..." menu on each row opens, edits, or archives the client, or adds a sub-brand to it.

## Archiving a client

Archive a client that's no longer active from its row's menu, or from the menu on its page. Its sub-brands are archived with it. An archived client leaves the clients list (it's under Archived), the dashboard's count, `clients_search` unless asked, and the client choices on new tickets, projects, invoices, quotes, and checkups. Everything else stays: its records, its history, and its contacts' portal sign-ins. Restore brings it back, with the sub-brands that were archived along with it. Claude and agents do the same with `clients_archive` and `clients_restore`. Automations can react to the `core.client_archived` and `core.client_restored` events.

## Contacts

Add each person you work with at a client from Contacts on the client's Overview tab: their name, role (such as Owner or Office manager), email, phone, and notes that only staff see. A contact needs none of these but a name, and nobody gets an email when you add one.

- **Primary contact.** The person you go to first. A client has one at most: marking someone primary clears the last one. When nobody at the client has a portal login, email that would go to portal users goes to the primary contact, or to the first contact added with an email address when the primary contact has none.
- **Billing contact.** Invoices, payment reminders, and receipts go to every billing contact with an email address. With no billing contacts they go where other client email goes. Stripe uses the first of these addresses for the client's Stripe customer.
- **Ticket replies by.** Email or text message, for tickets the contact opens in the portal and tickets staff open for the client (the primary contact's choice). Text needs a phone that takes texts. Clients change it themselves under Settings > Profile. A ticket they text or email in stays on that channel; see [Text messages](text-messages.md#replies).
- **Portal access.** Turning this on creates the contact's portal login and emails them a link to choose a password, and turning it off signs them out and stops the login working. Their tickets and messages keep their name either way. A login needs an email address that no other account uses. Changing portal access takes permission to manage users as well as clients. Resend invite sends a fresh link to someone who hasn't chosen a password yet.

Editing a contact with a portal login renames their login and changes its email too. Removing a contact turns their login off. Portal users added under Settings > Users show up as contacts of their client, and updating to this release makes a contact of every portal user you already had.

Search (Ctrl+K) finds contacts by name, email, or phone and opens their client.

Staff with the `users.impersonate` permission can open the portal as any contact with a login, read-only, from the **View as** button. See [Viewing the portal as a contact](portal-views.md).

## Sub-brands

When one owner runs several businesses you look after, make each one a sub-brand of the main client: pick the main client under Sub-brand of when you add or edit the client, or use Add sub-brand on the main client's page. Sub-brands go one level deep, so a sub-brand can't have sub-brands of its own.

- The Clients list shows each sub-brand indented under its main client.
- A sub-brand's page shows the main client's contacts under its own, so the owner and their office staff only need adding once.
- A sub-brand with no billing contacts of its own sends invoices, reminders, and receipts to the main client's billing contacts. Give it billing contacts of its own when it pays its own bills.

Each sub-brand keeps its own tickets, invoices, projects, and portal logins. A portal login sees only its own client, unless an area under Settings > Portal access is set to include sub-brands (see below). The portal then labels each record with the brand it belongs to.

## Portal access

Settings > Portal access decides which contacts see each area of the portal. Every area (tickets, invoices, quotes, projects, proposals, contracts, forms, checkups, domains, and the plan) has a **Who sees it** choice:

- **Every contact**, the default: anyone with a portal login for the client.
- **Billing contacts**: only contacts marked billing.
- **Primary contact**: only the client's primary contact.
- **No one**: the area is hidden from the portal.

Tick **With sub-brands** to let the same contacts of a main client see the area for its sub-brands too. A sub-brand's own contacts still see only their own records.

An area a contact can't see drops out of their portal menu, its pages answer as not found, and its activity leaves their portal home. Emails still go to the people they always did: billing contacts get invoices whatever the portal shows. Changing who sees an area needs the permission to create and edit roles, and Claude can do it with the `clients_get_portal_access` and `clients_set_portal_access` tools.

## Checking someone's access

Settings > Check access answers whether a person, agent, or contact can use a permission, either for at least some records or for one client's records. Pick who, the permission (staff permissions and the client portal areas are both listed), and optionally a client. The answer lists every grant that bears on it: where it comes from (their role, a grant of their own, Portal access, or an agent kept to its assigned clients), its conditions in words, whether it applies, and which one decides. Deny grants win over allow grants. It needs the permission to create and edit roles, and Claude can ask the same thing with the `users_check_access` tool.

## Assigned staff

The Assigned staff panel on a client's page lists who on staff looks after the client. Anyone who can edit the client can change it with Change, and Claude can with the `clients_assign_staff` tool. Agents can be assigned too. An agent can also be kept to its assigned clients whatever its role allows, from the Clients panel on its form ([Agents](ai-and-mcp.md)). Each change is noted on the client's timeline.

Assignments matter to roles limited to assigned clients. Under Settings > Roles, each client permission (View clients, Add and edit clients) has a choice of **All clients** or **Assigned clients**. With Assigned clients, the people holding the role see only the clients they're assigned to, and those clients' sub-brands, on the Clients list, the client pages, the export, search, the dashboard, and the client tools. Any other client answers as not found. Someone limited this way who adds a client is assigned to it, so they don't lose it.

The same choice appears on the ticket and invoicing permissions (View tickets, Open, reply to, and update tickets, View invoices and quotes, Create invoices and quotes). Limited to assigned clients, they cover the Tickets and Invoices and Quotes lists, each record's page, the client's Tickets and Invoices tabs, search, the dashboard widgets, and the support and invoicing tools. Totals such as Outstanding, Collected this month, and recurring revenue count only those clients. New tickets, invoices, and quotes can only be made for them.

Projects, proposals, and contracts offer it too (View projects; Manage projects, tasks, and milestones; View proposals; Write and send proposals; View contracts; Write and send contracts and templates). Limited to assigned clients, they cover each list, each record's page with its tasks, milestones, discussion, and files, the client's tabs, search, the dashboard widgets, and the projects, proposals, and contracts tools. New projects, proposals, and contracts can only be made for those clients.

Agreements, form requests, checkups, domains, and logged time offer it as well. Limited to assigned clients, the same lists, pages, client tabs, search, dashboard widgets, totals such as Agreements a month, and tools follow it. A few things belong to no client and stay open to anyone holding the permission: agreement plans, the forms themselves, checkup checklists, and the Cloudflare connections. A checkup for a lead that isn't a client yet, and a domain no client has yet, are outside a limited role's reach, so someone with All clients handles those.
