import { useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react';
import { Link, Navigate, useNavigate, useParams } from 'react-router';
import { ApiError, request, type Challenge, type Detail, type Feedback, type Identity, type LatestResult, type Manifest, type PracticeResponse, type Progress, type Session, type TopicsResponse } from './api';
import { Answers, ErrorNotice, Loading, Media, Modal, Page, errorText, useResource } from './components';
import { clearPrivateHints, useSession } from './session';
export function AccountRequired({ children }: {
    children: ReactNode;
}) {
    const { session, error, refresh } = useSession();
    if (error)
        return <Page><ErrorNotice message={error} retry={refresh}/></Page>;
    if (!session)
        return <Page><Loading /></Page>;
    return session.kind === 'account' ? children : <Navigate to="/sign-in" replace/>;
}
export function EmailSignIn({ link = false }: {
    link?: boolean;
}) {
    const { session, error: sessionError, update, refresh } = useSession();
    const navigate = useNavigate();
    const [email, setEmail] = useState('');
    const [code, setCode] = useState('');
    const [challenge, setChallenge] = useState<Challenge>();
    const [resendAt, setResendAt] = useState(0);
    const [tick, setTick] = useState(Date.now());
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const [notice, setNotice] = useState('');
    const codeField = useRef<HTMLInputElement>(null);
    const heading = useRef<HTMLHeadingElement>(null);
    const alive = useRef(true);
    useEffect(() => { alive.current = true; const interval = setInterval(() => setTick(Date.now()), 500); return () => { alive.current = false; clearInterval(interval); }; }, []);
    useEffect(() => { heading.current?.focus(); }, [challenge]);
    if (sessionError)
        return <Page><ErrorNotice message={sessionError} retry={refresh}/></Page>;
    if (!session)
        return <Page><Loading /></Page>;
    if (!link && session.kind === 'account')
        return <Navigate to="/" replace/>;
    const blocked = !link && !!session.active_exam_id;
    const base = link ? '/me/identities/email' : '/auth/email';
    const back = link ? '/account' : '/';
    async function send(event?: FormEvent) {
        event?.preventDefault();
        const resending = !!challenge;
        setBusy(true);
        setError('');
        try {
            const result = await request<Challenge>(base + '/code', 'POST', { email });
            if (!alive.current)
                return;
            setChallenge(result);
            setCode('');
            setResendAt(Date.now() + result.resend_after_seconds * 1000);
            setNotice(resending ? 'Надіслали новий код. Використовуйте код із найновішого листа.' : '');
        }
        catch (e) {
            if (alive.current) {
                setError(errorText(e));
                if (e instanceof ApiError && e.status === 409)
                    refresh();
            }
        }
        finally {
            if (alive.current)
                setBusy(false);
        }
    }
    async function verify(event: FormEvent) {
        event.preventDefault();
        setBusy(true);
        setError('');
        try {
            const result = await request<Session | {
                identities: Identity[];
            }>(base + '/verify', 'POST', { challenge_id: challenge!.challenge_id, code });
            if (!alive.current)
                return;
            if (!link) {
                clearPrivateHints();
                update(result as Session);
            }
            else
                refresh();
            navigate(link ? '/account' : '/', { replace: true });
        }
        catch (e) {
            if (alive.current) {
                setError(errorText(e));
                if (e instanceof ApiError && e.status === 409)
                    refresh();
                codeField.current?.focus();
            }
        }
        finally {
            if (alive.current)
                setBusy(false);
        }
    }
    const remaining = Math.max(0, Math.ceil((resendAt - tick) / 1000));
    return <Page><div className={`auth-shell ${link ? 'account-shell' : ''}`}>
    <Link className="button quiet auth-back" to={back}>{link ? 'До облікового запису' : 'На головну'}</Link>
    <section className="card"><h1 ref={heading} tabIndex={-1}>{blocked ? 'Спершу завершіть іспит' : challenge ? link ? 'Підтвердити електронну пошту' : 'Введіть код із листа' : link ? 'Додати електронну пошту' : 'Увійти до ПДР Тесту'}</h1>
      {blocked ? <><p>Поки іспит триває, увійти не можна. Навчання за темами буде доступне після завершення іспиту й входу.</p><Link className="button primary wide-button" to={`/exams/${session.active_exam_id}`}>Продовжити іспит</Link></> : challenge ? <>
        <p>Ми надіслали шестизначний код на <strong>{email}</strong>.</p>
        <form onSubmit={verify}><label htmlFor="email-code">Одноразовий код</label><input ref={codeField} id="email-code" type="text" inputMode="numeric" autoComplete="one-time-code" pattern="[0-9]{6}" maxLength={6} value={code} onChange={e => setCode(e.target.value.replace(/\D/g, ''))} required aria-describedby="auth-error" aria-invalid={error ? true : undefined}/><button className="primary wide-button" disabled={busy}>{busy ? 'Перевіряємо…' : link ? 'Підтвердити й додати' : 'Підтвердити й увійти'}</button></form>
        <p className="auth-error" id="auth-error" role="alert">{error}</p><p className="auth-status" role="status">{notice}</p><div className="auth-links"><button className="quiet" disabled={busy} onClick={() => { setChallenge(undefined); setCode(''); setError(''); }}>Змінити адресу</button><button className="quiet" disabled={busy || remaining > 0} onClick={() => void send()}>{remaining ? `Повторити через ${remaining} с` : 'Надіслати код ще раз'}</button></div>
      </> : <>
        <p>{link ? 'Ця адреса може відрізнятися від адреси вашого облікового запису Google.' : 'Увійдіть, щоб зберігати результати іспитів і відстежувати свій прогрес.'}</p>
        {!link && <><button className="wide-button" disabled>Google (недоступно)</button><p className="auth-divider">або електронною поштою</p></>}
        <form onSubmit={send}><label htmlFor="email-address">Електронна пошта</label><input id="email-address" type="email" autoComplete="email" placeholder="name@example.com" value={email} onChange={e => setEmail(e.target.value)} required aria-describedby="email-hint auth-error" aria-invalid={error ? true : undefined}/>{!link && <p className="note" id="email-hint">Надішлемо одноразовий код. Пароль не потрібен.</p>}<button className="primary wide-button" disabled={busy}>{busy ? 'Надсилаємо…' : 'Отримати код'}</button></form>
        <p className="auth-error" id="auth-error" role="alert">{error}</p>{!link && <p className="note">Якщо ви тут уперше, після підтвердження створимо обліковий запис.</p>}
      </>}
    </section>
  </div></Page>;
}
export function AccountScreen() {
    const { data, error, retry } = useResource(() => request<{
        identities: Identity[];
    }>('/me/identities'), 'identities');
    const { update } = useSession();
    const navigate = useNavigate();
    const [busy, setBusy] = useState(false);
    const [logoutError, setLogoutError] = useState('');
    async function logout() { setBusy(true); try {
        await request<void>('/auth/logout', 'POST');
        clearPrivateHints();
        update(undefined);
        navigate('/', { replace: true });
    }
    catch (e) {
        setLogoutError(errorText(e));
        setBusy(false);
    } }
    return <Page>{error ? <ErrorNotice message={error} retry={retry}/> : !data ? <Loading /> : <section className="card auth-shell account-shell"><h1>Обліковий запис</h1><h2>Способи входу</h2><p className="muted">Кожен підключений спосіб веде до цього облікового запису.</p>{(['email', 'google'] as const).map(provider => { const identity = data.identities.find(i => i.provider === provider); return <div className="account-method" key={provider}><div><strong>{provider === 'email' ? 'Електронна пошта' : 'Google'}</strong><p className="muted">{identity?.display_email ?? 'Не підключено'}</p></div>{!identity && (provider === 'email' ? <Link className="button" to="/account/email">Додати пошту</Link> : <button disabled aria-label="Google недоступний">Недоступно</button>)}</div>; })}<div className="account-actions"><button disabled={busy} onClick={() => void logout()}>{busy ? 'Виходимо…' : 'Вийти'}</button></div>{logoutError && <ErrorNotice message={logoutError}/>}</section>}</Page>;
}
export const states: LatestResult[] = ['correct', 'correct_unsure', 'wrong_unsure', 'wrong', 'unanswered'];
export const stateLabels = ['Правильно', 'Правильно, але невпевнено', 'Неправильно й невпевнено', 'Неправильно', 'Без відповіді'];
const colors = ['#43a77d', '#f4cc46', '#ed893e', '#d96364'];
const marks = ['✓', '✓?', '×?', '×', ''];
const countFormat = new Intl.NumberFormat('uk');
const percentFormat = new Intl.NumberFormat('uk', { style: 'percent', maximumFractionDigits: 1 });
const questionCount = (n: number) => `${countFormat.format(n)} ${new Intl.PluralRules('uk').select(n) === 'many' ? 'запитань' : 'запитання'}`;
export function ProgressBar({ progress, title }: {
    progress: Progress;
    title: string;
}) {
    const [open, setOpen] = useState(false);
    return <><button className="progress-button" aria-haspopup="dialog" aria-label={`Розподіл результатів: ${title === 'Загальний прогрес' ? 'усі теми' : title}`} onClick={() => setOpen(true)}><span className="segments" aria-hidden="true">{states.slice(0, 4).map((key, index) => progress[key] > 0 && <span key={key} style={{ width: `${progress.total ? progress[key] / progress.total * 100 : 0}%`, background: colors[index] }}/>)}</span></button>{open && <Modal title={title} close={() => setOpen(false)}><ul className="flask-legend">{states.map((key, index) => <li key={key}><span className={`flask-swatch ${index === 4 ? 'empty' : ''}`} aria-hidden="true" style={index < 4 ? { background: colors[index] } : undefined}/><span>{stateLabels[index]}</span><b>{countFormat.format(progress[key])} · {percentFormat.format(progress.total ? progress[key] / progress.total : 0)}</b></li>)}</ul></Modal>}</>;
}
export function TopicsScreen() {
    const { data, error, retry } = useResource(() => request<TopicsResponse>('/topics'), 'topics');
    return <Page><div className="topics-shell"><Link className="button quiet topic-back" to="/">На головну</Link><h1>Навчання за темами</h1>{error ? <ErrorNotice message={error} retry={retry}/> : !data ? <Loading /> : <><section className="card progress-card"><h2>Загальний прогрес</h2><p className="muted">Є відповіді: {countFormat.format(data.progress.total - data.progress.unanswered)} із {questionCount(data.progress.total)}</p><ProgressBar progress={data.progress} title="Загальний прогрес"/></section><h2>Оберіть тему</h2><ul className="topic-list">{data.topics.map(topic => <li className="topic-row" key={topic.id}><Link className="button topic-open" data-topic={topic.id} to={`/topics/${topic.id}`}><strong>{topic.title}</strong><span className="topic-count">{questionCount(topic.progress.total)}</span></Link><ProgressBar progress={topic.progress} title={topic.title}/></li>)}</ul></>}</div></Page>;
}
export function PracticeScreen() {
    const { topicId = '', questionId } = useParams();
    const navigate = useNavigate();
    const { data: topics, error: topicsError, retry: retryTopics } = useResource(() => request<TopicsResponse>('/topics'), 'practice-topics');
    const [manifest, setManifest] = useState<Manifest>();
    const [error, setError] = useState('');
    const [grid, setGrid] = useState(false);
    const [repeated, setRepeated] = useState(0);
    const [loadingGrid, setLoadingGrid] = useState(false);
    const topic = topics?.topics.find(t => t.id === topicId);
    useEffect(() => { let alive = true; setManifest(undefined); setError(''); request<Manifest>(`/topics/${topicId}/questions`).then(m => { if (alive)
        setManifest(m); }).catch(e => { if (alive)
        setError(errorText(e)); }); return () => { alive = false; }; }, [topicId]);
    useEffect(() => { if (manifest?.questions.length && !questionId) {
        const first = manifest.questions.find(q => q.latest_result === 'unanswered') ?? manifest.questions[0];
        navigate(`/topics/${topicId}/questions/${first.id}`, { replace: true });
    } }, [manifest, questionId, topicId, navigate]);
    const current = manifest?.questions.find(q => q.id === questionId);
    const index = manifest?.questions.findIndex(q => q.id === questionId) ?? -1;
    const { data: detail, error: detailError, retry: retryDetail } = useResource(() => questionId ? request<Detail>(`/topics/${topicId}/questions/${questionId}`) : Promise.resolve(undefined), `${topicId}:${questionId}:${repeated}`);
    async function openGrid() { setLoadingGrid(true); setError(''); try {
        setManifest(await request<Manifest>(`/topics/${topicId}/questions`));
        setGrid(true);
    }
    catch (e) {
        setError(errorText(e));
    }
    finally {
        setLoadingGrid(false);
    } }
    const move = (id: string) => { navigate(`/topics/${topicId}/questions/${id}`); setGrid(false); window.scrollTo(0, 0); };
    return <Page className="exam-page practice-page">{topicsError ? <ErrorNotice message={topicsError} retry={retryTopics}/> : !topic || !manifest ? <>{error ? <ErrorNotice message={error} retry={() => window.location.reload()}/> : <Loading />}</> : <>
    <section className="practice-top"><Link className="button quiet" to="/topics">До списку тем</Link><h1>{topic.title}</h1><ProgressBar progress={manifest.progress} title={topic.title}/></section>
    {!manifest.questions.length ? <p className="notice">Запитання за цією темою ще недоступні.</p> : <>
      <button className="grid-trigger" disabled={loadingGrid} onClick={() => void openGrid()}>Усі запитання <span className="grid-symbol" aria-hidden="true"/></button>
      {error && <ErrorNotice message={error}/>}{detailError ? <ErrorNotice message={detailError} retry={retryDetail}/> : !detail || !current ? <Loading /> : <PracticeQuestion key={`${questionId}:${repeated}`} detail={detail} total={manifest.questions.length} position={current.position} first={index === 0} last={index === manifest.questions.length - 1} prev={() => move(manifest.questions[index - 1].id)} next={() => move(manifest.questions[index + 1].id)} repeat={() => setRepeated(v => v + 1)} accepted={response => setManifest(m => m ? { ...m, progress: response.topic_progress, questions: m.questions.map(q => q.id === questionId ? { ...q, latest_result: response.latest_result } : q) } : m)}/>}
    </>}
    {grid && <Modal title="Усі запитання" sheet close={() => setGrid(false)}><p className="note">Колір показує результат останньої відповіді.</p><div className="question-grid practice-grid" aria-label="Перейти до запитання">{manifest.questions.map(q => { const state = states.indexOf(q.latest_result); return <button key={q.id} data-state={state} className={`status-${state}`} aria-current={questionId === q.id ? 'step' : undefined} aria-label={`Запитання ${q.position}: ${stateLabels[state]}`} onClick={() => move(q.id)}>{q.position}{marks[state] && <span className="grid-mark" aria-hidden="true">{marks[state]}</span>}</button>; })}</div></Modal>}
  </>}</Page>;
}
function PracticeQuestion({ detail, total, position, first, last, prev, next, repeat, accepted }: {
    detail: Detail;
    total: number;
    position: number;
    first: boolean;
    last: boolean;
    prev: () => void;
    next: () => void;
    repeat: () => void;
    accepted: (response: PracticeResponse) => void;
}) {
    const [selected, setSelected] = useState<number>();
    const [unsure, setUnsure] = useState(false);
    const [feedback, setFeedback] = useState<Feedback>();
    const [pending, setPending] = useState<{
        id: string;
        question_id: string;
        answer_position: number;
        unsure: boolean;
    }>();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const heading = useRef<HTMLHeadingElement>(null);
    useEffect(() => { heading.current?.focus(); window.scrollTo(0, 0); }, []);
    async function submit() { if (!selected || busy)
        return; const payload = pending ?? { id: crypto.randomUUID(), question_id: detail.question.id, answer_position: selected, unsure }; setPending(payload); setBusy(true); setError(''); try {
        const response = await request<PracticeResponse>('/practice/answers', 'POST', payload);
        setFeedback(response.feedback);
        setPending(undefined);
        accepted(response);
    }
    catch (e) {
        setError(errorText(e));
    }
    finally {
        setBusy(false);
    } }
    const state = states.indexOf(detail.latest_result);
    return <><section className="exam-card"><p className="eyebrow question-badge">ЗАПИТАННЯ {position} / {total}</p><h2 ref={heading} tabIndex={-1}>{detail.question.prompt}</h2><Media images={detail.question.images}/>{!feedback && (detail.latest_result === 'unanswered' ? <p className="last-answer">Ви ще не відповідали на це запитання.</p> : <p className="last-answer"><strong>Останній результат:</strong><span className={`status-chip status-${state}`}>{stateLabels[state]}</span></p>)}<Answers question={detail.question} feedback={feedback} selected={selected} select={setSelected} disabled={busy || !!pending}/>{feedback ? <><div className={`feedback ${feedback.correct ? 'success' : 'failure'}`} role="status">{feedback.correct ? 'Ви відповіли правильно.' : 'Ви відповіли неправильно. Правильний варіант позначено вище.'}</div>{feedback.unsure && <div className="review-flag">Позначено для повторення</div>}</> : <label className="unsure check"><input type="checkbox" checked={unsure} onChange={e => setUnsure(e.target.checked)} disabled={busy || !!pending}/><span><strong>Не впевнений(-а)</strong><small>Зберегти запитання для повторення</small></span></label>}{error && <ErrorNotice message={error}/>}</section><footer className="exam-footer"><div><button disabled={first || busy} onClick={prev}>Назад</button><button disabled={last || busy} onClick={next}>{feedback ? 'Далі' : 'Пропустити'}</button>{feedback ? <button className="primary" onClick={repeat}>Спробувати ще раз</button> : <button className="primary" disabled={!selected || busy} onClick={() => void submit()}>{busy ? 'Зберігаємо…' : 'Відповісти'}</button>}</div></footer></>;
}
