import { router, usePage } from '@inertiajs/react';
import { ArrowDown, ArrowUp, ChevronLeft, ChevronRight, ChevronsUpDown, ListFilter, Search, X } from 'lucide-react';
import { type ReactNode, useEffect, useRef, useState } from 'react';

import { type CustomFieldList, CustomValueView } from '@/components/CustomFields';
import { Button, CountBadge, Input, Select, TableHead, TableHeader, TableRoot } from '@/components/ui';
import { ActionsMenu, type MenuItem } from '@/components/ui/menu';
import { useLiveHighlight } from '@/lib/live-highlight';
import { useTabBadges } from '@/lib/tab-badges';
import { cn } from '@/lib/utils';
import type { ListFilter as Filter, ListState } from '@/types';

export interface Column<T> {
    /** Stable key for React. */
    key: string;
    header: ReactNode;
    cell: (row: T) => ReactNode;
    /** The sort key the server knows this column by (one of list.sorts). Leave out for a column that can't sort. */
    sort?: string;
    /** Which way a first click sorts. Dates and amounts read better newest or largest first. */
    sortFirst?: 'asc' | 'desc';
    /** Leave the column out below the sm breakpoint. */
    hideOnPhones?: boolean;
    className?: string;
    align?: 'left' | 'right';
}

/**
 * The table every list page uses: a search box, filters, sortable headers, a page of rows with an
 * actions menu on each, and a pager. Filtering, sorting, and paging happen on the server: the
 * table only writes the query string (q, the filter keys, sort, direction, page) that core/lists
 * reads, so a filtered list can be bookmarked or shared. Custom fields marked "Show in lists"
 * become columns, and their filters join the others.
 */
