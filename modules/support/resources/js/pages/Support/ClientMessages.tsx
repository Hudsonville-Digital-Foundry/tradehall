import { Link, useForm } from '@inertiajs/react';
import { Mail, MessageSquare, Send } from 'lucide-react';
import { useEffect, useRef, useState, type FormEvent } from 'react';

import { EmailStatus } from '@/components/EmailActivity';
import { useCanIntegrations } from '@/components/IntegrationsLink';
import { Badge, Button, ButtonLink, Dialog, Field, Input, Panel, Select, Textarea } from '@/components/ui';
import ClientLayout from '@/layouts/ClientLayout';
import { formatDateTime } from '@/lib/format';
import { useLiveHighlight } from '@/lib/live-highlight';
import type { Client, EmailTracking, TrackedEmail } from '@/types';

import { CallBackButton } from './Calls';
import TextBubble, { type ThreadText } from './TextBubble';

type Channel = 'email' | 'text';

interface Contact {
    id: number;
    name: string;
    email: string;
    phone: string;
    can_email: boolean;
    no_email: string;
    can_text: boolean;
    no_text: string;
    prefers: Channel;
}

interface ThreadSummary {
    key: string;
    kind: Channel;
    id: number;
    title: string;
    contact_id: number | null;
    contact_name: string;
    last_at: string;
    last: string;
    last_from_us: boolean;
    unread: number;
    ticket_id: number | null;
}

interface EmailMessage {
    id: number;
    direction: 'in' | 'out';
    address: string;
    body: string;
    author: string;
    created_at: string;
    emails: TrackedEmail[];
}

interface EmailThread {
    kind: 'email';
    key: string;
    email_thread: {
        id: number;
        subject: string;
        ticket_id: number | null;
        contact_id: number | null;
        contact?: { id: number; name: string } | null;
    };
    emails: EmailMessage[];
}

interface TextThread {
    kind: 'text';
    key: string;
    contact: { id: number; name: string };
    texts: ThreadText[];
}

interface Props {
    client: Client;
    threads: ThreadSummary[];
    open: string;
    thread: EmailThread | TextThread | null;
    contacts: Contact[];
    can_text: boolean;
    replies_back: boolean;
    can_call: boolean;
    email_tracking: EmailTracking;
}

function firstChannel(contact: Contact | undefined): Channel {
    if (!contact) return 'email';
    if (contact.prefers === 'text' && contact.can_text) return 'text';
    if (contact.can_email) return 'email';
    return contact.can_text ? 'text' : 'email';
}

