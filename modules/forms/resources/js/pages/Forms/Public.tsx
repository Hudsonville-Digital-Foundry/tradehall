import { useForm } from '@inertiajs/react';

import Markdown from '@/components/Markdown';
import PublicPage from '@/components/PublicPage';
import { Button } from '@/components/ui';

import AnswerInput, { startingValue } from './AnswerInput';
import { Help } from './Answers';
import type { AnswerValue, Question } from './types';

interface Props {
    name: string;
    slug: string;
    intro: string;
    questions: Question[];
    sent: boolean;
}

/** A form anyone can fill in. Sending it files a lead. */
export default function PublicForm({ name, slug, intro, questions, sent }: Props) {
    if (sent) {
        return (
            <PublicPage title={name}>
                <h1 className="text-xl font-semibold text-foreground">Thanks, we got it.</h1>
                <p className="mt-2 text-sm text-muted-foreground">We'll read your answers and get back to you.</p>
            </PublicPage>
        );
    }

    return (
        <PublicPage title={name}>
            <h1 className="text-xl font-semibold text-foreground">{name}</h1>
            {intro && <Markdown html={intro} className="mt-3" />}
            <Fill slug={slug} questions={questions} />
        </PublicPage>
    );
}

function Fill({ slug, questions }: { slug: string; questions: Question[] }) {
    const form = useForm<{ answers: Record<string, AnswerValue>; fax_number: string }>({
        answers: Object.fromEntries(
            questions
                .filter((question) => question.type !== 'section')
                .map((question) => [question.key, startingValue(question, undefined)]),
        ),
        fax_number: '',
    });
    const errors = form.errors as Record<string, string>;

    return (
        <form
            noValidate
            className="mt-6 space-y-6"
            onSubmit={(event) => {
                event.preventDefault();
                form.post(`/inquire/${slug}`, { preserveScroll: 'errors' });
            }}
        >
            {questions.map((question) =>
                question.type === 'section' ? (
                    <section key={question.key}>
                        <h2 className="text-sm font-semibold text-foreground">{question.label}</h2>
                        <Help question={question} className="mt-1 text-muted-foreground" />
                    </section>
                ) : (
                    <div
                        key={question.key}
                        role={question.type === 'multi_select' ? 'group' : undefined}
                        aria-labelledby={question.type === 'multi_select' ? `l-${question.key}` : undefined}
                    >
                        <label
                            id={`l-${question.key}`}
                            htmlFor={`q-${question.key}`}
                            className="block text-sm font-medium text-foreground"
                        >
                            {question.label}
                            {question.required && <span className="text-destructive"> *</span>}
                        </label>
                        <Help question={question} className="mt-1 text-muted-foreground" />
                        <div className="mt-2">
                            <AnswerInput
                                question={question}
                                value={form.data.answers[question.key]}
                                onChange={(value) =>
                                    form.setData('answers', { ...form.data.answers, [question.key]: value })
                                }
                            />
                        </div>
                        {errors[`answers.${question.key}`] && (
                            <p className="mt-1 text-sm text-destructive">{errors[`answers.${question.key}`]}</p>
                        )}
                    </div>
                ),
            )}
            <div aria-hidden="true" className="absolute -left-[9999px] h-0 overflow-hidden">
                <label>
                    Fax number
                    <input
                        tabIndex={-1}
                        autoComplete="off"
                        value={form.data.fax_number}
                        onChange={(event) => form.setData('fax_number', event.target.value)}
                    />
                </label>
            </div>
            {errors.form && <p className="text-sm text-destructive">{errors.form}</p>}
            {Object.keys(errors).some((key) => key.startsWith('answers.')) && (
                <p className="text-sm text-destructive">Some answers need a look. They're marked above.</p>
            )}
            <Button type="submit" disabled={form.processing}>
                Send
            </Button>
        </form>
    );
}