export function DataTable<T>({
    list,
    rows,
    columns,
    rowKey,
    rowActions,
    customFields,
    customFieldRecord,
    empty = 'Nothing here yet.',
    toolbar,
    className,
}: {
    list: ListState;
    rows: T[];
    columns: Column<T>[];
    rowKey: (row: T) => string | number;
    rowActions?: (row: T) => MenuItem[];
    customFields?: CustomFieldList;
    /** The record a row's custom field values belong to. Defaults to the row's key. */
    customFieldRecord?: (row: T) => number;
    /** Shown when nothing at all is listed, before any search or filter. */
    empty?: ReactNode;
    /** Extra controls at the end of the toolbar. */
    toolbar?: ReactNode;
    className?: string;
}) {
    const [busy, setBusy] = useState(false);
    const [showFilters, setShowFilters] = useState(false);
    const highlight = useLiveHighlight(rows, rowKey);

    const customColumns: Column<T>[] = (customFields?.fields ?? [])
        .filter((field) => field.show_in_list)
        .map((field) => ({
            key: `field.${field.key}`,
            header: field.label,
            sort: `field.${field.key}`,
            hideOnPhones: true,
            cell: (row: T) => {
                const id = customFieldRecord ? customFieldRecord(row) : Number(rowKey(row));

                return <CustomValueView field={field} value={customFields?.values[id]?.[field.key]} />;
            },
        }));
    const allColumns = [...columns, ...customColumns];
    const hasActions = rowActions !== undefined;

    function visit(changes: Record<string, string | null>) {
        const params = new URLSearchParams(window.location.search);
        for (const [key, value] of Object.entries(changes)) {
            if (value === null) params.delete(key);
            else params.set(key, value);
        }
        if (!('page' in changes)) params.delete('page');
        const search = params.toString();
        router.get(
            window.location.pathname + (search ? `?${search}` : ''),
            {},
            {
                preserveState: true,
                preserveScroll: true,
                replace: true,
                onStart: () => setBusy(true),
                onFinish: () => setBusy(false),
            },
        );
    }

    const setFilter = (filter: Filter, value: string) =>
        visit({ [filter.key]: value === filter.default ? null : value });

    function sortBy(column: Column<T>) {
        if (!column.sort) return;
        const first = column.sortFirst ?? 'asc';
        const direction = list.sort === column.sort ? (list.direction === 'asc' ? 'desc' : 'asc') : first;
        visit({ sort: column.sort, direction });
    }

    const tabs = list.filter_options.filter((filter) => filter.tabs);
    const sortable = allColumns.filter(
        (column) => column.sort && (list.sorts.includes(column.sort) || column.sort.startsWith('field.')),
    );
    const dropdowns = list.filter_options.filter((filter) => !filter.tabs);
    const customFilters = (customFields?.fields ?? []).filter((field) => field.filterable);
    const activeFilters =
        dropdowns.filter((filter) => (list.filters[filter.key] ?? '') !== filter.default).length +
        Object.keys(customFields?.filters ?? {}).length;
    const filtered = activeFilters > 0 || list.q !== '';
    const onOtherTab = tabs.some((t) => (list.filters[t.key] ?? '') !== t.default);

    function clearFilters() {
        const changes: Record<string, null> = { q: null };
        for (const filter of dropdowns) changes[filter.key] = null;
        for (const key of Object.keys(customFields?.filters ?? {})) changes[`field[${key}]`] = null;
        visit(changes);
    }

    const first = list.total === 0 ? 0 : (list.page - 1) * list.per_page + 1;
    const last = Math.min(list.total, first + rows.length - 1);
    const hasDropdowns = dropdowns.length > 0 || customFilters.length > 0;

    return (
        <div className={cn('space-y-3', className)}>
            <div className="flex flex-wrap items-center gap-2">
                {tabs.map((filter) => (
                    <Tabs
                        key={filter.key}
                        filter={filter}
                        value={list.filters[filter.key] ?? ''}
                        onChange={(value) => setFilter(filter, value)}
                    />
                ))}
                <div className="ml-auto flex w-full flex-wrap items-center gap-2 sm:w-auto">
                    {list.searchable && (
                        <SearchBox
                            value={list.q}
                            placeholder={list.search_placeholder || 'Search'}
                            onSearch={(q) => visit({ q: q === '' ? null : q })}
                        />
                    )}
                    {hasDropdowns && (
                        <Button
                            variant="outline"
                            className="sm:hidden"
                            aria-expanded={showFilters}
                            onClick={() => setShowFilters(!showFilters)}
                        >
                            <ListFilter aria-hidden />
                            Filters{activeFilters > 0 && ` (${activeFilters})`}
                        </Button>
                    )}
                    {toolbar}
                </div>
            </div>
            {hasDropdowns && (
                <div className={cn('flex-wrap items-center gap-2 sm:flex', showFilters ? 'flex' : 'hidden')}>
                    {dropdowns.map((filter) => (
                        <FilterSelect
                            key={filter.key}
                            label={filter.label}
                            value={list.filters[filter.key] ?? ''}
                            active={(list.filters[filter.key] ?? '') !== filter.default}
                            onChange={(value) => setFilter(filter, value)}
                            options={
                                filter.default === '' && !filter.options.some((o) => o.value === '')
                                    ? [{ value: '', label: 'Any' }, ...filter.options]
                                    : filter.options
                            }
                        />
                    ))}
                    {customFilters.map((field) => {
                        const value = customFields?.filters[field.key] ?? '';
                        const set = (next: string) => visit({ [`field[${field.key}]`]: next === '' ? null : next });
                        if (field.choices.length > 0 || field.type === 'checkbox') {
                            const options =
                                field.type === 'checkbox'
                                    ? [
                                          { value: 'yes', label: 'Yes' },
                                          { value: 'no', label: 'No' },
                                      ]
                                    : field.choices;

                            return (
                                <FilterSelect
                                    key={field.key}
                                    label={field.label}
                                    value={value}
                                    active={value !== ''}
                                    onChange={set}
                                    options={[{ value: '', label: 'Any' }, ...options]}
                                />
                            );
                        }

                        return (
                            <label key={field.key} className="flex items-center gap-1.5">
                                <span className="sr-only">{field.label}</span>
                                <Input
                                    type="search"
                                    defaultValue={value}
                                    placeholder={`${field.label} contains`}
                                    className="h-9 w-44 sm:h-8 sm:text-xs"
                                    onKeyDown={(event) => {
                                        if (event.key === 'Enter') set(event.currentTarget.value.trim());
                                    }}
                                    onBlur={(event) => {
                                        if (event.currentTarget.value.trim() !== value)
                                            set(event.currentTarget.value.trim());
                                    }}
                                />
                            </label>
                        );
                    })}
                    {activeFilters > 0 && (
                        <Button variant="ghost" size="sm" onClick={clearFilters}>
                            <X aria-hidden />
                            Clear filters
                        </Button>
                    )}
                </div>
            )}

            {sortable.length > 1 && rows.length > 1 && (
                <label className="flex items-center gap-2 text-sm text-muted-foreground sm:hidden">
                    Sort by
                    <select
                        className="h-9 rounded-md border bg-background px-2 text-foreground"
                        value={`${list.sort}:${list.direction}`}
                        onChange={(event) => {
                            const [sort, direction] = event.target.value.split(':');
                            visit({ sort, direction });
                        }}
                    >
                        {sortable.flatMap((column) => {
                            const label = typeof column.header === 'string' ? column.header : column.key;
                            return [
                                <option key={`${column.sort}:asc`} value={`${column.sort}:asc`}>
                                    {label}, ascending
                                </option>,
                                <option key={`${column.sort}:desc`} value={`${column.sort}:desc`}>
                                    {label}, descending
                                </option>,
                            ];
                        })}
                    </select>
                </label>
            )}
            <div
                className={cn(
                    'overflow-hidden rounded-lg border bg-card transition-opacity',
                    busy && 'pointer-events-none opacity-60',
                )}
                aria-busy={busy}
            >
                {rows.length === 0 ? (
                    <div className="px-4 py-10 text-center text-sm text-muted-foreground">
                        {filtered ? (
                            <>
                                <p>Nothing matches {list.q ? `"${list.q}"` : 'these filters'}.</p>
                                {(list.q !== '' || activeFilters > 0) && (
                                    <Button variant="link" size="sm" className="mt-1" onClick={clearFilters}>
                                        Clear search and filters
                                    </Button>
                                )}
                            </>
                        ) : onOtherTab ? (
                            'Nothing here.'
                        ) : (
                            empty
                        )}
                    </div>
                ) : (
                    <>
                        <ul className="divide-y divide-border sm:hidden">
                            {rows.map((row) => (
                                <StackedRow
                                    key={rowKey(row)}
                                    className={highlight(row)}
                                    row={row}
                                    columns={allColumns}
                                    actions={hasActions ? <ActionsMenu items={rowActions(row)} /> : null}
                                />
                            ))}
                        </ul>
                        <div className="overflow-x-auto max-sm:hidden">
                            <TableRoot>
                                <TableHeader className="bg-muted/40">
                                    <tr className="border-b">
                                        {allColumns.map((column) => (
                                            <TableHead
                                                key={column.key}
                                                className={cn(
                                                    'first:pl-4',
                                                    column.hideOnPhones && 'max-sm:hidden',
                                                    column.align === 'right' && 'text-right',
                                                    !hasActions && 'last:pr-4',
                                                )}
                                                aria-sort={
                                                    column.sort && list.sort === column.sort
                                                        ? list.direction === 'asc'
                                                            ? 'ascending'
                                                            : 'descending'
                                                        : undefined
                                                }
                                            >
                                                {column.sort &&
                                                (list.sorts.includes(column.sort) ||
                                                    column.sort.startsWith('field.')) ? (
                                                    <SortButton
                                                        active={list.sort === column.sort}
                                                        direction={list.direction}
                                                        align={column.align}
                                                        onClick={() => sortBy(column)}
                                                    >
                                                        {column.header}
                                                    </SortButton>
                                                ) : (
                                                    column.header
                                                )}
                                            </TableHead>
                                        ))}
                                        {hasActions && (
                                            <TableHead className="w-12 pr-2">
                                                <span className="sr-only">Actions</span>
                                            </TableHead>
                                        )}
                                    </tr>
                                </TableHeader>
                                <tbody className="[&>tr]:border-b [&>tr]:transition-colors [&>tr:hover]:bg-muted/40 [&>tr:last-child]:border-0">
                                    {rows.map((row) => (
                                        <tr key={rowKey(row)} className={highlight(row)}>
                                            {allColumns.map((column) => (
                                                <td
                                                    key={column.key}
                                                    className={cn(
                                                        'px-2 py-2.5 align-middle first:pl-4',
                                                        column.hideOnPhones && 'max-sm:hidden',
                                                        column.align === 'right' && 'text-right tabular-nums',
                                                        !hasActions && 'last:pr-4',
                                                        column.className,
                                                    )}
                                                >
                                                    {column.cell(row)}
                                                </td>
                                            ))}
                                            {hasActions && (
                                                <td className="w-12 py-1 pr-2 text-right align-middle">
                                                    <ActionsMenu items={rowActions(row)} />
                                                </td>
                                            )}
                                        </tr>
                                    ))}
                                </tbody>
                            </TableRoot>
                        </div>
                    </>
                )}
            </div>

            {list.total > 0 && (
                <nav
                    className="flex items-center justify-between gap-3 text-sm text-muted-foreground"
                    aria-label="Pages"
                >
                    <span>
                        {list.last_page > 1
                            ? `${first} to ${last} of ${list.total}`
                            : `${list.total} ${list.total === 1 ? 'row' : 'rows'}`}
                    </span>
                    {list.last_page > 1 && (
                        <div className="flex items-center gap-1">
                            <Button
                                variant="outline"
                                size="sm"
                                disabled={list.page <= 1}
                                onClick={() => visit({ page: String(list.page - 1) })}
                            >
                                <ChevronLeft aria-hidden />
                                Previous
                            </Button>
                            <span className="px-2 tabular-nums">
                                Page {list.page} of {list.last_page}
                            </span>
                            <Button
                                variant="outline"
                                size="sm"
                                disabled={list.page >= list.last_page}
                                onClick={() => visit({ page: String(list.page + 1) })}
                            >
                                Next
                                <ChevronRight aria-hidden />
                            </Button>
                        </div>
                    )}
                </nav>
            )}
        </div>
    );
}