function SendMessage({
    client,
    contacts,
    repliesBack,
    open,
    onClose,
}: {
    client: Client;
    contacts: Contact[];
    repliesBack: boolean;
    open: boolean;
    onClose: () => void;
}) {
    const reachable = contacts.filter((c) => c.can_email || c.can_text);
    const first = reachable[0];
    const form = useForm({
        contact_id: first ? String(first.id) : '',
        channel: firstChannel(first),
        subject: '',
        body: '',
    });
    const contact = contacts.find((c) => String(c.id) === form.data.contact_id);
    const email = form.data.channel === 'email';
    const usable = contact && (email ? contact.can_email : contact.can_text);

    function pickContact(id: string) {
        const picked = contacts.find((c) => String(c.id) === id);
        form.setData((d) => ({
            ...d,
            contact_id: id,
            channel: firstChannel(picked),
        }));
    }

    function submit(event: FormEvent) {
        event.preventDefault();
        form.transform((d) => ({
            ...d,
            contact_id: Number(d.contact_id),
            subject: email ? d.subject : '',
        }));
        form.post(`/clients/${client.id}/messages`, {
            preserveScroll: true,
            onSuccess: () => {
                form.reset('subject', 'body');
                onClose();
            },
        });
    }

    return (
        <Dialog
            open={open}
            onClose={onClose}
            title="Send a message"
            description="Email or text a contact about something that isn't a ticket. They get a plain email or text, and their answer comes back here."
        >
            {reachable.length === 0 ? (
                <p className="text-sm text-muted-foreground">
                    No contact has an email address or a mobile number yet. Add one on the Contacts tab.
                </p>
            ) : (
                <form onSubmit={submit} className="space-y-4">
                    <Field label="To" error={form.errors.contact_id}>
                        <Select value={form.data.contact_id} onChange={(e) => pickContact(e.target.value)}>
                            {contacts.map((c) => (
                                <option key={c.id} value={c.id} disabled={!c.can_email && !c.can_text}>
                                    {c.name}
                                    {!c.can_email && !c.can_text
                                        ? ` (${c.no_email.toLowerCase()}, ${c.no_text.toLowerCase()})`
                                        : ''}
                                </option>
                            ))}
                        </Select>
                    </Field>
                    {contact && (
                        <fieldset className="space-y-2">
                            <legend className="text-sm font-medium">Send by</legend>
                            <div className="grid gap-2 sm:grid-cols-2">
                                {(['email', 'text'] as const).map((channel) => {
                                    const can = channel === 'email' ? contact.can_email : contact.can_text;
                                    const detail =
                                        channel === 'email'
                                            ? contact.can_email
                                                ? contact.email
                                                : contact.no_email
                                            : contact.can_text
                                              ? contact.phone
                                              : contact.no_text;
                                    const Icon = channel === 'email' ? Mail : MessageSquare;
                                    return (
                                        <label
                                            key={channel}
                                            className={`flex cursor-pointer items-start gap-2 rounded-md border px-3 py-2 text-sm ${
                                                form.data.channel === channel
                                                    ? 'border-primary bg-primary/5'
                                                    : 'border-border'
                                            } ${can ? '' : 'cursor-not-allowed opacity-60'}`}
                                        >
                                            <input
                                                type="radio"
                                                name="channel"
                                                className="sr-only"
                                                value={channel}
                                                checked={form.data.channel === channel}
                                                disabled={!can}
                                                onChange={() => form.setData('channel', channel)}
                                            />
                                            <Icon
                                                className="mt-0.5 size-4 shrink-0 text-muted-foreground"
                                                aria-hidden
                                            />
                                            <span className="min-w-0">
                                                <span className="block font-medium">
                                                    {channel === 'email' ? 'Email' : 'Text'}
                                                    {contact.prefers === channel && can && (
                                                        <span className="ml-1 font-normal text-muted-foreground">
                                                            (preferred)
                                                        </span>
                                                    )}
                                                </span>
                                                <span className="block truncate text-xs text-muted-foreground">
                                                    {detail}
                                                </span>
                                            </span>
                                        </label>
                                    );
                                })}
                            </div>
                        </fieldset>
                    )}
                    {email && (
                        <Field label="Subject" error={form.errors.subject}>
                            <Input
                                value={form.data.subject}
                                onChange={(e) => form.setData('subject', e.target.value)}
                            />
                        </Field>
                    )}
                    <Field
                        label="Message"
                        error={form.errors.body}
                        hint={
                            email
                                ? repliesBack
                                    ? 'Markdown works. It comes from your support address and their reply lands here.'
                                    : "Markdown works. Replies go to your sending address until email-to-ticket is set up, so they won't land here yet."
                                : 'Up to 1,400 characters. For account and service matters, not marketing.'
                        }
                    >
                        <Textarea
                            rows={email ? 8 : 4}
                            maxLength={email ? 20000 : 1400}
                            value={form.data.body}
                            onChange={(e) => form.setData('body', e.target.value)}
                        />
                    </Field>
                    <div className="flex justify-end gap-2">
                        <Button type="button" variant="outline" onClick={onClose}>
                            Cancel
                        </Button>
                        <Button
                            type="submit"
                            disabled={
                                form.processing ||
                                !usable ||
                                !form.data.body.trim() ||
                                (email && !form.data.subject.trim())
                            }
                        >
                            <Send className="size-4" aria-hidden />
                            {email ? 'Send email' : 'Send text'}
                        </Button>
                    </div>
                </form>
            )}
        </Dialog>
    );
}

