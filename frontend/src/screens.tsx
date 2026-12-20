import { useEffect, useState } from 'react';
import { Link, Navigate, useNavigate, useParams } from 'react-router';
import { examPath, getExam, request, type Exam, type Review, type Session } from './api';
import { clearHints } from './hints';
import { Answers, ErrorNotice, Loading, Media, Page, errorText, useResource } from './components';
import car from '../../assets/logo.svg';
export function Home() {
  const { data: session, error, retry } = useResource(() => request<Session>('/session'), 'session');
  const [pending, setPending] = useState(false);
  const [startError, setStartError] = useState('');
  const navigate = useNavigate();
  useEffect(() => { if (session?.last_ended_exam_id) clearHints(session.last_ended_exam_id); }, [session?.last_ended_exam_id]);
  async function start() {
    if (session?.active_exam_id) {
      navigate(examPath(session.active_exam_id));
      return;
    }
    setPending(true);
    setStartError('');
    try {
      const exam = await request<Exam>('/exams', 'POST');
      navigate(examPath(exam.id));
    }
    catch (e) {
      setStartError(errorText(e));
      setPending(false);
    }
  }
  return <Page className="home">
    <div className="eyebrow page-label">ВАШ ШЛЯХ ДО ВПЕВНЕНОГО ВОДІННЯ</div>
    <section className="hero card">
      <div className="hero-art" aria-hidden="true">
        <img src={car} alt="" />
      </div>
      <div className="eyebrow">ПРОБНИЙ ТЕОРЕТИЧНИЙ ІСПИТ</div>
      <h1>Перевірте<br className="desktop-break" /> знання ПДР</h1>
      <p className="hero-description">Потренуйтеся перед справжнім іспитом.<br /> Дізнайтеся, що вже знаєте, а що варто повторити.</p>
      <div className="stats">
        <div>
          <strong>20</strong>
          <span>запитань</span>
        </div>
        <div>
          <strong>20 <small>хв</small>
          </strong>
          <span>на іспит</span>
        </div>
        <div>
          <strong>2</strong>
          <span>допустимі помилки</span>
        </div>
      </div>
      {error ? <ErrorNotice message={error} retry={retry} /> : <button className="primary home-start" disabled={!session || pending} onClick={start}>
        {pending ? 'Відкриваємо іспит…' : session?.active_exam_id ? 'Продовжити іспит' : 'Почати іспит'}
        <span aria-hidden="true">→</span>
      </button>}
      {startError && <ErrorNotice message={startError} />}
      {session?.last_ended_exam_id && <Link className="last-result" to={`${examPath(session.last_ended_exam_id)}/result`}>Останній результат →</Link>}
      <p className="small guest-note">Без реєстрації. Просто ви та запитання.</p>
    </section>
    <section className="card topics-teaser">
      <div className="book-icon" aria-hidden="true">▤</div>
      <div>
        <h2>Навчання за темами</h2>
        <p>Розбирайте запитання у своєму темпі<br className="desktop-break" /> та стежте за прогресом.</p>
        {session?.active_exam_id ? <p className="small">Вхід буде доступний після завершення іспиту.</p> : <Link className="text-link" to="/sign-in">Увійти для навчання <span aria-hidden="true">→</span>
        </Link>}
      </div>
    </section>
    <p className="home-footer">Крок за кроком — до впевненості на дорозі.</p>
  </Page>;
}
const reasons = { complete: 'Ви відповіли на всі запитання.', third_mistake: 'Іспит завершено після третьої помилки.', expired: 'Час іспиту вичерпано.', abandoned: 'Ви перервали іспит.' };
export function Result() {
  const { id = '' } = useParams();
  const { data, error, retry } = useResource(async () => {
    const exam = await getExam(id); if (exam.state === 'active')
      return { exam, review: undefined }; clearHints(id); return { exam, review: await request<Review>(`/exams/${encodeURIComponent(id)}/review`) };
  }, id);
  const [pending, setPending] = useState(false);
  const [startError, setStartError] = useState('');
  const navigate = useNavigate();
  if (data?.exam.state === 'active')
    return <Navigate to={examPath(id)} replace />;
  async function start() {
    setPending(true); try {
      const exam = await request<Exam>('/exams', 'POST');
      navigate(examPath(exam.id));
    }
      catch (e) {
        setStartError(errorText(e));
        setPending(false);
      }
  }
  return <Page>
    {error ? <ErrorNotice message={error} retry={retry} /> : !data ? <Loading /> : <section className="card result-card">
      <div className={`outcome-symbol ${data.exam.state === 'passed' ? 'passed' : ''}`} aria-hidden="true">
        {data.exam.state === 'passed' ? '✓' : data.exam.state === 'abandoned' ? 'Ⅱ' : '×'}
      </div>
      <div className="eyebrow">РЕЗУЛЬТАТ ІСПИТУ</div>
      <h1>
        {data.exam.state === 'passed' ? 'Іспит складено' : data.exam.state === 'abandoned' ? 'Іспит перервано' : 'Іспит не складено'}
      </h1>
      <p className="muted">
        {data.exam.end_reason && reasons[data.exam.end_reason]}
      </p>
      <div className="stats result-stats">
        <div>
          <strong>
            {data.exam.correct_count}
            <small> / {data.exam.total_questions}
            </small>
          </strong>
          <span>правильно</span>
        </div>
        <div>
          <strong>
            {data.exam.wrong_count}
          </strong>
          <span>помилки</span>
        </div>
        <div>
          <strong>
            {data.exam.total_questions - data.exam.answered_count}
          </strong>
          <span>без відповіді</span>
        </div>
      </div>
      <Link className="primary full-width" to={`${examPath(id)}/review`}>Переглянути відповіді ({data.review?.items.length ?? 0})</Link>
      <button className="secondary full-width" disabled={pending} onClick={() => void start()}>
        {pending ? 'Відкриваємо…' : 'Новий іспит'}
      </button>
      <Link className="text-link" to="/">На головну</Link>
      {startError && <ErrorNotice message={startError} />}
      <div className="result-note">
        <p>Продовжуйте вчитися у своєму темпі.</p>
        <Link className="text-link" to="/sign-in">Увійти для навчання за темами →</Link>
      </div>
    </section>}
  </Page>;
}
export function ReviewScreen() {
  const { id = '' } = useParams();
  const { data, error, retry } = useResource(async () => { const exam = await getExam(id); return { exam, review: exam.state === 'active' ? undefined : await request<Review>(`/exams/${encodeURIComponent(id)}/review`) }; }, id);
  if (data?.exam.state === 'active')
    return <Navigate to={examPath(id)} replace />;
  return <Page className="review-page">
    <Link className="back-link" to={`${examPath(id)}/result`}>← До результату</Link>
    <h1>Перегляд відповідей</h1>
    <p className="muted review-intro">Запитання з помилками та відповіді, у яких ви не були впевнені.</p>
    {error ? <ErrorNotice message={error} retry={retry} /> : !data ? <Loading /> : !data.review?.items.length ? <section className="card empty-state">
      <h2>Немає запитань для повторення</h2>
      <p>Серед збережених відповідей немає помилок або позначок невпевненості.</p>
    </section> : data.review.items.map(item => <article className="card review-card" key={item.position}>
      <div className="eyebrow">ЗАПИТАННЯ {item.position} / {data.exam.total_questions}
      </div>
      <div className="badges">
        {!item.feedback.correct && <span className="badge mistake">× Помилка</span>}{item.feedback.unsure && <span className="badge uncertain">? Не впевнений(-а)</span>}
      </div>
      <h2 className="question-prompt">
        {item.question.prompt}
      </h2>
      <Media images={item.question.images} />
      <Answers question={item.question} feedback={item.feedback} />
    </article>)}
  </Page>;
}
export function SignInDeferred() {
  const { data, error, retry } = useResource(() => request<Session>('/session'), 'session');
  return <Page>
    <Link className="back-link" to="/">← На головну</Link>
    <section className="card notice-card">
      <h1>
        {data?.active_exam_id ? 'Спершу завершіть іспит' : 'Навчання за темами'}
      </h1>
      {error ? <ErrorNotice message={error} retry={retry} /> : !data ? <Loading /> : data.active_exam_id ? <>
        <p>Вхід буде доступний після завершення гостьового іспиту.</p>
        <Link className="primary" to={examPath(data.active_exam_id)}>Продовжити іспит</Link>
      </> : <>
        <p>Вхід і навчання за темами ще готуються. Уже можна пройти пробний іспит без облікового запису.</p>
        <Link className="primary" to="/">До пробного іспиту</Link>
      </>}
    </section>
  </Page>;
}