/**
 * A row as a card on phones: the first column as its heading, the rest as labelled lines, so no
 * column has to be dropped. Lines a page added for phones only (sm:hidden) would repeat a column
 * here, so they stay hidden.
 */
function StackedRow<T>({
    row,
    columns,
    actions,
    className,
}: {
    row: T;
    columns: Column<T>[];
    actions: ReactNode;
    className?: string;
}) {
    const [first, ...rest] = columns;

    return (
        <li className={cn(String.raw`px-4 py-3 [&_.sm\:hidden]:hidden`, className)}>
            <div className="flex items-start justify-between gap-2">
                <div className="min-w-0 flex-1">{first && first.cell(row)}</div>
                {actions && <div className="-mt-1 -mr-2 shrink-0">{actions}</div>}
            </div>
            {rest.length > 0 && (
                <dl className="mt-2 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-sm">
                    {rest.map((column) => (
                        <div key={column.key} className="contents">
                            <dt className="text-xs text-muted-foreground">{column.header}</dt>
                            <dd className="min-w-0 break-words">{column.cell(row)}</dd>
                        </div>
                    ))}
                </dl>
            )}
        </li>
    );
}

function Tabs({ filter, value, onChange }: { filter: Filter; value: string; onChange: (value: string) => void }) {
    // The tab holding what the sidebar badge counts shows that part of it, beside its own total.
    const path = usePage().url.split('?')[0];
    const countFor = useTabBadges();

    return (
        <div
            role="tablist"
            aria-label={filter.label}
            className="flex gap-1 overflow-x-auto rounded-lg bg-muted p-1 [scrollbar-width:none] max-sm:w-full sm:flex-wrap [&::-webkit-scrollbar]:hidden"
        >
            {filter.options.map((option) => (
                <button
                    key={option.value}
                    type="button"
                    role="tab"
                    aria-selected={value === option.value}
                    onClick={() => onChange(option.value)}
                    className={cn(
                        'shrink-0 rounded-md px-3 py-1.5 text-sm font-medium whitespace-nowrap text-muted-foreground transition-colors hover:text-foreground',
                        value === option.value && 'bg-background text-foreground shadow-sm',
                    )}
                >
                    {option.label}
                    {option.count !== undefined && (
                        <span className="ml-1.5 text-xs text-muted-foreground tabular-nums">{option.count}</span>
                    )}
                    <SidebarCount count={countFor(path, { [filter.key]: option.value })} />
                </button>
            ))}
        </div>
    );
}