function ThreadList({ threads, open, clientId }: { threads: ThreadSummary[]; open: string; clientId: number }) {
    const highlight = useLiveHighlight(threads, (thread) => thread.key);
    if (threads.length === 0) {
        return (
            <p className="text-sm text-muted-foreground">
                No conversations yet. Send a message to email or text a contact.
            </p>
        );
    }

    return (
        <ul className="-mx-2 max-h-[70vh] space-y-1 overflow-y-auto">
            {threads.map((thread) => {
                const Icon = thread.kind === 'email' ? Mail : MessageSquare;
                return (
                    <li key={thread.key} className={`rounded-md ${highlight(thread)}`}>
                        <Link
                            href={`/clients/${clientId}/messages?thread=${thread.key}`}
                            preserveScroll
                            className={`block rounded-md px-2 py-2 hover:bg-muted ${thread.key === open ? 'bg-muted' : ''}`}
                        >
                            <span className="flex items-baseline justify-between gap-2">
                                <span className="flex min-w-0 items-center gap-1.5">
                                    <Icon
                                        className="size-3.5 shrink-0 text-muted-foreground"
                                        aria-label={thread.kind}
                                    />
                                    <span
                                        className={`truncate text-sm text-foreground ${thread.unread > 0 ? 'font-semibold' : ''}`}
                                    >
                                        {thread.title}
                                    </span>
                                </span>
                                <span className="shrink-0 text-xs text-muted-foreground">
                                    {formatDateTime(thread.last_at)}
                                </span>
                            </span>
                            <span className="mt-0.5 flex min-w-0 items-center gap-2">
                                <span className="truncate text-xs text-muted-foreground">
                                    {thread.kind === 'email' && thread.contact_name ? `${thread.contact_name}. ` : ''}
                                    {thread.last_from_us ? 'You: ' : ''}
                                    {thread.last}
                                </span>
                                {thread.unread > 0 && <Badge variant="secondary">New</Badge>}
                                {thread.ticket_id && <Badge variant="outline">#{thread.ticket_id}</Badge>}
                            </span>
                        </Link>
                    </li>
                );
            })}
        </ul>
    );
}

function EmailBubble({
    email,
    tracking,
    className,
}: {
    email: EmailMessage;
    tracking: EmailTracking;
    className: string;
}) {
    const out = email.direction === 'out';
    return (
        <li className={`flex rounded-lg ${out ? 'justify-end' : 'justify-start'} ${className}`}>
            <div className="max-w-[90%] space-y-1 sm:max-w-[75%]">
                <div
                    className={`rounded-lg px-3 py-2 text-sm break-words whitespace-pre-wrap ${
                        out ? 'bg-primary text-primary-foreground' : 'bg-muted text-foreground'
                    }`}
                >
                    {email.body}
                </div>
                <div
                    className={`flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground ${out ? 'justify-end' : ''}`}
                >
                    <span>
                        {email.author}, {formatDateTime(email.created_at)}
                        {out && `, to ${email.address}`}
                    </span>
                    {out && email.emails[0] && <EmailStatus email={email.emails[0]} tracking={tracking} />}
                </div>
            </div>
        </li>
    );
}

function EmailConversation({
    thread,
    client,
    tracking,
    repliesBack,
}: {
    thread: EmailThread;
    client: Client;
    tracking: EmailTracking;
    repliesBack: boolean;
}) {
    const form = useForm({ body: '' });
    const ticket = useForm({});
    const end = useRef<HTMLLIElement>(null);
    const highlight = useLiveHighlight(thread.emails, (email) => email.id);
    const info = thread.email_thread;
    const answered = thread.emails.some((email) => email.direction === 'in');
    useEffect(() => end.current?.scrollIntoView({ block: 'nearest' }), [thread.key, thread.emails.length]);

    function submit(event: FormEvent) {
        event.preventDefault();
        form.post(`/clients/${client.id}/messages/${info.id}/replies`, {
            preserveScroll: true,
            onSuccess: () => form.setData('body', ''),
        });
    }

    return (
        <Panel
            title={info.subject}
            description={`Email with ${info.contact?.name ?? 'a removed contact'}`}
            actions={
                info.ticket_id ? (
                    <ButtonLink href={`/tickets/${info.ticket_id}`} variant="outline">
                        Ticket #{info.ticket_id}
                    </ButtonLink>
                ) : (
                    answered && (
                        <Button
                            type="button"
                            variant="outline"
                            disabled={ticket.processing}
                            onClick={() => ticket.post(`/clients/${client.id}/messages/${info.id}/ticket`)}
                        >
                            Make a ticket
                        </Button>
                    )
                )
            }
        >
            <div className="space-y-6">
                <ul className="max-h-[55vh] space-y-3 overflow-y-auto">
                    {thread.emails.map((email) => (
                        <EmailBubble key={email.id} email={email} tracking={tracking} className={highlight(email)} />
                    ))}
                    <li ref={end} aria-hidden />
                </ul>
                {(ticket.errors as Record<string, string>).ticket && (
                    <p className="text-sm text-destructive">{(ticket.errors as Record<string, string>).ticket}</p>
                )}
                <div className="border-t border-border pt-4">
                    {info.ticket_id ? (
                        <p className="text-sm text-muted-foreground">
                            This conversation is{' '}
                            <Link href={`/tickets/${info.ticket_id}`} className="underline">
                                ticket #{info.ticket_id}
                            </Link>{' '}
                            now. Their replies to these emails go on the ticket.
                        </p>
                    ) : (
                        <form onSubmit={submit} className="space-y-3">
                            <Field
                                label={`Email ${info.contact?.name ?? 'the contact'}`}
                                error={form.errors.body}
                                hint={repliesBack ? 'Markdown works. Their reply lands here.' : 'Markdown works.'}
                            >
                                <Textarea
                                    rows={4}
                                    value={form.data.body}
                                    onChange={(e) => form.setData('body', e.target.value)}
                                />
                            </Field>
                            <div className="flex justify-end">
                                <Button
                                    type="submit"
                                    disabled={form.processing || !form.data.body.trim() || !info.contact_id}
                                >
                                    Send email
                                </Button>
                            </div>
                        </form>
                    )}
                </div>
            </div>
        </Panel>
    );
}

function TextConversation({
    thread,
    client,
    contact,
    canText,
    canCall,
}: {
    thread: TextThread;
    client: Client;
    contact: Contact | undefined;
    canText: boolean;
    canCall: boolean;
}) {
    const canIntegrations = useCanIntegrations();
    const form = useForm({ body: '' });
    const end = useRef<HTMLLIElement>(null);
    const highlight = useLiveHighlight(thread.texts, (text) => text.id);
    useEffect(() => end.current?.scrollIntoView({ block: 'nearest' }), [thread.key, thread.texts.length]);

    function submit(event: FormEvent) {
        event.preventDefault();
        form.transform((d) => ({ contact_id: thread.contact.id, body: d.body }));
        form.post(`/clients/${client.id}/texts`, {
            preserveScroll: true,
            onSuccess: () => form.setData('body', ''),
        });
    }

    return (
        <Panel
            title={`Texts with ${thread.contact.name}`}
            description={contact?.phone || 'No mobile number on file'}
            actions={
                canCall && contact?.phone ? <CallBackButton phone={contact.phone} contactId={contact.id} /> : undefined
            }
        >
            <div className="space-y-6">
                <ul className="max-h-[55vh] space-y-3 overflow-y-auto">
                    {thread.texts.map((text) => (
                        <TextBubble key={text.id} text={text} clientId={client.id} className={highlight(text)} />
                    ))}
                    <li ref={end} aria-hidden />
                </ul>
                <div className="border-t border-border pt-4">
                    {!canText ? (
                        <div className="flex flex-wrap items-center gap-3 text-sm text-muted-foreground">
                            <p>Texting is off until Twilio is connected.</p>
                            {canIntegrations && (
                                <ButtonLink href="/settings/integrations#twilio" variant="outline">
                                    Integrations
                                </ButtonLink>
                            )}
                        </div>
                    ) : !contact?.can_text ? (
                        <p className="text-sm text-muted-foreground">
                            {thread.contact.name} can't be texted:{' '}
                            {(contact?.no_text ?? 'no mobile number').toLowerCase()}.
                        </p>
                    ) : (
                        <form onSubmit={submit} className="space-y-3">
                            <Field
                                label={`Text ${thread.contact.name}`}
                                error={form.errors.body}
                                hint="Their reply comes back here. Replies on a ticket text from the ticket instead."
                            >
                                <Textarea
                                    rows={3}
                                    maxLength={1400}
                                    value={form.data.body}
                                    onChange={(e) => form.setData('body', e.target.value)}
                                />
                            </Field>
                            <div className="flex justify-end">
                                <Button type="submit" disabled={form.processing || !form.data.body.trim()}>
                                    Send text
                                </Button>
                            </div>
                        </form>
                    )}
                </div>
            </div>
        </Panel>
    );
}

export default function ClientMessages({
    client,
    threads,
    open,
    thread,
    contacts,
    can_text,
    replies_back,
    can_call,
    email_tracking,
}: Props) {
    const [sending, setSending] = useState(false);

    return (
        <ClientLayout client={client}>
            <div className="space-y-6">
                <div className="flex flex-wrap items-center justify-between gap-3">
                    <p className="text-sm text-muted-foreground">
                        Emails and texts with this client's contacts outside tickets. They see a normal email or text.
                    </p>
                    <Button type="button" onClick={() => setSending(true)}>
                        <Send className="size-4" aria-hidden />
                        Send a message
                    </Button>
                </div>
                <div className="grid gap-6 lg:grid-cols-[20rem_1fr] [&>*]:min-w-0">
                    <Panel title="Conversations">
                        <ThreadList threads={threads} open={open} clientId={client.id} />
                    </Panel>
                    {thread?.kind === 'email' && (
                        <EmailConversation
                            thread={thread}
                            client={client}
                            tracking={email_tracking}
                            repliesBack={replies_back}
                        />
                    )}
                    {thread?.kind === 'text' && (
                        <TextConversation
                            thread={thread}
                            client={client}
                            contact={contacts.find((c) => c.id === thread.contact.id)}
                            canText={can_text}
                            canCall={can_call}
                        />
                    )}
                </div>
            </div>
            <SendMessage
                client={client}
                contacts={contacts}
                repliesBack={replies_back}
                open={sending}
                onClose={() => setSending(false)}
            />
        </ClientLayout>
    );
}
