import { router, useForm } from '@inertiajs/react';
import { useState } from 'react';

import { Button } from '@/components/ui';
import PublicPage from '@/components/PublicPage';

import { type Appointment, type Day, duration, formatWhen, type Service, SlotPicker } from '../shared';

interface Props {
    appointment: Appointment;
    service: Service;
    days: Day[];
    timezone: string;
    open: boolean;
    token: string;
    booked: boolean;
}

export default function BookingPublicManage({ appointment, service, days, timezone, open, token, booked }: Props) {
    const [moving, setMoving] = useState(false);
    const form = useForm({ start: '' });
    const cancelled = appointment.status === 'cancelled';
    const cancel = () => {
        if (confirm('Cancel this booking?')) {
            router.delete(`/book/manage/${token}`, { preserveScroll: true });
        }
    };

    return (
        <PublicPage title={service.name}>
            {booked && !cancelled && (
                <p className="mb-6 rounded-md bg-success/10 px-4 py-3 text-sm text-success">
                    You're booked. We emailed a confirmation to {appointment.email} with a calendar invite.
                </p>
            )}
            <h1 className="text-xl font-semibold text-foreground">{service.name}</h1>
            <p className={`mt-2 text-base ${cancelled ? 'text-muted-foreground line-through' : 'text-foreground'}`}>
                {formatWhen(appointment.starts_at, timezone)}
            </p>
            <p className="mt-1 text-sm text-muted-foreground">
                {duration(service.minutes)} · Booked for {appointment.name}
                {appointment.company && <>, {appointment.company}</>}
            </p>
            {cancelled && <p className="mt-4 text-sm text-foreground">This booking is cancelled.</p>}
            {!cancelled && !open && <p className="mt-4 text-sm text-foreground">This booking has passed.</p>}
            {form.errors.start && !moving && <p className="mt-4 text-sm text-destructive">{form.errors.start}</p>}
            {open && !cancelled && !moving && (
                <div className="mt-6 flex flex-wrap gap-2">
                    {days.length > 0 && (
                        <Button variant="outline" onClick={() => setMoving(true)}>
                            Pick a new time
                        </Button>
                    )}
                    <Button variant="ghost" onClick={cancel}>
                        Cancel booking
                    </Button>
                </div>
            )}
            {moving && (
                <form
                    className="mt-6 space-y-4"
                    onSubmit={(event) => {
                        event.preventDefault();
                        form.put(`/book/manage/${token}`, {
                            preserveScroll: true,
                            onSuccess: () => {
                                setMoving(false);
                                form.reset();
                            },
                        });
                    }}
                >
                    <SlotPicker
                        days={days}
                        timezone={timezone}
                        value={form.data.start}
                        onChange={(slot) => form.setData('start', slot)}
                    />
                    {form.errors.start && <p className="text-sm text-destructive">{form.errors.start}</p>}
                    <div className="flex flex-wrap gap-2">
                        <Button type="submit" disabled={form.processing || !form.data.start}>
                            Move my booking
                        </Button>
                        <Button type="button" variant="ghost" onClick={() => setMoving(false)}>
                            Keep the current time
                        </Button>
                    </div>
                </form>
            )}
        </PublicPage>
    );
}
