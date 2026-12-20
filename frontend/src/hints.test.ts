import { afterEach, describe, expect, it, vi } from 'vitest';
import { initialHints, secondsLeft, saveHints, loadHints } from './hints';
import { ApiError, request, type Exam } from './api';
const exam = { id: 'exam', state: 'active', slots: [1, 2, 3].map(position => ({ position, feedback: position === 1 ? { correct: true } : null })) } as Exam;
afterEach(() => vi.unstubAllGlobals());
describe('navigation hints', () => {
    it('uses the first unanswered slot without hints, including malformed and stale hints', () => {
        for (const raw of [null, '{', '{}', '{"position":99,"skipped":[]}', 'null'])
            expect(initialHints(exam, raw)).toEqual({ position: 2, skipped: [] });
    });
    it('validates positions, drops answered skip markers, and deduplicates', () => {
        expect(initialHints(exam, '{"position":3,"skipped":[1,2,2,3,99,"2",null]}')).toEqual({ position: 3, skipped: [2, 3] });
    });
    it('ignores terminal hints and works when storage is unavailable', () => {
        expect(initialHints({ ...exam, state: 'failed' }, '{"position":3,"skipped":[3]}')).toEqual({ position: 2, skipped: [] });
        vi.stubGlobal('sessionStorage', { getItem() { throw Error(); }, setItem() { throw Error(); } });
        expect(loadHints(exam).position).toBe(2);
        expect(() => saveHints(exam.id, { position: 3, skipped: [] })).not.toThrow();
    });
    it('writes only the position and skip markers', () => {
        const setItem = vi.fn();
        vi.stubGlobal('sessionStorage', { setItem });
        saveHints('exam', { position: 2, skipped: [3] });
        expect(setItem).toHaveBeenCalledWith('pdr:exam:exam', '{"position":2,"skipped":[3]}');
    });
    it('aligns the display to server time and clamps at zero', () => {
        const clock = { deadline_at: '2026-01-01T12:20:00Z', server_time: '2026-01-01T12:00:00Z' };
        expect(secondsLeft(clock, 1000)).toBe(1199);
        expect(secondsLeft(clock, 1200001)).toBe(0);
    });
});
describe('native fetch boundary', () => {
    it('uses relative same-origin paths and sends only the intended answer payload', async () => {
        const fetch = vi.fn().mockResolvedValue(new Response('{"ok":true}'));
        vi.stubGlobal('fetch', fetch);
        await request('/exams/id/answers/slot', 'PUT', { answer_position: 2, unsure: true });
        expect(fetch).toHaveBeenCalledWith('/api/v1/exams/id/answers/slot', expect.objectContaining({ credentials: 'same-origin', cache: 'no-store', body: '{"answer_position":2,"unsure":true}' }));
    });
    it('retains a terminal summary in a conflict and localizes network failures', async () => {
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('{"message":"Іспит завершено.","exam":{"state":"failed"}}', { status: 409 })));
        await expect(request('/exams/id')).rejects.toMatchObject({ status: 409, exam: { state: 'failed' } });
        vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('offline')));
        await expect(request('/session')).rejects.toBeInstanceOf(ApiError);
    });
});
