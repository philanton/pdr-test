import { createContext, useContext, useCallback, useEffect, useRef, useState } from 'react';
import { useNavigate, useParams } from 'react-router';
import { ApiError, examPath, getExam, request, type Exam, type ExamSummary, type Feedback } from './api';
import { clearHints, initialHints, loadHints, saveHints, secondsLeft, type Hints } from './hints';
import { Answers, ErrorNotice, Header, Loading, Media, Modal, Page, errorText } from './components';
function QuestionForm({ exam, position, remaining, submit, busy, error }: {
  exam: Exam;
  position: number;
  remaining: number;
  submit: (answer: number, unsure: boolean) => Promise<boolean>;
  busy: boolean;
  error: string;
}) {
  const slot = exam.slots.find(s => s.position === position)!;
  const [selected, setSelected] = useState<number>();
  const [unsure, setUnsure] = useState(false);
  const [retryPayload, setRetryPayload] = useState<{
    answer: number;
    unsure: boolean;
  }>();
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => { heading.current?.focus(); window.scrollTo({ top: 0 }); }, []);
  async function answer() {
    if (!selected)
      return;
    const payload = retryPayload ?? { answer: selected, unsure };
    setRetryPayload(payload);
    if (await submit(payload.answer, payload.unsure))
      setRetryPayload(undefined);
  }
  return <>
    <section className="question-card exam-card">
      <p className="eyebrow question-badge">ЗАПИТАННЯ {position} / {exam.total_questions}</p>
      <h1 ref={heading} tabIndex={-1} className="question-prompt">
        {slot.question.prompt}
      </h1>
      <Media images={slot.question.images} />
      <Answers question={slot.question} feedback={slot.feedback} selected={selected} select={setSelected} disabled={busy || remaining === 0 || !!retryPayload} />
      {slot.feedback ? <>
        <div className={`feedback ${slot.feedback.correct ? 'success' : 'failure'}`} role="status">
          {slot.feedback.correct ? 'Ви відповіли правильно.' : 'Ви відповіли неправильно. Правильний варіант позначено вище.'}
        </div>
        {slot.feedback.unsure && <div className="review-flag">Позначено для повторення</div>}
      </> : <label className="unsure check">
        <input type="checkbox" checked={unsure} onChange={e => setUnsure(e.target.checked)} disabled={busy || !!retryPayload || remaining === 0} />
        <span><strong>Не впевнений(-а)</strong><small>Зберегти запитання для повторення</small></span>
      </label>}
      {error && <ErrorNotice message={error} />}
    </section>
    <ExamFooter exam={exam} position={position} busy={busy} canAnswer={!!selected && remaining > 0} answer={answer} />
  </>;
}
// Navigation controls are provided by the exam screen without placing server state in storage.
const Navigation = createContext({ move: (_position: number) => { }, next: (_skip: boolean) => { } });
function ExamFooter({ exam, position, busy, canAnswer, answer }: {
  exam: Exam;
  position: number;
  busy: boolean;
  canAnswer: boolean;
  answer: () => void;
}) {
  const nav = useContext(Navigation);
  const answered = !!exam.slots.find(s => s.position === position)?.feedback;
  return <footer className="exam-footer">
    <div>
      <button className="secondary back-button" disabled={position === 1 || busy} onClick={() => nav.move(position - 1)}>Назад</button>
      <button className={answered ? "primary" : "secondary"} disabled={busy} onClick={() => nav.next(!answered)}>
        {answered ? 'Далі' : 'Пропустити'}
      </button>
      {!answered && <button className="primary" disabled={!canAnswer || busy} onClick={answer}>
        {busy ? 'Зберігаємо…' : 'Відповісти'}
      </button>}
    </div>
  </footer>;
}
export function ExamScreen() {
  const { id = '' } = useParams();
  const navigate = useNavigate();
  const [loaded, setLoaded] = useState<{
    exam: Exam;
    receivedAt: number;
  }>();
  const [hints, setHints] = useState<Hints>();
  const [error, setError] = useState('');
  const [writeError, setWriteError] = useState('');
  const [busy, setBusy] = useState(false);
  const [grid, setGrid] = useState(false);
  const [abandon, setAbandon] = useState(false);
  const [tick, setTick] = useState(performance.now());
  const requestVersion = useRef(0);
  const screenVersion = useRef(0);
  const refresh = useCallback(async () => {
    const version = ++requestVersion.current;
    try {
      const exam = await getExam(id);
      if (version !== requestVersion.current) return;
      setLoaded({ exam, receivedAt: performance.now() });
      setError('');
      setHints(current => current ? initialHints(exam, JSON.stringify(current)) : loadHints(exam));
      if (exam.state !== 'active') {
        clearHints(id);
        navigate(`${examPath(id)}/result`, { replace: true });
      }
    }
    catch (e) {
      if (version === requestVersion.current) setError(errorText(e));
    }
  }, [id, navigate]);
  useEffect(() => {
    ++screenVersion.current;
    setLoaded(undefined); setHints(undefined); setBusy(false); setGrid(false); setAbandon(false); setWriteError(''); void refresh();
    return () => { ++requestVersion.current; ++screenVersion.current; };
  }, [refresh]);
  useEffect(() => { const timer = setInterval(() => setTick(performance.now()), 500); return () => clearInterval(timer); }, []);
  useEffect(() => {
    const visible = () => {
      if (document.visibilityState === 'visible')
        void refresh();
    };
    const online = () => { void refresh(); };
    document.addEventListener('visibilitychange', visible);
    window.addEventListener('online', online);
    window.addEventListener('focus', online);
    return () => { document.removeEventListener('visibilitychange', visible); window.removeEventListener('online', online); window.removeEventListener('focus', online); };
  }, [refresh]);
  const remaining = loaded ? secondsLeft(loaded.exam, Math.max(0, tick - loaded.receivedAt)) : 0;
  const expired = !!loaded && remaining === 0;
  useEffect(() => {
    if (!expired)
      return;
    void refresh();
    const retry = setInterval(() => void refresh(), 5000);
    return () => clearInterval(retry);
  }, [expired, refresh]);
  useEffect(() => {
    if (hints && loaded?.exam.state === 'active')
      saveHints(id, hints);
  }, [hints, id, loaded?.exam.state]);
  if (!loaded || !hints)
    return <Page>
      {error ? <ErrorNotice message={error} retry={() => void refresh()} /> : <Loading />}
    </Page>;
  const exam = loaded.exam;
  const position = hints.position;
  const move = (p: number) => {
    if (busy)
      return; setWriteError(''); setHints(current => ({ ...current!, position: p })); setGrid(false);
  };
  function next(skip: boolean) {
    if (skip)
      setHints(current => ({ ...current!, skipped: [...new Set([...current!.skipped, position])] }));
    if (position < exam.total_questions)
      move(position + 1);
    else {
      const outstanding = exam.slots.find(s => !s.feedback && s.position !== position);
      if (outstanding)
        move(outstanding.position);
      else
        setGrid(true);
    }
  }
  async function submit(answer: number, unsure: boolean) {
    const screen = screenVersion.current;
    if (busy || remaining === 0)
      return false;
    setBusy(true);
    ++requestVersion.current;
    setWriteError('');
    const slot = exam.slots.find(s => s.position === position)!;
    try {
      const response = await request<{
        feedback: Feedback;
        exam: ExamSummary;
      }>(`/exams/${encodeURIComponent(id)}/answers/${encodeURIComponent(slot.attempt_id)}`, 'PUT', { answer_position: answer, unsure });
      if (screen !== screenVersion.current) return false;
      ++requestVersion.current;
      setLoaded(current => ({ exam: { ...current!.exam, ...response.exam, slots: current!.exam.slots.map(s => s.attempt_id === slot.attempt_id ? { ...s, feedback: response.feedback } : s) }, receivedAt: performance.now() }));
      setHints(current => ({ ...current!, skipped: current!.skipped.filter(p => p !== position) }));
      if (response.exam.state !== 'active') {
        clearHints(id);
        navigate(`${examPath(id)}/result`, { replace: true });
      }
      return true;
    }
    catch (e) {
      if (screen !== screenVersion.current) return false;
      setWriteError(errorText(e));
      if (e instanceof ApiError && e.status === 409) {
        if (e.exam && e.exam.state !== 'active') {
          clearHints(id);
          navigate(`${examPath(id)}/result`, { replace: true });
        } else await refresh();
      }
      return false;
    }
    finally {
      if (screen === screenVersion.current) setBusy(false);
    }
  }
  async function abandonExam() {
    const screen = screenVersion.current;
    setBusy(true);
    ++requestVersion.current;
    setWriteError('');
    try {
      await request<Exam>(`/exams/${encodeURIComponent(id)}/abandon`, 'POST');
      if (screen !== screenVersion.current) return;
      clearHints(id);
      navigate(`${examPath(id)}/result`, { replace: true });
    }
    catch (e) {
      if (screen !== screenVersion.current) return;
      setWriteError(errorText(e));
      setAbandon(false);
      if (e instanceof ApiError && e.status === 409) {
        if (e.exam && e.exam.state !== 'active') {
          clearHints(id);
          navigate(`${examPath(id)}/result`, { replace: true });
        } else await refresh();
      }
    }
    finally {
      if (screen === screenVersion.current) setBusy(false);
    }
  }
  const skipped = hints.skipped.filter(p => !exam.slots.find(s => s.position === p)?.feedback);
  return <Navigation.Provider value={{ move, next }}>
    <Header remaining={remaining} />
    <main id="main" className="container exam-page">
      <div className="exam-progress progress-wrap">
        <div className="row"><span>{`Відповіді: ${exam.answered_count} із ${exam.total_questions}`}</span><span>Помилки: {exam.wrong_count} / 2</span></div>
        <div className="track" aria-hidden="true"><span style={{ width: `${exam.answered_count / exam.total_questions * 100}%` }} /></div>
        <progress className="sr-only" value={exam.answered_count} max={exam.total_questions} aria-label="Прогрес іспиту" />
      </div>
      <button className="grid-trigger" disabled={busy} onClick={() => setGrid(true)}>Усі запитання <span className="grid-symbol" aria-hidden="true" /></button>
      {expired && <div className="checking" role="status">
        <strong>Перевіряємо результат</strong>
        <p>Час вичерпано. Очікуємо підтвердження сервера.{error && ' Перевірте підключення — повторимо запит після відновлення зв’язку.'}
        </p>
      </div>}
      {error && <ErrorNotice message={error} retry={() => void refresh()} />}
      <QuestionForm key={`${id}:${position}`} exam={exam} position={position} remaining={remaining} busy={busy} submit={submit} error={writeError} />
      <button className="danger quiet abandon-link" disabled={busy || expired} onClick={() => setAbandon(true)}>Перервати іспит</button>
      {grid && <Modal title="Усі запитання" sheet close={() => setGrid(false)}>
        <p className="muted">Відповіді: {exam.answered_count} із {exam.total_questions}</p>
        <div className="question-grid exam-grid">
          {exam.slots.map(slot => {
            const state = slot.feedback ? slot.feedback.correct ? 0 : 3 : undefined;
            const label = slot.feedback ? slot.feedback.correct ? 'правильно' : 'неправильно' : skipped.includes(slot.position) ? 'пропущено' : 'без відповіді';
            return <button key={slot.attempt_id} data-state={state} aria-current={position === slot.position ? 'step' : undefined} aria-label={`Запитання ${slot.position}: ${label}`} className={`${state !== undefined ? `status-${state}` : skipped.includes(slot.position) ? 'skipped' : ''} ${position === slot.position ? 'current' : ''}`} onClick={() => move(slot.position)}>
            {slot.position}
            {(slot.feedback || skipped.includes(slot.position)) && <span className="grid-mark" aria-hidden="true">{slot.feedback ? slot.feedback.correct ? '✓' : '×' : '•'}</span>}
          </button>; })}
        </div>
        <p className="note grid-legend">{'✓ Правильно \u00a0 × Неправильно \u00a0 • Пропущено. Без позначки — без відповіді.'}</p>
        {skipped.length > 0 && <button className="primary full-width" onClick={() => move(skipped[0])}>До пропущеного №{skipped[0]}</button>}
      </Modal>}
      {abandon && <Modal title="Перервати іспит?" showClose={false} close={() => {
        if (!busy)
          setAbandon(false);
      }}>
        <p>Іспит завершиться, а поточний результат збережеться. Почати цей іспит знову буде неможливо.</p>
        <div className="modal-actions">
          <button autoFocus className="secondary" disabled={busy} onClick={() => setAbandon(false)}>Продовжити іспит</button>
          <button className="danger" disabled={busy} onClick={() => void abandonExam()}>
            {busy ? 'Завершуємо…' : 'Перервати'}
          </button>
        </div>
      </Modal>}
    </main>
  </Navigation.Provider>;
}
