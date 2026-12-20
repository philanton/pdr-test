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
    <section className="question-card card">
      <div className="eyebrow">ЗАПИТАННЯ {position} / {exam.total_questions}
      </div>
      <h1 ref={heading} tabIndex={-1} className="question-prompt">
        {slot.question.prompt}
      </h1>
      <Media images={slot.question.images} />
      <Answers question={slot.question} feedback={slot.feedback} selected={selected} select={setSelected} disabled={busy || remaining === 0 || !!retryPayload} />
      {slot.feedback ? <div className={`feedback ${slot.feedback.correct ? 'success' : 'failure'}`} role="status">
        <strong>
          {slot.feedback.correct ? '✓ Правильно' : '× Неправильно'}
        </strong>
        <p>
          {slot.feedback.correct ? 'Відповідь збережено. Рухаємося далі.' : 'Правильну відповідь позначено вище.'}
        </p>
        {slot.feedback.unsure && <p className="flagged">Позначено для повторення</p>}
      </div> : <label className="unsure">
        <input type="checkbox" checked={unsure} onChange={e => setUnsure(e.target.checked)} disabled={busy || !!retryPayload || remaining === 0} />
        <span>
          <strong>Не впевнений(-а)</strong>
          <span className="small">Зберегти запитання для повторення</span>
        </span>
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
      <button className="text-button" disabled={busy} onClick={() => nav.next(!answered)}>
        {answered ? 'Далі →' : 'Пропустити'}
      </button>
      <button className="primary" disabled={!canAnswer || answered || busy} onClick={answer}>
        {busy ? 'Зберігаємо…' : 'Відповісти'}
      </button>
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
      <div className="exam-progress">
        <div>
          <span>Відповіді <strong>
            {exam.answered_count} / {exam.total_questions}
          </strong>
          </span>
          <span>Помилки <strong>
            {exam.wrong_count} / 2</strong>
          </span>
        </div>
        <progress value={exam.answered_count} max={exam.total_questions} aria-label="Прогрес іспиту" />
      </div>
      <div className="question-toolbar">
        <span>Пробний іспит</span>
        <button className="secondary grid-trigger" disabled={busy} onClick={() => setGrid(true)}>
          <span aria-hidden="true">▦</span> Усі запитання</button>
      </div>
      {expired && <div className="checking" role="status">
        <strong>Перевіряємо результат</strong>
        <p>Час вичерпано. Очікуємо підтвердження сервера.{error && ' Перевірте підключення — повторимо запит після відновлення зв’язку.'}
        </p>
      </div>}
      {error && <ErrorNotice message={error} retry={() => void refresh()} />}
      <QuestionForm key={`${id}:${position}`} exam={exam} position={position} remaining={remaining} busy={busy} submit={submit} error={writeError} />
      <button className="text-button abandon-link" disabled={busy || expired} onClick={() => setAbandon(true)}>Перервати іспит</button>
      {grid && <Modal title="Усі запитання" sheet close={() => setGrid(false)}>
        <p className="muted">Оберіть номер, щоб перейти до запитання.</p>
        <div className="question-grid">
          {exam.slots.map(slot => <button key={slot.attempt_id} aria-current={position === slot.position ? 'step' : undefined} aria-label={`Запитання ${slot.position}: ${slot.feedback ? 'відповідь збережено' : skipped.includes(slot.position) ? 'пропущено' : 'без відповіді'}`} className={`${slot.feedback ? 'answered' : skipped.includes(slot.position) ? 'skipped' : ''} ${position === slot.position ? 'current' : ''}`} onClick={() => move(slot.position)}>
            {slot.position}
            <span aria-hidden="true">
              {slot.feedback ? '✓' : skipped.includes(slot.position) ? '·' : ''}
            </span>
          </button>)}
        </div>
        <div className="grid-legend">
          <span>✓ Відповідь збережено</span>
          <span>· Пропущено</span>
        </div>
        {skipped.length > 0 && <button className="secondary full-width" onClick={() => move(skipped[0])}>До першого пропущеного ({skipped[0]})</button>}
        <button className="text-button full-width" onClick={() => setGrid(false)}>Закрити</button>
      </Modal>}
      {abandon && <Modal title="Перервати іспит?" close={() => {
        if (!busy)
          setAbandon(false);
      }}>
        <p>Збережені відповіді залишаться в результаті. Продовжити цей іспит буде неможливо.</p>
        <div className="modal-actions">
          <button autoFocus className="primary" disabled={busy} onClick={() => setAbandon(false)}>Продовжити іспит</button>
          <button className="danger" disabled={busy} onClick={() => void abandonExam()}>
            {busy ? 'Завершуємо…' : 'Перервати'}
          </button>
        </div>
      </Modal>}
    </main>
  </Navigation.Provider>;
}
