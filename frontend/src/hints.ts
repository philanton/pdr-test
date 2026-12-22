import type { Exam } from './api';
export type Hints = {
    position: number;
    skipped: number[];
};
const prefix = 'pdr:exam:';
export function initialHints(exam: Exam, raw: string | null): Hints {
    const fallback = { position: exam.slots.find(s => !s.feedback)?.position ?? 1, skipped: [] };
    if (exam.state !== 'active' || !raw)
        return fallback;
    try {
        const value = JSON.parse(raw);
        const valid = (p: unknown): p is number => Number.isInteger(p) && exam.slots.some(s => s.position === p);
        if (!valid(value.position) || !Array.isArray(value.skipped))
            return fallback;
        return { position: value.position, skipped: [...new Set<number>(value.skipped.filter((p: unknown) => valid(p) && !exam.slots.find(s => s.position === p)?.feedback))] };
    }
    catch {
        return fallback;
    }
}
export function loadHints(exam: Exam) {
    try {
        return initialHints(exam, sessionStorage.getItem(prefix + exam.id));
    }
    catch {
        return initialHints(exam, null);
    }
}
export function saveHints(id: string, hints: Hints) {
    try {
        sessionStorage.setItem(prefix + id, JSON.stringify(hints));
    }
    catch { /* Navigation still works without storage. */ }
}
export function clearHints(id: string) { try {
    sessionStorage.removeItem(prefix + id);
}
catch { /* Storage may be disabled. */ } }
export function secondsLeft(exam: Pick<Exam, 'deadline_at' | 'server_time'>, elapsedMs: number) {
    return Math.max(0, Math.ceil((Date.parse(exam.deadline_at) - Date.parse(exam.server_time) - elapsedMs) / 1000));
}
