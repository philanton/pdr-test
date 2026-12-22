# PDR Test product design

**V1 UI baseline.** This specification captures the agreed clickable design for [issue #4](https://github.com/philanton/pdr-test/issues/4). The [architecture](architecture.md) owns persistence and API semantics. The UI is in Ukrainian; example labels below set the hierarchy and tone. Demo accounts, fixed codes, seeded progress, and sample questions illustrate states only. Do not ship them as production behavior or publish official question-bank material while clearance is pending.

## Visual baseline

| Element | Treatment |
| --- | --- |
| Overall | Calm, focused, slightly more serious than playful. Light, static blue-and-yellow palette. Never recolor the interface between questions. No decorative emoji or prototype-facing copy. |
| Colors | Canvas `#F3F7FC`; white cards; ink `#132C4C`; muted text `#486178`; borders `#D6E2EE`; primary blue `#164D88`, active/focus blue `#103E71`; pale blue `#E9F2FD`; yellow accent `#F3C84E`, pale yellow `#FFF1C5`. Reserve red/green treatments for states rather than decoration. |
| Type and spacing | System sans, 16 px body with about 1.55 line height; 14 px supporting labels; bold compact headings. Main content and header inner column max 760 px, 24 px side padding; at ≤540 px use 15 px. Topic index max 668 px, sign-in max 480 px, Account max 600 px. Rounded white cards, subtle borders, strong blue primary buttons; minimum 44 px targets. |
| Brand | Use [the original car](../assets/logo.svg) beside «ПДР Тест» at about 32 × 20 px. Solid asymmetrical blue body, yellow wheels separated from the body by negative space. [Graduation](../assets/logo-graduation.svg) and [holiday](../assets/logo-holiday.svg) are alternate assets only; the reviewed UI uses the original. Do not swap them in automatically. |

## Shell and navigation

- Sticky white header, logo left, compact menu right. Use a hamburger icon on phones and icon + «Меню» on wider screens. Open a white, right-aligned popover; highlight the current area. Close on selection, outside click, or Escape; return focus to the trigger when dismissed with Escape.
- Guest menu: «Головна», «Увійти або зареєструватися». Signed-in menu: «Головна», «Навчання за темами», «Обліковий запис». No second learning card on signed-in Home.
- During an active exam, replace navigation with the countdown and leave only exam controls and explicit abandonment. Sign-in and identity setup screens have explicit back/cancel links, not the global menu. Practice retains an explicit «До списку тем» route.
- Use selected, correct, wrong, skipped and current states that can be distinguished without color. Use visible focus, labeled fields and controls, keyboard-operable grids, and modal focus management. Leave room for the fixed question footer and mobile safe area so it cannot cover the content.

## Screen map

| Screen | From top to bottom |
| --- | --- |
| Guest Home | Yellow-top hero: «ПРОБНИЙ ТЕОРЕТИЧНИЙ ІСПИТ», «Перевірте знання ПДР», short description, three tiles (20 questions, 20 minutes, 2 allowed mistakes), blue «Почати іспит» or «Продовжити іспит». Show «Останній результат» when the current owner has an available result. Small note says no account needed. Below: quieter «Навчання за темами» teaser and sign-in action; if a guest exam is active, explain that sign-in is available after it ends. |
| Signed-in Home | Same exam-first hero and start/resume/result actions. No guest note when inactive and no learning card. Topics and Account stay in the menu. |
| Sign-in | Centered white card with thin yellow top edge and «На головну». Heading «Увійти до ПДР Тесту», one sentence about tracking progress, full-width «Продовжити з Google», divider «або електронною поштою», labeled email and blue «Отримати код». The code screen shows the destination email, six-digit numeric input, primary confirmation, edit address and resend with a cooldown; show errors by the form, allow correction and retry. Successful sign-in always opens signed-in Home, including when the learner started from Topics. While a guest exam is active, show «Спершу завершіть іспит» and a resume action instead of offering sign-in. |
| Active exam | Header timer → answered/mistake counts → thin blue completion bar → «Усі запитання» → numbered prompt/images/choices → uncertainty or feedback → quiet «Перервати іспит» → fixed bottom controls. |
| Exam result | Outcome heading («Іспит складено», «Іспит не складено» or «Іспит перервано»), one line explaining why it ended, then correct out of 20 / wrong / unanswered. Primary «Переглянути відповіді (N)», then home/new-exam actions. Guests can sign in after the exam. |
| Exam review | Back to result, then one card per submitted wrong **or** unsure answer in exam order. Show prompt and images, original question number, the chosen and correct options, and applicable «Помилка» / «Не впевнений(-а)» badges. A wrong-and-unsure answer appears once; skipped questions do not appear. Explain when there is nothing to review. |
| Topics | «На головну», «Навчання за темами», pale-blue «Загальний прогрес» card with answered/total and tappable summary bar. Below «Оберіть тему»: compact rows with topic title, question count and its own tappable bar. The title/count area opens the topic at the first never-answered question in topic order, or at question 1 if all have a result. Tapping the bar opens its legend instead. |
| Topic question | «До списку тем», topic title, thinner topic progress bar, «Усі запитання», then the same question layout and bottom controls as the exam. No timer, mistake limit or score panel. Show a notice instead of a question if the topic is empty. |
| Account | Centered «Обліковий запис» card. Under «Способи входу», separate email and Google rows show the linked address or «Не підключено». Offer «Додати пошту» or «Підключити Google» only for the missing method. Put a visible «Вийти» below. No disconnect controls in v1. |

On larger Home layouts, place the car illustration in a softly rotated pale-yellow square at the right of the hero. On phones, omit that decoration, stack the content, and make primary Home actions full-width. Keep the three exam stats compact.

## Shared question layout

1. Show «ЗАПИТАННЯ N / M», then the full prompt as a wrapping heading. Never truncate long prompts or answer text.
2. Omit the media area if there is no image. Fit wide and tall images without cropping; show a pair side by side where room allows. Tapping a thumbnail opens a larger image with «Закрити». Keep the text and the controls usable with a tall image and long answer options. Check at least four fixtures: short text only, wide diagram, tall diagram with long copy, and paired diagrams.
3. Stack radio choices as full-width rounded rows labeled А, Б, В, Г, Д as applicable. Selecting is not submitting; mark selection clearly and enable «Відповісти». Include an optional checkbox «Не впевнений(-а)» with «Зберегти запитання для повторення». It does not affect the score or whether the answer can be submitted.
4. After a successful submission, lock that response, mark the correct choice in green, mark an incorrect chosen choice in red, and show a short feedback line with text as well as color. If unsure was checked, show «Позначено для повторення». Preserve the selection on a network error so retry is possible; never show correctness on a failed submission.
5. Before submission, the bottom bar offers «Назад», «Пропустити», and «Відповісти». After submission, show «Далі» instead of «Пропустити»; practice additionally offers «Спробувати ще раз», which starts a new answer without erasing history. Disable navigation past topic boundaries. On exam end, the result takes precedence over staying on the last question; the review contains flagged answers.

## Exam-specific interaction

- The fixed 20-question ticket and deadline survive refresh/resume. Show `MM:SS` with tabular digits; use a soft warning treatment below two minutes. Keep current position and skip markers local to the browser. On a new device, or when no local state remains, resume an active exam at the first unanswered question in ticket order. The grid derives answered states from saved submissions; skip markers from another browser do not appear. A client countdown is display only. Never add a manual “submit exam” step.
- Open the numbered question grid only on request. Use five columns, compact numbered buttons, a distinct current outline and four states: saved correct (practice green + ✓), saved wrong (practice red + ×), skipped (pale yellow + dot), and unanswered (neutral). Derive correctness only from the slot's saved `feedback.correct`, update after an accepted submission and restore it from the server on refresh/resume. Ignore uncertainty for this grid's coloring; keep uncertainty and review behavior unchanged. Give each button an accessible status label and provide a text/marker legend, so correctness never relies on color alone. An unsubmitted selection never reveals correctness. Show a shortcut to the first outstanding skipped item when one exists. On compact screens use a scrollable bottom sheet; wider screens use a centered dialog. Jumping never submits or changes an answer.
- After the last position, redirect to another remaining unanswered position if applicable, or show the grid. Confirm abandonment with «Продовжити іспит» and destructive «Перервати». Abandoning preserves the score, is not a pass, and cannot be undone. A new exam starts separately.
- The third mistake ends the exam immediately. Answering all 20 ends it, and the deadline ends it even with blanks. At timeout, 18 or more correct answers still pass. At zero, disable new answers and fetch the server result. If the browser is offline, show «Перевіряємо результат» with a connection hint, retry on reconnect, and do not show a provisional pass or fail. Use the result and reason supplied by the server; see [architecture](architecture.md#exam-and-practice-behavior).

## Practice progress and revisiting

Each question contributes exactly one state based on its **most recent submitted** exam or practice answer for this account and exact question version. A selection, skip, new visit or repeat without submission does not erase the last state. There are no topic rounds or reset actions.

| State | Bar fill | Grid text marker |
| --- | --- | --- |
| «Правильно» | Green `#43A77D` | ✓ |
| «Правильно, але невпевнено» | Yellow `#F4CC46` | ✓? |
| «Неправильно й невпевнено» | Orange `#ED893E` | ×? |
| «Неправильно» | Red `#D96364` | × |
| «Без відповіді» | Unfilled | Neutral numbered button |

- Bars are slim, symmetrical capsules with a fine outline and unfilled remainder, not a flask neck. Use about 12 px for the topic/total bars and 9 px above a question. Segment widths use count divided by the full question count, including the unanswered portion. Sum counts for overall progress; do not average percentages across topics.
- The bar is an accessible button with a larger hit target than the colored track. Open a dialog listing all five states with label, swatch, **question count and percentage** (Ukrainian formatting; up to one decimal), and a close control. Do not show a permanent legend under rows. Zero-total topics have an empty bar and zeroes, not invalid percentages.
- Practice’s «Усі запитання» uses the numbered grid format but colors buttons by latest result, with the markers above and a current outline. It loads only when requested and must remain usable with 100+ questions (scroll within the dialog; render controls in order).
- On revisiting before submission, show «Останній результат» with a labeled status chip, or «Ви ще не відповідали на це запитання». Do **not** restore the old selected option, mark the correct answer, or show earlier answer text. Immediate feedback after a fresh submission still includes the correct choice. Update aggregates and grid after the server accepts the new answer.

## Account actions

- Add email asks for the address, then verifies a one-time code. It may differ from the Google address. Edit/resend/cancel should not change the linked methods. Add Google uses an explicit provider confirmation and returns to Account. On success, show the newly linked address and a short confirmation. Verification failure, cancellation or an identity already owned by another account must not change the current account or either account’s progress.
- «Вийти» returns to guest Home, removes signed-in navigation and clears private UI state. It does not delete history or disconnect either method. Signing in again with either verified method reaches the same account.
- V1 shows the most recently available exam result and its review. Do not add an all-exams history destination or a practice timeline. The data remains available for a later feature.

## Possible post-v1 improvements

- **Dark theme:** Offer a dark variant of the blue-and-yellow palette. Keep text, focus indicators, and answer and progress states readable in both themes.
- **English language option:** Keep Ukrainian as the default and offer English for the interface. Decide separately whether to translate the question bank. The trainer should make clear that the exam covers Ukrainian driving rules.

## Review the implementation against this design

At phone and desktop widths, check guest and signed-in Home/menu; long prompts and 0/1/2 images; timer/skip/resume/abandon; timeout with 18 versus 17 correct; wrong/unsure review; topic legend, practice revisiting and a 357-question grid; both directions of identity linking, conflict/cancel, and logout. Use synthetic fixtures for shared screenshots and tests.
