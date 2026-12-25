import { Field, Input } from '@/components/ui';
import type { Address, Client } from '@/types';

export const emptyAddress: Address = { line1: '', line2: '', city: '', state: '', postal_code: '', country: '' };

export function addressOf(client: Client): Address {
    return {
        line1: client.address_line1 ?? '',
        line2: client.address_line2 ?? '',
        city: client.city ?? '',
        state: client.state ?? '',
        postal_code: client.postal_code ?? '',
        country: client.country ?? '',
    };
}

export default function AddressFields({
    value,
    onChange,
    errors,
    hint,
}: {
    value: Address;
    onChange: (address: Address) => void;
    errors: Record<string, string | undefined>;
    hint: string;
}) {
    const set = (key: keyof Address, next: string) => onChange({ ...value, [key]: next });

    return (
        <fieldset className="space-y-4 rounded-lg border border-border p-4">
            <legend className="px-1 text-sm font-medium text-foreground">Billing address</legend>
            <p className="text-sm text-muted-foreground">{hint}</p>
            <Field label="Street address" error={errors['address.line1']}>
                <Input
                    value={value.line1}
                    autoComplete="address-line1"
                    onChange={(event) => set('line1', event.target.value)}
                />
            </Field>
            <Field label="Suite, unit, or floor" error={errors['address.line2']}>
                <Input
                    value={value.line2}
                    autoComplete="address-line2"
                    onChange={(event) => set('line2', event.target.value)}
                />
            </Field>
            <div className="grid gap-4 sm:grid-cols-2">
                <Field label="City" error={errors['address.city']}>
                    <Input
                        value={value.city}
                        autoComplete="address-level2"
                        onChange={(event) => set('city', event.target.value)}
                    />
                </Field>
                <Field label="State" error={errors['address.state']}>
                    <Input
                        value={value.state}
                        placeholder="MI"
                        autoComplete="address-level1"
                        onChange={(event) => set('state', event.target.value)}
                    />
                </Field>
                <Field label="ZIP or postal code" error={errors['address.postal_code']}>
                    <Input
                        value={value.postal_code}
                        autoComplete="postal-code"
                        onChange={(event) => set('postal_code', event.target.value)}
                    />
                </Field>
                <Field label="Country" error={errors['address.country']} hint="Two letters, such as US.">
                    <Input
                        value={value.country}
                        maxLength={2}
                        placeholder="US"
                        autoComplete="country"
                        onChange={(event) => set('country', event.target.value.toUpperCase())}
                    />
                </Field>
            </div>
        </fieldset>
    );
}
