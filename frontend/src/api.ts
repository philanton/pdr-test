export type Image = {
    id: string;
    url: string;
    alt: string | null;
};
export type Question = {
    id: string;
    position: number;
    prompt: string;
    options: {
        position: number;
        text: string;
    }[];
    images: Image[];
};
export type Feedback = {
    answer_position: number;
    correct_answer_position: number;
    correct: boolean;
    unsure: boolean;
    submitted_at: string;
};
export type Slot = {
    attempt_id: string;
    position: number;
    question: Question;
    feedback: Feedback | null;
};
export type ExamSummary = {
    id: string;
    state: 'active' | 'passed' | 'failed' | 'abandoned';
    started_at: string;
    deadline_at: string;
    ended_at: string | null;
    server_time: string;
    total_questions: number;
    answered_count: number;
    correct_count: number;
    wrong_count: number;
    score: number | null;
    end_reason: 'complete' | 'third_mistake' | 'expired' | 'abandoned' | null;
};
export type Exam = ExamSummary & {
    slots: Slot[];
};
export type Session = {
    kind: 'signed_out' | 'guest' | 'account';
    active_exam_id: string | null;
    last_ended_exam_id: string | null;
};
export type Review = {
    exam_id: string;
    items: {
        position: number;
        question: Question;
        feedback: Feedback;
    }[];
};
export class ApiError extends Error {
    constructor(message: string, public status: number, public exam?: ExamSummary) { super(message); }
}
let privateEpoch = 0;
export function invalidatePrivateRequests() { privateEpoch++; }
export async function request<T>(path: string, method = 'GET', body?: unknown): Promise<T> {
    const epoch = privateEpoch;
    let response: Response;
    try {
        response = await fetch(`/api/v1${path}`, {
            method, credentials: 'same-origin', cache: 'no-store',
            headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
            body: body === undefined ? undefined : JSON.stringify(body),
        });
    }
    catch {
        throw new ApiError('Немає зв’язку із сервером. Перевірте підключення та спробуйте ще раз.', 0);
    }
    if (response.status === 204 && response.ok)
        return undefined as T;
    const data = await response.json().catch(() => null);
    if (response.status === 401 && epoch === privateEpoch && typeof window !== 'undefined')
        window.dispatchEvent(new Event('pdr-session-expired'));
    if (!response.ok)
        throw new ApiError(data?.message || 'Не вдалося виконати запит. Спробуйте ще раз.', response.status, data?.exam);
    if (data === null)
        throw new ApiError('Сервер повернув порожню відповідь. Спробуйте ще раз.', 502);
    return data as T;
}
export const getExam = (id: string) => request<Exam>(`/exams/${encodeURIComponent(id)}`);
export const examPath = (id: string) => `/exams/${encodeURIComponent(id)}`;
export type LatestResult = 'correct' | 'correct_unsure' | 'wrong_unsure' | 'wrong' | 'unanswered';
export type Progress = Record<LatestResult, number> & {
    total: number;
};
export type Topic = {
    id: string;
    title: string;
    topic_number: number;
    subtopic_number: number | null;
    progress: Progress;
};
export type TopicsResponse = {
    bank_version_id: string;
    progress: Progress;
    topics: Topic[];
};
export type Manifest = {
    topic_id: string;
    progress: Progress;
    questions: {
        id: string;
        position: number;
        latest_result: LatestResult;
    }[];
};
export type Detail = {
    question: Question;
    latest_result: LatestResult;
};
export type Identity = {
    provider: 'email' | 'google';
    display_email: string | null;
};
export type Challenge = {
    challenge_id: string;
    resend_after_seconds: number;
};
export type PracticeResponse = {
    id: string;
    feedback: Feedback;
    latest_result: LatestResult;
    topic_progress: Progress;
    overall_progress: Progress;
};
