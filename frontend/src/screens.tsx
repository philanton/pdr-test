import { useEffect, useState } from 'react';
import { Link, Navigate, useNavigate, useParams } from 'react-router';
import { examPath, getExam, request, type Exam, type Review, type Session } from './api';
import { clearHints } from './hints';
import { ErrorNotice, Loading, Media, Page, errorText, useResource } from './components';
import car from '../../assets/logo.svg';

export function Home() {
  const { data: session, error, retry } = useResource(() => request<Session>('/session'), 'session');
  const [pending, setPending] = useState(false);
  const [startError, setStartError] = useState('');
  const navigate = useNavigate();
  useEffect(() => { if (session?.last_ended_exam_id) clearHints(session.last_ended_exam_id); }, [session?.last_ended_exam_id]);
  async function start() {
    if (session?.active_exam_id) { navigate(examPath(session.active_exam_id)); return; }
    setPending(true); setStartError('');
    try { const exam = await request<Exam>('/exams', 'POST'); navigate(examPath(exam.id)); }
    catch (e) { setStartError(errorText(e)); setPending(false); }
  }
  return <Page className="home">
    <section className="card hero home-hero" aria-labelledby="home-title">
      <div className="home-intro">
        <div>
          <p className="eyebrow">ПРОБНИЙ ТЕОРЕТИЧНИЙ ІСПИТ</p>
          <h1 id="home-title">Перевірте знання ПДР</h1>
          <p>Спробуйте свої сили у форматі іспиту. Після кожної відповіді ви одразу побачите правильний варіант.</p>
        </div>
        <div className="brand-plate" aria-hidden="true"><img src={car} width="96" height="60" alt="" /></div>
      </div>
      <div className="stats">
        <div><strong>20</strong><span className="stat-label">запитань</span></div>
        <div><strong>20 хв</strong><span className="stat-label">на іспит</span></div>
        <div><strong>2</strong><span className="stat-label">дозволені помилки</span></div>
      </div>
      {error ? <ErrorNotice message={error} retry={retry} /> : <div className="home-actions">
        <button className="primary" disabled={!session || pending} onClick={start}>
          {pending ? 'Відкриваємо іспит…' : session?.active_exam_id ? 'Продовжити іспит' : 'Почати іспит'}
        </button>
        {session?.last_ended_exam_id && <Link className="button" to={`${examPath(session.last_ended_exam_id)}/result`}>Останній результат</Link>}
      </div>}
      {startError && <ErrorNotice message={startError} />}
      <p className="home-guest">{session?.active_exam_id ? 'Ваш іспит ще триває.' : 'Обліковий запис не потрібен.'}</p>
    </section>
    <section className="card practice-card" aria-labelledby="learn-title">
      <div><h2 id="learn-title">Навчання за темами</h2><p className="muted">Тренування без таймера доступні після входу.</p></div>
      {session?.active_exam_id ? <p className="note">Вхід доступний після завершення іспиту.</p> : <Link className="button" to="/sign-in">Увійти або зареєструватися</Link>}
    </section>
  </Page>;
}

