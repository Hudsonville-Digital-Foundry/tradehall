import { Link } from '@inertiajs/react';

import { ButtonLink, Cell, PageHeader, Panel, Table } from '@/components/ui';
import AppLayout from '@/layouts/AppLayout';
import { formatDate, formatMoney } from '@/lib/format';
import type { Client } from '@/types';

interface BillableItem {
    id: number;
    source: string;
    description: string;
    quantity: string;
    unit_price: string;
    created_at: string;
}

interface UnbilledClient {
    client: Client;
    items: BillableItem[];
    total: string;
    can_manage: boolean;
}

interface Props {
    clients: UnbilledClient[];
    total: string;
    /** Each module's name by its ID, for the From column. */
    sources?: Record<string, string>;
}

export default function UnbilledWork({ clients, total, sources = {} }: Props) {
    const count = clients.length;

    return (
        <AppLayout title="Unbilled work">
            <PageHeader
                title="Unbilled work"
                description={
                    count === 0
                        ? 'Nothing is waiting to be billed.'
                        : `${formatMoney(total)} waiting to be billed for ${count} client${count === 1 ? '' : 's'}. Review a client's work to put it on an invoice.`
                }
                actions={
                    <ButtonLink href="/invoices" variant="outline">
                        All invoices
                    </ButtonLink>
                }
            />
            <div className="space-y-6">
                {clients.map(({ client, items, total: clientTotal, can_manage }) => (
                    <Panel
                        key={client.id}
                        title={client.name}
                        description={`${items.length} item${items.length === 1 ? '' : 's'}, ${formatMoney(clientTotal)}`}
                        actions={
                            <div className="flex flex-wrap gap-2">
                                <ButtonLink href={`/clients/${client.id}/invoices`} variant="outline">
                                    Client billing
                                </ButtonLink>
                                {can_manage && (
                                    <ButtonLink href={`/invoices/create?client=${client.id}&unbilled=1`}>
                                        Invoice {formatMoney(clientTotal)}
                                    </ButtonLink>
                                )}
                            </div>
                        }
                    >
                        <Table
                            headers={['From', 'Description', 'Recorded', 'Qty', 'Price', 'Amount']}
                            hideOnPhones={[1, 3, 5]}
                        >
                            {items.map((item) => (
                                <tr key={item.id}>
                                    <Cell className="text-muted-foreground">{sources[item.source] ?? item.source}</Cell>
                                    <Cell>{item.description}</Cell>
                                    <Cell className="whitespace-nowrap text-muted-foreground">
                                        {formatDate(item.created_at)}
                                    </Cell>
                                    <Cell>{Number(item.quantity)}</Cell>
                                    <Cell>{formatMoney(item.unit_price)}</Cell>
                                    <Cell className="text-right">
                                        {formatMoney(Number(item.quantity) * Number(item.unit_price))}
                                    </Cell>
                                </tr>
                            ))}
                        </Table>
                    </Panel>
                ))}
                {count === 0 && (
                    <Panel>
                        <p className="py-6 text-center text-sm text-muted-foreground">
                            Logged hours, finished milestones, domain renewals and other billable work show up here
                            until they're invoiced.{' '}
                            <Link href="/invoices" className="text-primary hover:underline">
                                See invoices
                            </Link>
                            .
                        </p>
                    </Panel>
                )}
            </div>
        </AppLayout>
    );
}
