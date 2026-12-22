// Uses the existing Chromium tooling and isolated browser sessions; never restarts the mock.
import assert from 'node:assert/strict';
import {mkdir,readFile} from 'node:fs/promises';
const {chromium}=await import(process.env.PDR_PLAYWRIGHT_MODULE||'playwright');
const browser=await chromium.launch({headless:true,...(process.env.PDR_CHROME_PATH?{executablePath:process.env.PDR_CHROME_PATH}:{})});
const origin=process.env.PDR_SMOKE_ORIGIN||'http://127.0.0.1:5173';
const inbox=process.env.PDR_MAILBOX_ORIGIN||'http://127.0.0.1:5176';
const output=process.env.PDR_GRID_OUTPUT||'/tmp/pdr-exam-grid-evidence';await mkdir(output,{recursive:true});
const source=await readFile(new URL('../dev/fixtures.ts',import.meta.url),'utf8');
const solutions=JSON.parse(source.match(/const solutions = (\[[^\]]+\])/)[1]);
const errors=[];
async function question(page,n){await page.getByText(`ЗАПИТАННЯ ${n} / 20`,{exact:true}).waitFor();}
async function openGrid(page){await page.getByRole('button',{name:'Усі запитання',exact:true}).click();await page.getByRole('dialog').waitFor();}
async function checkButton(page,n,label,mark,state){
 const button=page.getByRole('button',{name:`Запитання ${n}: ${label}`,exact:true});
 assert.equal(await button.count(),1);assert.equal((await button.locator('.grid-mark').allTextContents()).join(''),mark);
 assert.equal(await button.getAttribute('data-state'),state===undefined?null:String(state));
 if(state!==undefined){const color=await button.evaluate(el=>{const s=getComputedStyle(el);return[s.backgroundColor,s.color];});assert.deepEqual(color,state===0?['rgb(223, 244, 232)','rgb(24, 85, 59)']:['rgb(250, 229, 229)','rgb(132, 43, 43)']);}
 return button;
}
async function checkSaved(page){
 assert.equal(await page.locator('.exam-grid button').count(),20);
 await checkButton(page,1,'правильно','✓',0);await checkButton(page,2,'неправильно','×',3);
 await checkButton(page,3,'правильно','✓',0);await checkButton(page,4,'неправильно','×',3);
 await checkButton(page,5,'пропущено','•');await checkButton(page,7,'без відповіді','');
 assert.equal(await page.locator('.exam-grid .status-1,.exam-grid .status-2').count(),0);
 assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
}
try{
 for(const [width,viewport]of[['desktop',{width:1280,height:900}],['mobile',{width:390,height:844}]])for(const kind of ['guest','account']){
  const context=await browser.newContext({viewport});const page=await context.newPage();page.on('pageerror',e=>errors.push(e.message));
  if(kind==='account'){
   const email=`grid-${width}-${Date.now()}@example.test`;await page.goto(origin+'/sign-in');await page.getByLabel('Електронна пошта',{exact:true}).fill(email);await page.getByRole('button',{name:'Отримати код',exact:true}).click();await page.getByLabel('Одноразовий код').waitFor();
   const mail=(await(await fetch(inbox)).text()).split('<article>').find(s=>s.includes(`<p>${email} ·`));assert(mail,'Synthetic delivery');
   await page.getByLabel('Одноразовий код').fill(mail.match(/<strong>(\d{6})<\/strong>/)[1]);await page.getByRole('button',{name:'Підтвердити й увійти',exact:true}).click();
  }else await page.goto(origin);
  await page.getByRole('button',{name:'Почати іспит',exact:true}).click();await question(page,1);
  for(let n=1;n<=4;n++){
   const correct=n%2===1,answer=correct?solutions[n-1]:solutions[n-1]===1?2:1;
   await page.getByRole('radio').nth(answer-1).check();if(n>=3)await page.getByRole('checkbox').check();
   await openGrid(page);await checkButton(page,n,'без відповіді','');await page.keyboard.press('Escape');
   await page.getByRole('button',{name:'Відповісти',exact:true}).click();await page.locator(correct?'.feedback.success':'.feedback.failure').waitFor();
   await openGrid(page);await checkButton(page,n,correct?'правильно':'неправильно',correct?'✓':'×',correct?0:3);await page.keyboard.press('Escape');
   await page.getByRole('button',{name:'Далі',exact:true}).click();await question(page,n+1);
  }
  await page.getByRole('button',{name:'Пропустити',exact:true}).click();await question(page,6);
  await page.getByRole('radio').nth(solutions[5]-1).check();await page.route('**/answers/*',route=>route.fulfill({status:503,contentType:'application/json',body:'{"message":"Тимчасова помилка."}'}));
  await page.getByRole('button',{name:'Відповісти',exact:true}).click();await page.getByRole('alert').waitFor();await openGrid(page);await checkSaved(page);await checkButton(page,6,'без відповіді','');await page.keyboard.press('Escape');await page.unroute('**/answers/*');
  await page.getByRole('button',{name:'Відповісти',exact:true}).click();await page.locator('.feedback.success').waitFor();
  await page.reload();await question(page,6);await page.goto(origin);await page.getByRole('button',{name:'Продовжити іспит',exact:true}).click();await question(page,6);
  await openGrid(page);await checkSaved(page);const current=await checkButton(page,6,'правильно','✓',0);assert.equal(await current.getAttribute('aria-current'),'step');assert.equal(await current.evaluate(el=>getComputedStyle(el).outlineWidth),'2px');
  await page.screenshot({path:`${output}/${kind}-${width}.png`,fullPage:true});await page.keyboard.press('Escape');
  await page.getByRole('button',{name:'Перервати іспит',exact:true}).click();await page.getByRole('button',{name:'Перервати',exact:true}).click();await page.getByRole('link',{name:'Переглянути відповіді (3)',exact:true}).click();await page.locator('.review-card').first().waitFor();assert.equal(await page.locator('.review-card').count(),3);
  console.log(`PASS ${kind} ${width}: four correct/wrong/unsure combinations, selection/failed write stays neutral, skipped/current, accepted update, reload/resume, review preserved`);await context.close();
 }
 assert.deepEqual(errors,[]);
}finally{await browser.close();}
