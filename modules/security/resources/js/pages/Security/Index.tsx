import { Link } from '@inertiajs/react';
import { Eye } from 'lucide-react';

import { type Column, DataTable } from '@/components/DataTable';
import { PageHeader } from '@/components/ui';
import AppLayout from '@/layouts/AppLayout';
import { formatDate } from '@/lib/format';
import type { ListState } from '@/types';

import { SeverityBadge, StatusBadge } from './badges';
import type { Report } from './types';

export default function SecurityIndex({ reports, list }: { reports: Report[]; list: ListState }) {
    const columns: Column<Report>[] = [
        {
            key: 'title',
            header: 'Report',
            sort: 'title',
            cell: (report) => (
                <div className="min-w-0">
                    <Link
                        href={`/security/reports/${report.id}`}
                        className="font-medium break-words text-foreground hover:text-primary hover:underline"
                    >
                        {report.title}
                    </Link>
                    <div className="text-xs break-all text-muted-foreground">
                        #{report.id} · {report.reporter_name || report.reporter_email || 'Unknown sender'}
                    </div>
                </div>
            ),
        },
        {
            key: 'product',
            header: 'Product',
            sort: 'product',
            cell: (report) => report.product || <span className="text-muted-foreground">Not set</span>,
        },
        {
            key: 'severity',
            header: 'Severity',
            sort: 'severity',
            sortFirst: 'desc',
            cell: (report) => <SeverityBadge severity={report.severity} />,
        },
        { key: 'status', header: 'Status', cell: (report) => <StatusBadge status={report.status} /> },
        {
            key: 'created',
            header: 'Received',
            sort: 'created',
            sortFirst: 'desc',
            cell: (report) => (
                <span className="whitespace-nowrap text-muted-foreground">{formatDate(report.created_at)}</span>
            ),
        },
    ];

    return (
        <AppLayout title="Security reports">
            <PageHeader
                title="Security reports"
                description="Vulnerability reports sent to your security address. Only people allowed to see them do."
            />
            <DataTable
                list={list}
                rows={reports}
                columns={columns}
                rowKey={(report) => report.id}
                empty="No open security reports."
                rowActions={(report) => [{ label: 'Open', icon: Eye, href: `/security/reports/${report.id}` }]}
            />
        </AppLayout>
    );
}
