// Compare the authorized, unmodified reference served locally with the app.
// The reference source and any authentication credentials are never committed.
import { readFile, mkdir, writeFile } from 'node:fs/promises';
import assert from 'node:assert/strict';
const { chromium } = await import(process.env.PDR_PLAYWRIGHT_MODULE || 'playwright');
const output = process.env.PDR_VISUAL_OUTPUT || '/tmp/pdr-parity/after';
const referenceOrigin = process.env.PDR_REFERENCE_ORIGIN || 'http://127.0.0.1:5175';
const localOrigin = process.env.PDR_SMOKE_ORIGIN || 'http://127.0.0.1:5173';
const fixtures = await readFile(new URL('../dev/fixtures.ts', import.meta.url), 'utf8');
const solutions = JSON.parse(fixtures.match(/const solutions = (\[[^\]]+\])/)[1]);
await mkdir(output, { recursive: true });
const browser = await chromium.launch({ headless: true, ...(process.env.PDR_CHROME_PATH ? { executablePath: process.env.PDR_CHROME_PATH } : {}) });
const measurements = {};
const screenNames = ['home', 'menu', 'exam', 'selected', 'feedback', 'home-resume', 'wide', 'image', 'tall', 'paired', 'grid', 'result', 'home-result', 'review', 'result-passed', 'review-empty', 'abandon', 'result-abandoned'];
async function question(page, n) { await page.getByText(`ЗАПИТАННЯ ${n} / 20`, { exact: true }).waitFor(); }
async function answer(page, n, unsure = false) {
  await page.getByRole('radio').nth(n - 1).check();
  if (unsure) await page.getByRole('checkbox').check();
  await page.getByRole('button', { name: 'Відповісти', exact: true }).click();
}
async function capture(page, width, kind, screen, fullPage = false) {
  await page.mouse.move(0, 0);
  await page.evaluate(async () => { await document.fonts.ready; await Promise.all([...document.images].map(image => image.complete ? Promise.resolve() : new Promise(resolve => { image.onload = resolve; image.onerror = resolve; }))); });
  assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `${kind} ${screen} overflows`);
  await page.screenshot({ path: `${output}/${width}-${kind}-${screen}.png`, fullPage });
  measurements[`${width}-${kind}-${screen}`] = await page.evaluate(() => {
    const selectors = ['header', 'header>div', 'main', 'main>.card', 'main h1', '.home-intro', '.brand-plate', '.stats', '.practice-card', '.progress-wrap', '.grid-trigger', '.question-badge', '.exam-card > h1,.exam-card > h2', '.choice', '.check', '.feedback', '.review-flag', '.pictures', '.exam-actions,.exam-footer', 'dialog', 'dialog .grid,dialog .question-grid', '.menu,#site-nav', 'button,a.button,.menu a', '.chip', 'article.card', '.choice .letter'];
    return Object.fromEntries(selectors.map(selector => [selector, [...document.querySelectorAll(selector)].filter(el => el.getBoundingClientRect().width > 0).map(el => {
      const rect = el.getBoundingClientRect(); const style = getComputedStyle(el);
      return { x: rect.x, y: rect.y, width: rect.width, height: rect.height, font: style.font, color: style.color, background: style.backgroundColor, border: style.border, radius: style.borderRadius, padding: style.padding, margin: style.margin };
    })]));
  });
}
try {
  if (process.argv.includes('--compare-only')) Object.assign(measurements, JSON.parse(await readFile(`${output}/measurements.json`, 'utf8')));
  else for (const [width, viewport] of [['desktop', { width: 1280, height: 900 }], ['mobile', { width: 390, height: 844 }]]) {
    for (const [kind, origin] of [['reference', referenceOrigin], ['local', localOrigin]]) {
      const context = await browser.newContext({ viewport }); const page = await context.newPage();
      await page.goto(origin); await page.getByRole('button', { name: 'Почати іспит', exact: true }).waitFor();
      await capture(page, width, kind, 'home');
      await page.getByRole('button', { name: 'Меню', exact: true }).click(); await capture(page, width, kind, 'menu'); await page.keyboard.press('Escape');
      await page.getByRole('button', { name: 'Почати іспит', exact: true }).click(); await question(page, 1);
      await capture(page, width, kind, 'exam');
      await page.getByRole('radio').first().check(); await page.getByRole('checkbox').check(); await capture(page, width, kind, 'selected');
      await page.getByRole('button', { name: 'Відповісти', exact: true }).click(); await page.getByText('Позначено для повторення', { exact: true }).waitFor();
      await capture(page, width, kind, 'feedback');
      await page.getByRole('button', { name: 'Далі', exact: true }).click(); await question(page, 2);
      if (kind === 'reference') await page.reload(); else await page.goto(origin);
      await page.getByRole('button', { name: 'Продовжити іспит', exact: true }).waitFor(); await capture(page, width, kind, 'home-resume');
      await page.getByRole('button', { name: 'Продовжити іспит', exact: true }).click(); await question(page, 2); await capture(page, width, kind, 'wide');
      await page.getByRole('button', { name: 'Збільшити зображення 1', exact: true }).click(); await page.getByRole('dialog').waitFor(); await capture(page, width, kind, 'image'); await page.keyboard.press('Escape');
      await page.getByRole('button', { name: 'Пропустити', exact: true }).click(); await question(page, 3); await capture(page, width, kind, 'tall', true);
      await page.getByRole('button', { name: 'Пропустити', exact: true }).click(); await question(page, 4); await capture(page, width, kind, 'paired');
      await answer(page, 2, true); await page.getByText('Позначено для повторення', { exact: true }).waitFor();
      await page.getByRole('button', { name: 'Усі запитання', exact: true }).click(); await capture(page, width, kind, 'grid');
      await page.getByRole('button', { name: 'До пропущеного №2', exact: true }).click(); await question(page, 2);
      await answer(page, 2); await page.getByRole('button', { name: 'Далі', exact: true }).click(); await question(page, 3); await answer(page, 1);
      await page.getByRole('heading', { name: 'Іспит не складено', exact: true }).waitFor();
      await capture(page, width, kind, 'result');
      await page.getByRole(kind === 'reference' ? 'button' : 'link', { name: 'На головну', exact: true }).click();
      await page.getByRole(kind === 'reference' ? 'button' : 'link', { name: 'Останній результат', exact: true }).waitFor(); await capture(page, width, kind, 'home-result');
      await page.getByRole(kind === 'reference' ? 'button' : 'link', { name: 'Останній результат', exact: true }).click();
      await page.getByRole('heading', { name: 'Іспит не складено', exact: true }).waitFor();
      await page.getByRole(kind === 'reference' ? 'button' : 'link', { name: 'Переглянути відповіді (4)', exact: true }).click();
      await page.getByRole('heading', { name: 'Перегляд відповідей', exact: true }).waitFor();
      await page.locator('article.card').first().waitFor(); await capture(page, width, kind, 'review', true);
      await page.getByRole(kind === 'reference' ? 'button' : 'link', { name: 'Назад до результату', exact: true }).click();
      await page.getByRole('button', { name: 'Почати новий іспит', exact: true }).click();
      for (let n = 1; n <= 20; n++) { await question(page, n); await answer(page, solutions[n - 1]); if (n < 20) await page.getByRole('button', { name: 'Далі', exact: true }).click(); }
      await page.getByRole('heading', { name: 'Іспит складено', exact: true }).waitFor(); await capture(page, width, kind, 'result-passed');
      await page.getByRole(kind === 'reference' ? 'button' : 'link', { name: 'Переглянути відповіді (0)', exact: true }).click();
      await page.getByText('Немає помилок або невпевнених відповідей для перегляду.', { exact: true }).waitFor(); await capture(page, width, kind, 'review-empty');
      await page.getByRole(kind === 'reference' ? 'button' : 'link', { name: 'Назад до результату', exact: true }).click();
      await page.getByRole('button', { name: 'Почати новий іспит', exact: true }).click(); await question(page, 1);
      await page.getByRole('button', { name: 'Перервати іспит', exact: true }).click(); await capture(page, width, kind, 'abandon');
      await page.getByRole('button', { name: 'Перервати', exact: true }).click(); await page.getByRole('heading', { name: 'Іспит перервано', exact: true }).waitFor(); await capture(page, width, kind, 'result-abandoned');
      console.log(`PASS ${width} ${kind}: captured 18 matched states with identical synthetic questions and answers`);
      await context.close();
    }
  }
  await writeFile(`${output}/measurements.json`, JSON.stringify(measurements, null, 2));
  const geometryFailures = [];
  const retainedStyles = [];
  const equivalentPaintStyles = [];
  const identicalPngs = [];
  const approvedGridDifferences = [];
  let comparedBoxes = 0;
  for (const width of ['desktop', 'mobile']) {
    for (const screen of screenNames) {
      const reference = measurements[`${width}-reference-${screen}`];
      const local = measurements[`${width}-local-${screen}`];
      for (const selector of Object.keys(reference).filter(selector => selector !== 'main h1')) {
        // Approved follow-up replaces v13's blue answered cells and legend.
        // Check the revised modal with exam-grid-smoke.mjs; retain the surrounding screen comparison.
        if (screen === 'grid' && ['dialog', 'dialog .grid,dialog .question-grid', 'button,a.button,.menu a'].includes(selector)) {
          approvedGridDifferences.push({ width, screen, selector, reason: 'Saved correctness colors, markers, current outline and expanded legend' });
          continue;
        }
        assert.equal(local[selector].length, reference[selector].length, `${width} ${screen}: ${selector} count`);
        const visualOrder = items => selector === 'button,a.button,.menu a' ? [...items].sort((a, b) => a.y - b.y || a.x - b.x) : items;
        const expectedItems = visualOrder(reference[selector]);
        const actualItems = visualOrder(local[selector]);
        expectedItems.forEach((expected, index) => {
          const actual = actualItems[index]; comparedBoxes++;
          for (const key of ['x', 'y', 'width', 'height']) if (Math.abs(expected[key] - actual[key]) > 0.1) geometryFailures.push({ width, screen, selector, index, key, expected: expected[key], actual: actual[key] });
          for (const key of ['font', 'padding', 'border', 'background', 'radius', 'color']) {
            if (expected[key] === actual[key]) continue;
            const entry = { width, screen, selector, index, key, expected: expected[key], actual: actual[key] };
            if (selector === '.choice' && ['feedback', 'grid'].includes(screen) && ['border', 'background'].includes(key)) retainedStyles.push(entry);
            else if (selector === 'button,a.button,.menu a' && screen === 'menu' && key === 'background' && expected[key] === 'rgb(255, 255, 255)' && actual[key] === 'rgba(0, 0, 0, 0)') equivalentPaintStyles.push(entry);
            else geometryFailures.push(entry);
          }
        });
      }
      const referencePng = await readFile(`${output}/${width}-reference-${screen}.png`);
      const localPng = await readFile(`${output}/${width}-local-${screen}.png`);
      if (referencePng.equals(localPng)) identicalPngs.push(`${width}-${screen}`);
    }
  }
  const comparison = { comparedStates: screenNames.length * 2, comparedBoxes, geometryFailures, retainedStyles, equivalentPaintStyles, approvedGridDifferences, identicalPngs };
  await writeFile(`${output}/comparison.json`, JSON.stringify(comparison, null, 2));
  assert.equal(geometryFailures.length, 0, `Matched boxes and styles must agree within 0.1 CSS px: ${JSON.stringify(geometryFailures.slice(0, 5))}`);
  console.log(`PASS visual geometry: ${comparedBoxes} matched boxes across ${screenNames.length * 2} states; ${identicalPngs.length} identical PNG pairs; documented feedback and exam-grid differences retained`);

} finally { await browser.close(); }
