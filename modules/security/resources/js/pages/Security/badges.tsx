import { Badge } from '@/components/ui';

import { type Severity, type Status, severities, statuses } from './types';

const statusVariants = {
    new: 'warning',
    investigating: 'info',
    confirmed: 'info',
    fixed: 'success',
    declined: 'secondary',
    spam: 'secondary',
} as const;

export function StatusBadge({ status }: { status: Status }) {
    return <Badge variant={statusVariants[status]}>{statuses.find((s) => s.value === status)?.label}</Badge>;
}

export function SeverityBadge({ severity }: { severity: Severity }) {
    if (severity === '') {
        return <span className="text-muted-foreground">Not set</span>;
    }
    const variant = severity === 'critical' || severity === 'high' ? 'destructive' : 'outline';

    return <Badge variant={variant}>{severities.find((s) => s.value === severity)?.label}</Badge>;
}
