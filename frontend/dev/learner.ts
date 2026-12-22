import { randomInt, randomUUID } from 'node:crypto';
import type { Exam, Feedback, Identity, LatestResult, Progress, Question } from '../src/api';
import { questions, correctPosition } from './fixtures.ts';
export type Mail = {
    email: string;
    code: string;
    sent_at: string;
    expires_at: string;
};
export type Owner = {
    kind: 'guest' | 'account';
    exams: Exam[];
    identities: Identity[];
    latest: Map<string, Feedback>;
};
export const json = (data: unknown, status = 200, cookie?: string) => new Response(JSON.stringify(data), { status, headers: { 'Content-Type': 'application/json', 'Cache-Control': 'private, no-store', ...(cookie ? { 'Set-Cookie': cookie } : {}) } });
export const resultOf = (f?: Feedback): LatestResult => !f ? 'unanswered' : f.correct ? f.unsure ? 'correct_unsure' : 'correct' : f.unsure ? 'wrong_unsure' : 'wrong';
export function createLearnerMock(owners: Map<string, Owner>, refresh: (e: Exam) => void, now: () => number, deliver: (mail: Mail) => void, largeTopic = false, emptyLastTopic = false) {
    const newOwner = (kind: Owner['kind']): Owner => ({ kind, exams: [], identities: [], latest: new Map() });
    const accounts = new Map<string, Owner>();
    const sessionExpiries = new Map<string, number>();
    const challenges = new Map<string, {
        email: string;
        code: string;
        binding: string;
        owner?: Owner;
        sessionToken?: string;
        expires: number;
        sent: number;
        failures: number;
        used: boolean;
    }>();
    const history = new Map<string, {
        owner: Owner;
        body: string;
        feedback: Feedback;
    }>();
    const bank = questions();
    const groups = [[8, 13, 18], [9, 14, 19], [1, 2, 3, 4, 5, 6, 7, 10, 11, 12, 15, 16, 17], [20]];
    const titles = ['Дорожні знаки', 'Дорожня розмітка', 'Проїзд перехресть', 'Зупинка і стоянка'];
    const catalog = groups.map((items, i) => ({ id: `10000000-0000-4000-8000-${String(i + 1).padStart(12, '0')}`, title: titles[i], items: items.map((n, position) => ({ ...bank[n - 1], position: position + 1 })) }));
    if (largeTopic)
        catalog[0].items = [...catalog[0].items, ...Array.from({ length: 354 }, (_, i) => ({ ...bank[i % 20], id: `20000000-0000-4000-8000-${String(i + 1).padStart(12, '0')}`, position: i + 4 }))];
    if (emptyLastTopic)
        catalog[3].items = [];
    const solution = (q: Question) => q.id.startsWith('20000000') ? correctPosition((Number(q.id.slice(-12)) - 1) % 20 + 1) : correctPosition(bank.findIndex(item => item.id === q.id) + 1);
    const progress = (owner: Owner, items = catalog.flatMap(t => t.items)): Progress => {
        const p: Progress = { correct: 0, correct_unsure: 0, wrong_unsure: 0, wrong: 0, unanswered: 0, total: items.length };
        for (const q of items)
            p[resultOf(owner.latest.get(q.id))]++;
        return p;
    };
    const record = (owner: Owner | undefined, id: string, feedback: Feedback) => { if (owner)
        owner.latest.set(id, feedback); };
    async function handle(request: Request, path: string, ownerId: string | undefined, owner: Owner | undefined): Promise<Response | undefined> {
        if (path === '/auth/logout' && request.method === 'POST') {
            if (ownerId) { owners.delete(ownerId); sessionExpiries.delete(ownerId); }
            return new Response(null, { status: 204, headers: { 'Cache-Control': 'private, no-store', 'Set-Cookie': 'pdr_dev_guest=; Max-Age=0; HttpOnly; SameSite=Lax; Path=/' } });
        }
        const link = path.startsWith('/me/identities/email/');
        if (['/auth/email/code', '/auth/email/verify', '/me/identities/email/code', '/me/identities/email/verify'].includes(path) && request.method === 'POST') {
            if (link && owner?.kind !== 'account')
                return json({ message: 'Увійдіть до облікового запису.' }, 401);
            owner?.exams.forEach(refresh);
            if (!link && owner?.kind === 'guest' && owner.exams.some(e => e.state === 'active'))
                return json({ message: 'Спершу завершіть іспит.' }, 409);
            if (!link && owner?.kind === 'account')
                return json({ message: 'Ви вже увійшли.' }, 409);
            let body;
            try {
                body = await request.json();
            }
            catch {
                return json({ message: 'Перевірте введені дані.' }, 400);
            }
            if (!body || typeof body !== 'object')
                return json({ message: 'Перевірте введені дані.' }, 400);
            let binding = request.headers.get('cookie')?.match(/(?:^|;\s*)pdr_dev_flow=([^;]+)/)?.[1];
            if (path.endsWith('/code')) {
                const email = typeof body.email === 'string' ? body.email.trim().toLowerCase() : '';
                if (!/^[a-z0-9.!#$%&'*+\/=?^_`{|}~-]+@(?:[a-z0-9.-]+\.test|example\.com)$/.test(email))
                    return json({ message: 'Для локального перегляду використайте синтетичну адресу, наприклад learner@example.test.', fields: { email: 'Потрібна адреса у домені .test.' } }, 400);
                const previous = [...challenges.values()].find(c => c.binding === binding && c.owner === (link ? owner : undefined) && !c.used);
                if (previous && now() - previous.sent < 60000)
                    return json({ message: 'Зачекайте хвилину перед повторним надсиланням.' }, 429);
                if (!binding)
                    binding = randomUUID();
                const id = randomUUID(), code = String(randomInt(1000000)).padStart(6, '0'), expires = now() + 600000;
            try { deliver({ email, code, sent_at: new Date(now()).toISOString(), expires_at: new Date(expires).toISOString() }); }
            catch { return json({message:'Не вдалося надіслати код. Спробуйте ще раз.'},503); }
            for (const c of challenges.values()) if (c.binding === binding && c.owner === (link ? owner : undefined)) c.used = true;
            challenges.set(id, { email, code, binding, owner: link ? owner : undefined, sessionToken: link ? ownerId : undefined, expires, sent: now(), failures: 0, used: false });
            return json({ challenge_id: id, resend_after_seconds: 60 }, 202, `pdr_dev_flow=${binding}; HttpOnly; SameSite=Lax; Path=/`);
            }
            const c = challenges.get(body.challenge_id);
            if (!c || c.binding !== binding || c.used || c.expires <= now() || c.owner !== (link ? owner : undefined) || (link && c.sessionToken !== ownerId))
                return json({ message: 'Код недійсний або термін дії минув. Надішліть новий код.' }, 400);
            if (c.failures >= 5)
                return json({ message: 'Забагато спроб. Надішліть новий код.' }, 429);
            if (typeof body.code !== 'string' || !/^\d{6}$/.test(body.code) || c.code !== body.code) {
                c.failures++;
                return json({ message: 'Неправильний код. Перевірте його й спробуйте ще раз.' }, 400);
            }
            if (link) {
                if (accounts.has(c.email) && accounts.get(c.email) !== owner)
                    return json({ message: 'Не вдалося додати цей спосіб входу.' }, 409);
                if (owner!.identities.some(i => i.provider === 'email'))
                    return json({ message: 'Електронну пошту вже підключено.' }, 409);
                c.used = true;
                owner!.identities.push({ provider: 'email', display_email: c.email });
                accounts.set(c.email, owner!);
                return json({ identities: owner!.identities });
            }
            c.used = true;
            let account = accounts.get(c.email);
            if (!account) {
                account = newOwner('account');
                account.identities = [{ provider: 'email', display_email: c.email }];
                accounts.set(c.email, account);
                if (owner?.kind === 'guest') {
                    account.exams = owner.exams.filter(e => e.state !== 'active');
                    account.exams.flatMap(e => e.slots).filter(s => s.feedback).sort((a, b) => a.feedback!.submitted_at.localeCompare(b.feedback!.submitted_at) || a.attempt_id.localeCompare(b.attempt_id)).forEach(s => record(account, s.question.id, s.feedback!));
                    owner.exams = owner.exams.filter(e => e.state === 'active');
                }
            }
            if (ownerId)
                owners.delete(ownerId);
            const token = randomUUID();
            owners.set(token, account);
            sessionExpiries.set(token, now() + 2592000000);
            account.exams.forEach(refresh);
            return json({ kind: 'account', active_exam_id: account.exams.find(e => e.state === 'active')?.id ?? null, last_ended_exam_id: account.exams.findLast(e => e.state !== 'active')?.id ?? null }, 200, `pdr_dev_guest=${token}; HttpOnly; SameSite=Lax; Path=/; Max-Age=2592000`);
        }
        if (!path.startsWith('/topics') && path !== '/practice/answers' && path !== '/me/identities')
            return undefined;
        if (owner?.kind !== 'account')
            return json({ message: 'Увійдіть, щоб продовжити навчання.' }, 401);
        if (path === '/me/identities' && request.method === 'GET')
            return json({ identities: owner.identities });
        if (path === '/topics' && request.method === 'GET')
            return json({ bank_version_id: '30000000-0000-4000-8000-000000000001', progress: progress(owner), topics: catalog.map((t, i) => ({ id: t.id, title: t.title, topic_number: i + 1, subtopic_number: null, progress: progress(owner, t.items) })) });
        const match = path.match(/^\/topics\/([^/]+)\/questions(?:\/([^/]+))?$/);
        const topic = catalog.find(t => t.id === match?.[1]);
        if (topic && request.method === 'GET') {
            if (!match![2])
                return json({ topic_id: topic.id, progress: progress(owner, topic.items), questions: topic.items.map(q => ({ id: q.id, position: q.position, latest_result: resultOf(owner.latest.get(q.id)) })) });
            const q = topic.items.find(q => q.id === match![2]);
            if (q)
                return json({ question: q, latest_result: resultOf(owner.latest.get(q.id)) });
        }
        if (path === '/practice/answers' && request.method === 'POST') {
            let body;
            try {
                body = await request.json();
            }
            catch {
                return json({ message: 'Перевірте відповідь.' }, 400);
            }
            if (!body || typeof body !== 'object')
                return json({ message: 'Перевірте відповідь.' }, 400);
            const topic = catalog.find(t => t.items.some(q => q.id === body.question_id)), q = topic?.items.find(q => q.id === body.question_id);
            if (!q)
                return json({ message: 'Запитання недоступне.' }, 404);
            if (typeof body.id !== 'string' || !/^[\da-f]{8}-[\da-f]{4}-[\da-f]{4}-[\da-f]{4}-[\da-f]{12}$/i.test(body.id) || typeof body.unsure !== 'boolean' || !q.options.some(o => o.position === body.answer_position))
                return json({ message: 'Оберіть відповідь.' }, 400);
            const signature = JSON.stringify([body.question_id, body.answer_position, body.unsure]);
            const saved = history.get(body.id);
            if (saved && saved.owner !== owner)
                return json({ message: 'Відповідь недоступна.' }, 404);
            if (saved && saved.body !== signature)
                return json({ message: 'Цю відповідь уже збережено.' }, 409);
            const feedback = saved?.feedback ?? { answer_position: body.answer_position, correct_answer_position: solution(q), correct: body.answer_position === solution(q), unsure: body.unsure, submitted_at: new Date(now()).toISOString() };
            if (!saved) {
                history.set(body.id, { owner, body: signature, feedback });
                record(owner, q.id, feedback);
            }
            return json({ id: body.id, feedback, latest_result: resultOf(owner.latest.get(q.id)), topic_progress: progress(owner, topic!.items), overall_progress: progress(owner) }, saved ? 200 : 201);
        }
        return json({ message: 'Ресурс недоступний.' }, 404);
    }
    const resolveOwner = (token: string | undefined, owner: Owner | undefined) => {
        if (owner?.kind === 'account' && token && (sessionExpiries.get(token) ?? 0) <= now()) {
            owners.delete(token); sessionExpiries.delete(token); return undefined;
        }
        return owner;
    };
    const examQuestion = (question: Question) => catalog.flatMap(topic => topic.items).find(item => item.id === question.id) ?? question;
    return { newOwner, record, handle, resolveOwner, examQuestion };
}
