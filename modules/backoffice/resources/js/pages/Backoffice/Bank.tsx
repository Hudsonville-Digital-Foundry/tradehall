import { Link, router } from '@inertiajs/react';
import { useState } from 'react';

import { Badge, Button, Cell, Checkbox, CountBadge, Input, PageHeader, Panel, Select, Table } from '@/components/ui';
import AppLayout from '@/layouts/AppLayout';
import { formatDate, formatDateTime, formatMoney } from '@/lib/format';
import { useTabBadges } from '@/lib/tab-badges';

import { BackofficeTabs, type BankAccountRow, type StripeSnapshot } from './shared';
import IntegrationsLink from '@/components/IntegrationsLink';

type Review = 'unreviewed' | 'business' | 'personal' | 'ignored';

interface Transaction {
    id: number;
    date: string;
    description: string;
    amount: string;
    status: 'pending' | 'posted' | 'void';
    review: Review;
    matched_by: 'auto' | 'rule' | 'staff' | null;
    cost_id: number | null;
    cost: string | null;
    account: string | null;
    merchant: string;
}

interface Rule {
    id: number;
    pattern: string;
    review: Review;
    cost_id: number | null;
    cost: string | null;
}

interface Filter {
    show: string;
    account: number;
    month: string;
    search: string;
    unmatched: boolean;
}

interface Props {
    accounts: BankAccountRow[];
    transactions: Transaction[];
    limit: number;
    counts: Record<string, number>;
    rules: Rule[];
    costs: { id: number; name: string; amount: string }[];
    filter: Filter;
    missing: string;
    stripe: StripeSnapshot | null;
    can_manage: boolean;
}

const tabs = [
    { key: 'review', label: 'To review' },
    { key: 'business', label: 'Business' },
    { key: 'personal', label: 'Personal' },
    { key: 'ignored', label: 'Ignored' },
    { key: 'money_in', label: 'Money in' },
    { key: 'all', label: 'All' },
];

const reviewLabels: Record<Review, string> = {
    unreviewed: 'To review',
    business: 'Business',
    personal: 'Personal',
    ignored: 'Ignored',
};

interface StripeJS {
    collectFinancialConnectionsAccounts(options: { clientSecret: string }): Promise<{
        financialConnectionsSession?: { id: string; accounts: unknown[] };
        error?: { message?: string };
    }>;
}

declare global {
    interface Window {
        Stripe?: (key: string) => StripeJS;
    }
}

/** Loads Stripe.js once, from Stripe, as Stripe requires. */
function loadStripe(): Promise<NonNullable<Window['Stripe']>> {
    if (window.Stripe) return Promise.resolve(window.Stripe);

    return new Promise((resolve, reject) => {
        const script = document.createElement('script');
        script.src = 'https://js.stripe.com/v3/';
        script.onload = () => (window.Stripe ? resolve(window.Stripe) : reject(new Error('Stripe.js did not load.')));
        script.onerror = () => reject(new Error('Stripe.js could not be loaded.'));
        document.head.appendChild(script);
    });
}

function review(ids: number[], decision: Review, extra: { cost_id?: number | null; remember_as?: string } = {}) {
    router.post('/backoffice/bank/reviews', { ids, review: decision, ...extra }, { preserveScroll: true });
}

