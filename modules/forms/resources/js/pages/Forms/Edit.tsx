import { Link, router, useForm } from '@inertiajs/react';
import { ArrowDown, ArrowUp, Copy, Trash2 } from 'lucide-react';

import { Button, Field, PageHeader, Panel, inputClass } from '@/components/ui';
import AppLayout from '@/layouts/AppLayout';
import { cn } from '@/lib/utils';

import { type IntakeForm, type Question, type QuestionType, typeLabels } from './types';

interface Mapping {
    value: string;
    label: string;
    group: string;
    types: QuestionType[];
}

interface Props {
    form: (Omit<IntakeForm, 'id'> & { id?: number }) | null;
    types: QuestionType[];
    mappings: Mapping[];
    creatable: { kind: string; label: string }[];
    templates: { slug: string; name: string; description: string }[];
    /** Where public forms live, ending in a slash. */
    base_url: string;
}

/** A question as the editor holds it: choices and table rows as lines of text. */
interface Draft {
    uid: number;
    key: string;
    label: string;
    type: QuestionType;
    options: string;
    rows: string;
    help: string;
    required: boolean;
    maps_to: string;
}

let nextUid = 1;

function toDraft(question: Partial<Question>): Draft {
    return {
        uid: nextUid++,
        key: question.key ?? '',
        label: question.label ?? '',
        type: question.type ?? 'text',
        options: (question.options ?? []).join('\n'),
        rows: (question.rows ?? []).map((row) => row.join(' | ')).join('\n'),
        help: question.help ?? '',
        required: question.required ?? false,
        maps_to: question.maps_to ?? '',
    };
}

function toQuestion(draft: Draft): Question {
    const lines = (text: string) =>
        text
            .split('\n')
            .map((line) => line.trim())
            .filter(Boolean);

    return {
        key: draft.key,
        label: draft.label,
        type: draft.type,
        options: lines(draft.options),
        rows: draft.type === 'table' ? lines(draft.rows).map((line) => line.split('|').map((cell) => cell.trim())) : [],
        help: draft.help,
        required: draft.required,
        maps_to: draft.maps_to,
    };
}

