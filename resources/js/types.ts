export interface AuthUser {
    id: number;
    name: string;
    email: string;
    is_staff: boolean;
    can_integrations?: boolean;
}

export interface NavItem {
    label: string;
    href: string;
    /** A count beside the label, such as unread chats. */
    badge?: number;
    /**
     * The badge split by the link that holds each part, such as "/backoffice/bank?show=review",
     * so the tabs on the entry's pages show where the count comes from.
     */
    tab_badges?: Record<string, number>;
    /** The sidebar heading, empty for top-level entries and every portal entry. */
    group: string;
    /** A name from resources/js/lib/icons.ts. */
    icon: string;
}

export interface Pin {
    id: number;
    href: string;
}

export interface QuickAction {
    /** Stable id for keyboard shortcuts, such as "invoices.create". */
    key: string;
    label: string;
    href: string;
    icon: string;
}

export interface ShortcutSettings {
    /** Actions whose keys the user changed; "" turns one off. */
    bindings: Record<string, string>;
    /** Turns off shortcuts without Ctrl or ⌘. */
    disabled: boolean;
}

/** A stop on the welcome tour, from handlers/tour. */
export interface TourStep {
    key: string;
    title: string;
    body: string;
    /** One thing to try on the page. */
    try?: string;
    /** The page the step shows on; none for steps that fit any page. */
    href?: string;
    /** A sidebar group's pages, on the staff tour's step for that group. */
    pages?: { title: string; body: string; href: string }[];
}

/** How far someone got with the tour. An empty status means they never saw it. */
export interface TourProgress {
    status: '' | 'open' | 'dismissed' | 'done';
    step: string;
}

export interface SearchResult {
    kind: string;
    title: string;
    detail: string;
    href: string;
}

export interface Brand {
    name: string;
    color: string;
    logo_url: string | null;
    logo_dark_url: string | null;
    favicon_url: string | null;
    email_footer: string | null;
    support_email: string | null;
    support_phone: string | null;
    portal_welcome: string | null;
    powered_by: boolean;
}

export interface SettingsSection {
    label: string;
    href: string;
    description: string;
    /** account, team, workspace, services, connections, system, or a module's own group. */
    group: string;
    /** The href of the page this one is a tab of. */
    parent?: string;
    /** The page's label on its tabs, when it differs from the menu's. */
    tab?: string;
    keywords?: string[];
}

export interface Role {
    id: number;
    name: string;
}

export interface SidebarLayout {
    groups: string[];
    order: string[];
    hidden: string[];
}

export interface SharedProps {
    name: string;
    brand: Brand;
    settings_sections: SettingsSection[];
    auth: { user: AuthUser | null };
    navigation: NavItem[];
    /** The pages the user pinned, oldest first. */
    pins: Pin[];
    /** How the user arranged their sidebar; empty lists keep the server's order. */
    sidebar_layout?: SidebarLayout;
    /** What staff can start from the palette or a shortcut, such as a new invoice. */
    quick_actions: QuickAction[];
    /** The user's changes to the default keyboard shortcuts, null when signed out. */
    shortcuts: ShortcutSettings | null;
    /** How far the user got with the welcome tour, null when signed out. */
    tour: TourProgress | null;
    status: string | null;
    /** Set on a public demo install: when it starts over and the accounts to try. */
    demo?: Demo | null;
    /** Set while staff view the portal as a client contact. */
    impersonation?: Impersonation | null;
    /** For a contact of a client with sub-brands, each brand's name by client ID; null otherwise. */
    brands?: Record<string, string> | null;
    /** The owner's markup slots, sent only to clients and guests. */
    custom_html?: {
        portal_header: string;
        portal_footer: string;
        login_footer: string;
    } | null;
    [key: string]: unknown;
}

export interface Impersonation {
    impersonator_name: string;
    contact_name: string;
    client_name: string;
    /** view is read-only; act saves changes as the contact. */
    mode: 'view' | 'act';
    can_act: boolean;
    ends_at: string;
}

export interface Demo {
    next_reset_at: string;
    reset_hours: number;
    logins: { label: string; email: string }[];
    password: string;
}

export interface Client {
    id: number;
    name: string;
    notes: string | null;
    parent_id: number | null;
    archived_at: string | null;
    address_line1: string | null;
    address_line2: string | null;
    city: string | null;
    state: string | null;
    postal_code: string | null;
    country: string | null;
    created_at: string;
}

export interface Address {
    line1: string;
    line2: string;
    city: string;
    state: string;
    postal_code: string;
    country: string;
}

export type ReplyChannel = 'email' | 'text';

export interface ClientContact {
    id: number;
    client_id: number;
    name: string;
    title: string | null;
    email: string | null;
    phone: string | null;
    notes: string | null;
    is_primary: boolean;
    is_billing: boolean;
    /** The contact's portal login, when they have one. */
    user_id: number | null;
    portal: 'active' | 'invited' | 'off';
    /** How they hear back on tickets they open in the portal or staff open for them. */
    reply_channel: ReplyChannel;
    /** The notes, rendered from Markdown. */
    notes_html?: string;
    email_status?: DeliveryStatus | null;
    text_status?: DeliveryStatus | null;
}

/** What the email or text provider last said about an address, from its webhooks. */
export interface DeliveryStatus {
    channel: 'email' | 'text';
    address: string;
    subscribed: boolean;
    reason: string | null;
    changed_at: string | null;
    last_status: string | null;
    last_detail: string | null;
    last_status_at: string | null;
}

export interface ClientTab {
    label: string;
    href: string;
}

export interface UserSummary {
    id: number;
    name: string;
    email: string;
}

export interface Activity {
    id: number;
    module: string;
    description: string;
    url: string | null;
    created_at: string;
    user?: UserSummary | null;
}

/** A list page's search, filters, sort, and page, as core/lists reads them from its query string. */
export interface ListState {
    q: string;
    searchable: boolean;
    search_placeholder: string;
    sort: string;
    direction: 'asc' | 'desc';
    sorts: string[];
    filters: Record<string, string>;
    filter_options: ListFilter[];
    page: number;
    per_page: number;
    total: number;
    last_page: number;
}

export interface ListFilter {
    key: string;
    label: string;
    options: { value: string; label: string; count?: number }[];
    default: string;
    tabs: boolean;
}

/** Open and click tracking on emails about records, from Settings > Email. */
export interface EmailTracking {
    opens: boolean;
    clicks: boolean;
    /** Whether tracking can work with how email is sent; reason says what's missing. */
    available: boolean;
    reason: string;
    /** Whether SendGrid's delivery events reach Tradehall, so delivery shows without tracking. */
    events: boolean;
}

/** One email about a record (an invoice, quote, proposal, contract, or ticket reply) to one recipient. */
export interface TrackedEmail {
    id: number;
    record_type: string;
    record_id: number;
    recipient: string;
    subject: string;
    /** Whether opens or clicks were tracked when it went out. */
    tracked: boolean;
    sent_at: string;
    status: 'sent' | 'delivered' | 'deferred' | 'bounced' | 'blocked' | 'dropped';
    status_detail: string | null;
    status_at: string | null;
    opened_at: string | null;
    last_opened_at: string | null;
    opens: number;
    /** Opens SendGrid flagged as made by a machine, mostly Apple Mail Privacy Protection. */
    machine_opens: number;
    clicked_at: string | null;
    last_clicked_at: string | null;
    clicks: number;
    last_url: string | null;
}

export interface EmailActivity {
    tracking: EmailTracking;
    emails: TrackedEmail[];
}
