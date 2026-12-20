import { StrictMode, useEffect } from 'react';
import { createRoot } from 'react-dom/client';
import { BrowserRouter, Link, Route, Routes, useLocation } from 'react-router';
import { Page } from './components';
import { ExamScreen } from './exam';
import { Home, Result, ReviewScreen, SignInDeferred } from './screens';
import './styles.css';
function RouteAnnouncements() {
  const { pathname } = useLocation();
  useEffect(() => { window.scrollTo(0, 0); document.title = pathname.endsWith('/review') ? 'Перегляд відповідей — ПДР Тест' : pathname.endsWith('/result') ? 'Результат іспиту — ПДР Тест' : pathname.startsWith('/exams/') ? 'Пробний іспит — ПДР Тест' : 'ПДР Тест — пробний іспит'; }, [pathname]);
  return null;
}
function App() {
  return <BrowserRouter>
    <a className="skip-link" href="#main">До вмісту</a>
    <RouteAnnouncements />
    <Routes>
      <Route path="/" element={<Home />} />
      <Route path="/sign-in" element={<SignInDeferred />} />
      <Route path="/exams/:id" element={<ExamScreen />} />
      <Route path="/exams/:id/result" element={<Result />} />
      <Route path="/exams/:id/review" element={<ReviewScreen />} />
      <Route path="*" element={<Page>
        <h1>Сторінку не знайдено</h1>
        <Link to="/">На головну</Link>
      </Page>} />
    </Routes>
  </BrowserRouter>;
}
createRoot(document.getElementById('root')!).render(<StrictMode>
  <App />
</StrictMode>);
