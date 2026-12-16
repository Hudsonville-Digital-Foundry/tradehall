import { router, useForm } from '@inertiajs/react';

import { Badge, Button, ButtonLink, Checkbox, Field, Input, Panel } from '@/components/ui';
import SettingsLayout from '@/layouts/SettingsLayout';
import { formatDateTime } from '@/lib/format';

import { plural, sectionLabels } from './shared';
import { useCanIntegrations } from '@/components/IntegrationsLink';

interface Connection {
    id: number;
    name: string;
    token_hint: string;
    account_id: string | null;
    accounts: { id: string; name: string }[];
    synced_at: string | null;
    last_error: string | null;
}

interface SyncRun {
    status: 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled';
    warnings: string[];
    found: number;
    added: number;
    finished_at: string | null;
}

interface NamecheapRun extends SyncRun {
    error: string | null;
    priced: number;
}

type Namecheap =
    | { connected: false }
    | { connected: true; username: string; sandbox: boolean; domains: number; latest_sync: NamecheapRun | null };

interface Props {
    options: {
        reminder_days: number[];
        portal_fields: string[];
        bill_renewals: boolean;
        renewal_price: string;
        renewal_markup: string;
        renewal_markup_max: string;
    };
    connections: { connection: Connection; domains: number; latest_sync: SyncRun | null; missing: string[] }[];
    sections: string[];
    namecheap: Namecheap;
}

function ConnectionCard({ connection, domains, latest_sync, missing }: Props['connections'][number]) {
    const registrar = missing.find((permission) => permission.includes('Registrar'));

    return (
        <div className="space-y-3 rounded-lg border p-4">
            <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="min-w-0">
                    <div className="font-medium text-foreground">{connection.name}</div>
                    <div className="text-xs text-muted-foreground">
                        {plural(domains, 'domain')}
                        {connection.synced_at && <> · Synced {formatDateTime(connection.synced_at)}</>}
                    </div>
                    <div className="mt-1.5 flex flex-wrap gap-1">
                        {connection.accounts.map((account) => (
                            <Badge key={account.id} variant="secondary">
                                {account.name}
                            </Badge>
                        ))}
                    </div>
                </div>
                <Button
                    size="sm"
                    variant="outline"
                    onClick={() =>
                        router.post(
                            `/settings/domains/connections/${connection.id}/syncs`,
                            {},
                            { preserveScroll: true },
                        )
                    }
                >
                    Sync now
                </Button>
            </div>
            {connection.last_error && (
                <p className="rounded-md bg-destructive/10 px-3 py-2 text-sm text-destructive">
                    The last sync failed: {connection.last_error}
                </p>
            )}
            {registrar && (
                <p className="rounded-md bg-warning/10 px-3 py-2 text-sm text-warning">
                    This token can't read {registrar}, so expiry dates and renewals are missing.
                </p>
            )}
            {latest_sync && ['queued', 'running'].includes(latest_sync.status) && (
                <p className="text-sm text-muted-foreground">A sync is {latest_sync.status}.</p>
            )}
            {latest_sync && latest_sync.warnings.length > 0 && (
                <ul className="space-y-1 rounded-md bg-warning/10 px-3 py-2 text-sm text-warning">
                    {latest_sync.warnings.map((warning) => (
                        <li key={warning}>{warning}</li>
                    ))}
                </ul>
            )}
        </div>
    );
}

function NamecheapCard({ namecheap }: { namecheap: Namecheap }) {
    if (!namecheap.connected) {
        return (
            <p className="text-sm text-muted-foreground">
                Not connected. Connect it on Settings › Integrations to sync domains registered at Namecheap.
            </p>
        );
    }
    const run = namecheap.latest_sync;

    return (
        <div className="space-y-3 rounded-lg border p-4">
            <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="min-w-0">
                    <div className="font-medium text-foreground">
                        {namecheap.username}
                        {namecheap.sandbox && (
                            <Badge variant="secondary" className="ml-2">
                                Sandbox
                            </Badge>
                        )}
                    </div>
                    <div className="text-xs text-muted-foreground">
                        {plural(namecheap.domains, 'domain')}
                        {run?.finished_at && run.status === 'succeeded' && (
                            <>
                                {' '}
                                · Synced {formatDateTime(run.finished_at)}, {plural(run.priced, 'renewal price')}
                            </>
                        )}
                    </div>
                </div>
                <Button
                    size="sm"
                    variant="outline"
                    onClick={() => router.post('/settings/domains/namecheap/syncs', {}, { preserveScroll: true })}
                >
                    Sync now
                </Button>
            </div>
            {run?.status === 'failed' && run.error && (
                <p className="rounded-md bg-destructive/10 px-3 py-2 text-sm text-destructive">
                    The last sync failed: {run.error}
                </p>
            )}
            {run && ['queued', 'running'].includes(run.status) && (
                <p className="text-sm text-muted-foreground">A sync is {run.status}.</p>
            )}
            {run && run.warnings.length > 0 && (
                <ul className="space-y-1 rounded-md bg-warning/10 px-3 py-2 text-sm text-warning">
                    {run.warnings.map((warning) => (
                        <li key={warning}>{warning}</li>
                    ))}
                </ul>
            )}
        </div>
    );
}