function SidebarCount({ count }: { count: number }) {
    return count > 0 ? <CountBadge count={count} label="need a look" /> : null;
}

function FilterSelect({
    label,
    value,
    active,
    options,
    onChange,
}: {
    label: string;
    value: string;
    active: boolean;
    options: { value: string; label: string }[];
    onChange: (value: string) => void;
}) {
    return (
        <label
            className={cn(
                'flex h-10 items-center gap-1.5 rounded-md border bg-card pl-3 text-sm shadow-xs sm:h-8 sm:text-xs',
                active && 'border-primary/60 bg-primary/5',
            )}
        >
            <span className="font-medium whitespace-nowrap text-muted-foreground">{label}</span>
            <Select
                value={value}
                onChange={(event) => onChange(event.target.value)}
                className="h-full w-auto min-w-0 border-0 bg-transparent py-0 pl-1 shadow-none focus-visible:ring-0 sm:h-full sm:text-xs"
            >
                {options.map((option) => (
                    <option key={option.value} value={option.value}>
                        {option.label}
                    </option>
                ))}
            </Select>
        </label>
    );
}

function SearchBox({
    value,
    placeholder,
    onSearch,
}: {
    value: string;
    placeholder: string;
    onSearch: (value: string) => void;
}) {
    const [text, setText] = useState(value);
    const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
    useEffect(() => setText(value), [value]);
    useEffect(() => () => clearTimeout(timer.current), []);

    function change(next: string) {
        setText(next);
        clearTimeout(timer.current);
        timer.current = setTimeout(() => {
            if (next.trim() !== value) onSearch(next.trim());
        }, 350);
    }

    return (
        <form
            role="search"
            className="relative min-w-0 flex-1 sm:w-64 sm:flex-none"
            onSubmit={(event) => {
                event.preventDefault();
                clearTimeout(timer.current);
                onSearch(text.trim());
            }}
        >
            <Search
                className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
                aria-hidden
            />
            <Input
                type="search"
                aria-label={placeholder}
                placeholder={placeholder}
                value={text}
                onChange={(event) => change(event.target.value)}
                className="pl-9"
            />
        </form>
    );
}

function SortButton({
    active,
    direction,
    align,
    onClick,
    children,
}: {
    active: boolean;
    direction: 'asc' | 'desc';
    align?: 'left' | 'right';
    onClick: () => void;
    children: ReactNode;
}) {
    const Icon = !active ? ChevronsUpDown : direction === 'asc' ? ArrowUp : ArrowDown;

    return (
        <button
            type="button"
            onClick={onClick}
            className={cn(
                '-mx-1 inline-flex items-center gap-1 rounded px-1 py-0.5 tracking-wide uppercase hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:outline-none',
                active && 'text-foreground',
                align === 'right' && 'flex-row-reverse',
            )}
        >
            {children}
            <Icon className={cn('size-3.5', !active && 'opacity-40')} aria-hidden />
        </button>
    );
}
