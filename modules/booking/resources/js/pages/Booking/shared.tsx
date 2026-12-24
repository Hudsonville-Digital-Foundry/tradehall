import { useState } from 'react';

import { cn } from '@/lib/utils';

export interface Service {
    id: number;
    name: string;
    slug: string;
    description: string | null;
    /** The description rendered from Markdown, on the public pages. */
    description_html?: string;
    minutes: number;
    active: boolean;
}

export interface Appointment {
    id: number;
    service_id: number;
    lead_id: number | null;
    name: string;
    company: string | null;
    email: string;
    phone: string | null;
    notes: string | null;
    starts_at: string;
    ends_at: string;
    status: 'booked' | 'cancelled';
    cancelled_at: string | null;
    service?: Service;
}

export interface Day {
    date: string;
    slots: string[];
}

export function formatDay(value: string, timezone: string): string {
    return new Date(value).toLocaleDateString('en-US', {
        weekday: 'long',
        month: 'long',
        day: 'numeric',
        timeZone: timezone,
    });
}

export function formatTime(value: string, timezone: string): string {
    return new Date(value).toLocaleTimeString('en-US', { hour: 'numeric', minute: '2-digit', timeZone: timezone });
}

/** "Monday, January 5 at 9:00 AM EST", in the business's time zone. */
export function formatWhen(value: string, timezone: string): string {
    const zone = new Date(value)
        .toLocaleTimeString('en-US', { timeZone: timezone, timeZoneName: 'short' })
        .split(' ')
        .pop();

    return `${formatDay(value, timezone)} at ${formatTime(value, timezone)} ${zone}`;
}

export function duration(minutes: number): string {
    if (minutes < 60) {
        return `${minutes} minutes`;
    }
    const hours = minutes / 60;

    return Number.isInteger(hours) ? `${hours} hour${hours === 1 ? '' : 's'}` : `${minutes} minutes`;
}

/** Open days as a row of buttons, then the chosen day's times. */
export function SlotPicker({
    days,
    timezone,
    value,
    onChange,
}: {
    days: Day[];
    timezone: string;
    value: string;
    onChange: (slot: string) => void;
}) {
    const [chosen, setChosen] = useState(() => {
        const withValue = days.find((day) => day.slots.includes(value));

        return (withValue ?? days[0])?.date ?? '';
    });
    const day = days.find((d) => d.date === chosen);

    if (days.length === 0) {
        return (
            <p className="rounded-md border border-dashed px-4 py-6 text-center text-sm text-muted-foreground">
                No times are open right now. Please check back soon, or get in touch.
            </p>
        );
    }

    return (
        <div className="space-y-4">
            <div className="-mx-1 flex gap-2 overflow-x-auto px-1 pb-1" role="tablist" aria-label="Day">
                {days.map((d) => {
                    const noon = `${d.date}T12:00:00Z`;
                    const selected = d.date === chosen;

                    return (
                        <button
                            key={d.date}
                            type="button"
                            role="tab"
                            aria-selected={selected}
                            onClick={() => setChosen(d.date)}
                            className={cn(
                                'flex min-w-16 shrink-0 flex-col items-center rounded-md border px-3 py-2 text-sm',
                                selected
                                    ? 'border-primary bg-primary text-primary-foreground'
                                    : 'border-border bg-card text-foreground hover:bg-accent',
                            )}
                        >
                            <span className="text-xs opacity-80">
                                {new Date(noon).toLocaleDateString('en-US', { weekday: 'short', timeZone: 'UTC' })}
                            </span>
                            <span className="font-medium">
                                {new Date(noon).toLocaleDateString('en-US', {
                                    month: 'short',
                                    day: 'numeric',
                                    timeZone: 'UTC',
                                })}
                            </span>
                        </button>
                    );
                })}
            </div>
            {day && (
                <div>
                    <p className="mb-2 text-sm font-medium text-foreground">{formatDay(day.slots[0], timezone)}</p>
                    <div className="grid grid-cols-3 gap-2 sm:grid-cols-4">
                        {day.slots.map((slot) => (
                            <button
                                key={slot}
                                type="button"
                                aria-pressed={slot === value}
                                onClick={() => onChange(slot)}
                                className={cn(
                                    'min-h-11 rounded-md border px-2 py-2 text-sm',
                                    slot === value
                                        ? 'border-primary bg-primary text-primary-foreground'
                                        : 'border-border bg-card text-foreground hover:bg-accent',
                                )}
                            >
                                {formatTime(slot, timezone)}
                            </button>
                        ))}
                    </div>
                </div>
            )}
            <p className="text-xs text-muted-foreground">Times are shown in {timezone.replaceAll('_', ' ')} time.</p>
        </div>
    );
}
