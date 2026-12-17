import { usePage } from '@inertiajs/react';
import { useState, type ReactNode } from 'react';

import { Archive } from 'lucide-react';

import { PageHeader, PageTabs, SubTabs, type PageTab } from '@/components/ui';
import { formatDate } from '@/lib/format';
import AppLayout from '@/layouts/AppLayout';
import type { Client } from '@/types';

/// The client page shell. Module tabs render inside it, so every module's tab looks native...
export default function ClientLayout({
    client,
    actions,
    children,
}: {
    client: Client;
    actions?: ReactNode;
    children: ReactNode;
}) {
    const path = usePage().url.split('?')[0];
    const overview = `/clients/${client.id}`;
    const all: ClientTab[] = [{ label: 'Overview', href: overview }, ...useClientTabs()];
    const active =
        all.find((tab) => tab.href === path) ??
        all.filter((tab) => tab.href !== overview && path.startsWith(tab.href + '/')).pop();
    const [showAll, setShowAll] = useShowAll();
    const empty = (tab: ClientTab) => tab.optional && tab.summary?.count === 0 && tab.href !== active?.href;
    const hidden = all.filter(empty);
    const tabs = showAll ? all : all.filter((tab) => !empty(tab));
    const top = groupTabs(tabs);
    const activeTop = top.find((entry) => entry.tabs.some((tab) => tab.href === active?.href));
    const toggle = hidden.length > 0 && (
        <button
            type="button"
            onClick={() => setShowAll(!showAll)}
            title={showAll ? undefined : `Empty for this client: ${hidden.map((tab) => tab.label).join(', ')}`}
            className="-mb-px shrink-0 border-b-2 border-transparent px-2 py-2 text-sm whitespace-nowrap text-muted-foreground hover:text-foreground sm:px-3"
        >
            {showAll ? 'Hide empty' : `+${hidden.length} empty`}
        </button>
    );

    return (
        <AppLayout title={client.name}>
            <PageHeader title={client.name} actions={actions} />
            {client.archived_at && (
                <div className="mb-4 flex items-center gap-2 rounded-lg border bg-muted/50 px-4 py-2.5 text-sm text-muted-foreground">
                    <Archive className="size-4 shrink-0" aria-hidden />
                    Archived on {formatDate(client.archived_at)}. It's hidden from the clients list and from the client
                    choices on new work.
                </div>
            )}
            <PageTabs label="Client sections" tabs={top} current={activeTop?.href} after={toggle} />
            {activeTop && activeTop.tabs.length > 1 && (
                <SubTabs label={activeTop.label} tabs={activeTop.tabs} current={active?.href} />
            )}
            {children}
        </AppLayout>
    );
}

type ClientTab = PageTab & {
    group?: string;
    summary?: { count: number; badge?: number; detail?: string; attention?: boolean };
    optional?: boolean;
};

const showAllKey = 'clientTabs.showAll';

/** Whether empty tabs show, for the rest of this browser session. */
function useShowAll(): [boolean, (show: boolean) => void] {
    const [show, setShow] = useState(() => {
        if (typeof window === 'undefined') return false;
        try {
            return window.sessionStorage.getItem(showAllKey) === '1';
        } catch {
            return false;
        }
    });

    return [
        show,
        (next: boolean) => {
            setShow(next);
            try {
                window.sessionStorage.setItem(showAllKey, next ? '1' : '0');
            } catch {
                // Storage can be refused; the choice then lasts until the next page.
            }
        },
    ];
}

export function useClientTabs(): ClientTab[] {
    const { props } = usePage<{ client_tabs?: ClientTab[] }>();

    return (props.client_tabs ?? []).map((tab) => ({
        ...tab,
        badge: tab.summary?.badge,
        attention: tab.summary?.attention,
    }));
}

/**
 * Folds the tabs into one top-level entry per group, linked to the group's first tab, so the row
 * stays short however many modules add tabs. A group with only one tab the person can see shows
 * that tab under its own name.
 */
export function groupTabs<T extends ClientTab>(tabs: T[]): (PageTab & { tabs: T[]; group?: string })[] {
    const top: (PageTab & { tabs: T[]; group?: string })[] = [];
    for (const tab of tabs) {
        const entry = tab.group ? top.find((t) => t.group === tab.group) : undefined;
        if (entry) entry.tabs.push(tab);
        else top.push({ ...tab, tabs: [tab] });
    }

    return top.map((entry) =>
        entry.tabs.length > 1
            ? {
                  ...entry,
                  label: entry.group ?? entry.label,
                  href: entry.tabs[0].href,
                  title: entry.tabs.map((tab) => tab.label).join(', '),
                  // The heading counts what its tabs do, so a count under a closed group still shows.
                  badge: entry.tabs.reduce((sum, tab) => sum + (tab.badge ?? 0), 0) || undefined,
                  attention: entry.tabs.some((tab) => tab.attention),
              }
            : entry,
    );
}

export type { ClientTab };