export default function Bank({
    accounts,
    transactions,
    limit,
    counts,
    rules,
    costs,
    filter,
    missing,
    stripe,
    can_manage,
}: Props) {
    const [linking, setLinking] = useState(false);
    const [problem, setProblem] = useState<string | null>(null);
    const [selected, setSelected] = useState<number[]>([]);
    const [bulkCost, setBulkCost] = useState('');
    const [remember, setRemember] = useState(false);
    const [pattern, setPattern] = useState('');
    const [search, setSearch] = useState(filter.search);
    const active = accounts.filter((account) => account.status === 'active');
    // The sidebar's Back office badge, live: it counts the To review tab.
    const sidebarCount = useTabBadges();

    const go = (changes: Partial<Filter>) => {
        const next = { ...filter, ...changes };
        const query: Record<string, string> = {};
        if (next.show && next.show !== 'review') query.show = next.show;
        if (next.account) query.account = String(next.account);
        if (next.month) query.month = next.month;
        if (next.search) query.search = next.search;
        if (next.unmatched) query.unmatched = 'true';
        setSelected([]);
        router.get('/backoffice/bank', query, { preserveState: true, preserveScroll: true });
    };

    const link = async () => {
        setLinking(true);
        setProblem(null);
        try {
            const response = await fetch('/backoffice/bank/sessions', {
                method: 'POST',
                headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
                body: '{}',
            });
            const body = await response.json().catch(() => ({}));
            if (!response.ok) {
                setProblem(body.message ?? 'Stripe couldn’t start the bank link.');
                return;
            }
            const Stripe = await loadStripe();
            const result = await Stripe(body.publishable_key).collectFinancialConnectionsAccounts({
                clientSecret: body.client_secret,
            });
            const session = result.financialConnectionsSession;
            if (result.error) {
                setProblem(result.error.message ?? 'The bank link didn’t finish.');
            } else if (session && session.accounts.length > 0) {
                router.post('/backoffice/bank/accounts', { session_id: session.id });
            }
        } catch (error) {
            setProblem(error instanceof Error ? error.message : 'The bank link didn’t finish.');
        } finally {
            setLinking(false);
        }
    };

    const toggle = (id: number) =>
        setSelected((current) => (current.includes(id) ? current.filter((x) => x !== id) : [...current, id]));
    const decideSelected = (decision: Review) => {
        review(selected, decision, {
            cost_id: decision === 'business' && bulkCost ? Number(bulkCost) : null,
            remember_as: remember ? pattern : '',
        });
        setSelected([]);
        setRemember(false);
    };
    const firstSelected = transactions.find((t) => selected.includes(t.id));

    return (
        <AppLayout title="Bank">
            <PageHeader
                title="Back office"
                description="Your linked bank, so the budget can be checked against what actually left the account."
                actions={
                    can_manage && (
                        <div className="flex gap-2">
                            {active.length > 0 && (
                                <Button
                                    variant="outline"
                                    onClick={() => router.post('/backoffice/bank/syncs', {}, { preserveScroll: true })}
                                >
                                    Sync now
                                </Button>
                            )}
                            <Button onClick={link} disabled={linking || missing !== ''}>
                                {linking ? 'Opening Stripe…' : 'Link a bank'}
                            </Button>
                        </div>
                    )
                }
            />
            <BackofficeTabs current="/backoffice/bank" />
            <div className="space-y-6">
                {missing && (
                    <Panel>
                        <p className="text-sm text-foreground">{missing}</p>
                        <p className="mt-1 text-sm text-muted-foreground">
                            Stripe Financial Connections reads balances and transactions; Tradehall never sees your bank
                            sign-in. Live mode needs Financial Connections turned on in your Stripe dashboard.{' '}
                            {missing.includes('Back office') ? (
                                <Link href="/settings/backoffice" className="text-primary hover:underline">
                                    Open Settings, Back office
                                </Link>
                            ) : (
                                <IntegrationsLink>Open Settings, Integrations</IntegrationsLink>
                            )}
                        </p>
                    </Panel>
                )}
                {problem && (
                    <Panel>
                        <p className="text-sm text-destructive">{problem}</p>
                    </Panel>
                )}
                {accounts.length === 0 ? (
                    !missing && (
                        <Panel>
                            <p className="text-sm text-muted-foreground">
                                No bank linked yet. Link the account the business pays from, and Tradehall reads its
                                balance and transactions each day. Charges that match a cost are filed for you; the rest
                                wait here for you to call business or personal.
                            </p>
                        </Panel>
                    )
                ) : (
                    <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
                        {accounts.map((account) => (
                            <AccountCard key={account.id} account={account} canManage={can_manage} />
                        ))}
                        {stripe && <StripeCard snapshot={stripe} />}
                    </div>
                )}
                {accounts.length > 0 && (
                    <Panel
                        title="Transactions"
                        description="Charges matching a running cost's vendor and amount are filed as business on their own. Personal and ignored ones stay out of the budget."
                    >
                        <div className="mb-4 flex flex-wrap items-center gap-2">
                            {tabs.map((tab) => (
                                <button
                                    key={tab.key}
                                    type="button"
                                    onClick={() => go({ show: tab.key })}
                                    aria-pressed={filter.show === tab.key}
                                    className={`rounded-full border px-3 py-1 text-sm ${
                                        filter.show === tab.key
                                            ? 'border-primary bg-primary text-primary-foreground'
                                            : 'border-border bg-card text-foreground hover:bg-accent'
                                    }`}
                                >
                                    {tab.label}
                                    {sidebarCount('/backoffice/bank', { show: tab.key }) > 0 ? (
                                        <CountBadge
                                            count={sidebarCount('/backoffice/bank', { show: tab.key })}
                                            label="to review"
                                            className={
                                                filter.show === tab.key
                                                    ? 'bg-primary-foreground text-primary'
                                                    : undefined
                                            }
                                        />
                                    ) : (
                                        counts[tab.key] !== undefined && (
                                            <span className="ml-1.5 tabular-nums opacity-75">{counts[tab.key]}</span>
                                        )
                                    )}
                                </button>
                            ))}
                        </div>
                        <form
                            className="mb-4 flex flex-wrap items-center gap-2"
                            onSubmit={(event) => {
                                event.preventDefault();
                                go({ search });
                            }}
                        >
                            <Input
                                type="month"
                                value={filter.month}
                                onChange={(event) => go({ month: event.target.value })}
                                className="w-44"
                                aria-label="Month"
                            />
                            {accounts.length > 1 && (
                                <Select
                                    value={filter.account || ''}
                                    onChange={(event) => go({ account: Number(event.target.value) || 0 })}
                                    className="w-56"
                                    aria-label="Account"
                                >
                                    <option value="">Every account</option>
                                    {accounts.map((account) => (
                                        <option key={account.id} value={account.id}>
                                            {account.label}
                                        </option>
                                    ))}
                                </Select>
                            )}
                            <Input
                                value={search}
                                onChange={(event) => setSearch(event.target.value)}
                                placeholder="Search descriptions"
                                className="w-56"
                            />
                            {filter.show === 'business' && (
                                <label className="flex items-center gap-2 text-sm">
                                    <Checkbox
                                        checked={filter.unmatched}
                                        onChange={(event) => go({ unmatched: event.target.checked })}
                                    />
                                    Not in the budget
                                </label>
                            )}
                        </form>
                        {can_manage && selected.length > 0 && (
                            <div className="mb-4 space-y-3 rounded-md border bg-muted/40 p-3 text-sm">
                                <div className="flex flex-wrap items-center gap-2">
                                    <span className="font-medium">{selected.length} selected</span>
                                    <Select
                                        value={bulkCost}
                                        onChange={(event) => setBulkCost(event.target.value)}
                                        className="w-64"
                                        aria-label="Budget line"
                                    >
                                        <option value="">No budget line</option>
                                        {costs.map((cost) => (
                                            <option key={cost.id} value={cost.id}>
                                                {cost.name}
                                            </option>
                                        ))}
                                    </Select>
                                    <Button size="sm" onClick={() => decideSelected('business')}>
                                        Business
                                    </Button>
                                    <Button size="sm" variant="outline" onClick={() => decideSelected('personal')}>
                                        Personal
                                    </Button>
                                    <Button size="sm" variant="outline" onClick={() => decideSelected('ignored')}>
                                        Ignore
                                    </Button>
                                </div>
                                <label className="flex flex-wrap items-center gap-2">
                                    <Checkbox
                                        checked={remember}
                                        onChange={(event) => {
                                            setRemember(event.target.checked);
                                            if (event.target.checked && !pattern && firstSelected) {
                                                setPattern(firstSelected.merchant);
                                            }
                                        }}
                                    />
                                    Decide future transactions containing
                                    <Input
                                        value={pattern}
                                        onChange={(event) => setPattern(event.target.value)}
                                        disabled={!remember}
                                        className="w-48"
                                        aria-label="Description contains"
                                    />
                                    the same way
                                </label>
                            </div>
                        )}
                        <Table
                            headers={[
                                can_manage ? ' ' : '',
                                'Date',
                                'Description',
                                'Amount',
                                'Filed as',
                                can_manage ? 'Decide' : '',
                            ]}
                            empty={
                                filter.show === 'review'
                                    ? 'Nothing to review. Every charge is sorted.'
                                    : 'No transactions here.'
                            }
                            hideOnPhones={[5]}
                        >
                            {transactions.map((t) => (
                                <TransactionRow
                                    key={t.id}
                                    transaction={t}
                                    costs={costs}
                                    canManage={can_manage}
                                    selected={selected.includes(t.id)}
                                    onToggle={() => toggle(t.id)}
                                />
                            ))}
                        </Table>
                        {transactions.length === limit && (
                            <p className="mt-3 text-xs text-muted-foreground">
                                Showing the latest {limit}. Pick a month to see earlier ones.
                            </p>
                        )}
                    </Panel>
                )}
                {rules.length > 0 && (
                    <Panel
                        title="Rules"
                        description="New transactions whose description contains a pattern are decided for you."
                    >
                        <Table headers={['Description contains', 'Decided as', '']}>
                            {rules.map((rule) => (
                                <tr key={rule.id}>
                                    <Cell className="font-medium">{rule.pattern}</Cell>
                                    <Cell>
                                        {reviewLabels[rule.review]}
                                        {rule.cost && <span className="text-muted-foreground">: {rule.cost}</span>}
                                    </Cell>
                                    <Cell className="text-right">
                                        {can_manage && (
                                            <Button
                                                size="sm"
                                                variant="ghost"
                                                onClick={() =>
                                                    router.delete(`/backoffice/bank/rules/${rule.id}`, {
                                                        preserveScroll: true,
                                                    })
                                                }
                                            >
                                                Remove
                                            </Button>
                                        )}
                                    </Cell>
                                </tr>
                            ))}
                        </Table>
                    </Panel>
                )}
            </div>
        </AppLayout>
    );
}

