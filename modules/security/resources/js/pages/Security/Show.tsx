import { router, useForm } from '@inertiajs/react';
import { Download } from 'lucide-react';
import type { FormEvent } from 'react';

import Markdown from '@/components/Markdown';
import { Badge, Button, Field, PageHeader, Panel, inputClass } from '@/components/ui';
import AppLayout from '@/layouts/AppLayout';
import { formatDateTime } from '@/lib/format';

import { SeverityBadge, StatusBadge } from './badges';
import { type Entry, type Report, type Severity, type Status, severities, statuses } from './types';

interface Props {
    report: Report;
    history: Entry[];
    products: string[];
    can_manage: boolean;
}

export default function SecurityShow({ report, history, products, can_manage }: Props) {
    const remove = () => {
        if (confirm(`Delete report #${report.id}, its emails, and its files for good?`)) {
            router.delete(`/security/reports/${report.id}`);
        }
    };

    return (
        <AppLayout title={`Security report #${report.id}`}>
            <PageHeader
                title={report.title}
                description={
                    <span className="inline-flex flex-wrap items-center gap-2">
                        <span>#{report.id}</span>
                        <StatusBadge status={report.status} />
                        {report.severity && <SeverityBadge severity={report.severity} />}
                        {report.product && <span>{report.product}</span>}
                    </span>
                }
                actions={
                    can_manage && (
                        <Button variant="ghost" onClick={remove}>
                            Delete
                        </Button>
                    )
                }
            />
            <div className="grid grid-cols-1 gap-6 lg:grid-cols-[1fr_20rem]">
                <div className="min-w-0 space-y-6">
                    <p className="rounded-md bg-warning/10 px-3 py-2 text-sm">
                        Emails here come from strangers. Links aren't clickable on purpose, and files only download.
                        Open them somewhere safe.
                    </p>
                    {history.map((entry) =>
                        entry.kind === 'change' ? (
                            <p key={entry.id} className="px-4 text-xs break-words text-muted-foreground">
                                {formatDateTime(entry.created_at)} · {entry.user?.name ?? 'Someone'}: {entry.body}
                            </p>
                        ) : (
                            <EntryPanel key={entry.id} reportId={report.id} entry={entry} />
                        ),
                    )}
                    {can_manage && <NoteForm report={report} />}
                </div>
                <div className="space-y-6">
                    <Panel title="Reporter">
                        <p className="text-sm break-words">{report.reporter_name || 'No name given'}</p>
                        <p className="mt-1 text-sm break-all text-muted-foreground">
                            {report.reporter_email || 'No address'}
                        </p>
                        <p className="mt-3 text-xs text-muted-foreground">
                            Answer from your own mailbox, and copy your security address so your reply is kept here.
                        </p>
                    </Panel>
                    {can_manage ? (
                        <DetailsForm key={report.updated_at} report={report} products={products} />
                    ) : (
                        report.advisory_url && (
                            <Panel title="Advisory">
                                <AdvisoryLink url={report.advisory_url} />
                            </Panel>
                        )
                    )}
                </div>
            </div>
        </AppLayout>
    );
}

function EntryPanel({ reportId, entry }: { reportId: number; entry: Entry }) {
    const email = entry.kind === 'email';

    return (
        <Panel className={email ? undefined : 'bg-muted/40'}>
            <div className="mb-3 flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                {email ? (
                    <>
                        <span className="break-all">
                            {entry.from_name && <span className="font-medium text-foreground">{entry.from_name} </span>}
                            {entry.from_address || 'Unknown sender'}
                        </span>
                        {entry.sender_verified ? (
                            <Badge variant="success">Sender verified</Badge>
                        ) : (
                            <Badge variant="outline">Sender not verified</Badge>
                        )}
                    </>
                ) : (
                    <>
                        <span className="font-medium text-foreground">{entry.user?.name ?? 'Someone'}</span>
                        <Badge variant="secondary">Staff note</Badge>
                    </>
                )}
                <span>{formatDateTime(entry.created_at)}</span>
            </div>
            {entry.body_html ? (
                <Markdown html={entry.body_html} />
            ) : (
                <p className="text-sm break-words whitespace-pre-wrap">{entry.body}</p>
            )}
            {entry.attachments && entry.attachments.length > 0 && (
                <ul className="mt-4 space-y-1 border-t pt-3 text-sm">
                    {entry.attachments.map((file) => (
                        <li key={file.id}>
                            <a
                                href={`/security/reports/${reportId}/attachments/${file.id}`}
                                download
                                className="inline-flex items-center gap-2 break-all text-primary hover:underline"
                            >
                                <Download className="size-4 shrink-0" />
                                {file.name}
                                <span className="text-xs whitespace-nowrap text-muted-foreground">
                                    {Math.max(1, Math.round(file.size / 1024))} KB
                                </span>
                            </a>
                        </li>
                    ))}
                </ul>
            )}
        </Panel>
    );
}

