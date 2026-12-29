import Markdown from '@/components/Markdown';
import PublicPage from '@/components/PublicPage';
import { formatDate } from '@/lib/format';

import { Fill } from './Fill';
import type { FormRequest, Question } from './types';

interface Props {
    title: string;
    token: string;
    state: 'open' | 'sent' | 'expired';
    request?: Pick<FormRequest, 'id' | 'answers' | 'due_on' | 'created_at' | 'updated_at'>;
    questions?: Question[];
    message_html?: string;
    intro?: string;
    record_title?: string;
}

/** One sent form, filled in from a link without signing in. It can be sent once. */
export default function LinkForm({
    title,
    token,
    state,
    request,
    questions,
    message_html,
    intro,
    record_title,
}: Props) {
    if (state === 'sent') {
        return (
            <PublicPage title={title}>
                <h1 className="text-xl font-semibold text-foreground">Thanks, your answers were sent.</h1>
                <p className="mt-2 text-sm text-muted-foreground">
                    This form is done. If something needs changing, let us know and we'll reopen it.
                </p>
            </PublicPage>
        );
    }
    if (state === 'expired' || !request || !questions) {
        return (
            <PublicPage title={title}>
                <h1 className="text-xl font-semibold text-foreground">This link has expired.</h1>
                <p className="mt-2 text-sm text-muted-foreground">
                    Ask whoever sent it for a new one. Anything you saved is still there.
                </p>
            </PublicPage>
        );
    }

    const base = `/f/${token}`;

    return (
        <PublicPage title={title}>
            <h1 className="text-xl font-semibold text-foreground">{title}</h1>
            {(record_title || request.due_on) && (
                <p className="mt-1 text-sm text-muted-foreground">
                    {record_title && `For ${record_title}`}
                    {record_title && request.due_on && ' · '}
                    {request.due_on && `Please fill in by ${formatDate(request.due_on)}`}
                </p>
            )}
            <div className="mt-4 space-y-6">
                {message_html && (
                    <div className="rounded-lg border border-info/20 bg-info/10 p-4">
                        <Markdown html={message_html} />
                    </div>
                )}
                {intro && <Markdown html={intro} />}
                <p className="text-sm text-muted-foreground">
                    Use Save and finish later to keep your answers and come back to this same link. Send answers when
                    you're done; the form can be sent once.
                </p>
                <Fill request={request} questions={questions} action={base} filesUrl={`${base}/files/`} />
            </div>
        </PublicPage>
    );
}
