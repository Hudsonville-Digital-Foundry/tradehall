import { Plus, X } from 'lucide-react';

import { Button, inputClass } from '@/components/ui';

import type { AnswerValue, Question } from './types';

export function startingValue(question: Question, saved: AnswerValue | undefined): AnswerValue {
    if (saved !== undefined && saved !== null) {
        return saved;
    }
    switch (question.type) {
        case 'multi_select':
            return [];
        case 'checkbox':
            return false;
        case 'table':
            return question.rows?.length ? question.rows : [(question.options ?? []).map(() => '')];
        case 'file':
            return null;
        default:
            return '';
    }
}

/** One question's input, for every type but file uploads and sections. */
export default function AnswerInput({
    question,
    value,
    onChange,
}: {
    question: Question;
    value: AnswerValue | undefined;
    onChange: (value: AnswerValue) => void;
}) {
    const id = `q-${question.key}`;
    const text = typeof value === 'string' || typeof value === 'number' ? String(value) : '';

    switch (question.type) {
        case 'long_text':
            return (
                <textarea
                    id={id}
                    rows={4}
                    className={inputClass}
                    value={text}
                    onChange={(e) => onChange(e.target.value)}
                />
            );
        case 'number':
            return (
                <input
                    id={id}
                    inputMode="decimal"
                    className={`${inputClass} max-w-xs`}
                    value={text}
                    onChange={(e) => onChange(e.target.value)}
                />
            );
        case 'date':
            return (
                <input
                    id={id}
                    type="date"
                    className={`${inputClass} max-w-xs`}
                    value={text}
                    onChange={(e) => onChange(e.target.value)}
                />
            );
        case 'select':
            return (
                <select id={id} className={inputClass} value={text} onChange={(e) => onChange(e.target.value)}>
                    <option value="">Choose one</option>
                    {(question.options ?? []).map((option) => (
                        <option key={option} value={option}>
                            {option}
                        </option>
                    ))}
                </select>
            );
        case 'multi_select': {
            const chosen = Array.isArray(value) ? (value as string[]) : [];
            return (
                <div className="flex flex-wrap gap-x-4 gap-y-2">
                    {(question.options ?? []).map((option) => (
                        <label key={option} className="flex items-center gap-2 text-sm text-foreground">
                            <input
                                type="checkbox"
                                checked={chosen.includes(option)}
                                onChange={(e) =>
                                    onChange(
                                        e.target.checked ? [...chosen, option] : chosen.filter((c) => c !== option),
                                    )
                                }
                            />
                            {option}
                        </label>
                    ))}
                </div>
            );
        }
        case 'checkbox':
            return (
                <label className="flex items-center gap-2 text-sm text-foreground">
                    <input
                        id={id}
                        type="checkbox"
                        checked={value === true}
                        onChange={(e) => onChange(e.target.checked)}
                    />
                    Yes
                </label>
            );
        case 'table':
            return (
                <TableInput
                    columns={question.options ?? []}
                    rows={Array.isArray(value) ? (value as string[][]) : []}
                    onChange={onChange}
                />
            );
        default:
            return (
                <input
                    id={id}
                    type={question.type === 'email' ? 'email' : question.type === 'url' ? 'url' : 'text'}
                    className={inputClass}
                    value={text}
                    onChange={(e) => onChange(e.target.value)}
                />
            );
    }
}

/** Rows under the question's columns: a grid on wide screens, a card per row on phones. */
function TableInput({
    columns,
    rows,
    onChange,
}: {
    columns: string[];
    rows: string[][];
    onChange: (rows: string[][]) => void;
}) {
    const setCell = (i: number, j: number, cell: string) =>
        onChange(rows.map((row, r) => (r === i ? columns.map((_, c) => (c === j ? cell : (row[c] ?? ''))) : row)));

    return (
        <div className="space-y-3">
            {rows.map((row, i) => (
                <div key={i} className="rounded-md border border-border p-3">
                    <div className="mb-2 flex items-center justify-between text-xs font-medium text-muted-foreground">
                        <span>Row {i + 1}</span>
                        {rows.length > 1 && (
                            <button
                                type="button"
                                className="flex items-center gap-1 hover:text-destructive"
                                onClick={() => onChange(rows.filter((_, r) => r !== i))}
                            >
                                <X className="size-3.5" aria-hidden /> Remove
                            </button>
                        )}
                    </div>
                    <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
                        {columns.map((column, j) => (
                            <label key={column} className="block">
                                <span className="mb-1 block text-xs text-muted-foreground">{column}</span>
                                <input
                                    className={inputClass}
                                    value={row[j] ?? ''}
                                    onChange={(e) => setCell(i, j, e.target.value)}
                                />
                            </label>
                        ))}
                    </div>
                </div>
            ))}
            <Button type="button" variant="outline" onClick={() => onChange([...rows, columns.map(() => '')])}>
                <Plus className="size-4" aria-hidden /> Add a row
            </Button>
        </div>
    );
}
