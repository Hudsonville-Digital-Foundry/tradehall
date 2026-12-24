export type Status = 'new' | 'investigating' | 'confirmed' | 'fixed' | 'declined' | 'spam';
export type Severity = '' | 'low' | 'medium' | 'high' | 'critical';

export interface Report {
    id: number;
    product: string;
    title: string;
    reporter_name: string;
    reporter_email: string;
    status: Status;
    severity: Severity;
    advisory_url: string;
    created_at: string;
    updated_at: string;
}

export interface Attachment {
    id: number;
    name: string;
    size: number;
}

export interface Entry {
    id: number;
    kind: 'email' | 'note' | 'change';
    from_name: string;
    from_address: string;
    /** Whether the From address passed DMARC. */
    sender_verified: boolean;
    body: string;
    /** A staff note rendered from Markdown. Emails never have it. */
    body_html?: string;
    created_at: string;
    user?: { id: number; name: string };
    attachments: Attachment[] | null;
}

export const statuses: { value: Status; label: string }[] = [
    { value: 'new', label: 'New' },
    { value: 'investigating', label: 'Investigating' },
    { value: 'confirmed', label: 'Confirmed' },
    { value: 'fixed', label: 'Fixed' },
    { value: 'declined', label: 'Declined' },
    { value: 'spam', label: 'Spam' },
];

export const severities: { value: Severity; label: string }[] = [
    { value: '', label: 'Not set' },
    { value: 'low', label: 'Low' },
    { value: 'medium', label: 'Medium' },
    { value: 'high', label: 'High' },
    { value: 'critical', label: 'Critical' },
];
