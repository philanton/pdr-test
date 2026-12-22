import type { ExamSummary } from './api';

const fallback = 'Не вдалося виконати запит. Спробуйте ще раз.';

// Status, endpoint, field names and the exam shape are the existing contract.
// Server wording and field-hint values are never rendered as learner copy.
export function localizeApiError(status: number, path: string, fields?: unknown, exam?: ExamSummary): string {
    const has = (key: string) => fields !== null && typeof fields === 'object' && Object.hasOwn(fields, key);
    if (status === 0) return 'Немає зв’язку із сервером. Перевірте підключення та спробуйте ще раз.';
    if (status === 400) {
        if (has('code') || has('challenge_id')) return 'Перевірте найновіший шестизначний код із листа або отримайте новий.';
        if (has('email')) return 'Введіть коректну електронну адресу без імені одержувача.';
        if (has('answer_position') || has('unsure')) return 'Оберіть доступний варіант відповіді та перевірте позначку невпевненості.';
        if (path.endsWith('/email/verify')) return 'Код недійсний або термін його дії минув. Отримайте новий код.';
        return 'Перевірте введені дані та спробуйте ще раз.';
    }
    if (status === 401) return 'Сесію завершено. Увійдіть знову.';
    if (status === 403) return 'Не вдалося підтвердити запит. Оновіть сторінку.';
    if (status === 404) return 'Запитувані дані недоступні.';
    if (status === 429) return 'Забагато спроб. Зачекайте та спробуйте пізніше.';
    if (status === 503) return 'Сервіс тимчасово недоступний. Спробуйте ще раз.';
    if (status === 409) {
        if (exam?.state === 'active' && path.startsWith('/auth/')) return 'Спершу завершіть гостьовий іспит.';
        if (exam && exam.state !== 'active') return 'Іспит завершено. Перегляньте актуальний результат.';
        if (path.startsWith('/me/identities')) return 'Не вдалося додати цей спосіб входу.';
        if (path === '/auth/email/code') return 'Спершу завершіть гостьовий іспит.';
        if (path === '/auth/email/verify') return 'Увійдіть початковим способом і додайте новий у розділі облікового запису.';
        if (path.startsWith('/practice/')) return 'Цю відповідь уже збережено. Почніть нову спробу, щоб відповісти інакше.';
        return 'Стан змінився. Оновіть дані та спробуйте ще раз.';
    }
    return fallback;
}

export class ApiError extends Error {
    constructor(public status: number, public exam?: ExamSummary, path = '', fields?: unknown) {
        super(localizeApiError(status, path, fields, exam));
    }
}
export const errorText = (error: unknown) => error instanceof ApiError ? error.message : fallback;
