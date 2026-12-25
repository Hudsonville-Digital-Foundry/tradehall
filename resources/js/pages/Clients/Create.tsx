import { useForm } from '@inertiajs/react';
import type { FormEvent } from 'react';

import AddressFields, { emptyAddress } from '@/components/clients/AddressFields';
import { type CustomFieldDefinition, CustomFieldInputs, type CustomValues } from '@/components/CustomFields';
import { Button, Field, Input, PageHeader, Panel, Select, Textarea } from '@/components/ui';
import AppLayout from '@/layouts/AppLayout';

export default function ClientsCreate({
    custom_fields,
    parents,
    parent_id,
}: {
    custom_fields: CustomFieldDefinition[];
    parents: { id: number; name: string }[];
    parent_id: number | null;
}) {
    const form = useForm({
        name: '',
        contact: { name: '', title: '', email: '', phone: '' },
        notes: '',
        parent_id: parent_id ? String(parent_id) : '',
        address: emptyAddress,
        custom_fields: {} as CustomValues,
    });
    const errors = form.errors as Record<string, string | undefined>;
    const setContact = (key: keyof typeof form.data.contact, value: string) =>
        form.setData('contact', { ...form.data.contact, [key]: value });

    function submit(event: FormEvent) {
        event.preventDefault();
        form.transform((data) => ({ ...data, parent_id: data.parent_id ? Number(data.parent_id) : null }));
        form.post('/clients');
    }

    return (
        <AppLayout title="New client">
            <PageHeader title="New client" />
            <Panel>
                <form onSubmit={submit} className="max-w-lg space-y-4">
                    <Field label="Name" error={errors.name}>
                        <Input value={form.data.name} onChange={(event) => form.setData('name', event.target.value)} />
                    </Field>
                    {parents.length > 0 && (
                        <Field
                            label="Sub-brand of"
                            error={errors.parent_id}
                            hint="For a business an owner runs alongside another one you look after."
                        >
                            <Select
                                value={form.data.parent_id}
                                onChange={(event) => form.setData('parent_id', event.target.value)}
                            >
                                <option value="">None, it stands alone</option>
                                {parents.map((parent) => (
                                    <option key={parent.id} value={parent.id}>
                                        {parent.name}
                                    </option>
                                ))}
                            </Select>
                        </Field>
                    )}
                    <fieldset className="space-y-4 rounded-lg border border-border p-4">
                        <legend className="px-1 text-sm font-medium text-foreground">Main contact</legend>
                        <p className="text-sm text-muted-foreground">
                            The person you deal with. They become the primary and billing contact, with no portal login
                            until you turn it on. Leave it blank to add people later.
                        </p>
                        <div className="grid gap-4 sm:grid-cols-2">
                            <Field label="Name" error={errors['contact.name']}>
                                <Input
                                    value={form.data.contact.name}
                                    onChange={(event) => setContact('name', event.target.value)}
                                />
                            </Field>
                            <Field label="Title" error={errors['contact.title']}>
                                <Input
                                    value={form.data.contact.title}
                                    placeholder="Owner"
                                    onChange={(event) => setContact('title', event.target.value)}
                                />
                            </Field>
                            <Field label="Email" error={errors['contact.email']}>
                                <Input
                                    type="email"
                                    value={form.data.contact.email}
                                    onChange={(event) => setContact('email', event.target.value)}
                                />
                            </Field>
                            <Field label="Phone" error={errors['contact.phone']}>
                                <Input
                                    type="tel"
                                    value={form.data.contact.phone}
                                    onChange={(event) => setContact('phone', event.target.value)}
                                />
                            </Field>
                        </div>
                    </fieldset>
                    <AddressFields
                        value={form.data.address}
                        onChange={(address) => form.setData('address', address)}
                        errors={errors}
                        hint={
                            form.data.parent_id
                                ? 'Printed on invoices and sent to Stripe for tax. Leave it blank to bill at the parent client’s address.'
                                : 'Printed on invoices and sent to Stripe for tax. Leave it blank if you don’t have it yet.'
                        }
                    />
                    <Field label="Notes" error={errors.notes}>
                        <Textarea
                            rows={3}
                            value={form.data.notes}
                            onChange={(event) => form.setData('notes', event.target.value)}
                        />
                    </Field>
                    <CustomFieldInputs
                        fields={custom_fields}
                        values={form.data.custom_fields}
                        onChange={(values) => form.setData('custom_fields', values)}
                        errors={errors}
                    />
                    <Button type="submit" disabled={form.processing}>
                        Create client
                    </Button>
                </form>
            </Panel>
        </AppLayout>
    );
}
