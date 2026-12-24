/**
 * The building blocks every core and module page uses. The primitives are shadcn/ui components
 * styled by the theme tokens in app.css, so a theme an owner saves restyles every page.
 */
import type { ReactNode } from 'react';

import { cn } from '@/lib/utils';

import { Card } from './card';
import { TableHead, TableHeader, TableRoot } from './table';

export { Badge, badgeVariants } from './badge';
export { Button, ButtonLink, buttonVariants } from './button';
export { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from './card';
export { Dialog } from './dialog';
export { Kbd, Skeleton } from './skeleton';
export { Checkbox, Input, Label, Select, Textarea, fieldIconClass, inputClass } from './input';
export { CountBadge, PageTabs, SubTabs, type PageTab } from './tabs';
export { TableBody, TableCell, TableHead, TableHeader, TableRoot, TableRow } from './table';

export function PageHeader({
    title,
    description,
    actions,
}: {
    title: string;
    description?: ReactNode;
    actions?: ReactNode;
}) {
    return (
        <div className="mb-6 flex flex-wrap items-end justify-between gap-4">
            <div className="min-w-0">
                <h1 className="text-xl font-semibold tracking-tight break-words text-foreground md:text-2xl">
                    {title}
                </h1>
                {description && <p className="mt-1 text-sm text-muted-foreground">{description}</p>}
            </div>
            {actions && <div className="flex flex-wrap gap-2">{actions}</div>}
        </div>
    );
}

/** A card with an optional titled header. */
export function Panel({
    title,
    description,
    actions,
    className,
    children,
}: {
    title?: string;
    description?: ReactNode;
    actions?: ReactNode;
    className?: string;
    children: ReactNode;
}) {
    return (
        <Card className={cn('rounded-lg', className)}>
            {title && (
                <header className="flex flex-wrap items-center justify-between gap-3 border-b px-4 py-3">
                    <div className="min-w-0 flex-1 basis-56">
                        <h2 className="text-sm font-semibold text-foreground">{title}</h2>
                        {description && <p className="mt-0.5 text-xs text-muted-foreground">{description}</p>}
                    </div>
                    {actions}
                </header>
            )}
            <div className="p-4">{children}</div>
        </Card>
    );
}

/**
 * A labelled control with an optional hint or error under it. Put Fields side by side in a row that
 * aligns to the top (items-start), and give a button beside them `field-offset` (see app.css), so a
 * hint or error under one field never knocks the others out of line.
 */
export function Field({
    label,
    error,
    hint,
    children,
}: {
    label: string;
    error?: string;
    hint?: ReactNode;
    children: ReactNode;
}) {
    return (
        <label data-slot="field" className="block">
            <span className="mb-1.5 block text-sm font-medium text-foreground">{label}</span>
            {children}
            {hint && !error && <span className="mt-1 block text-xs text-muted-foreground">{hint}</span>}
            {error && <span className="mt-1 block text-sm text-destructive">{error}</span>}
        </label>
    );
}

// Static class names, so Tailwind sees each one. Column numbers count from 1.
const hiddenOnPhones: Record<number, string> = {
    1: '[&_tr>*:nth-child(1)]:max-sm:hidden',
    2: '[&_tr>*:nth-child(2)]:max-sm:hidden',
    3: '[&_tr>*:nth-child(3)]:max-sm:hidden',
    4: '[&_tr>*:nth-child(4)]:max-sm:hidden',
    5: '[&_tr>*:nth-child(5)]:max-sm:hidden',
    6: '[&_tr>*:nth-child(6)]:max-sm:hidden',
};

/// A table that scrolls sideways inside its panel when it's wider than the screen. `hideOnPhones`
/// lists secondary columns, counted from 1, to leave out below the `sm` breakpoint.
export function Table({
    headers,
    children,
    empty,
    hideOnPhones = [],
}: {
    headers: string[];
    children: ReactNode;
    empty?: string;
    hideOnPhones?: number[];
}) {
    const rows = Array.isArray(children) ? children.length : children ? 1 : 0;

    if (rows === 0 && empty) {
        return <p className="py-6 text-center text-sm text-muted-foreground">{empty}</p>;
    }

    const hidden = hideOnPhones.map((column) => hiddenOnPhones[column]).join(' ');

    return (
        <div className="-mx-4 overflow-x-auto px-4">
            <TableRoot className={hidden}>
                <TableHeader>
                    <tr className="border-b">
                        {headers.map((header) => (
                            <TableHead key={header}>{header}</TableHead>
                        ))}
                    </tr>
                </TableHeader>
                <tbody className="[&>tr]:border-b [&>tr]:transition-colors [&>tr:hover]:bg-muted/50 [&>tr:last-child]:border-0">
                    {children}
                </tbody>
            </TableRoot>
        </div>
    );
}

export function Cell({ children, className = '' }: { children: ReactNode; className?: string }) {
    return <td className={cn('px-2 py-2.5 align-middle', className)}>{children}</td>;
}