export default function FormEditor({ form, types, mappings, creatable, templates, base_url }: Props) {
    const editing = Boolean(form?.id);
    const editor = useForm({
        name: form?.name ?? '',
        description: form?.description ?? '',
        clients_can_start: form?.clients_can_start ?? false,
        creates: form?.creates ?? '',
        public_slug: form?.public_slug ?? '',
        notify_email: form?.notify_email ?? '',
        questions: (form?.questions ?? [{ label: '', type: 'text' as QuestionType }]).map(toDraft),
    });
    const { data, setData, errors, processing } = editor;
    const fieldErrors = errors as Record<string, string>;

    const change = (uid: number, changes: Partial<Draft>) =>
        setData(
            'questions',
            data.questions.map((question) => (question.uid === uid ? { ...question, ...changes } : question)),
        );
    const move = (index: number, by: number) => {
        const questions = [...data.questions];
        const [moved] = questions.splice(index, 1);
        questions.splice(index + by, 0, moved);
        setData('questions', questions);
    };
    const add = (type: QuestionType) => setData('questions', [...data.questions, toDraft({ type, label: '' })]);

    const submit = (e: React.FormEvent) => {
        e.preventDefault();
        editor.transform((values) => ({ ...values, questions: values.questions.map(toQuestion) }));
        if (form?.id) {
            editor.put(`/forms/${form.id}`);
        } else {
            editor.post('/forms');
        }
    };

    return (
        <AppLayout title={editing ? `Edit ${form?.name}` : 'New form'}>
            <PageHeader
                title={editing ? `Edit ${form?.name}` : 'New form'}
                description={
                    editing
                        ? 'Forms already sent keep the questions they were sent with.'
                        : 'Add questions, then send it from a client or project.'
                }
                actions={
                    form?.id && (
                        <Button
                            variant="outline"
                            onClick={() => {
                                if (window.confirm('Archive this form? Forms already sent keep working.')) {
                                    router.delete(`/forms/${form.id}`);
                                }
                            }}
                        >
                            Archive
                        </Button>
                    )
                }
            />
            {!editing && templates.length > 0 && (
                <Panel title="Start from a template" className="mb-6">
                    <ul className="grid grid-cols-1 gap-3 md:grid-cols-2">
                        {templates.map((template) => (
                            <li key={template.slug}>
                                <Link
                                    href={`/forms/create?template=${template.slug}`}
                                    className="block rounded-md border border-border p-3 hover:bg-muted"
                                >
                                    <span className="font-medium text-primary">{template.name}</span>
                                    <span className="mt-1 block text-sm text-muted-foreground">
                                        {template.description}
                                    </span>
                                </Link>
                            </li>
                        ))}
                    </ul>
                </Panel>
            )}
            <form onSubmit={submit} className="space-y-6">
                <Panel>
                    <div className="space-y-4">
                        <Field label="Name" error={errors.name}>
                            <input
                                className={inputClass}
                                value={data.name}
                                onChange={(e) => setData('name', e.target.value)}
                            />
                        </Field>
                        <Field
                            label="Introduction"
                            error={errors.description}
                            hint="Shown above the questions. Markdown works."
                        >
                            <textarea
                                rows={3}
                                className={inputClass}
                                value={data.description}
                                onChange={(e) => setData('description', e.target.value)}
                            />
                        </Field>
                        <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
                            <label className="flex items-start gap-2 text-sm text-foreground">
                                <input
                                    type="checkbox"
                                    className="mt-1"
                                    checked={data.clients_can_start}
                                    onChange={(e) => setData('clients_can_start', e.target.checked)}
                                />
                                <span>
                                    Clients can start this form themselves
                                    <span className="block text-xs text-muted-foreground">
                                        It shows under Forms in the portal, such as a new project request.
                                    </span>
                                </span>
                            </label>
                            {creatable.length > 0 && (
                                <Field
                                    label="When it's submitted for no record"
                                    error={errors.creates}
                                    hint="Answers mapped to the record fill the new one, such as its name."
                                >
                                    <select
                                        className={inputClass}
                                        value={data.creates}
                                        onChange={(e) => setData('creates', e.target.value)}
                                    >
                                        <option value="">Just keep the answers</option>
                                        {creatable.map((target) => (
                                            <option key={target.kind} value={target.kind}>
                                                Create a {target.label.toLowerCase()}
                                            </option>
                                        ))}
                                    </select>
                                </Field>
                            )}
                            <Field
                                label="Public address"
                                error={errors.public_slug}
                                hint={
                                    data.public_slug
                                        ? `Anyone can fill it in at ${base_url}${data.public_slug}, and each one becomes a lead.`
                                        : 'Such as start-a-project. Anyone can then fill it in without signing in, and each one becomes a lead. Leave it empty to keep the form private.'
                                }
                            >
                                <input
                                    className={inputClass}
                                    value={data.public_slug}
                                    onChange={(e) => setData('public_slug', e.target.value)}
                                />
                            </Field>
                            {data.public_slug && (
                                <Field
                                    label="Email each one to"
                                    error={errors.notify_email}
                                    hint="Staff can also get a phone notification, under Settings > Notifications."
                                >
                                    <input
                                        type="email"
                                        className={inputClass}
                                        value={data.notify_email}
                                        onChange={(e) => setData('notify_email', e.target.value)}
                                    />
                                </Field>
                            )}
                        </div>
                    </div>
                </Panel>

                {fieldErrors.questions && <p className="text-sm text-destructive">{fieldErrors.questions}</p>}
                <ol className="space-y-3">
                    {data.questions.map((question, index) => {
                        const at = (field: string) => fieldErrors[`questions.${index}.${field}`];
                        const fits = mappings.filter((mapping) => mapping.types.includes(question.type));
                        const groups = [...new Set(fits.map((mapping) => mapping.group))];
                        const section = question.type === 'section';

                        return (
                            <li
                                key={question.uid}
                                className={`rounded-lg border p-4 ${section ? 'border-primary/30 bg-primary/5' : 'border-border bg-card'}`}
                            >
                                <div className="mb-3 flex items-center justify-between gap-2">
                                    <span className="text-xs font-medium text-muted-foreground">
                                        {section
                                            ? 'Section'
                                            : `Question ${data.questions.slice(0, index + 1).filter((q) => q.type !== 'section').length}`}
                                    </span>
                                    <div className="flex items-center gap-1">
                                        <IconButton
                                            label="Move up"
                                            disabled={index === 0}
                                            onClick={() => move(index, -1)}
                                        >
                                            <ArrowUp className="size-4" />
                                        </IconButton>
                                        <IconButton
                                            label="Move down"
                                            disabled={index === data.questions.length - 1}
                                            onClick={() => move(index, 1)}
                                        >
                                            <ArrowDown className="size-4" />
                                        </IconButton>
                                        <IconButton
                                            label="Duplicate"
                                            onClick={() => {
                                                const questions = [...data.questions];
                                                questions.splice(index + 1, 0, {
                                                    ...question,
                                                    uid: nextUid++,
                                                    key: '',
                                                });
                                                setData('questions', questions);
                                            }}
                                        >
                                            <Copy className="size-4" />
                                        </IconButton>
                                        <IconButton
                                            label="Remove"
                                            onClick={() =>
                                                setData(
                                                    'questions',
                                                    data.questions.filter((q) => q.uid !== question.uid),
                                                )
                                            }
                                        >
                                            <Trash2 className="size-4" />
                                        </IconButton>
                                    </div>
                                </div>
                                <div className="grid grid-cols-1 gap-3 md:grid-cols-[1fr_12rem]">
                                    <Field label={section ? 'Heading' : 'Question'} error={at('label')}>
                                        <input
                                            className={inputClass}
                                            value={question.label}
                                            onChange={(e) => change(question.uid, { label: e.target.value })}
                                        />
                                    </Field>
                                    <Field label="Type" error={at('type')}>
                                        <select
                                            className={inputClass}
                                            value={question.type}
                                            onChange={(e) =>
                                                change(question.uid, {
                                                    type: e.target.value as QuestionType,
                                                    maps_to: '',
                                                })
                                            }
                                        >
                                            {types.map((type) => (
                                                <option key={type} value={type}>
                                                    {typeLabels[type]}
                                                </option>
                                            ))}
                                        </select>
                                    </Field>
                                </div>
                                {(question.type === 'select' ||
                                    question.type === 'multi_select' ||
                                    question.type === 'table') && (
                                    <div className="mt-3 grid gap-3 md:grid-cols-2">
                                        <Field
                                            label={question.type === 'table' ? 'Columns' : 'Choices'}
                                            error={at('options')}
                                            hint="One per line."
                                        >
                                            <textarea
                                                rows={4}
                                                className={inputClass}
                                                value={question.options}
                                                onChange={(e) => change(question.uid, { options: e.target.value })}
                                            />
                                        </Field>
                                        {question.type === 'table' && (
                                            <Field
                                                label="Starting rows"
                                                hint="One row per line, cells split with |. Clients can add rows."
                                            >
                                                <textarea
                                                    rows={4}
                                                    className={inputClass}
                                                    value={question.rows}
                                                    onChange={(e) => change(question.uid, { rows: e.target.value })}
                                                />
                                            </Field>
                                        )}
                                    </div>
                                )}
                                <div className="mt-3">
                                    <Field
                                        label={section ? 'Text' : 'Help'}
                                        error={at('help')}
                                        hint={
                                            section
                                                ? 'Shown under the heading. Markdown works.'
                                                : 'Optional hint under the question.'
                                        }
                                    >
                                        <textarea
                                            rows={section ? 4 : 2}
                                            className={inputClass}
                                            value={question.help}
                                            onChange={(e) => change(question.uid, { help: e.target.value })}
                                        />
                                    </Field>
                                </div>
                                {!section && (
                                    <div className="mt-3 flex flex-wrap items-start gap-4">
                                        <label
                                            className={cn(
                                                'flex items-center gap-2 text-sm text-foreground',
                                                fits.length > 0 && 'field-offset h-10 sm:h-9',
                                            )}
                                        >
                                            <input
                                                type="checkbox"
                                                checked={question.required}
                                                onChange={(e) => change(question.uid, { required: e.target.checked })}
                                            />
                                            Required
                                        </label>
                                        {fits.length > 0 && (
                                            <div className="min-w-56 flex-1">
                                                <Field label="Fills in" error={at('maps_to')}>
                                                    <select
                                                        className={inputClass}
                                                        value={question.maps_to}
                                                        onChange={(e) =>
                                                            change(question.uid, { maps_to: e.target.value })
                                                        }
                                                    >
                                                        <option value="">Nothing, just keep the answer</option>
                                                        {groups.map((group) => (
                                                            <optgroup key={group} label={group}>
                                                                {fits
                                                                    .filter((mapping) => mapping.group === group)
                                                                    .map((mapping) => (
                                                                        <option
                                                                            key={mapping.value + group}
                                                                            value={mapping.value}
                                                                        >
                                                                            {group}: {mapping.label}
                                                                        </option>
                                                                    ))}
                                                            </optgroup>
                                                        ))}
                                                    </select>
                                                </Field>
                                            </div>
                                        )}
                                    </div>
                                )}
                            </li>
                        );
                    })}
                </ol>
                <div className="flex flex-wrap gap-2">
                    <Button type="button" variant="outline" onClick={() => add('text')}>
                        Add a question
                    </Button>
                    <Button type="button" variant="outline" onClick={() => add('section')}>
                        Add a section
                    </Button>
                </div>
                <div className="sticky bottom-0 -mx-4 flex items-center gap-3 border-t border-border bg-background/95 px-4 py-3 backdrop-blur sm:mx-0 sm:rounded-lg sm:border">
                    <Button type="submit" disabled={processing}>
                        Save form
                    </Button>
                    <Link href="/forms" className="text-sm text-muted-foreground hover:text-foreground">
                        Cancel
                    </Link>
                </div>
            </form>
        </AppLayout>
    );
}

function IconButton({
    label,
    disabled,
    onClick,
    children,
}: {
    label: string;
    disabled?: boolean;
    onClick: () => void;
    children: React.ReactNode;
}) {
    return (
        <button
            type="button"
            title={label}
            aria-label={label}
            disabled={disabled}
            onClick={onClick}
            className="rounded-md p-1.5 text-muted-foreground hover:bg-muted hover:text-foreground disabled:opacity-40"
        >
            {children}
        </button>
    );
}
