import { Link, router, useForm } from '@inertiajs/react';

import Markdown from '@/components/Markdown';
import { Button, Field, PageHeader, Panel, inputClass } from '@/components/ui';
import AppLayout from '@/layouts/AppLayout';
import { formatDate, formatDateTime } from '@/lib/format';
import type { Client } from '@/types';

import Answers from './Answers';
import { RequestBadge } from './RequestBadge';
import { type AttachedRecord, type FormRequest, type Question, answeredCount } from './types';

interface Props {
    request: FormRequest;
    /** The message to the client, rendered from Markdown. */
    message_html: string;
    questions: Question[];
    client: Client;
    record: AttachedRecord | null;
    people: { requested_by?: string; submitted_by?: string };
    can_send: boolean;
    /** The link to fill it in without signing in, for staff who may send forms. */
    link: FormLink | null;
    can_text: boolean;
}

interface FormLink {
    url: string;
    for: string | null;
    expires_at: string;
    expired: boolean;
}

export default function FormRequestShow({
    request,
    message_html,
    questions,
    client,
    record,
    people,
    can_send,
    link,
    can_text,
}: Props) {
    const [answered, asked] = answeredCount(questions, request.answers);

    return (
        <AppLayout title={request.title}>
            <PageHeader
                title={request.title}
                description={
                    <>
                        <Link href={`/clients/${client.id}/forms`} className="hover:underline">
                            {client.name}
                        </Link>
                        {record && (
                            <>
                                {' · '}
                                <Link href={record.href} className="hover:underline">
                                    {record.title}
                                </Link>
                            </>
                        )}
                    </>
                }
                actions={
                    <div className="flex items-center gap-3">
                        <RequestBadge request={request} />
                        {can_send && request.status === 'submitted' && (
                            <Button
                                variant="outline"
                                onClick={() => router.post(`/form-requests/${request.id}/reopening`)}
                            >
                                Reopen for changes
                            </Button>
                        )}
                    </div>
                }
            />
            <div className="grid grid-cols-1 gap-6 lg:grid-cols-3">
                <div className="lg:col-span-2">
                    <Panel
                        title={request.status === 'submitted' ? 'Answers' : 'Answers so far'}
                        description={`${answered} of ${asked} questions answered`}
                    >
                        <Answers
                            questions={questions}
                            answers={request.answers}
                            filesUrl={`/form-requests/${request.id}/files/`}
                        />
                    </Panel>
                </div>
                <div className="space-y-6">
                    <Panel title="Details">
                        <dl className="space-y-2 text-sm">
                            <Detail label="Sent">
                                {people.requested_by
                                    ? `${formatDate(request.created_at)} by ${people.requested_by}`
                                    : `Started by the client ${formatDate(request.created_at)}`}
                            </Detail>
                            {request.due_on && <Detail label="Due">{formatDate(request.due_on)}</Detail>}
                            {request.submitted_at && (
                                <Detail label="Answered">
                                    {formatDateTime(request.submitted_at)}
                                    {people.submitted_by && ` by ${people.submitted_by}`}
                                </Detail>
                            )}
                        </dl>
                        {message_html && (
                            <div className="mt-4 border-t border-border pt-3 text-sm">
                                <p className="mb-1 font-medium text-muted-foreground">Message to the client</p>
                                <Markdown html={message_html} />
                            </div>
                        )}
                    </Panel>
                    {can_send && <LinkPanel request={request} link={link} canText={can_text} />}
                    {can_send && (
                        <Button
                            variant="outline"
                            className="text-destructive"
                            onClick={() => {
                                if (window.confirm('Delete this request and its answers?')) {
                                    router.delete(`/form-requests/${request.id}`);
                                }
                            }}
                        >
                            Delete request
                        </Button>
                    )}
                </div>
            </div>
        </AppLayout>
    );
}

function Detail({ label, children }: { label: string; children: React.ReactNode }) {
    return (
        <div className="flex justify-between gap-3">
            <dt className="text-muted-foreground">{label}</dt>
            <dd className="text-right text-foreground">{children}</dd>
        </div>
    );
}

/** A link to fill in this one form without signing in, to copy or text to anyone. */
function LinkPanel({ request, link, canText }: { request: FormRequest; link: FormLink | null; canText: boolean }) {
    const make = useForm({ for: link?.for ?? '' });
    const text = useForm({ phone: '' });
    const working = link && !link.expired;
    const base = `/form-requests/${request.id}/link`;

    return (
        <Panel
            title="Link to fill in"
            description="Anyone with the link can fill in this form without signing in, and send it once."
        >
            <div className="space-y-4 text-sm">
                {working ? (
                    <>
                        <div className="flex gap-2">
                            <input
                                className={inputClass}
                                readOnly
                                value={link.url}
                                onFocus={(e) => e.target.select()}
                            />
                            <Button
                                type="button"
                                variant="outline"
                                onClick={() => void navigator.clipboard?.writeText(link.url)}
                            >
                                Copy
                            </Button>
                        </div>
                        <p className="text-muted-foreground">
                            {link.for && `For ${link.for}. `}
                            {request.status === 'submitted'
                                ? 'The form was sent, so the link only says thanks until you reopen it.'
                                : `Works until ${formatDate(link.expires_at)} or until the form is sent.`}
                        </p>
                        {canText && request.status === 'open' && (
                            <form
                                className="flex items-end gap-2"
                                onSubmit={(e) => {
                                    e.preventDefault();
                                    text.post(`${base}/texts`, { onSuccess: () => text.reset() });
                                }}
                            >
                                <div className="flex-1">
                                    <Field label="Text it to" error={text.errors.phone}>
                                        <input
                                            type="tel"
                                            className={inputClass}
                                            placeholder="(616) 555-0123"
                                            value={text.data.phone}
                                            onChange={(e) => text.setData('phone', e.target.value)}
                                        />
                                    </Field>
                                </div>
                                <Button type="submit" variant="outline" disabled={text.processing}>
                                    Text
                                </Button>
                            </form>
                        )}
                    </>
                ) : (
                    <p className="text-muted-foreground">
                        {link?.expired ? 'The link expired.' : 'No link yet.'} Make one to copy or text to someone who
                        doesn't sign in to the portal.
                    </p>
                )}
                <form
                    className="flex items-end gap-2"
                    onSubmit={(e) => {
                        e.preventDefault();
                        if (!working || window.confirm('Make a new link? The current one stops working.')) {
                            make.post(base);
                        }
                    }}
                >
                    <div className="flex-1">
                        <Field label="For" error={make.errors.for}>
                            <input
                                className={inputClass}
                                placeholder="Who'll fill it in (optional)"
                                value={make.data.for}
                                onChange={(e) => make.setData('for', e.target.value)}
                            />
                        </Field>
                    </div>
                    <Button type="submit" variant="outline" disabled={make.processing}>
                        {working ? 'New link' : 'Make link'}
                    </Button>
                </form>
                {working && (
                    <button
                        type="button"
                        className="text-destructive hover:underline"
                        onClick={() => router.delete(base)}
                    >
                        Turn off the link
                    </button>
                )}
            </div>
        </Panel>
    );
}