function AdvisoryLink({ url }: { url: string }) {
    return (
        <a
            href={url}
            target="_blank"
            rel="noopener noreferrer"
            className="text-sm break-all text-primary hover:underline"
        >
            {url}
        </a>
    );
}

function DetailsForm({ report, products }: { report: Report; products: string[] }) {
    const form = useForm({
        title: report.title,
        product: report.product,
        status: report.status,
        severity: report.severity,
        advisory_url: report.advisory_url,
    });

    function submit(event: FormEvent) {
        event.preventDefault();
        form.put(`/security/reports/${report.id}`, { preserveScroll: true });
    }

    return (
        <Panel title="Details">
            <form onSubmit={submit} className="space-y-3">
                <Field label="Status" error={form.errors.status}>
                    <select
                        value={form.data.status}
                        onChange={(e) => form.setData('status', e.target.value as Status)}
                        className={inputClass}
                    >
                        {statuses.map((s) => (
                            <option key={s.value} value={s.value}>
                                {s.label}
                            </option>
                        ))}
                    </select>
                </Field>
                <Field label="Severity" error={form.errors.severity}>
                    <select
                        value={form.data.severity}
                        onChange={(e) => form.setData('severity', e.target.value as Severity)}
                        className={inputClass}
                    >
                        {severities.map((s) => (
                            <option key={s.value} value={s.value}>
                                {s.label}
                            </option>
                        ))}
                    </select>
                </Field>
                <Field label="Product" error={form.errors.product}>
                    <input
                        list="security-products"
                        value={form.data.product}
                        onChange={(e) => form.setData('product', e.target.value)}
                        className={inputClass}
                    />
                </Field>
                <datalist id="security-products">
                    {products.map((name) => (
                        <option key={name} value={name} />
                    ))}
                </datalist>
                <Field label="Title" error={form.errors.title}>
                    <input
                        value={form.data.title}
                        onChange={(e) => form.setData('title', e.target.value)}
                        className={inputClass}
                    />
                </Field>
                <Field
                    label="Advisory"
                    hint="Where the fix is tracked, such as a GitHub security advisory."
                    error={form.errors.advisory_url}
                >
                    <input
                        type="url"
                        value={form.data.advisory_url}
                        onChange={(e) => form.setData('advisory_url', e.target.value)}
                        className={inputClass}
                        placeholder="https://"
                    />
                </Field>
                {report.advisory_url && <AdvisoryLink url={report.advisory_url} />}
                <Button type="submit" className="w-full" disabled={form.processing}>
                    Save
                </Button>
            </form>
        </Panel>
    );
}

function NoteForm({ report }: { report: Report }) {
    const form = useForm({ body: '' });

    function submit(event: FormEvent) {
        event.preventDefault();
        form.post(`/security/reports/${report.id}/notes`, { preserveScroll: true, onSuccess: () => form.reset() });
    }

    return (
        <Panel title="Add a note" description="Only staff who can see security reports see it.">
            <form onSubmit={submit} className="space-y-3">
                <Field label="Note" error={form.errors.body}>
                    <textarea
                        rows={3}
                        value={form.data.body}
                        onChange={(e) => form.setData('body', e.target.value)}
                        className={inputClass}
                    />
                </Field>
                <Button type="submit" disabled={form.processing}>
                    Add note
                </Button>
            </form>
        </Panel>
    );
}
