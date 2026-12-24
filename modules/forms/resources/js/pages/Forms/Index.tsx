import { Link } from '@inertiajs/react';
import { Building2, Eye, RotateCcw } from 'lucide-react';

import { type Column, DataTable } from '@/components/DataTable';
import { Badge, ButtonLink, PageHeader, Panel } from '@/components/ui';
import AppLayout from '@/layouts/AppLayout';
import { formatDate } from '@/lib/format';
import type { ListState } from '@/types';

import { RequestBadge } from './RequestBadge';
import type { FormRequest, IntakeForm } from './types';

interface Props {
    forms: IntakeForm[];
    requests: FormRequest[];
    list: ListState;
    can_manage: boolean;
    can_send: boolean;
}

export default function FormsIndex({ forms, requests, list, can_manage, can_send }: Props) {
    const columns: Column<FormRequest>[] = [
        {
            key: 'title',
            header: 'Form',
            sort: 'title',
            cell: (request) => (
                <div>
                    <Link
                        href={`/form-requests/${request.id}`}
                        className="font-medium text-foreground hover:text-primary hover:underline"
                    >
                        {request.title}
                    </Link>
                    <div className="mt-0.5 text-xs text-muted-foreground sm:hidden">{request.client?.name}</div>
                </div>
            ),
        },
        {
            key: 'client',
            header: 'Client',
            sort: 'client',
            hideOnPhones: true,
            cell: (request) => request.client?.name,
        },
        {
            key: 'updated',
            header: 'Updated',
            sort: 'updated',
            sortFirst: 'desc',
            hideOnPhones: true,
            cell: (request) => (
                <div>
                    <div className="whitespace-nowrap">{formatDate(request.submitted_at ?? request.updated_at)}</div>
                    {request.due_on && request.status === 'open' && (
                        <div className="text-xs text-muted-foreground">Due {formatDate(request.due_on)}</div>
                    )}
                </div>
            ),
        },
        { key: 'status', header: 'Status', cell: (request) => <RequestBadge request={request} /> },
    ];

    return (
        <AppLayout title="Forms">
            <PageHeader
                title="Forms"
                description="Intake forms clients fill in from the portal. Send one from a client's Forms tab or a project."
                actions={can_manage && <ButtonLink href="/forms/create">New form</ButtonLink>}
            />
            <div className="grid grid-cols-1 gap-6 lg:grid-cols-3">
                <div className="min-w-0 lg:col-span-2">
                    <DataTable
                        list={list}
                        rows={requests}
                        columns={columns}
                        rowKey={(request) => request.id}
                        empty="No forms sent yet."
                        rowActions={(request) => [
                            { label: 'Open', icon: Eye, href: `/form-requests/${request.id}` },
                            request.client && {
                                label: 'Go to client',
                                icon: Building2,
                                href: `/clients/${request.client.id}`,
                            },
                            can_send &&
                                request.status === 'submitted' && {
                                    label: 'Reopen for changes',
                                    icon: RotateCcw,
                                    method: 'post',
                                    href: `/form-requests/${request.id}/reopening`,
                                    confirm: {
                                        title: `Reopen ${request.title}?`,
                                        description:
                                            'The client can change their answers and submit again from the portal.',
                                    },
                                },
                        ]}
                    />
                </div>
                <Panel title="Your forms">
                    {forms.length === 0 ? (
                        <p className="text-sm text-muted-foreground">
                            No forms yet.{can_manage && ' Start from a template or build your own.'}
                        </p>
                    ) : (
                        <ul className="divide-y divide-border">
                            {forms.map((form) => (
                                <li key={form.id} className="py-2">
                                    <div className="flex items-center justify-between gap-2">
                                        {can_manage ? (
                                            <Link
                                                href={`/forms/${form.id}/edit`}
                                                className="font-medium text-primary hover:underline"
                                            >
                                                {form.name}
                                            </Link>
                                        ) : (
                                            <span className="font-medium">{form.name}</span>
                                        )}
                                        <span className="text-xs text-muted-foreground">
                                            {form.questions.filter((q) => q.type !== 'section').length} questions
                                        </span>
                                    </div>
                                    <div className="mt-1 flex flex-wrap gap-1">
                                        {form.clients_can_start && <Badge variant="info">Clients can start it</Badge>}
                                        {form.public_slug && (
                                            <a href={`/inquire/${form.public_slug}`} target="_blank" rel="noopener">
                                                <Badge variant="success">Public page</Badge>
                                            </a>
                                        )}
                                        {form.creates && <Badge variant="secondary">Creates a {form.creates}</Badge>}
                                    </div>
                                </li>
                            ))}
                        </ul>
                    )}
                </Panel>
            </div>
        </AppLayout>
    );
}
