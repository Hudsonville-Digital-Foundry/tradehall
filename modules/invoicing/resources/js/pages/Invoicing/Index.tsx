import { Link } from '@inertiajs/react';
import { Building2, Eye, Printer } from 'lucide-react';

import type { CustomFieldList } from '@/components/CustomFields';
import { type Column, DataTable } from '@/components/DataTable';
import { ButtonLink, PageHeader } from '@/components/ui';
import AppLayout from '@/layouts/AppLayout';
import { formatDate, formatMoney } from '@/lib/format';
import type { ListState } from '@/types';

import StatusBadge from './StatusBadge';
import type { Invoice } from './types';

interface Props {
    custom_fields: CustomFieldList;
    invoices: Invoice[];
    list: ListState;
    monthly_revenue: string;
    /** What open invoices still owe after partial payments, matching the dashboard. */
    outstanding: string;
    overdue: number;
    can_create: boolean;
}

function Stat({ label, value }: { label: string; value: string }) {
    return (
        <div className="rounded-lg border border-border bg-card px-4 py-3">
            <div className="text-xs font-medium tracking-wide text-muted-foreground uppercase">{label}</div>
            <div className="mt-1 text-xl font-semibold text-foreground">{value}</div>
        </div>
    );
}

export default function InvoicesIndex({
    custom_fields,
    invoices,
    list,
    monthly_revenue,
    outstanding,
    overdue,
    can_create,
}: Props) {
    const columns: Column<Invoice>[] = [
        {
            key: 'number',
            header: 'Number',
            sort: 'number',
            sortFirst: 'desc',
            cell: (invoice) => (
                <div>
                    <Link
                        href={`/invoices/${invoice.id}`}
                        className="font-medium whitespace-nowrap text-foreground hover:text-primary hover:underline"
                    >
                        {invoice.number}
                    </Link>
                    <div className="mt-0.5 text-xs text-muted-foreground sm:hidden">{invoice.client?.name}</div>
                </div>
            ),
        },
        {
            key: 'client',
            header: 'Client',
            sort: 'client',
            hideOnPhones: true,
            cell: (invoice) =>
                invoice.client && (
                    <Link href={`/clients/${invoice.client.id}`} className="hover:underline">
                        {invoice.client.name}
                    </Link>
                ),
        },
        {
            key: 'issued',
            header: 'Issued',
            sort: 'issued',
            sortFirst: 'desc',
            hideOnPhones: true,
            cell: (invoice) => <span className="whitespace-nowrap">{formatDate(invoice.issued_on)}</span>,
        },
        {
            key: 'due',
            header: 'Due',
            sort: 'due',
            hideOnPhones: true,
            cell: (invoice) => <span className="whitespace-nowrap">{formatDate(invoice.due_on)}</span>,
        },
        { key: 'status', header: 'Status', cell: (invoice) => <StatusBadge invoice={invoice} /> },
        {
            key: 'total',
            header: 'Total',
            sort: 'total',
            sortFirst: 'desc',
            align: 'right',
            cell: (invoice) => formatMoney(invoice.total),
        },
    ];

    return (
        <AppLayout title="Invoices">
            <PageHeader
                title="Invoices"
                actions={
                    <>
                        <ButtonLink href="/invoices/unbilled" variant="outline">
                            Unbilled work
                        </ButtonLink>
                        {can_create && <ButtonLink href="/invoices/create">New invoice</ButtonLink>}
                    </>
                }
            />
            <div className="mb-6 grid grid-cols-2 gap-3 sm:grid-cols-3 sm:gap-4">
                <Stat label="Recurring per month" value={formatMoney(monthly_revenue)} />
                <Stat label="Outstanding" value={formatMoney(outstanding)} />
                <Stat label="Overdue" value={`${overdue} invoice${overdue === 1 ? '' : 's'}`} />
            </div>
            <DataTable
                list={list}
                rows={invoices}
                columns={columns}
                rowKey={(invoice) => invoice.id}
                customFields={custom_fields}
                empty="No invoices yet."
                rowActions={(invoice) => [
                    { label: 'Open', icon: Eye, href: `/invoices/${invoice.id}` },
                    {
                        label: 'Print or save as PDF',
                        icon: Printer,
                        href: `/invoices/${invoice.id}/print`,
                        newTab: true,
                    },
                    invoice.client && { label: 'Go to client', icon: Building2, href: `/clients/${invoice.client.id}` },
                ]}
            />
        </AppLayout>
    );
}
