import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Link, useLocation } from 'react-router';
import type { Feedback, Image, Question } from './api';
import { useSession } from './session';
import car from '../../assets/logo.svg';
const letters = ['А', 'Б', 'В', 'Г', 'Д'];
export const errorText = (e: unknown) => e instanceof Error ? e.message : 'Не вдалося завантажити дані. Спробуйте ще раз.';
export function ErrorNotice({ message, retry }: {
  message: string;
  retry?: () => void;
}) {
  return <div className="error-notice" role="alert">
    <p>
      {message}
    </p>
    {retry && <button className="text-button" onClick={retry}>Спробувати ще раз</button>}
  </div>;
}
export function Loading() { return <p className="loading" role="status">Завантажуємо…</p>; }
export function useResource<T>(load: () => Promise<T>, key: string) {
  const [data, setData] = useState<T>();
  const [error, setError] = useState('');
  const [version, setVersion] = useState(0);
  useEffect(() => {
    let alive = true;
    setData(undefined);
    setError('');
    load().then(value => {
      if (alive)
        setData(value);
    }).catch(e => {
      if (alive)
        setError(errorText(e));
    });
    return () => { alive = false; };
    // The route key and explicit retry own this request's lifecycle.
    // load is intentionally supplied inline by the screen.
  }, [key, version]);
  return { data, error, retry: () => setVersion(v => v + 1) };
}
export function Modal({ title, children, close, sheet = false, showClose = true, image = false }: {
  title: string;
  children: ReactNode;
  close: () => void;
  sheet?: boolean;
  showClose?: boolean;
  image?: boolean;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const closeRef = useRef(close);
  closeRef.current = close;
  useEffect(() => {
    const element = ref.current!;
    const previous = document.activeElement as HTMLElement | null;
    element.showModal();
    return () => { element.close(); previous?.focus(); };
  }, []);
  return <dialog ref={ref} className={sheet ? 'modal sheet' : image ? 'modal image-dialog' : 'modal'} aria-labelledby="dialog-title" onCancel={e => { e.preventDefault(); closeRef.current(); }} onClick={e => {
    if (e.target === e.currentTarget)
      close();
  }}>
    <div className="dialog-content">
      {showClose ? <div className="dialog-heading">
        <h2 id="dialog-title">{title}</h2>
        <button onClick={close} aria-label="Закрити">Закрити</button>
      </div> : <h2 id="dialog-title">{title}</h2>}
      {children}
    </div>
  </dialog>;
}
export function Header({ remaining }: {
  remaining?: number;
}) {
  const [open, setOpen] = useState(false);
  const menu = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const location = useLocation();
  const {session} = useSession();
  const setup = location.pathname === '/sign-in' || location.pathname === '/account/email';
  useEffect(() => { setOpen(false); }, [location.pathname]);
  useEffect(() => {
    if (!open)
      return;
    const click = (e: PointerEvent) => {
      if (!menu.current?.contains(e.target as Node))
        setOpen(false);
    };
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOpen(false);
        trigger.current?.focus();
      }
    };
    document.addEventListener('pointerdown', click);
    document.addEventListener('keydown', key);
    return () => { document.removeEventListener('pointerdown', click); document.removeEventListener('keydown', key); };
  }, [open]);
  return <header className="header">
    <div className="header-inner">
      {remaining === undefined ? <Link className="brand" to="/" aria-label="ПДР Тест — головна">
        <img src={car} alt="" />ПДР Тест</Link> : <span className="brand">
        <img src={car} alt="" />ПДР Тест</span>}
      <span className="head-note">Тренажер теоретичного іспиту</span>
      {remaining !== undefined ? <div className={`timer ${remaining < 120 ? 'warning' : ''}`} aria-label={`Залишилось ${Math.floor(remaining / 60)} хвилин ${remaining % 60} секунд`}>
        {String(Math.floor(remaining / 60)).padStart(2, '0')}:{String(remaining % 60).padStart(2, '0')}
      </div> : setup ? null : <div className="menu-wrap" ref={menu}>
        <button ref={trigger} className="menu-trigger" aria-label="Меню" aria-expanded={open} aria-controls="navigation" onClick={() => setOpen(!open)}>
          <span className="nav-icon" aria-hidden="true"><i /><i /><i /></span>
          <span className="menu-label">Меню</span>
        </button>
        {open && <nav id="navigation" className="menu" aria-label="Основна навігація">
          <Link aria-current={location.pathname === '/' ? 'page' : undefined} to="/">Головна</Link>
          {session?.kind === 'account' ? <>
            <Link aria-current={location.pathname.startsWith('/topics')?'page':undefined} to="/topics">Навчання за темами</Link>
            <Link aria-current={location.pathname.startsWith('/account')?'page':undefined} to="/account">Обліковий запис</Link>
          </> : <Link to="/sign-in">Увійти або зареєструватися</Link>}
        </nav>}
      </div>}
    </div>
  </header>;
}
export function Page({ children, className = '' }: {
  children: ReactNode;
  className?: string;
}) {
  return <>
    <Header />
    <main id="main" className={`container ${className}`}>
      {children}
    </main>
  </>;
}
function Illustration({ image }: { image: Image }) {
  const [shape, setShape] = useState('wide');
  return <img src={image.url} alt={image.alt ?? 'Ілюстрація до запитання'} data-shape={shape}
    onLoad={event => { const image = event.currentTarget; setShape(image.naturalWidth / image.naturalHeight > 6 ? 'strip' : image.naturalWidth < image.naturalHeight ? 'portrait' : 'wide'); }} />;
}
export function Media({ images, interactive = true }: { images: Image[]; interactive?: boolean }) {
  const [enlarged, setEnlarged] = useState<{ image: Image; number: number }>();
  if (!images.length) return null;
  return <>
    <div className={`question-media pictures ${images.length > 1 ? 'two' : ''}`}>
      {images.map((image, index) => interactive ?
        <button key={image.id} className="image-button picture" aria-label={`Збільшити зображення ${index + 1}`} onClick={() => setEnlarged({ image, number: index + 1 })}>
          <Illustration image={image} /><span aria-hidden="true">+</span>
        </button> : <div key={image.id} className="picture"><Illustration image={image} /></div>)}
    </div>
    {enlarged && <Modal title={`Зображення ${enlarged.number}`} image close={() => setEnlarged(undefined)}>
      <img className="enlarged-image" src={enlarged.image.url} alt={enlarged.image.alt ?? 'Ілюстрація до запитання'} />
    </Modal>}
  </>;
}
export function Answers({ question, feedback, selected, select, disabled = false }: {
  question: Question;
  feedback?: Feedback | null;
  selected?: number;
  select?: (n: number) => void;
  disabled?: boolean;
}) {
  return <fieldset className="answers" disabled={!!feedback || disabled}>
    <legend className="sr-only">Оберіть відповідь</legend>
    {question.options.map(option => {
      const correct = feedback?.correct_answer_position === option.position;
      const chosen = (feedback?.answer_position ?? selected) === option.position;
      const wrong = !!feedback && chosen && !correct;
      return <label key={option.position} className={`answer choice ${chosen ? 'selected' : ''} ${correct ? 'correct' : ''} ${wrong ? 'wrong' : ''}`}>
        <input type="radio" name={`answer-${question.id}`} checked={chosen} onChange={() => select?.(option.position)} />
        <span className="letter" aria-hidden="true">
          {letters[option.position - 1] ?? option.position}
        </span>
        <span className="answer-text">
          {option.text}{feedback && (correct || chosen) && <span className="answer-state">
            {correct ? '✓ Правильна відповідь' : '× Ваша відповідь'}
          </span>}
        </span>
      </label>;
    })}
  </fieldset>;
}
