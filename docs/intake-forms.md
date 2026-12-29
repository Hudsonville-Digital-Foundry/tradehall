# Intake forms and client projects

Clients can work on projects with you from the portal, and you can send them forms to gather what you need before the work starts.

## Projects in the portal

Each project has a **Discussion**. You and the client's contacts post messages and attach files, up to 10 files of 25 MB each per message. Tick **Staff only** to leave a note the client never sees. Every file shared in the discussion is listed under **Files**.

The **Client portal** panel on the project page chooses what the client sees:

- **Show this project in the portal.** Turn it off to keep a project, its discussion, and its files out of the portal.
- **Tasks not marked staff only**, with the progress bar.
- **Milestones and their fees.**

When staff post where the client can see it, the client's contacts get an email. When the client posts, it shows in the client's activity, publishes the `projects.comment_posted` automation event, and sends agents the `projects.client_commented` signal.

## Building a form

Open **Forms** and choose **New form**. Start from a template or from a blank form, then add questions:

| Type | The client answers with |
| --- | --- |
| Short text, Long text | Text |
| Number, Date, Web address, Email | One value, checked for its kind |
| Choose one, Choose several | Choices you list |
| Yes or no | A tick box |
| File upload | Up to 10 files, 25 MB each |
| Table | Rows under columns you name, such as one row per staff member. Starting rows are optional, and the client can add more |
| Section heading | Nothing. A heading with text between questions. Markdown works |

Questions are optional unless you tick **Required**. The form's introduction, a section's text, and a question's help can use Markdown.

Each question has a key, made from its label, that automations and agents read answers by. It stays the same when you rename the question. Changing a form doesn't change forms you already sent, because each one keeps the questions it was sent with.

### Filling fields from answers

**Fills in** copies an answer into a field once the client submits:

- a client custom field,
- a project's name, description, or due date,
- a project custom field.

Project fields fill when the form was sent for a project, or when the form creates one. An answer that doesn't fit its field, such as a choice the field no longer offers, stays only in the answers.

### Forms clients start

Tick **Clients can start this form themselves** to list it under **Forms** in the portal. Set **When it's submitted for no record** to **Create a project** for a new project request. Submitting it creates the project, fills it from the answers, and attaches the form to it.

### Public forms

A form can also take answers from people who aren't clients yet, such as a contact form linked from your website. Give it a **Public address**, such as `start-a-project`, and anyone can fill it in at `/inquire/start-a-project` on your Tradehall address, without signing in. The page shows your logo, the form's introduction, and its questions. The form needs:

- a required **Email** question that fills in **Lead: Email**,
- a required **Short text** question that fills in **Lead: Business** or **Lead: Contact name**,
- no file uploads.

Each one becomes a [lead](leads.md) from the website, with every answer in its notes. If an open lead already has that email, the answers go on its history instead. Put an address in **Email each one to** to hear about each one, or turn on **Someone sends a public form** under Settings > Notifications to get it on your phone.

Say on the form how you use what people send, for example in a section at the end with a link to your privacy policy. The page has a hidden field that only bots fill in, and it takes at most five forms an hour from one address. Clear the public address, or archive the form, to take the page down.

## Sending a form

Send a form from the client's **Forms** tab, or **Send a form** on a project page. Choose the record it's for, an optional due date, and a note. The client's contacts get an email with a link.

Clients can **Save and finish later** as often as they like before they **Send answers**. Their answers are kept as they go, and staff can see them as **Answers so far**. Once a form is submitted it's locked, until staff choose **Reopen for changes**. Answers stay filled in, and files stay unless the client uploads new ones for that question.

### Sending a link instead

Some people can't sign in to the portal: a client you haven't finished setting up, one with no email address yet, or someone the client hands the form to who isn't one of their contacts. For them, pick **Make a link to copy or text** under **How** when you send the form, and optionally say who it's for. Nobody is emailed. The form's page shows the link, with **Copy** and, once [texting](text-messages.md) is set up, **Text it to** any phone number. Only text someone who expects it.

Anyone with the link can fill in that one form without signing in. They can **Save and finish later** and come back to the same link, and they can **Send answers** once: after that the link only says thanks. **Reopen for changes** opens it again. A link works for 30 days, until the form is sent, or until you **Turn off the link**. **New link** replaces it, and the old one stops working. You can also make a link for a form you already emailed.

The page shows your logo, the form, and its note, and nothing else about the client. It isn't indexed by search engines. Answers fill fields and make records the same way as answers from the portal, and the submission shows who the link was for, such as "Mary Kasa (through a link)". Treat a link like a password: whoever has it can read and change the answers saved so far.

When a client submits a form you sent, you get an email. Every submission shows in the client's activity, publishes `forms.form_submitted`, and sends agents the `forms.form_submitted` signal. Sending publishes `forms.request_sent`. A public form publishes and signals `forms.inquiry_received`.

Don't use forms for health or other sensitive personal information, such as a medical consent form. Tradehall stores answers like any other client record.

## Permissions

| Permission | Allows |
| --- | --- |
| `forms.forms.manage` | Building and archiving forms, including public ones |
| `forms.requests.view` | Seeing sent forms and their answers |
| `forms.requests.send` | Sending forms, making, texting, and turning off their links, reopening them, and deleting them |

## For agents and MCP clients

`forms_list`, `forms_create`, `forms_update`, `forms_send`, `forms_list_requests`, `forms_get_request`, and `forms_reopen_request`. `forms_send` with `delivery: "link"` makes a link instead of emailing, and `forms_create_link`, `forms_text_link`, and `forms_revoke_link` make, text, and turn off a form's link; `forms_text_link` asks the model to confirm the number with you first. `forms.form_submitted` has `by_link` set for a form that came in through a link. Another module offers its records to forms through `FormTargets`; see [Writing a module](modules.md).
