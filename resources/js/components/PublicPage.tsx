import { Head, usePage } from '@inertiajs/react';
import type { ReactNode } from 'react';

import AppearanceToggle from '@/components/AppearanceToggle';
import BrandLogo from '@/components/BrandLogo';
import Toaster from '@/components/Toaster';
import { Card } from '@/components/ui';
import type { SharedProps } from '@/types';

/** The centred page that people who aren't signed in see, with the business's logo. */
export default function PublicPage({ title, children }: { title: string; children: ReactNode }) {
    const { brand } = usePage<SharedProps>().props;

    return (
        <div className="flex min-h-screen flex-col items-center bg-muted px-4 py-10">
            <Head title={title} />
            <Card className="w-full max-w-2xl p-6 sm:p-8">
                {brand?.logo_url || brand?.logo_dark_url ? (
                    <BrandLogo brand={brand} className="mb-6 max-h-12 max-w-48" />
                ) : (
                    brand?.name && <p className="mb-6 text-sm font-medium text-muted-foreground">{brand.name}</p>
                )}
                {children}
            </Card>
            <div className="mt-6 flex items-center gap-4 text-xs text-muted-foreground">
                {brand?.powered_by && <p>Powered by Tradehall</p>}
                <AppearanceToggle />
            </div>
            <Toaster />
        </div>
    );
}