function AccountCard({ account, canManage }: { account: BankAccountRow; canManage: boolean }) {
    const disconnect = () => {
        if (confirm(`Disconnect ${account.label}? Its transactions stay in the budget's history.`)) {
            router.delete(`/backoffice/bank/accounts/${account.id}`);
        }
    };

    return (
        <div className="rounded-lg border bg-card p-4">
            <div className="flex items-start justify-between gap-2">
                <div>
                    <div className="text-xs text-muted-foreground">{account.institution}</div>
                    <div className="font-medium text-foreground">
                        {account.name}
                        {account.last4 && <span className="text-muted-foreground"> ••{account.last4}</span>}
                    </div>
                </div>
                {account.status !== 'active' && (
                    <Badge tone="neutral">{account.status === 'disconnected' ? 'Disconnected' : 'Inactive'}</Badge>
                )}
            </div>
            <div className="mt-2 text-2xl font-semibold tabular-nums text-foreground">
                {account.balance !== null ? formatMoney(account.balance) : '–'}
            </div>
            <div className="mt-1 text-xs text-muted-foreground">
                {account.balance_as_of ? `Balance as of ${formatDateTime(account.balance_as_of)}` : 'No balance yet'}
                {account.synced_at && <> · Synced {formatDateTime(account.synced_at)}</>}
            </div>
            {account.sync_error && <p className="mt-2 text-xs text-destructive">{account.sync_error}</p>}
            {canManage && account.status === 'active' && (
                <button
                    type="button"
                    onClick={disconnect}
                    className="mt-3 text-xs text-muted-foreground hover:underline"
                >
                    Disconnect
                </button>
            )}
        </div>
    );
}

