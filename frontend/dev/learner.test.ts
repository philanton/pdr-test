import { describe, expect, it } from 'vitest';
import { randomUUID } from 'node:crypto';
import { createMockApi } from './mock-api';
import { correctPosition } from './fixtures';
import type { Mail } from './learner';
function environment(largeTopic = false) {
    let time = 100000;
    const mailbox: Mail[] = [];
    const handle = createMockApi({ now: () => time, deliver: mail => mailbox.push(mail), largeTopic });
    const client = () => {
        const cookies = new Map<string, string>();
        const call = async (path: string, method = 'GET', body?: unknown, headers: Record<string, string> = {}) => {
            const response = await handle(new Request(`http://localhost/api/v1${path}`, { method, headers: { origin: 'http://localhost', cookie: [...cookies].map(([key, value]) => `${key}=${value}`).join('; '), ...headers }, body: body === undefined ? undefined : JSON.stringify(body) }));
            for (const cookie of response.headers.getSetCookie()) {
                const [key, value] = cookie.split(';')[0].split('=');
                cookies.set(key, value);
            }
            return { status: response.status, body: response.status === 204 ? null : await response.json(), headers: response.headers };
        };
        const signIn = async (email: string) => { const sent = await call('/auth/email/code', 'POST', { email }); expect(sent.status).toBe(202); const message = mailbox.findLast(m => m.email === email)!; const result = await call('/auth/email/verify', 'POST', { challenge_id: sent.body.challenge_id, code: message.code }); expect(result.status, result.body.message).toBe(200); return result; };
        return { call, signIn, cookies };
    };
    return { client, mailbox, advance: (ms: number) => { time += ms; } };
}
describe('email and account mock contract', () => {
    it('delivers random synthetic OTP out of band, binds it to the browser, rejects wrong/expired/replayed codes and rotates credentials', async () => {
        const e = environment();
        const a = e.client(), b = e.client();
        const guest = await a.call('/exams', 'POST');
        await a.call(`/exams/${guest.body.id}/abandon`, 'POST');
        const old = a.cookies.get('pdr_dev_guest');
        const sent = await a.call('/auth/email/code', 'POST', { email: 'learner@example.test' });
        expect(sent.status).toBe(202);
        expect(sent.body).toEqual({ challenge_id: expect.any(String), resend_after_seconds: 60 });
        expect(/^\d{6}$/.test(e.mailbox[0].code)).toBe(true);
        const payload = { challenge_id: sent.body.challenge_id, code: e.mailbox[0].code };
        expect((await b.call('/auth/email/verify', 'POST', payload)).status).toBe(400);
        expect((await a.call('/auth/email/verify', 'POST', { ...payload, code: 'bad' })).status).toBe(400);
        const verified = await a.call('/auth/email/verify', 'POST', payload);
        expect(verified.body.kind).toBe('account');
        expect(a.cookies.get('pdr_dev_guest')).not.toBe(old);
        expect(verified.headers.get('set-cookie')).toContain('HttpOnly');
        expect((await a.call('/auth/email/verify', 'POST', payload)).status).toBe(409);
        expect((await a.call('/me/identities')).body.identities).toEqual([{ provider: 'email', display_email: 'learner@example.test' }]);
        await a.call('/auth/logout', 'POST');
        const exp = await a.call('/auth/email/code', 'POST', { email: 'expiry@example.test' });
        e.advance(600001);
        expect((await a.call('/auth/email/verify', 'POST', { challenge_id: exp.body.challenge_id, code: e.mailbox.at(-1)!.code })).status).toBe(400);
    });
    it('rejects expired account sessions and does not claim delivery when the mailbox fails', async () => {
        const e=environment(), a=e.client(); await a.signIn('session@example.test'); e.advance(2592000001);
        expect((await a.call('/topics')).status).toBe(401); expect((await a.call('/session')).body.kind).toBe('signed_out');
        const api=createMockApi({deliver:()=>{throw new Error('Mailbox unavailable');}});
        const response=await api(new Request('http://localhost/api/v1/auth/email/code',{method:'POST',headers:{origin:'http://localhost'},body:JSON.stringify({email:'delivery@example.test'})}));
        expect(response.status).toBe(503); expect(await response.json()).toEqual({message:'Не вдалося надіслати код. Спробуйте ще раз.'});
    });
    it('gates sign-in both before delivery and at completion, including another tab starting a guest exam', async () => {
        const e = environment(), a = e.client();
        const sent = await a.call('/auth/email/code', 'POST', { email: 'gate@example.test' });
        const exam = await a.call('/exams', 'POST');
        expect((await a.call('/auth/email/code', 'POST', { email: 'gate@example.test' })).status).toBe(409);
        expect((await a.call('/auth/email/verify', 'POST', { challenge_id: sent.body.challenge_id, code: e.mailbox[0].code })).status).toBe(409);
        await a.call(`/exams/${exam.body.id}/abandon`, 'POST');
        expect((await a.call('/auth/email/verify', 'POST', { challenge_id: sent.body.challenge_id, code: e.mailbox[0].code })).body.kind).toBe('account');
    });
    it('invalidates old codes on resend, enforces cooldown/failure limits and does not send real mail', async () => {
        const e = environment(), a = e.client();
        expect((await a.call('/auth/email/code', 'POST', { email: 'person@gmail.com' })).status).toBe(400);
        expect(e.mailbox).toHaveLength(0);
        const sent = await a.call('/auth/email/code', 'POST', { email: 'resend@example.test' });
        const old = e.mailbox[0].code;
        expect((await a.call('/auth/email/code', 'POST', { email: 'resend@example.test' })).status).toBe(429);
        e.advance(60001);
        const resent = await a.call('/auth/email/code', 'POST', { email: 'resend@example.test' });
        expect((await a.call('/auth/email/verify', 'POST', { challenge_id: sent.body.challenge_id, code: old })).status).toBe(400);
        for (let i = 0; i < 5; i++)
            await a.call('/auth/email/verify', 'POST', { challenge_id: resent.body.challenge_id, code: 'bad' });
        expect((await a.call('/auth/email/verify', 'POST', { challenge_id: resent.body.challenge_id, code: e.mailbox.at(-1)!.code })).status).toBe(429);
    });
    it('imports ended guest exams only on account creation; existing sign-in resumes account exam without importing new guest history', async () => {
        const e = environment(), a = e.client();
        const guest = (await a.call('/exams', 'POST')).body;
        await a.call(`/exams/${guest.id}/answers/${guest.slots[0].attempt_id}`, 'PUT', { answer_position: 1, unsure: true });
        await a.call(`/exams/${guest.id}/abandon`, 'POST');
        expect((await a.signIn('import@example.test')).body.last_ended_exam_id).toBe(guest.id);
        expect((await a.call(`/exams/${guest.id}/review`)).body.items).toHaveLength(1);
        expect((await a.call('/topics')).body.progress.correct_unsure).toBe(1);
        const account = (await a.call('/exams', 'POST')).body;
        await a.call('/auth/logout', 'POST');
        const later = (await a.call('/exams', 'POST')).body;
        await a.call(`/exams/${later.id}/abandon`, 'POST');
        const existing = await a.signIn('import@example.test');
        expect(existing.body.active_exam_id).toBe(account.id);
        expect(existing.body.last_ended_exam_id).toBe(guest.id);
        expect((await a.call(`/exams/${later.id}`)).status).toBe(404);
    });
    it('protects private data, retains history on logout and returns no mailbox or Google shortcut on public API', async () => {
        const e = environment(), a = e.client();
        for (const path of ['/topics', '/me/identities'])
            expect((await a.call(path)).status).toBe(401);
        await a.signIn('private@example.test');
        await a.call('/auth/logout', 'POST');
        expect((await a.call('/topics')).status).toBe(401);
        for (const path of ['/mailbox', '/dev-mailbox', '/auth/google/start'])
            expect((await a.call(path)).status).toBe(404);
        expect((await a.call('/auth/email/code', 'POST', { email: 'origin@example.test' }, { origin: 'https://foreign.test' })).status).toBe(403);
    });
});
describe('topic/practice mock contract', () => {
    it('returns ordered manifests without choices, no previous choice in detail, replay-safe writes and current aggregates', async () => {
        const e = environment(), a = e.client();
        await a.signIn('practice@example.test');
        const topics = (await a.call('/topics')).body;
        expect(topics.progress).toMatchObject({ total: 20, unanswered: 20 });
        const topic = topics.topics[0];
        const manifest = (await a.call(`/topics/${topic.id}/questions`)).body;
        expect(manifest.questions[0]).toEqual({ id: expect.any(String), position: 1, latest_result: 'unanswered' });
        const q = (await a.call(`/topics/${topic.id}/questions/${manifest.questions[0].id}`)).body;
        expect(q).not.toHaveProperty('feedback');
        expect(q.question).not.toHaveProperty('correct_answer_position');
        const payload = { id: randomUUID(), question_id: q.question.id, answer_position: correctPosition(8), unsure: true };
        const first = await a.call('/practice/answers', 'POST', payload);
        expect(first.status).toBe(201);
        expect(first.body.latest_result).toBe('correct_unsure');
        expect((await a.call('/practice/answers', 'POST', payload)).status).toBe(200);
        expect((await a.call('/practice/answers', 'POST', { ...payload, unsure: false })).status).toBe(409);
        await a.call('/practice/answers', 'POST', { ...payload, id: randomUUID(), answer_position: correctPosition(8) === 1 ? 2 : 1, unsure: false });
        const replay = await a.call('/practice/answers', 'POST', payload);
        expect(replay.body.feedback.correct).toBe(true);
        expect(replay.body.latest_result).toBe('wrong');
        expect(replay.body.topic_progress.wrong).toBe(1);
        const detail = (await a.call(`/topics/${topic.id}/questions/${q.question.id}`)).body;
        expect(detail.latest_result).toBe('wrong');
        expect(detail).not.toHaveProperty('answer_position');
    });
    it('returns a 357-question manifest in one compact request', async () => { const e = environment(true), a = e.client(); await a.signIn('large@example.test'); const t = (await a.call('/topics')).body.topics[0]; const m = (await a.call(`/topics/${t.id}/questions`)).body; expect(m.questions).toHaveLength(357); expect(m.progress.unanswered).toBe(357); expect(m.questions.at(-1).position).toBe(357); });
});