export default function DomainSettings({ options, connections, sections, namecheap }: Props) {
    const canIntegrations = useCanIntegrations();
    const settings = useForm({
        reminder_days: options.reminder_days.join(', '),
        portal_fields: options.portal_fields,
        bill_renewals: options.bill_renewals,
        renewal_price: Number(options.renewal_price) ? options.renewal_price : '',
        renewal_markup: Number(options.renewal_markup) ? options.renewal_markup : '',
        renewal_markup_max: Number(options.renewal_markup_max) ? options.renewal_markup_max : '',
    });

    return (
        <SettingsLayout
            title="Domains"
            description="Renewal reminders and billing, and what clients see of their domains by default."
        >
            <div className="space-y-6">
                <Panel
                    title="Cloudflare tokens"
                    description="Domains sync from every connected token every six hours."
                    actions={
                        <ButtonLink variant="outline" href="/settings/cloudflare">
                            Manage tokens
                        </ButtonLink>
                    }
                >
                    <div className="space-y-3">
                        {connections.length === 0 && (
                            <p className="text-sm text-muted-foreground">
                                No Cloudflare token is connected yet. Add one in Settings › Cloudflare.
                            </p>
                        )}
                        {connections.map((entry) => (
                            <ConnectionCard key={entry.connection.id} {...entry} />
                        ))}
                    </div>
                </Panel>
                <Panel
                    title="Namecheap"
                    description="For TLDs Cloudflare Registrar doesn't offer. Expiry dates, auto-renew, and renewal prices sync every six hours."
                    actions={
                        canIntegrations && (
                            <ButtonLink variant="outline" href="/settings/integrations">
                                {namecheap.connected ? 'Manage' : 'Connect'}
                            </ButtonLink>
                        )
                    }
                >
                    <NamecheapCard namecheap={namecheap} />
                </Panel>
                <Panel title="Reminders, portal and billing">
                    <form
                        className="space-y-4"
                        onSubmit={(event) => {
                            event.preventDefault();
                            settings.transform((data) => ({
                                ...data,
                                reminder_days: data.reminder_days
                                    .split(/[\s,]+/)
                                    .filter(Boolean)
                                    .map(Number),
                            }));
                            settings.put('/settings/domains', { preserveScroll: true });
                        }}
                    >
                        <Field
                            label="Remind me this many days before a domain expires"
                            error={settings.errors.reminder_days}
                            hint="Each fires the domains.domain_expiring event for automations, and agents hear about domains that won't auto-renew."
                        >
                            <Input
                                value={settings.data.reminder_days}
                                onChange={(event) => settings.setData('reminder_days', event.target.value)}
                                placeholder="60, 30, 14, 7, 1"
                            />
                        </Field>
                        <fieldset className="space-y-2">
                            <legend className="mb-1 text-sm font-medium text-foreground">
                                What clients see of a newly found domain
                            </legend>
                            {sections.map((section) => (
                                <label key={section} className="flex items-start gap-3">
                                    <Checkbox
                                        className="mt-0.5"
                                        checked={settings.data.portal_fields.includes(section)}
                                        onChange={(event) =>
                                            settings.setData(
                                                'portal_fields',
                                                event.target.checked
                                                    ? [...settings.data.portal_fields, section]
                                                    : settings.data.portal_fields.filter((s) => s !== section),
                                            )
                                        }
                                    />
                                    <span className="text-sm">
                                        <span className="block text-foreground">{sectionLabels[section].label}</span>
                                        <span className="text-xs text-muted-foreground">
                                            {sectionLabels[section].detail}
                                        </span>
                                    </span>
                                </label>
                            ))}
                        </fieldset>
                        <fieldset className="space-y-3">
                            <legend className="mb-1 text-sm font-medium text-foreground">Renewal billing</legend>
                            <label className="flex items-start gap-3">
                                <Checkbox
                                    className="mt-0.5"
                                    checked={settings.data.bill_renewals}
                                    onChange={(event) => settings.setData('bill_renewals', event.target.checked)}
                                />
                                <span className="text-sm">
                                    <span className="block text-foreground">Bill clients when a domain renews</span>
                                    <span className="text-xs text-muted-foreground">
                                        When a sync sees the expiry date move forward, the renewal goes on the client's
                                        next invoice. Namecheap domains get their cost from Namecheap's prices.
                                        Cloudflare's API has no prices, so set those here or on each domain.
                                    </span>
                                </span>
                            </label>
                            <div className="grid gap-3 sm:grid-cols-2">
                                <Field
                                    label="Default price a year"
                                    error={settings.errors.renewal_price}
                                    hint="For domains with no cost or price of their own."
                                >
                                    <Input
                                        inputMode="decimal"
                                        placeholder="25.00"
                                        value={settings.data.renewal_price}
                                        onChange={(event) => settings.setData('renewal_price', event.target.value)}
                                    />
                                </Field>
                                <Field
                                    label="Markup on cost (%)"
                                    error={settings.errors.renewal_markup}
                                    hint="Added to a domain's registrar cost."
                                >
                                    <Input
                                        inputMode="decimal"
                                        placeholder="50"
                                        value={settings.data.renewal_markup}
                                        onChange={(event) => settings.setData('renewal_markup', event.target.value)}
                                    />
                                </Field>
                                <Field
                                    label="Most markup a year"
                                    error={settings.errors.renewal_markup_max}
                                    hint="Caps the markup on each domain, so premium domains aren't overcharged. Blank for no cap."
                                >
                                    <Input
                                        inputMode="decimal"
                                        placeholder="20.00"
                                        value={settings.data.renewal_markup_max}
                                        onChange={(event) => settings.setData('renewal_markup_max', event.target.value)}
                                    />
                                </Field>
                            </div>
                        </fieldset>
                        <Button type="submit" disabled={settings.processing}>
                            Save
                        </Button>
                    </form>
                </Panel>
            </div>
        </SettingsLayout>
    );
}