function StripeCard({ snapshot }: { snapshot: StripeSnapshot }) {
    const payouts = snapshot.payouts ?? [];

    return (
        <div className="rounded-lg border bg-card p-4">
            <div className="text-xs text-muted-foreground">Stripe</div>
            <div className="font-medium text-foreground">Balance</div>
            <div className="mt-2 text-2xl font-semibold tabular-nums text-foreground">
                {formatMoney(snapshot.available)}
            </div>
            <div className="mt-1 text-xs text-muted-foreground">{formatMoney(snapshot.pending)} pending</div>
            {payouts.length > 0 && (
                <ul className="mt-3 space-y-1 text-xs">
                    {payouts.slice(0, 3).map((payout, i) => (
                        <li key={i} className="flex justify-between gap-2">
                            <span className="text-muted-foreground">
                                Payout {payout.status === 'paid' ? 'arrived' : 'arrives'}{' '}
                                {formatDate(payout.arrives_on)}
                            </span>
                            <span className="tabular-nums">{formatMoney(payout.amount)}</span>
                        </li>
                    ))}
                </ul>
            )}
        </div>
    );
}

function TransactionRow({
    transaction: t,
    costs,
    canManage,
    selected,
    onToggle,
}: {
    transaction: Transaction;
    costs: Props['costs'];
    canManage: boolean;
    selected: boolean;
    onToggle: () => void;
}) {
    const out = Number(t.amount) < 0;
    const decide = (value: string) => {
        if (value === 'personal' || value === 'ignored' || value === 'unreviewed') {
            review([t.id], value);
        } else if (value === 'business') {
            review([t.id], 'business');
        } else if (value.startsWith('cost:')) {
            review([t.id], 'business', { cost_id: Number(value.slice(5)) });
        }
    };

    return (
        <tr>
            <Cell className="w-8">
                {canManage && (
                    <Checkbox checked={selected} onChange={onToggle} aria-label={`Select ${t.description}`} />
                )}
            </Cell>
            <Cell className="whitespace-nowrap text-muted-foreground">{formatDate(t.date)}</Cell>
            <Cell>
                <div className="font-medium text-foreground">{t.description}</div>
                <div className="text-xs text-muted-foreground">
                    {t.account}
                    {t.status === 'pending' && ' · Pending'}
                </div>
            </Cell>
            <Cell className={`tabular-nums whitespace-nowrap ${out ? 'text-foreground' : 'text-success'}`}>
                {out ? formatMoney(t.amount) : `+${formatMoney(t.amount)}`}
            </Cell>
            <Cell>
                {t.review === 'unreviewed' ? (
                    out ? (
                        <Badge tone="warn">To review</Badge>
                    ) : (
                        <span className="text-muted-foreground">–</span>
                    )
                ) : (
                    <div>
                        <span>{reviewLabels[t.review]}</span>
                        {t.cost && <span className="text-muted-foreground">: {t.cost}</span>}
                        {t.matched_by && t.matched_by !== 'staff' && (
                            <div className="text-xs text-muted-foreground">
                                {t.matched_by === 'auto' ? 'Matched to the budget' : 'By a rule'}
                            </div>
                        )}
                    </div>
                )}
            </Cell>
            <Cell>
                {canManage && (
                    <div className="flex items-center gap-1">
                        <Select
                            value=""
                            onChange={(event) => decide(event.target.value)}
                            className="w-36"
                            aria-label={`File ${t.description}`}
                        >
                            <option value="">File as…</option>
                            <option value="business">Business</option>
                            {costs.length > 0 && (
                                <optgroup label="Business, under">
                                    {costs.map((cost) => (
                                        <option key={cost.id} value={`cost:${cost.id}`}>
                                            {cost.name}
                                        </option>
                                    ))}
                                </optgroup>
                            )}
                            <option value="personal">Personal</option>
                            <option value="ignored">Ignore</option>
                            {t.review !== 'unreviewed' && <option value="unreviewed">Back to review</option>}
                        </Select>
                        {t.review === 'unreviewed' && out && (
                            <Button
                                size="sm"
                                variant="ghost"
                                title={`Mark this and every transaction containing “${t.merchant}” personal`}
                                onClick={() => review([t.id], 'personal', { remember_as: t.merchant })}
                            >
                                Always personal
                            </Button>
                        )}
                    </div>
                )}
            </Cell>
        </tr>
    );
}
