// Uses the already-approved Playwright/Chromium toolchain; no production dependency.
// PDR_PLAYWRIGHT_MODULE may point at an existing tooling installation.
import assert from 'node:assert/strict';
import { mkdir, readFile } from 'node:fs/promises';
const { chromium } = await import(process.env.PDR_PLAYWRIGHT_MODULE || 'playwright');
const browser = await chromium.launch({ headless: true, ...(process.env.PDR_CHROME_PATH ? { executablePath: process.env.PDR_CHROME_PATH } : {}) });
const origin = process.env.PDR_SMOKE_ORIGIN || 'http://127.0.0.1:5173';
const output = process.env.PDR_SMOKE_OUTPUT || '/tmp/pdr-frontend-evidence';
await mkdir(output, { recursive: true });
const errors = [];
const fixtureSource = await readFile(new URL('../dev/fixtures.ts', import.meta.url), 'utf8');
const solutions = JSON.parse(fixtureSource.match(/const solutions = (\[[^\]]+\])/)[1]);
async function screenshot(page, name) { await page.screenshot({ path: `${output}/${name}.png`, fullPage: true }); }
async function noOverflow(page) { assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), 'No horizontal overflow'); }
async function question(page, number) { await page.getByText(`ЗАПИТАННЯ ${number} / 20`, { exact: true }).waitFor(); }
async function choose(page, index, unsure = false) {
  await page.getByRole('radio').nth(index - 1).check();
  if (unsure) await page.getByRole('checkbox').check();
  await page.getByRole('button', { name: 'Відповісти', exact: true }).click();
}
try {
  for (const [name, viewport] of [['desktop', { width: 1280, height: 900 }], ['mobile', { width: 390, height: 844 }]]) {
    const context = await browser.newContext({ viewport }); const page = await context.newPage();
    page.on('pageerror', e => errors.push(String(e)));
    await page.goto(origin); await page.getByRole('button', { name: 'Почати іспит' }).waitFor();
    await noOverflow(page); await screenshot(page, `home-${name}`);
    await page.getByRole('button', { name: /Меню|☰/ }).click();
    await page.getByRole('navigation').waitFor(); await page.keyboard.press('Escape');
    assert(await page.getByRole('button', { name: /Меню|☰/ }).evaluate(el => el === document.activeElement));
    await page.getByRole('button', { name: 'Почати іспит' }).click(); await question(page, 1);
    const examUrl = page.url();
    assert((await context.cookies()).some(c => c.name === 'pdr_dev_guest' && c.httpOnly));
    assert.equal(await page.getByRole('button', { name: 'Відповісти', exact: true }).isDisabled(), true);
    let failed = false;
    await page.route('**/answers/*', async route => {
      if (!failed) { failed = true; await route.fulfill({ status: 503, contentType: 'application/json', body: '{"message":"Тимчасова помилка. Спробуйте ще раз."}' }); }
      else await route.continue();
    });
    await choose(page, 1, true);
    await page.getByRole('alert').waitFor();
    assert(await page.getByRole('radio').first().isChecked());
    assert(await page.getByRole('radio').first().isDisabled());
    assert.equal(await page.getByText('✓ Правильна відповідь', { exact: true }).count(), 0);
    await page.getByRole('button', { name: 'Відповісти', exact: true }).click();
    await page.getByText('Позначено для повторення', { exact: true }).waitFor();
    assert(await page.getByRole('radio').first().isDisabled());
    await screenshot(page, `feedback-${name}`);
    await page.getByRole('button', { name: 'Далі', exact: true }).click(); await question(page, 2);
    await page.getByRole('button', { name: 'Пропустити', exact: true }).click(); await question(page, 3);
    await noOverflow(page); await screenshot(page, `tall-${name}`);
    await page.getByRole('button', { name: 'Збільшити зображення 1' }).click();
    await page.getByRole('dialog').waitFor(); await page.keyboard.press('Escape');
    assert(await page.getByRole('button', { name: 'Збільшити зображення 1' }).evaluate(el => el === document.activeElement));
    await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
    assert(await page.locator('.unsure').evaluate(el => el.getBoundingClientRect().bottom <= document.querySelector('.exam-footer').getBoundingClientRect().top));
    await page.getByRole('button', { name: 'Пропустити', exact: true }).click(); await question(page, 4);
    await noOverflow(page); await screenshot(page, `paired-${name}`);
    await choose(page, 2, true); await page.locator('.feedback.failure').waitFor();
    await page.getByRole('button', { name: /Усі запитання/ }).click();
    await page.getByRole('dialog').waitFor(); await screenshot(page, `grid-${name}`);
    await page.getByRole('button', { name: 'Запитання 20: без відповіді', exact: true }).click(); await question(page, 20);
    await page.getByRole('button', { name: 'Пропустити', exact: true }).click(); await question(page, 2);
    await page.getByRole('button', { name: /Усі запитання/ }).click();
    await page.getByRole('button', { name: 'До пропущеного №2', exact: true }).click(); await question(page, 2);
    await page.reload(); await question(page, 2);
    await page.goto(origin); await page.getByRole('button', { name: 'Продовжити іспит' }).click(); await question(page, 2);
    await screenshot(page, `wide-${name}`);
    const storage = await page.evaluate(() => ({ local: { ...localStorage }, session: { ...sessionStorage } }));
    assert.deepEqual(storage.local, {});
    for (const [key, value] of Object.entries(storage.session)) { assert(key.startsWith('pdr:exam:')); assert.deepEqual(Object.keys(JSON.parse(value)).sort(), ['position', 'skipped']); }
    await choose(page, 2); await page.locator('.feedback.failure').waitFor();
    await page.getByRole('button', { name: 'Далі', exact: true }).click(); await question(page, 3);
    await choose(page, 1); await page.getByRole('heading', { name: 'Іспит не складено', exact: true }).waitFor();
    await screenshot(page, `result-${name}`);
    assert.equal(await page.evaluate(() => sessionStorage.length), 0);
    await page.getByRole('link', { name: 'Переглянути відповіді (4)', exact: true }).click();
    await page.getByRole('heading', { name: 'Перегляд відповідей', exact: true }).waitFor();
    await page.locator('.review-card').first().waitFor();
    assert.equal(await page.locator('.review-card').count(), 4); await noOverflow(page); await screenshot(page, `review-${name}`);
    await page.goBack(); await page.getByRole('heading', { name: 'Іспит не складено', exact: true }).waitFor();
    await page.goForward(); await page.locator('.review-card').first().waitFor();
    await page.reload(); await page.locator('.review-card').first().waitFor(); assert.equal(await page.locator('.review-card').count(), 4);
    await page.goto(`${examUrl}/result`); await page.getByRole('button', { name: 'Почати новий іспит' }).click(); await question(page, 1);
    await page.getByRole('button', { name: 'Перервати іспит', exact: true }).click();
    await page.getByRole('button', { name: 'Продовжити іспит', exact: true }).click(); await question(page, 1);
    await page.getByRole('button', { name: 'Перервати іспит', exact: true }).click();
    await page.getByRole('button', { name: 'Перервати', exact: true }).click();
    await page.getByRole('heading', { name: 'Іспит перервано', exact: true }).waitFor();
    await page.getByRole('link', { name: 'Переглянути відповіді (0)', exact: true }).click();
    await page.getByText('Немає помилок або невпевнених відповідей для перегляду.', { exact: true }).waitFor();
    console.log(`PASS ${name}: home/menu, retry, feedback/unsure, all four media fixtures, skip/grid, reload/resume, third mistake, result/review, abandonment/empty review, storage and overflow`);
    await context.close();
  }
  const context = await browser.newContext({ viewport: { width: 320, height: 740 } }); const page = await context.newPage();
  await page.goto(origin); await page.getByRole('button', { name: 'Почати іспит' }).click(); await question(page, 1);
  for (let number = 1; number <= 20; number++) {
    await question(page, number); await choose(page, solutions[number - 1]);
    if (number < 20) { await page.locator('.feedback.success').waitFor(); await noOverflow(page); await page.getByRole('button', { name: 'Далі', exact: true }).click(); }
  }
  await page.getByRole('heading', { name: 'Іспит складено', exact: true }).waitFor(); await noOverflow(page);
  console.log('PASS 320px: complete 20/20 passing exam, all fixtures without horizontal overflow'); await context.close();
  {
    const context = await browser.newContext(); const page = await context.newPage();
    await page.goto(origin); await page.getByRole('button', { name: 'Почати іспит' }).click(); await question(page, 1);
    let lost = false; const payloads = [];
    await page.route('**/answers/*', async route => {
      payloads.push({ url: route.request().url(), body: route.request().postData() });
      if (!lost) { lost = true; await route.fetch(); await route.abort('failed'); }
      else await route.continue();
    });
    await choose(page, 1, true); await page.getByRole('alert').waitFor();
    assert.equal(await page.getByText('✓ Правильна відповідь', { exact: true }).count(), 0);
    await page.getByRole('button', { name: 'Відповісти', exact: true }).click();
    await page.getByText('Позначено для повторення', { exact: true }).waitFor();
    assert.deepEqual(payloads[0], payloads[1]);
    assert.equal(await page.locator('.exam-progress .row span').first().textContent(), 'Відповіді: 1 із 20');
    console.log('PASS lost response: exact attempt/payload replay, one accepted answer, no provisional correctness');
    await context.close();
  }
  {
    const context = await browser.newContext(); const page = await context.newPage();
    await page.goto(origin); await page.getByRole('button', { name: 'Почати іспит' }).click(); await question(page, 1);
    await page.route('**/answers/*', async route => {
      const url = route.request().url().replace(/\/answers\/[^/]+$/, '/abandon');
      const response = await route.fetch({ url, method: 'POST', postData: '' });
      assert.equal(response.status(), 200); await route.continue();
    });
    await choose(page, 1);
    await page.getByRole('heading', { name: 'Іспит перервано', exact: true }).waitFor();
    console.log('PASS terminal conflict: server ends exam before pending answer, terminal 409 summary routes to Result');
    await context.close();
  }
  if (process.env.PDR_SMOKE_SHORT_ORIGIN) {
    for (const count of [17, 18]) {
      const context = await browser.newContext({ viewport: { width: 390, height: 844 } }); const page = await context.newPage();
      await page.goto(process.env.PDR_SMOKE_SHORT_ORIGIN); await page.getByRole('button', { name: 'Почати іспит' }).click(); await question(page, 1);
      await page.evaluate(async ({ count, solutions }) => {
        const exam = await (await fetch('/api/v1/exams', { method: 'POST' })).json();
        for (const slot of exam.slots.slice(0, count)) await fetch(`/api/v1/exams/${exam.id}/answers/${slot.attempt_id}`, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ answer_position: solutions[slot.position - 1], unsure: false }) });
      }, { count, solutions });
      await page.evaluate(() => sessionStorage.clear());
      await page.reload(); await question(page, count + 1); await context.setOffline(true);
      await page.getByText('Перевіряємо результат', { exact: true }).waitFor({ timeout: 15000 });
      assert.equal(await page.getByRole('button', { name: 'Відповісти', exact: true }).isDisabled(), true);
      assert.equal(await page.getByRole('heading', { name: /Іспит складено|Іспит не складено/ }).count(), 0);
      await screenshot(page, `offline-expiry-${count}`); await context.setOffline(false);
      await page.getByRole('heading', { name: count === 18 ? 'Іспит складено' : 'Іспит не складено', exact: true }).waitFor();
      await page.getByText('Час вичерпано.', { exact: true }).waitFor();
      console.log(`PASS expiry ${count}: offline zero state blocks answers, reconnect obtains authoritative ${count === 18 ? 'pass' : 'fail'}`); await context.close();
    }
  }
  assert.deepEqual(errors, []); console.log(`Screenshots: ${output}`);
} finally { await browser.close(); }