const reasons = {
  complete: 'Ви відповіли на всі 20 запитань.',
  third_mistake: 'Іспит завершено після третьої помилки.',
  expired: 'Час вичерпано.',
  abandoned: 'Ви перервали іспит. Збережено відповіді, які ви встигли подати.',
};
export function Result() {
  const { id = '' } = useParams();
  const { data, error, retry } = useResource(async () => {
    const exam = await getExam(id);
    if (exam.state === 'active') return { exam, review: undefined };
    clearHints(id);
    return { exam, review: await request<Review>(`/exams/${encodeURIComponent(id)}/review`) };
  }, id);
  const [pending, setPending] = useState(false);
  const [startError, setStartError] = useState('');
  const navigate = useNavigate();
  if (data?.exam.state === 'active') return <Navigate to={examPath(id)} replace />;
  async function start() {
    setPending(true);
    try { const exam = await request<Exam>('/exams', 'POST'); navigate(examPath(exam.id)); }
    catch (e) { setStartError(errorText(e)); setPending(false); }
  }
  return <Page>
    {error ? <ErrorNotice message={error} retry={retry} /> : !data ? <Loading /> : <>
      <section className="card hero result-card">
        <p className="eyebrow">РЕЗУЛЬТАТ ІСПИТУ</p>
        <h1>{data.exam.state === 'passed' ? 'Іспит складено' : data.exam.state === 'abandoned' ? 'Іспит перервано' : 'Іспит не складено'}</h1>
        <p>{data.exam.end_reason && reasons[data.exam.end_reason]}</p>
        <div className="scores result-stats">
          <div><strong>{`${data.exam.correct_count} / ${data.exam.total_questions}`}</strong><span className="stat-label">правильних</span></div>
          <div><strong>{data.exam.wrong_count}</strong><span className="stat-label">помилок</span></div>
          <div><strong>{data.exam.total_questions - data.exam.answered_count}</strong><span className="stat-label">без відповіді</span></div>
        </div>
        <Link className="button primary" to={`${examPath(id)}/review`}>{`Переглянути відповіді (${data.review?.items.length ?? 0})`}</Link>
      </section>
      <section className="card result-actions">
        <div className="actions">
          <Link className="button" to="/">На головну</Link>
          <button disabled={pending} onClick={() => void start()}>{pending ? 'Відкриваємо…' : 'Почати новий іспит'}</button>
        </div>
        <hr className="review-divider" />
        <Link className="button" to="/sign-in">Створити обліковий запис</Link>
        {startError && <ErrorNotice message={startError} />}
      </section>
    </>}
  </Page>;
}

export function ReviewScreen() {
  const { id = '' } = useParams();
  const { data, error, retry } = useResource(async () => {
    const exam = await getExam(id);
    return { exam, review: exam.state === 'active' ? undefined : await request<Review>(`/exams/${encodeURIComponent(id)}/review`) };
  }, id);
  if (data?.exam.state === 'active') return <Navigate to={examPath(id)} replace />;
  return <Page className="review-page">
    <section className="card review-intro">
      <p className="eyebrow">РОБОТА НАД ПОМИЛКАМИ</p>
      <h1>Перегляд відповідей</h1>
      <p>Тут є помилки й відповіді, у яких ви не були впевнені. Якщо є обидві позначки, запитання з’явиться лише один раз.</p>
      <Link className="button" to={`${examPath(id)}/result`}>Назад до результату</Link>
    </section>
    {error ? <ErrorNotice message={error} retry={retry} /> : !data ? <Loading /> : !data.review?.items.length ?
      <p className="notice empty-state">Немає помилок або невпевнених відповідей для перегляду.</p> :
      data.review.items.map(item => <article className="card review-card" key={item.position}>
        <p className="eyebrow">ЗАПИТАННЯ {item.position}</p>
        {!item.feedback.correct && <span className="chip">Помилка</span>}
        {item.feedback.unsure && <span className="chip unsure-chip">Не впевнений(-а)</span>}
        <h2>{item.question.prompt}</h2>
        <Media images={item.question.images} interactive={false} />
        <p><strong>Ваша відповідь:</strong> {item.question.options.find(option => option.position === item.feedback.answer_position)?.text}</p>
        <p><strong>Правильна відповідь:</strong> {item.question.options.find(option => option.position === item.feedback.correct_answer_position)?.text}</p>
      </article>)}
  </Page>;
}

export function SignInDeferred() {
  const { data, error, retry } = useResource(() => request<Session>('/session'), 'session');
  return <Page>
    <Link className="button quiet back-link" to="/">На головну</Link>
    <section className="card notice-card">
      <h1>{data?.active_exam_id ? 'Спершу завершіть іспит' : 'Навчання за темами'}</h1>
      {error ? <ErrorNotice message={error} retry={retry} /> : !data ? <Loading /> : data.active_exam_id ? <>
        <p>Вхід буде доступний після завершення гостьового іспиту.</p>
        <Link className="button primary" to={examPath(data.active_exam_id)}>Продовжити іспит</Link>
      </> : <>
        <p>Вхід і навчання за темами ще готуються. Уже можна пройти пробний іспит без облікового запису.</p>
        <Link className="button primary" to="/">До пробного іспиту</Link>
      </>}
    </section>
  </Page>;
}
