import { Link } from '@inertiajs/react';
import PublicPage from '@/components/PublicPage';

import { duration, type Service } from '../shared';

import Markdown from '@/components/Markdown';

export default function BookingPublicIndex({ services }: { services: Service[] }) {
    return (
        <PublicPage title="Book a time">
            <h1 className="mb-2 text-xl font-semibold text-foreground">Book a time</h1>
            <p className="mb-6 text-sm text-muted-foreground">Pick what you'd like to book.</p>
            {services.length === 0 ? (
                <p className="text-sm text-muted-foreground">Nothing can be booked right now.</p>
            ) : (
                <ul className="space-y-3">
                    {services.map((service) => (
                        <li key={service.id}>
                            <Link
                                href={`/book/${service.slug}`}
                                className="block rounded-lg border p-4 hover:border-primary hover:bg-accent"
                            >
                                <span className="font-medium text-foreground">{service.name}</span>
                                <span className="ml-2 text-sm text-muted-foreground">{duration(service.minutes)}</span>
                                {service.description_html && (
                                    <Markdown html={service.description_html} className="mt-1 text-muted-foreground" />
                                )}
                            </Link>
                        </li>
                    ))}
                </ul>
            )}
        </PublicPage>
    );
}
