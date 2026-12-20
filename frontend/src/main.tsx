import { StrictMode, useEffect } from 'react';
import { createRoot } from 'react-dom/client';
import { BrowserRouter, Link, Route, Routes, useLocation } from 'react-router';
import { Page } from './components';
import { ExamScreen } from './exam';
import { Home, Result, ReviewScreen } from './screens';
import { SessionProvider } from './session';
import { AccountRequired, EmailSignIn, AccountScreen, TopicsScreen, PracticeScreen } from './learner';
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
    <SessionProvider><Routes>
      <Route path="/" element={<Home />} />
      <Route path="/sign-in" element={<EmailSignIn />} />
      <Route path="/account" element={<AccountRequired><AccountScreen/></AccountRequired>}/>
      <Route path="/account/email" element={<AccountRequired><EmailSignIn link/></AccountRequired>}/>
      <Route path="/topics" element={<AccountRequired><TopicsScreen/></AccountRequired>}/>
      <Route path="/topics/:topicId" element={<AccountRequired><PracticeScreen/></AccountRequired>}/>
      <Route path="/topics/:topicId/questions/:questionId" element={<AccountRequired><PracticeScreen/></AccountRequired>}/>
      <Route path="/exams/:id" element={<ExamScreen />} />
      <Route path="/exams/:id/result" element={<Result />} />
      <Route path="/exams/:id/review" element={<ReviewScreen />} />
      <Route path="*" element={<Page>
        <h1>Сторінку не знайдено</h1>
        <Link to="/">На головну</Link>
      </Page>} />
    </Routes></SessionProvider>
  </BrowserRouter>;
}
createRoot(document.getElementById('root')!).render(<StrictMode>
  <App />
</StrictMode>);
