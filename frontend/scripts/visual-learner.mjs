import {readFile,writeFile,mkdir} from 'node:fs/promises';
import {spawn} from 'node:child_process';
import {fileURLToPath} from 'node:url';
import assert from 'node:assert/strict';
const {chromium}=await import(process.env.PDR_PLAYWRIGHT_MODULE||'playwright');
const browser=await chromium.launch({headless:true,...(process.env.PDR_CHROME_PATH?{executablePath:process.env.PDR_CHROME_PATH}:{})});
const output=process.env.PDR_LEARNER_VISUAL_OUTPUT||'/tmp/pdr-learner-parity';await mkdir(output,{recursive:true});
const reference=process.env.PDR_REFERENCE_ORIGIN||'http://127.0.0.1:5175';
const html=await readFile(process.env.PDR_REFERENCE_HTML||'/private/tmp/pdr-reference-v13/index.html','utf8');
const referenceCode=html.match(/reviewCode='(\d{6})'/)[1]; // Reference-only prototype interaction; never used by the app or mock.
const source=await readFile(new URL('../dev/fixtures.ts',import.meta.url),'utf8');const solutions=JSON.parse(source.match(/const solutions = (\[[^\]]+\])/)[1]);
const measurements={};
async function capture(page,width,kind,screen){
 await page.mouse.move(0,0);await page.evaluate(async()=>{await document.fonts.ready;await Promise.all([...document.images].map(im=>im.complete?Promise.resolve():new Promise(resolve=>{im.onload=resolve;im.onerror=resolve;})));});
 assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),'No horizontal overflow');await page.screenshot({path:`${output}/${width}-${kind}-${screen}.png`,fullPage:true});
 measurements[`${width}-${kind}-${screen}`]=await page.evaluate(()=>Object.fromEntries(['header','header>div','main','.auth-shell','.auth-shell>.card','.auth-shell h1','.home-hero','.home-intro','.stats','.menu,#site-nav','.topics-shell','.progress-card','.topic-row','.progress-button','.segments','.practice-top','.grid-trigger','.exam-card>.question-badge','.exam-card>h1,.exam-card>h2','.choice','.check','.last-answer','.feedback','.review-flag','dialog','.flask-legend','.question-grid,.grid','.account-method','.exam-actions,.exam-footer'].map(selector=>[selector,[...document.querySelectorAll(selector)].filter(e=>e.getBoundingClientRect().width>0).map(e=>{const r=e.getBoundingClientRect(),s=getComputedStyle(e);return{x:r.x,y:r.y,width:r.width,height:r.height,font:s.font,padding:s.padding,margin:s.margin};})])));
}
async function seed(page){await page.evaluate(async solutions=>{const topics=await(await fetch('/api/v1/topics')).json();const buckets=[[0,0,1,4],[0,2,3,4],[0,0,1,2,3,4,4,4],[4]];for(let index=0;index<topics.topics.length;index++){const t=topics.topics[index],m=await(await fetch(`/api/v1/topics/${t.id}/questions`)).json();for(let i=0;i<m.questions.length;i++){const bucket=buckets[index][i]??4;if(bucket===4)continue;const q=m.questions[i],solution=solutions[Number(q.id.slice(-12))-1];const answer=bucket<2?solution:solution===1?2:1;await fetch('/api/v1/practice/answers',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({id:crypto.randomUUID(),question_id:q.id,answer_position:answer,unsure:bucket===1||bucket===2})});}}},solutions);}
async function menu(page,kind,label){await page.getByRole('button',{name:'Меню',exact:true}).click();await page.getByRole('navigation').getByRole(kind==='reference'?'button':'link',{name:label,exact:true}).click();}
async function startFixture(){
 const child=spawn(process.execPath,['node_modules/vite/bin/vite.js','--mode','mock','--host','127.0.0.1','--port','5181','--bypass-lock'],{cwd:fileURLToPath(new URL('../',import.meta.url)),env:{...process.env,PDR_MOCK_MAILBOX_PORT:'5182'},stdio:['ignore','pipe','pipe']});
 let error='';child.stderr.on('data',chunk=>{error+=chunk.toString();});
 for(let n=0;n<100;n++){if(child.exitCode!==null)throw Error(error||'Visual fixture exited');try{if((await fetch('http://127.0.0.1:5181/api/v1/session')).ok)return child;}catch{}await new Promise(resolve=>setTimeout(resolve,100));}
 child.kill();throw Error('Visual fixture did not start');
}
try{
 for(const [width,viewport]of[['desktop',{width:1280,height:900}],['mobile',{width:390,height:844}]]){
  const child=await startFixture();
  try{for(const [kind,origin]of[['reference',reference],['local','http://127.0.0.1:5181']]){
   const context=await browser.newContext({viewport});const page=await context.newPage();await page.goto(origin);await page.getByRole('button',{name:'Меню',exact:true}).click();await page.getByRole('navigation').getByRole(kind==='reference'?'button':'link',{name:'Увійти або зареєструватися',exact:true}).click();await page.getByLabel('Електронна пошта',{exact:true}).waitFor();await capture(page,width,kind,'email');
   await page.getByLabel('Електронна пошта',{exact:true}).fill('learner@example.com');await page.getByRole('button',{name:'Отримати код',exact:true}).click();await page.getByLabel('Одноразовий код',{exact:true}).waitFor();await capture(page,width,kind,'code');
   let code=referenceCode;if(kind==='local'){const mail=await(await fetch('http://127.0.0.1:5182/')).text();code=mail.match(/<strong>(\d{6})<\/strong>/)[1];}
   await page.getByLabel('Одноразовий код',{exact:true}).fill(code);await page.getByRole('button',{name:'Підтвердити й увійти',exact:true}).click();await page.getByRole('heading',{name:'Перевірте знання ПДР',exact:true}).waitFor();if(kind==='local')await seed(page);await capture(page,width,kind,'home');
   await page.getByRole('button',{name:'Меню',exact:true}).click();await capture(page,width,kind,'menu');await page.getByRole(kind==='reference'?'button':'link',{name:'Навчання за темами',exact:true}).click();await page.getByRole('heading',{name:'Оберіть тему',exact:true}).waitFor();await capture(page,width,kind,'topics');
   await page.getByRole('button',{name:'Розподіл результатів: усі теми',exact:true}).click();await page.getByRole('dialog').waitFor();await capture(page,width,kind,'legend');await page.keyboard.press('Escape');
   await page.getByRole(kind==='reference'?'button':'link',{name:/^Дорожні знаки /}).click();await page.getByRole('radio').first().waitFor();await page.getByText('Останній результат:',{exact:true}).waitFor();await capture(page,width,kind,'practice');
   await page.getByRole('radio').nth(solutions[7]-1).check();await page.getByRole('checkbox').check();await page.getByRole('button',{name:'Відповісти',exact:true}).click();await page.getByText('Позначено для повторення',{exact:true}).waitFor();await capture(page,width,kind,'feedback');
   await page.getByRole('button',{name:'Спробувати ще раз',exact:true}).click();await page.locator('.last-answer').getByText('Правильно, але невпевнено',{exact:true}).waitFor();await capture(page,width,kind,'repeat');
   await page.getByRole('button',{name:'Усі запитання',exact:true}).click();await page.getByRole('dialog').waitFor();await capture(page,width,kind,'grid');await page.keyboard.press('Escape');
   await menu(page,kind,'Обліковий запис');await page.getByText('learner@example.com',{exact:true}).waitFor();await capture(page,width,kind,'account');
   await menu(page,kind,'Головна');await page.getByRole('button',{name:'Почати іспит',exact:true}).click();await page.getByText('ЗАПИТАННЯ 1 / 20',{exact:true}).waitFor();await capture(page,width,kind,'exam');
   await page.getByRole('button',{name:'Перервати іспит',exact:true}).click();await page.getByRole('button',{name:'Перервати',exact:true}).click();await page.getByRole('heading',{name:'Іспит перервано',exact:true}).waitFor();
   await menu(page,kind,'Обліковий запис');await page.getByRole('button',{name:'Вийти',exact:true}).click();await page.getByRole('heading',{name:'Перевірте знання ПДР',exact:true}).waitFor();await page.locator('.practice-card').waitFor();await capture(page,width,kind,'logout');
   console.log(`PASS ${width} ${kind}: captured 13 signed-in/auth states using normal form and API interactions`);await context.close();
  }}finally{child.kill('SIGTERM');await new Promise(resolve=>child.once('exit',resolve));}
 }
 await writeFile(`${output}/measurements.json`,JSON.stringify(measurements,null,2));
 const diffs=[];let boxes=0;
 for(const width of ['desktop','mobile'])for(const screen of ['email','code','home','menu','topics','legend','practice','feedback','repeat','grid','account','exam','logout']){
  const a=measurements[`${width}-reference-${screen}`],b=measurements[`${width}-local-${screen}`];
  for(const selector of Object.keys(a)){if(a[selector].length!==b[selector].length){diffs.push({width,screen,selector,count:[a[selector].length,b[selector].length]});continue;}a[selector].forEach((r,i)=>{boxes++;const s=b[selector][i];const delta=Object.fromEntries(['x','y','width','height'].filter(k=>Math.abs(r[k]-s[k])>.1).map(k=>[k,+(s[k]-r[k]).toFixed(3)]));if(Object.keys(delta).length)diffs.push({width,screen,selector,index:i,delta});});}
 }
 await writeFile(`${output}/geometry-differences.json`,JSON.stringify({boxes,diffs},null,2));assert.equal(diffs.length,0,`Unexpected layout difference: ${JSON.stringify(diffs.slice(0,5))}`);console.log(`PASS ${boxes} matched boxes across 26 signed-in/auth states; Google deferral and 60s cooldown are deliberate.`);
}finally{await browser.close();}
