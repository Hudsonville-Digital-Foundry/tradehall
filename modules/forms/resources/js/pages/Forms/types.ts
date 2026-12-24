export type QuestionType =
    | 'text'
    | 'long_text'
    | 'number'
    | 'date'
    | 'select'
    | 'multi_select'
    | 'checkbox'
    | 'url'
    | 'email'
    | 'file'
    | 'table'
    | 'section';

export interface Question {
    key: string;
    label: string;
    type: QuestionType;
    /** A select's choices, or a table's columns. */
    options: string[] | null;
    /** A table's starting rows. */
    rows?: string[][] | null;
    help: string;
    help_html?: string;
    required: boolean;
    maps_to: string;
}

export interface IntakeForm {
    id: number;
    name: string;
    description: string | null;
    questions: Question[];
    clients_can_start: boolean;
    creates: string;
    /** Set when anyone can fill the form in at /inquire/<public_slug>. */
    public_slug: string | null;
    /** Gets an email for each public form sent. */
    notify_email: string | null;
    archived_at: string | null;
}

export interface UploadedFile {
    id: number;
    name: string;
    size: number;
}

export type AnswerValue = string | number | boolean | string[] | string[][] | UploadedFile[] | null;

export interface FormRequest {
    id: number;
    form_id: number;
    client_id: number;
    title: string;
    message: string | null;
    questions: Question[];
    record_type: string | null;
    record_id: number | null;
    status: 'open' | 'submitted';
    answers: Record<string, AnswerValue>;
    due_on: string | null;
    submitted_at: string | null;
    created_at: string;
    updated_at: string;
    client?: { id: number; name: string };
}

/** A request's attached record, as forms describes it. */
export interface AttachedRecord {
    title: string;
    client_id: number;
    href: string;
    portal_href: string;
}

export const typeLabels: Record<QuestionType, string> = {
    text: 'Short text',
    long_text: 'Long text',
    number: 'Number',
    date: 'Date',
    select: 'Choose one',
    multi_select: 'Choose several',
    checkbox: 'Yes or no',
    url: 'Web address',
    email: 'Email',
    file: 'File upload',
    table: 'Table',
    section: 'Section heading',
};

/** How many questions have answers, out of those that take one. */
export function answeredCount(questions: Question[], answers: Record<string, AnswerValue>): [number, number] {
    const asked = questions.filter((question) => question.type !== 'section');
    const answered = asked.filter((question) => isAnswered(answers[question.key]));

    return [answered.length, asked.length];
}

export function isAnswered(value: AnswerValue | undefined): boolean {
    if (value === null || value === undefined || value === '' || value === false) {
        return false;
    }

    return !Array.isArray(value) || value.length > 0;
}
