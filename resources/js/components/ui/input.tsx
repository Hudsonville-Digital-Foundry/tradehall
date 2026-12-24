import type { ComponentProps } from 'react';

import { cn } from '@/lib/utils';

/** Input styles, also for native selects and file inputs. Phones get 16px text so iOS doesn't zoom. */
export const inputClass =
    'flex w-full min-w-0 rounded-md border border-input bg-card px-3 py-2 text-base text-foreground shadow-xs transition-[color,box-shadow] outline-none placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:cursor-not-allowed disabled:opacity-50 aria-invalid:border-destructive aria-invalid:ring-destructive/20 sm:text-sm file:mr-3 file:rounded-md file:border file:border-input file:bg-background file:px-3 file:py-1 file:text-sm file:text-foreground';

/**
 * An icon at one end of a field, inside a `relative` wrapper. The inset matches the gap above and
 * below the 16px icon at both field heights (h-10 on phones, h-9 from sm). Pad the input with
 * pl-9 or pr-9 to clear it.
 */
export const fieldIconClass = {
    left: 'pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground sm:left-2.5',
    right: 'pointer-events-none absolute top-1/2 right-3 size-4 -translate-y-1/2 text-muted-foreground sm:right-2.5',
};

export function Input({ className, type, ...props }: ComponentProps<'input'>) {
    return <input type={type} data-slot="input" className={cn(inputClass, 'h-10 sm:h-9', className)} {...props} />;
}

export function Textarea({ className, ...props }: ComponentProps<'textarea'>) {
    return <textarea data-slot="textarea" className={cn(inputClass, 'min-h-16', className)} {...props} />;
}

export function Select({ className, ...props }: ComponentProps<'select'>) {
    return <select data-slot="select" className={cn(inputClass, 'h-10 sm:h-9', className)} {...props} />;
}

export function Label({ className, ...props }: ComponentProps<'label'>) {
    return (
        <label
            data-slot="label"
            className={cn('text-sm leading-none font-medium text-foreground select-none', className)}
            {...props}
        />
    );
}

export function Checkbox({ className, ...props }: Omit<ComponentProps<'input'>, 'type'>) {
    return (
        <input
            type="checkbox"
            data-slot="checkbox"
            className={cn('size-4 shrink-0 rounded border-input accent-primary', className)}
            {...props}
        />
    );
}
