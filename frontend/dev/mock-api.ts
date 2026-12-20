import type { Server } from 'node:http';
import { randomUUID } from 'node:crypto';
import type { Plugin } from 'vite';
import type { Exam, ExamSummary, Session } from '../src/api';
import { correctPosition, diagram, questions } from './fixtures.ts';
import { createLearnerMock, type Owner, type Mail } from './learner.ts';
export function createMockApi({ now = Date.now, durationSeconds = 1200, failAnswerOnce = false, deliver = (_mail: Mail) => { }, largeTopic = false, emptyLastTopic = false } = {}) {
    const owners = new Map<string, Owner>();
    const stamp = () => new Date(now()).toISOString();
    const summary = ({ slots: _slots, ...exam }: Exam): ExamSummary => exam;
    function finish(exam: Exam, reason: Exam['end_reason']) {
        exam.end_reason = reason;
        exam.ended_at = reason === 'expired' ? exam.deadline_at : stamp();
        exam.score = exam.correct_count;
        exam.state = reason === 'abandoned' ? 'abandoned' : exam.correct_count >= 18 ? 'passed' : 'failed';
    }
    function refresh(exam: Exam) {
        exam.server_time = stamp();
        if (exam.state === 'active' && now() >= Date.parse(exam.deadline_at))
            finish(exam, 'expired');
    }
    const learner = createLearnerMock(owners, refresh, now, deliver, largeTopic, emptyLastTopic);
    return async (request: Request): Promise<Response> => {
        const url = new URL(request.url);
        const path = url.pathname.replace(/^\/api\/v1/, '');
        const json = (data: unknown, status = 200, cookie?: string) => new Response(JSON.stringify(data), {
            status, headers: { 'Content-Type': 'application/json', 'Cache-Control': 'private, no-store', ...(cookie ? { 'Set-Cookie': cookie } : {}) },
        });
        let requestOrigin = request.headers.get('origin');
        try {
            if (!requestOrigin && request.headers.get('referer'))
                requestOrigin = new URL(request.headers.get('referer')!).origin;
        }
        catch { /* Reject malformed origins. */ }
        if (request.method !== 'GET' && requestOrigin !== url.origin)
            return json({ message: 'Недозволене джерело запиту.' }, 403);
        if (path.startsWith('/dev-images/') && request.method === 'GET')
            return new Response(diagram(path.split('/').pop()!.replace('.svg', '')), { headers: { 'Content-Type': 'image/svg+xml' } });
        let ownerId = request.headers.get('cookie')?.match(/(?:^|;\s*)pdr_dev_guest=([^;]+)/)?.[1];
        let owner = learner.resolveOwner(ownerId, ownerId ? owners.get(ownerId) : undefined);
        if (request.method === 'GET' && path === '/session') {
            owner?.exams.forEach(refresh);
            const session: Session = { kind: owner?.kind ?? 'signed_out', active_exam_id: owner?.exams.find(e => e.state === 'active')?.id ?? null, last_ended_exam_id: owner?.exams.findLast(e => e.state !== 'active')?.id ?? null };
            return json(session);
        }
        if (request.method === 'POST' && path === '/exams') {
            let cookie: string | undefined;
            if (!owner) {
                ownerId = randomUUID();
                owner = learner.newOwner('guest');
                owners.set(ownerId, owner);
                cookie = `pdr_dev_guest=${ownerId}; HttpOnly; SameSite=Lax; Path=/`;
            }
            owner.exams.forEach(refresh);
            const active = owner.exams.find(e => e.state === 'active');
            if (active)
                return json(active);
            const exam: Exam = { id: randomUUID(), state: 'active', started_at: stamp(), deadline_at: new Date(now() + durationSeconds * 1000).toISOString(), ended_at: null, server_time: stamp(), total_questions: 20, answered_count: 0, correct_count: 0, wrong_count: 0, score: null, end_reason: null, slots: questions().map(question => ({ attempt_id: randomUUID(), position: question.position, question: learner.examQuestion(question), feedback: null })) };
            owner.exams.push(exam);
            return json(exam, 201, cookie);
        }
        const learned = await learner.handle(request, path, ownerId, owner);
        if (learned)
            return learned;
        const match = path.match(/^\/exams\/([^/]+)(?:\/(review|abandon|answers)(?:\/([^/]+))?)?$/);
        const exam = owner?.exams.find(e => e.id === match?.[1]);
        if (!exam || !match)
            return json({ message: 'Іспит недоступний. Поверніться на головну та почніть новий.' }, 404);
        refresh(exam);
        if (request.method === 'GET' && !match[2])
            return json(exam);
        if (request.method === 'GET' && match[2] === 'review') {
            if (exam.state === 'active')
                return json({ message: 'Спершу завершіть іспит.' }, 409);
            return json({ exam_id: exam.id, items: exam.slots.filter(s => s.feedback && (!s.feedback.correct || s.feedback.unsure)).map(({ position, question, feedback }) => ({ position, question, feedback })) });
        }
        if (request.method === 'POST' && match[2] === 'abandon') {
            if (exam.state === 'active')
                finish(exam, 'abandoned');
            else if (exam.state !== 'abandoned')
                return json({ message: 'Іспит уже завершено.', exam: summary(exam) }, 409);
            return json(exam);
        }
        if (request.method === 'PUT' && match[2] === 'answers') {
            const slot = exam.slots.find(s => s.attempt_id === match[3]);
            if (!slot)
                return json({ message: 'Запитання недоступне.' }, 404);
            let body;
            try {
                body = await request.json();
            }
            catch {
                return json({ message: 'Некоректна відповідь.' }, 400);
            }
            if (!body || typeof body.unsure !== 'boolean' || !slot.question.options.some(o => o.position === body.answer_position))
                return json({ message: 'Оберіть одну відповідь.', fields: { answer_position: 'Некоректна відповідь.' } }, 400);
            if (slot.feedback) {
                if (slot.feedback.answer_position !== body.answer_position || slot.feedback.unsure !== body.unsure)
                    return json({ message: 'Відповідь уже збережено.', exam: summary(exam) }, 409);
                return json({ feedback: slot.feedback, exam: summary(exam) });
            }
            if (exam.state !== 'active')
                return json({ message: 'Іспит уже завершено.', exam: summary(exam) }, 409);
            if (failAnswerOnce) {
                failAnswerOnce = false;
                return json({ message: 'Не вдалося зберегти відповідь. Спробуйте ще раз.' }, 503);
            }
            const correct = body.answer_position === correctPosition(slot.position);
            slot.feedback = { ...body, correct_answer_position: correctPosition(slot.position), correct, submitted_at: stamp() };
            learner.record(owner, slot.question.id, slot.feedback!);
            exam.answered_count++;
            if (correct)
                exam.correct_count++;
            else
                exam.wrong_count++;
            if (exam.wrong_count >= 3)
                finish(exam, 'third_mistake');
            else if (exam.answered_count === 20)
                finish(exam, 'complete');
            return json({ feedback: slot.feedback, exam: summary(exam) });
        }
        return json({ message: 'Маршрут недоступний.' }, 404);
    };
}
export function mockPlugin(): Plugin {
    const mailbox: Mail[] = [];
    let opening: Promise<Server> | undefined;
    let closing: Promise<void> | undefined;
    const closeInbox = () => {
        if (closing)
            return closing;
        if (!opening)
            return Promise.resolve();
        closing = opening.then(server => new Promise<void>(resolve => { server.closeAllConnections(); server.close(() => resolve()); })).catch(() => { });
        return closing;
    };
    let mailboxFailure = false;
    const handle = createMockApi({ durationSeconds: Number(process.env.PDR_MOCK_DURATION_SECONDS) || 1200, failAnswerOnce: process.env.PDR_MOCK_FAIL_ANSWER_ONCE === '1', deliver: mail => { if(mailboxFailure) throw new Error('Mailbox unavailable'); mailbox.push(mail); }, largeTopic: process.env.PDR_MOCK_LARGE_TOPIC === '1', emptyLastTopic: process.env.PDR_MOCK_EMPTY_TOPIC === '1' });
    return { name: 'development-exam-api', closeBundle: closeInbox, async configureServer(server) {
            const { openMailbox } = await import('./mailbox.ts');
            // Vite prepares a replacement server before closing the old one.
            // Bind only after the new HTTP listener starts, after old resources close.
            server.httpServer?.once('listening', () => {
                opening = openMailbox(mailbox, Number(process.env.PDR_MOCK_MAILBOX_PORT) || 5176);
                opening.catch(error => { mailboxFailure = true; server.config.logger.error(`Local test mailbox failed: ${error.message}`); });
            });
            server.middlewares.use(async (req, res, next) => {
                if (!req.url?.startsWith('/api/'))
                    return next();
                try {
                    const chunks: Buffer[] = [];
                    for await (const chunk of req)
                        chunks.push(Buffer.from(chunk));
                    const origin = `http://127.0.0.1:${server.config.server.port}`;
                    if (req.headers.host !== new URL(origin).host) {
                        res.statusCode = 403;
                        res.end(JSON.stringify({ message: 'Недозволений хост.' }));
                        return;
                    }
                    const headers = new Headers();
                    for (const [key, value] of Object.entries(req.headers))
                        if (value)
                            headers.set(key, Array.isArray(value) ? value.join(', ') : value);
                    const response = await handle(new Request(new URL(req.url, origin), { method: req.method, headers, body: chunks.length ? Buffer.concat(chunks) : undefined }));
                    res.statusCode = response.status;
                    response.headers.forEach((value, key) => res.setHeader(key, value));
                    res.end(await response.text());
                }
                catch {
                    res.statusCode = 500;
                    res.end(JSON.stringify({ message: 'Помилка локального сервера.' }));
                }
            });
        } };
}
