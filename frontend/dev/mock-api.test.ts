import { describe, expect, it } from 'vitest';
import { createMockApi } from './mock-api';
import { correctPosition } from './fixtures';
import type { Exam, Review } from '../src/api';
function client(options?: Parameters<typeof createMockApi>[0]) {
    const handle = createMockApi(options);
    let cookie = '';
    async function call(path: string, method = 'GET', body?: unknown, headers: Record<string, string> = {}) {
        const response = await handle(new Request(`http://localhost/api/v1${path}`, { method, headers: { origin: 'http://localhost', cookie, ...headers }, body: body === undefined ? undefined : JSON.stringify(body) }));
        const setCookie = response.headers.get('set-cookie');
        if (setCookie)
            cookie = setCookie.split(';')[0];
        return { status: response.status, body: await response.json(), headers: response.headers };
    }
    const start = async () => (await call('/exams', 'POST')).body as Exam;
    const answer = (exam: Exam, position: number, correct: boolean, unsure = false) => call(`/exams/${exam.id}/answers/${exam.slots[position - 1].attempt_id}`, 'PUT', { answer_position: correct ? correctPosition(position) : correctPosition(position) === 1 ? 2 : 1, unsure });
    return { call, start, answer };
}
describe('development API contract', () => {
    it('does not create a guest on session read; creates an HTTP-only guest and resumes the fixed ticket', async () => {
        const c = client({ now: () => 100000 });
        expect((await c.call('/session')).body).toEqual({ kind: 'signed_out', active_exam_id: null, last_ended_exam_id: null });
        const started = await c.call('/exams', 'POST');
        const exam: Exam = started.body;
        expect(started.status).toBe(201);
        expect(started.headers.get('set-cookie')).toContain('HttpOnly');
        expect(started.headers.get('cache-control')).toBe('private, no-store');
        expect((await c.start()).id).toBe(exam.id);
        expect(exam.slots).toHaveLength(20);
        expect(new Set(exam.slots.map(s => s.question.id)).size).toBe(20);
        expect(JSON.stringify(exam)).not.toContain('correct_answer_position');
        expect(exam.slots.every(s => s.feedback === null)).toBe(true);
        expect((await c.call(`/exams/${exam.id}`)).body).toEqual(exam);
    });
    it('accepts once, replays matching requests, rejects edits and unknown slots', async () => {
        const c = client({ now: () => 100000 });
        const exam = await c.start();
        const first = await c.answer(exam, 1, true, true);
        expect(first.body.feedback).toMatchObject({ answer_position: 1, correct_answer_position: 1, correct: true, unsure: true });
        expect(first.body.exam).not.toHaveProperty('slots');
        expect((await c.answer(exam, 1, true, true)).body).toEqual(first.body);
        expect((await c.answer(exam, 1, true, false)).status).toBe(409);
        expect((await c.call(`/exams/${exam.id}/answers/missing`, 'PUT', { answer_position: 1, unsure: false })).status).toBe(404);
        expect((await c.call(`/exams/${exam.id}/answers/${exam.slots[1].attempt_id}`, 'PUT', { answer_position: 99, unsure: false })).status).toBe(400);
        expect((await c.call(`/exams/${exam.id}/review`)).status).toBe(409);
    });
    it('ends on the third mistake and reviews wrong/unsure once, in ticket order, excluding blanks', async () => {
        const c = client();
        const exam = await c.start();
        await c.answer(exam, 4, false, true);
        await c.answer(exam, 2, true, true);
        await c.answer(exam, 1, false);
        const last = await c.answer(exam, 3, false);
        expect(last.body.exam).toMatchObject({ state: 'failed', end_reason: 'third_mistake', correct_count: 1, wrong_count: 3, score: 1 });
        const review: Review = (await c.call(`/exams/${exam.id}/review`)).body;
        expect(review.items.map(i => i.position)).toEqual([1, 2, 3, 4]);
        expect((await c.answer(exam, 4, false, true)).status).toBe(200);
        expect((await c.answer(exam, 5, true)).body.exam.state).toBe('failed');
        expect((await c.call(`/exams/${exam.id}/abandon`, 'POST')).status).toBe(409);
        const session = (await c.call('/session')).body;
        expect(session.active_exam_id).toBeNull();
        expect(session.last_ended_exam_id).toBe(exam.id);
    });
    it('finishes a complete passing exam without a final submit request', async () => {
        const c = client();
        const exam = await c.start();
        let last;
        for (let i = 1; i <= 20; i++)
            last = await c.answer(exam, i, i > 2);
        expect(last!.body.exam).toMatchObject({ state: 'passed', end_reason: 'complete', score: 18 });
    });
    it.each([17, 18])('uses the server deadline with %i correct and retains exact retries after expiry', async (count) => {
        let now = 100000;
        const c = client({ now: () => now });
        const exam = await c.start();
        for (let i = 1; i <= count; i++)
            await c.answer(exam, i, true);
        now += 1200000;
        const expired = (await c.call(`/exams/${exam.id}`)).body;
        expect(expired).toMatchObject({ state: count === 18 ? 'passed' : 'failed', end_reason: 'expired', score: count, ended_at: exam.deadline_at });
        expect((await c.answer(exam, 20, true)).status).toBe(409);
        expect((await c.answer(exam, 1, true)).status).toBe(200);
        expect((await c.call(`/exams/${exam.id}/abandon`, 'POST')).status).toBe(409);
    });
    it('abandons idempotently without discarding answers and starts a separate exam', async () => {
        const c = client();
        const exam = await c.start();
        await c.answer(exam, 1, true, true);
        const ended = await c.call(`/exams/${exam.id}/abandon`, 'POST');
        expect(ended.body).toMatchObject({ state: 'abandoned', score: 1, answered_count: 1 });
        expect((await c.call(`/exams/${exam.id}/abandon`, 'POST')).status).toBe(200);
        expect((await c.start()).id).not.toBe(exam.id);
    });
    it('isolates owners and rejects writes from a different origin', async () => {
        const a = client();
        const b = client();
        const exam = await a.start();
        expect((await b.call(`/exams/${exam.id}`)).status).toBe(404);
        expect((await a.call('/exams', 'POST', undefined, { origin: 'https://elsewhere.test' })).status).toBe(403);
    });
    it('can fail one answer without revealing correctness or saving it, then accept a retry', async () => {
        const c = client({ failAnswerOnce: true });
        const exam = await c.start();
        const failed = await c.answer(exam, 1, true);
        expect(failed.status).toBe(503);
        expect(failed.body).not.toHaveProperty('feedback');
        expect((await c.call(`/exams/${exam.id}`)).body.answered_count).toBe(0);
        expect((await c.answer(exam, 1, true)).body.exam.answered_count).toBe(1);
    });
});
