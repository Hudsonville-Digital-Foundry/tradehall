import { Link } from '@inertiajs/react';
import { Search } from 'lucide-react';
import type { ReactNode } from 'react';

import { fieldIconClass, inputClass } from '@/components/ui/input';
import { matchesSetting } from '@/lib/settings';
import { cn } from '@/lib/utils';
import type { SettingsSection } from '@/types';

/** The search box over the settings menu. */
export function SettingsSearchInput({
    value,
    onChange,
    className,
    autoFocus,
}: {
    value: string;
    onChange: (value: string) => void;
    className?: string;
    autoFocus?: boolean;
}) {
    return (
        <div className={cn('relative', className)}>
            <Search aria-hidden className={fieldIconClass.left} />
            <input
                type="search"
                value={value}
                autoFocus={autoFocus}
                onChange={(event) => onChange(event.target.value)}
                onKeyDown={(event) => {
                    if (event.key === 'Escape') onChange('');
                }}
                placeholder="Search settings"
                aria-label="Search settings"
                className={cn(inputClass, 'h-10 pl-9 sm:h-9')}
            />
        </div>
    );
}

/** The settings pages matching the query, tabs included, each saying which page it is a tab of. */
export function SettingsSearchResults({
    sections,
    query,
    compact = false,
}: {
    sections: SettingsSection[];
    query: string;
    compact?: boolean;
}) {
    const found = sections.filter((section) => matchesSetting(section, query));
    const where = (section: SettingsSection): ReactNode => {
        const parent = section.parent ? sections.find((s) => s.href === section.parent) : undefined;

        return parent ? `${parent.label} › ` : null;
    };

    if (found.length === 0) {
        return <p className="px-3 py-2 text-sm text-muted-foreground">No settings match “{query.trim()}”.</p>;
    }

    return (
        <ul
            className={
                compact
                    ? 'space-y-0.5'
                    : 'divide-y divide-border overflow-hidden rounded-lg border border-border bg-card'
            }
        >
            {found.map((section) => (
                <li key={section.href}>
                    <Link
                        href={section.href}
                        className={cn('block hover:bg-accent', compact ? 'rounded-md px-3 py-2' : 'px-4 py-3')}
                    >
                        <span className="block text-sm font-medium text-foreground">
                            <span className="font-normal text-muted-foreground">{where(section)}</span>
                            {section.label}
                        </span>
                        {!compact && (
                            <span className="mt-0.5 block text-sm text-muted-foreground">{section.description}</span>
                        )}
                    </Link>
                </li>
            ))}
        </ul>
    );
}
