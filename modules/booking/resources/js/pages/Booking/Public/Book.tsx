import { useForm } from '@inertiajs/react';

import Markdown from '@/components/Markdown';
import PublicPage from '@/components/PublicPage';
import { Button, Field, Input, Textarea } from '@/components/ui';

import { type Day, duration, formatWhen, type Service, SlotPicker } from '../shared';

interface Props {
    service: Service;
    days: Day[];
    timezone: string;
}

export default function BookingPublicBook({ service, days, timezone }: Props) {
    const form = useForm({ name: '', company: '', email: '', phone: '', notes: '', start: '', website: '' });

    return (
        <PublicPage title={`Book a ${service.name}`}>
            <h1 className="text-xl font-semibold text-foreground">Book a {service.name}</h1>
            <p className="mt-1 text-sm text-muted-foreground">{duration(service.minutes)}</p>
            {service.description_html && <Markdown html={service.description_html} className="mt-3" />}
            <form
                className="mt-6 space-y-6"
                onSubmit={(event) => {
                    event.preventDefault();
                    form.post(`/book/${service.slug}`, { preserveScroll: true });
                }}
            >
                <section>
                    <h2 className="mb-3 text-sm font-semibold text-foreground">1. Pick a time</h2>
                    <SlotPicker
                        days={days}
                        timezone={timezone}
                        value={form.data.start}
                        onChange={(slot) => form.setData('start', slot)}
                    />
                    {form.errors.start && <p className="mt-2 text-sm text-destructive">{form.errors.start}</p>}
                </section>
                {days.length > 0 && (
                    <section className="space-y-4">
                        <h2 className="text-sm font-semibold text-foreground">2. Your details</h2>
                        <div className="grid gap-4 sm:grid-cols-2">
                            <Field label="Your name" error={form.errors.name}>
                                <Input
                                    required
                                    autoComplete="name"
                                    value={form.data.name}
                                    onChange={(event) => form.setData('name', event.target.value)}
                                />
                            </Field>
                            <Field label="Business" error={form.errors.company}>
                                <Input
                                    autoComplete="organization"
                                    value={form.data.company}
                                    onChange={(event) => form.setData('company', event.target.value)}
                                />
                            </Field>
                            <Field label="Email" error={form.errors.email}>
                                <Input
                                    required
                                    type="email"
                                    autoComplete="email"
                                    value={form.data.email}
                                    onChange={(event) => form.setData('email', event.target.value)}
                                />
                            </Field>
                            <Field label="Phone" error={form.errors.phone}>
                                <Input
                                    type="tel"
                                    autoComplete="tel"
                                    value={form.data.phone}
                                    onChange={(event) => form.setData('phone', event.target.value)}
                                />
                            </Field>
                        </div>
                        <Field
                            label="Anything we should know?"
                            error={form.errors.notes}
                            hint="Such as how many people and computers you have, or what's bothering you."
                        >
                            <Textarea
                                rows={3}
                                value={form.data.notes}
                                onChange={(event) => form.setData('notes', event.target.value)}
                            />
                        </Field>
                        <div aria-hidden="true" className="absolute -left-[9999px] h-0 overflow-hidden">
                            <label>
                                Website
                                <input
                                    tabIndex={-1}
                                    autoComplete="off"
                                    value={form.data.website}
                                    onChange={(event) => form.setData('website', event.target.value)}
                                />
                            </label>
                        </div>
                        <div className="flex flex-wrap items-center gap-3">
                            <Button type="submit" disabled={form.processing || !form.data.start}>
                                Book it
                            </Button>
                            <span className="text-sm text-muted-foreground">
                                {form.data.start ? formatWhen(form.data.start, timezone) : 'Pick a time above first.'}
                            </span>
                        </div>
                    </section>
                )}
            </form>
        </PublicPage>
    );
}
