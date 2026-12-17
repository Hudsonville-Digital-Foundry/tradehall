import { usePage } from '@inertiajs/react';
import { useMemo } from 'react';

import type { NavItem } from '@/types';

/**
 * The sidebar's counts, split by the tab that holds them. Modules key each count by a link, such
 * as "/backoffice/bank?show=review"; a tab shows the sum of the counts on its path whose query has
 * every parameter the tab's own link (or list filter) sets. The sidebar badge is the same numbers
 * added up, and both reload together when a live update arrives.
 */
export function useTabBadges(): (href: string, params?: Record<string, string>) => number {
    const navigation = usePage<{ navigation?: NavItem[] }>().props.navigation;
    const counts = useMemo(
        () =>
            (navigation ?? []).flatMap((item) =>
                Object.entries(item.tab_badges ?? {}).map(([link, count]) => ({ ...parse(link), count })),
            ),
        [navigation],
    );

    return (href, params) => {
        if (counts.length === 0) return 0;
        const tab = parse(href);
        const wanted = { ...Object.fromEntries(tab.query), ...params };

        return counts
            .filter(
                (entry) =>
                    entry.path === tab.path &&
                    Object.entries(wanted).every(([key, value]) => entry.query.get(key) === value),
            )
            .reduce((sum, entry) => sum + entry.count, 0);
    };
}

function parse(link: string): { path: string; query: URLSearchParams } {
    const [path, query = ''] = link.split('?');

    return { path, query: new URLSearchParams(query) };
}
