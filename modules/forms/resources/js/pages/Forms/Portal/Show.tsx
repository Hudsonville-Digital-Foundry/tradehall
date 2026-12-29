import { Link } from '@inertiajs/react';

import Markdown from '@/components/Markdown';
import { PageHeader, Panel } from '@/components/ui';
import AppLayout from '@/layouts/AppLayout';
import { formatDate, formatDateTime } from '@/lib/format';

import Answers from '../Answers';
import { Fill } from '../Fill';
import type { AttachedRecord, FormRequest, Question } from '../types';

interface Props {
    request: FormRequest;
    message_html: string;
    questions: Question[];
    record: AttachedRecord | null;
    intro: string;
}

export default function PortalForm({ request, message_html, questions, record, intro }: Props) {
    const filesUrl = `/portal/forms/${request.id}/files/`;

    return (
        <AppLayout title={request.title}>
            <PageHeader
                title={request.title}
                description={
                    <>
                        {record?.portal_href && (
                            <>
                                For{' '}
                                <Link href={record.portal_href} className="text-primary hover:underline">
                                    {record.title}
                                </Link>
                                {request.due_on && ' · '}
                            </>
                        )}
                        {request.due_on && `Please fill in by ${formatDate(request.due_on)}`}
                    </>
                }
            />
            <div className="max-w-3xl space-y-6">
                {message_html && (
                    <div className="rounded-lg border border-info/20 bg-info/10 p-4">
                        <Markdown html={message_html} />
                    </div>
                )}
                {intro && <Markdown html={intro} />}
                {request.status === 'submitted' ? (
                    <Panel
                        title="Your answers"
                        description={
                            request.submitted_at
                                ? `Sent ${formatDateTime(request.submitted_at)}. To change anything, reply on the project or open a ticket and we'll reopen it.`
                                : undefined
                        }
                    >
                        <Answers questions={questions} answers={request.answers} filesUrl={filesUrl} />
                    </Panel>
                ) : (
                    <Fill
                        request={request}
                        questions={questions}
                        action={`/portal/forms/${request.id}`}
                        filesUrl={filesUrl}
                    />
                )}
            </div>
        </AppLayout>
    );
}
