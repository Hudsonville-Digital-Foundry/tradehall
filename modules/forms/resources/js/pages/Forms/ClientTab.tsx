import { Link, useForm } from '@inertiajs/react';

import { Button, Cell, Field, Panel, Table, inputClass } from '@/components/ui';
import ClientLayout from '@/layouts/ClientLayout';
import { formatDate } from '@/lib/format';
import type { Client } from '@/types';

import { RequestBadge } from './RequestBadge';
import type { FormRequest, IntakeForm } from './types';

interface Props {
    client: Client;
    requests: FormRequest[];
    forms: IntakeForm[];
    records: { value: string; label: string; group: string }[];
    can_send: boolean;
}

export default function ClientForms({ client, requests, forms, records, can_send }: Props) {
    return (
        <ClientLayout client={client}>
            <div className="space-y-6">
                {can_send && <SendForm client={client} forms={forms} records={records} />}
                <Panel title="Forms">
                    <Table
                        headers={['Form', 'Sent', 'Answered', 'Status']}
                        hideOnPhones={[2, 3]}
                        empty="No forms sent yet."
                    >
                        {requests.map((request) => (
                            <tr key={request.id}>
                                <Cell>
                                    <Link
                                        href={`/form-requests/${request.id}`}
                                        className="font-medium text-primary hover:underline"
                                    >
                                        {request.title}
                                    </Link>
                                </Cell>
                                <Cell>{formatDate(request.created_at)}</Cell>
                                <Cell>{request.submitted_at ? formatDate(request.submitted_at) : 'Not yet'}</Cell>
                                <Cell>
                                    <RequestBadge request={request} />
                                </Cell>
                            </tr>
                        ))}
                    </Table>
                </Panel>
            </div>
        </ClientLayout>
    );
}

function SendForm({ client, forms, records }: Pick<Props, 'client' | 'forms' | 'records'>) {
    const preset =
        typeof window === 'undefined' ? '' : (new URLSearchParams(window.location.search).get('record') ?? '');
    const form = useForm({
        form_id: forms[0]?.id ?? 0,
        client_id: client.id,
        record: records.some((record) => record.value === preset) ? preset : '',
        due_on: '',
        message: '',
        delivery: 'email',
        link_for: '',
    });
    const { data, setData, errors, processing } = form;
    const groups = [...new Set(records.map((record) => record.group))];

    if (forms.length === 0) {
        return (
            <Panel title="Send a form">
                <p className="text-sm text-muted-foreground">
                    Build a form first under{' '}
                    <Link href="/forms" className="text-primary underline">
                        Forms
                    </Link>
                    .
                </p>
            </Panel>
        );
    }

    return (
        <Panel
            title="Send a form"
            description={
                data.delivery === 'link'
                    ? 'Makes a link anyone can fill it in from without signing in. Nobody is emailed; copy or text the link.'
                    : 'Their portal contacts get an email with a link to fill it in.'
            }
        >
            <form
                onSubmit={(e) => {
                    e.preventDefault();
                    form.post('/form-requests');
                }}
                className="grid grid-cols-1 gap-3 md:grid-cols-2"
            >
                <Field label="Form" error={errors.form_id}>
                    <select
                        className={inputClass}
                        value={data.form_id}
                        onChange={(e) => setData('form_id', Number(e.target.value))}
                    >
                        {forms.map((option) => (
                            <option key={option.id} value={option.id}>
                                {option.name}
                            </option>
                        ))}
                    </select>
                </Field>
                <Field label="For" error={errors.record} hint="Answers can fill the record's fields.">
                    <select
                        className={inputClass}
                        value={data.record}
                        onChange={(e) => setData('record', e.target.value)}
                    >
                        <option value="">The client in general</option>
                        {groups.map((group) => (
                            <optgroup key={group} label={group}>
                                {records
                                    .filter((record) => record.group === group)
                                    .map((record) => (
                                        <option key={record.value} value={record.value}>
                                            {record.label}
                                        </option>
                                    ))}
                            </optgroup>
                        ))}
                    </select>
                </Field>
                <Field label="Due" error={errors.due_on}>
                    <input
                        type="date"
                        className={inputClass}
                        value={data.due_on}
                        onChange={(e) => setData('due_on', e.target.value)}
                    />
                </Field>
                <Field label="Message" error={errors.message}>
                    <input
                        className={inputClass}
                        placeholder="Optional note shown with the form"
                        value={data.message}
                        onChange={(e) => setData('message', e.target.value)}
                    />
                </Field>
                <Field label="How" error={errors.delivery}>
                    <select
                        className={inputClass}
                        value={data.delivery}
                        onChange={(e) => setData('delivery', e.target.value)}
                    >
                        <option value="email">Email their portal contacts</option>
                        <option value="link">Make a link to copy or text</option>
                    </select>
                </Field>
                {data.delivery === 'link' && (
                    <Field label="For" error={errors.link_for} hint="Who'll fill it in. Doesn't need to be a contact.">
                        <input
                            className={inputClass}
                            placeholder="Optional, such as Mary Kasa"
                            value={data.link_for}
                            onChange={(e) => setData('link_for', e.target.value)}
                        />
                    </Field>
                )}
                <div className="md:col-span-2">
                    <Button type="submit" disabled={processing}>
                        {data.delivery === 'link' ? 'Make link' : 'Send'}
                    </Button>
                </div>
            </form>
        </Panel>
    );
}
