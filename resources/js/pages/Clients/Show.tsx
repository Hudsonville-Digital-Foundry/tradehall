import { Link } from '@inertiajs/react';
import { Archive, ArchiveRestore, Pencil, Plus } from 'lucide-react';
import { useState } from 'react';

import Markdown from '@/components/Markdown';
import ActivityFeed from '@/components/ActivityFeed';
import AtAGlance from '@/components/clients/AtAGlance';
import AssignedStaff, { type ClientStaff } from '@/components/clients/AssignedStaff';
import ContactDialog from '@/components/clients/ContactDialog';
import ContactList from '@/components/clients/ContactList';
import ViewAsDialog from '@/components/clients/ViewAsDialog';
import { type CustomFieldPanel, CustomFieldsPanel } from '@/components/CustomFields';
import { Button, Panel, buttonVariants } from '@/components/ui';
import { ActionsMenu } from '@/components/ui/menu';
import ClientLayout from '@/layouts/ClientLayout';
import type { Activity, Client, ClientContact } from '@/types';

export default function ClientsShow({
    client,
    notes_html,
    billing_address,
    billing_address_from_parent,
    contacts,
    parent,
    shared_contacts,
    sub_brands,
    activities,
    custom_fields,
    can_manage,
    can_invite,
    can_view_as,
    staff,
}: {
    client: Client;
    notes_html: string;
    billing_address: string[];
    billing_address_from_parent: boolean;
    contacts: ClientContact[];
    parent: Client | null;
    shared_contacts: ClientContact[];
    sub_brands: Client[];
    activities: Activity[];
    custom_fields: CustomFieldPanel;
    can_manage: boolean;
    can_invite: boolean;
    can_view_as: boolean;
    staff: ClientStaff;
}) {
    // undefined: closed, null: adding, a contact: editing it.
    const [editing, setEditing] = useState<ClientContact | null | undefined>(undefined);
    const [viewingAs, setViewingAs] = useState<ClientContact | null>(null);

    return (
        <ClientLayout
            client={client}
            actions={
                can_manage && (
                    <ActionsMenu
                        label="Client actions"
                        items={[
                            { label: 'Edit details', icon: Pencil, href: `/clients/${client.id}/edit` },
                            !client.parent_id &&
                                !client.archived_at && {
                                    label: 'Add a sub-brand',
                                    icon: Plus,
                                    href: `/clients/create?parent=${client.id}`,
                                },
                            '-',
                            client.archived_at
                                ? {
                                      label: 'Restore',
                                      icon: ArchiveRestore,
                                      method: 'delete',
                                      href: `/clients/${client.id}/archive`,
                                  }
                                : {
                                      label: 'Archive',
                                      icon: Archive,
                                      method: 'post',
                                      href: `/clients/${client.id}/archive`,
                                      confirm: {
                                          title: `Archive ${client.name}?`,
                                          description:
                                              (sub_brands.length > 0 ? 'Its sub-brands are archived with it. ' : '') +
                                              'It leaves the clients list and the client choices on new work. Its records, history, and portal sign-ins stay, and you can restore it any time.',
                                      },
                                  },
                        ]}
                    />
                )
            }
        >
            <AtAGlance />
            <div className="grid grid-cols-1 gap-6 md:grid-cols-2">
                <Panel
                    title="Contacts"
                    className="md:col-span-2"
                    description={
                        contacts.length > 0
                            ? `${contacts.length} ${contacts.length === 1 ? 'person' : 'people'}`
                            : undefined
                    }
                    actions={
                        can_manage && (
                            <Button size="sm" onClick={() => setEditing(null)}>
                                Add contact
                            </Button>
                        )
                    }
                >
                    <ContactList
                        contacts={contacts}
                        empty={
                            parent && shared_contacts.length > 0
                                ? `No contacts of its own yet. ${parent.name}'s people are below.`
                                : 'No contacts yet. Add the people you work with here.'
                        }
                        onEdit={can_manage ? setEditing : undefined}
                        canInvite={can_invite}
                        onViewAs={can_view_as ? setViewingAs : undefined}
                    />
                    {parent && shared_contacts.length > 0 && (
                        <div className="mt-4 border-t pt-4">
                            <h3 className="mb-3 text-xs font-medium tracking-wide text-muted-foreground uppercase">
                                From{' '}
                                <Link
                                    href={`/clients/${parent.id}`}
                                    className="text-primary normal-case hover:underline"
                                >
                                    {parent.name}
                                </Link>
                            </h3>
                            <ContactList
                                contacts={shared_contacts}
                                empty=""
                                onViewAs={can_view_as ? setViewingAs : undefined}
                            />
                        </div>
                    )}
                </Panel>
                <Panel
                    title="Details"
                    actions={
                        can_manage && (
                            <Link
                                href={`/clients/${client.id}/edit`}
                                className={buttonVariants({ variant: 'outline', size: 'sm' })}
                            >
                                Edit
                            </Link>
                        )
                    }
                >
                    <dl className="space-y-2 text-sm">
                        {parent && (
                            <div>
                                <dt className="text-muted-foreground">Sub-brand of</dt>
                                <dd>
                                    <Link href={`/clients/${parent.id}`} className="text-primary hover:underline">
                                        {parent.name}
                                    </Link>
                                </dd>
                            </div>
                        )}
                        <div>
                            <dt className="text-muted-foreground">Billing address</dt>
                            <dd>
                                {billing_address.length > 0 ? (
                                    <>
                                        {billing_address.map((line) => (
                                            <span key={line} className="block">
                                                {line}
                                            </span>
                                        ))}
                                        {billing_address_from_parent && parent && (
                                            <span className="block text-xs text-muted-foreground">
                                                {parent.name}’s address
                                            </span>
                                        )}
                                    </>
                                ) : (
                                    'None'
                                )}
                            </dd>
                        </div>
                        <div>
                            <dt className="text-muted-foreground">Notes</dt>
                            <dd>{notes_html ? <Markdown html={notes_html} /> : 'None'}</dd>
                        </div>
                    </dl>
                </Panel>
                {!parent && (sub_brands.length > 0 || can_manage) && (
                    <Panel
                        title="Sub-brands"
                        description="Businesses this client owns that you look after too."
                        actions={
                            can_manage && (
                                <Link
                                    href={`/clients/create?parent=${client.id}`}
                                    className={buttonVariants({ variant: 'outline', size: 'sm' })}
                                >
                                    Add sub-brand
                                </Link>
                            )
                        }
                    >
                        {sub_brands.length === 0 ? (
                            <p className="py-4 text-center text-sm text-muted-foreground">No sub-brands.</p>
                        ) : (
                            <ul className="divide-y divide-border text-sm">
                                {sub_brands.map((brand) => (
                                    <li
                                        key={brand.id}
                                        className="flex flex-wrap justify-between gap-2 py-2 first:pt-0 last:pb-0"
                                    >
                                        <Link
                                            href={`/clients/${brand.id}`}
                                            className="font-medium text-primary hover:underline"
                                        >
                                            {brand.name}
                                        </Link>
                                    </li>
                                ))}
                            </ul>
                        )}
                    </Panel>
                )}
                <AssignedStaff clientId={client.id} staff={staff} />
                {custom_fields.fields.length > 0 && (
                    <div className="md:col-span-2">
                        <CustomFieldsPanel panel={custom_fields} />
                    </div>
                )}
                <div className="md:col-span-2">
                    <Panel title="Activity">
                        <ActivityFeed activities={activities} />
                    </Panel>
                </div>
            </div>
            {editing !== undefined && (
                <ContactDialog
                    key={editing?.id ?? 'new'}
                    clientId={client.id}
                    contact={editing}
                    canInvite={can_invite}
                    open
                    onClose={() => setEditing(undefined)}
                />
            )}
            <ViewAsDialog key={viewingAs?.id ?? 'none'} contact={viewingAs} onClose={() => setViewingAs(null)} />
        </ClientLayout>
    );
}
