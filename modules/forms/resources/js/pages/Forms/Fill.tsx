import { useForm } from '@inertiajs/react';

import { Button, Panel, inputClass } from '@/components/ui';
import { formatDateTime } from '@/lib/format';

import AnswerInput, { startingValue } from './AnswerInput';
import { Help } from './Answers';
import { type AnswerValue, type FormRequest, type Question, type UploadedFile, answeredCount } from './types';

type Fillable = Pick<FormRequest, 'answers' | 'created_at' | 'updated_at'>;

/** The questions to answer, with buttons to send or save a draft. action is where they post to. */
export function Fill({
    request,
    questions,
    action,
    filesUrl,
}: {
    request: Fillable;
    questions: Question[];
    action: string;
    filesUrl: string;
}) {
    const form = useForm<{
        answers: Record<string, AnswerValue>;
        files: Record<string, File[]>;
    }>({
        answers: Object.fromEntries(
            questions
                .filter((question) => question.type !== 'section' && question.type !== 'file')
                .map((question) => [question.key, startingValue(question, request.answers[question.key])]),
        ),
        files: {},
    });
    const { data, errors, processing } = form;
    const fieldErrors = errors as Record<string, string>;
    const [answered, asked] = answeredCount(questions, {
        ...request.answers,
        ...data.answers,
    });

    const setAnswer = (key: string, value: AnswerValue) => form.setData('answers', { ...data.answers, [key]: value });
    const send = (path: 'draft' | 'submission') =>
        form.post(`${action}/${path}`, {
            preserveScroll: path === 'draft',
            onSuccess: () => form.setData('files', {}),
        });

    return (
        <form
            onSubmit={(e) => {
                e.preventDefault();
                send('submission');
            }}
            className="space-y-6"
        >
            <Panel>
                <div className="space-y-6">
                    {questions.map((question) =>
                        question.type === 'section' ? (
                            <section key={question.key} className="border-b border-border pt-2 pb-3 first:pt-0">
                                <h2 className="text-lg font-semibold text-foreground">{question.label}</h2>
                                <Help question={question} className="mt-2" />
                            </section>
                        ) : (
                            <div key={question.key}>
                                <label
                                    htmlFor={`q-${question.key}`}
                                    className="block text-sm font-medium text-foreground"
                                >
                                    {question.label}
                                    {question.required && <span className="text-destructive"> *</span>}
                                </label>
                                <Help question={question} className="mt-1 text-muted-foreground" />
                                <div className="mt-2">
                                    {question.type === 'file' ? (
                                        <FileInput
                                            question={question}
                                            saved={(request.answers[question.key] as UploadedFile[] | null) ?? []}
                                            filesUrl={filesUrl}
                                            onChange={(files) =>
                                                form.setData('files', {
                                                    ...data.files,
                                                    [question.key]: files,
                                                })
                                            }
                                        />
                                    ) : (
                                        <AnswerInput
                                            question={question}
                                            value={data.answers[question.key]}
                                            onChange={(value) => setAnswer(question.key, value)}
                                        />
                                    )}
                                </div>
                                {fieldErrors[`answers.${question.key}`] && (
                                    <p className="mt-1 text-sm text-destructive">
                                        {fieldErrors[`answers.${question.key}`]}
                                    </p>
                                )}
                            </div>
                        ),
                    )}
                </div>
            </Panel>
            {fieldErrors.form && <p className="text-sm text-destructive">{fieldErrors.form}</p>}
            {Object.keys(fieldErrors).some((key) => key.startsWith('answers.')) && (
                <p className="text-sm text-destructive">Some answers need a look. They're marked above.</p>
            )}
            <div className="sticky bottom-0 -mx-4 flex flex-wrap items-center gap-3 border-t border-border bg-background/95 px-4 py-3 backdrop-blur sm:mx-0 sm:rounded-lg sm:border">
                <Button type="submit" disabled={processing}>
                    Send answers
                </Button>
                <Button type="button" variant="outline" disabled={processing} onClick={() => send('draft')}>
                    Save and finish later
                </Button>
                <span className="text-xs text-muted-foreground">
                    {answered} of {asked} answered
                    {request.updated_at !== request.created_at && ` · saved ${formatDateTime(request.updated_at)}`}
                </span>
            </div>
        </form>
    );
}

function FileInput({
    question,
    saved,
    filesUrl,
    onChange,
}: {
    question: Question;
    saved: UploadedFile[];
    filesUrl: string;
    onChange: (files: File[]) => void;
}) {
    return (
        <div className="space-y-2">
            {saved.length > 0 && (
                <ul className="space-y-1 text-sm">
                    {saved.map((file) => (
                        <li key={file.id}>
                            <a href={`${filesUrl}${file.id}`} className="text-primary underline">
                                {file.name}
                            </a>
                        </li>
                    ))}
                </ul>
            )}
            <input
                id={`q-${question.key}`}
                type="file"
                multiple
                className={inputClass}
                onChange={(e) => onChange(Array.from(e.target.files ?? []))}
            />
            <p className="text-xs text-muted-foreground">
                Up to 10 files, 25 MB each.
                {saved.length > 0 && ' New files replace the ones above.'}
            </p>
        </div>
    );
}
