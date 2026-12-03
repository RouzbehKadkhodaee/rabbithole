import { launch, login, step, summary, assert, track, BASE } from './lib.mjs';

const { browser, page, problems } = await launch();
track(page);
await login(page);
const ids=[];
let bookID;
const testImage='/tmp/genimg/gradient.png';
async function ready(){ await page.waitForLoadState('load'); }
async function addItem({kind,title,creator='',progress='0',total='0',unit='chapters',status='active',note='',rating='',cover=false}){
  await page.goto(BASE+'/admin/shelf/new');
  await page.selectOption('#item-kind',kind);
  await page.fill('#item-title',title);
  await page.fill('#item-creator',creator);
  if(kind!=='film'){
    await page.selectOption('#item-unit',unit);
    await page.fill('#item-progress',progress);
    if(unit!=='percent')await page.fill('#item-total',total);
  }
  await page.selectOption('#item-status',status);
  if(rating)await page.fill('#item-rating',rating);
  await page.fill('#item-note',note);
  if(cover){
    await page.setInputFiles('#item-cover-file',testImage);
    await page.getByText('Image ready. Save to apply.',{exact:true}).waitFor();
  }
  await Promise.all([page.waitForURL(/\/admin\/now\?item=/),page.getByRole('button',{name:'Add to shelf',exact:true}).click()]);
  const id=new URL(page.url()).searchParams.get('item');ids.push(id);return id;
}
try{
  await step('create a public book with an initial progress note',async()=>{
    bookID=await addItem({kind:'book',title:'The Dispossessed',creator:'Ursula K. Le Guin',progress:'2',total:'20',cover:true,note:'An opening that makes the familiar feel unfamiliar. I’m curious about the world taking shape.'});
    assert(await page.inputValue('#quick-progress')==='2');
    assert(await page.locator('.flash').innerText()==='Saved to your shelf.');
  });
  await step('uploaded cover loads and empty updates leave history unchanged',async()=>{
    const update=page.getByRole('button',{name:'Save update'});
    assert(await update.isDisabled(),'unchanged form allows a save');
    await page.fill('#quick-progress','3');
    assert(await update.isEnabled(),'progress edit should allow a save');
    await page.fill('#quick-progress','2');
    assert(await update.isDisabled(),'reverted value should disable save');
    await page.fill('#quick-note','A new thought.');
    assert(await update.isEnabled(),'note-only update should allow a save');
    await page.fill('#quick-note','   ');
    assert(await update.isDisabled(),'whitespace does not count as a note');
    const csrf=await page.locator('#progress-form input[name="_csrf"]').inputValue();
    const response=await page.request.post(BASE+'/admin/now/update',{
      form:{_csrf:csrf,id:bookID,progress:'2',status:'active',note:' '},maxRedirects:0
    });
    assert(response.status()===303,'unexpected no-op response');
    await page.goto(BASE+'/admin/shelf/'+bookID+'/history');
    assert(await page.locator('.progress-timeline > li').count()===1,'empty update added history');
    await page.goto(BASE+'/shelf/'+bookID);
    const image=page.locator('.item-cover img');
    await image.scrollIntoViewIfNeeded();
    await page.waitForFunction(()=>document.querySelector('.item-cover img')?.naturalWidth>0);
    await page.goto(BASE+'/admin/now?item='+bookID);
  });
  await step('quick updates append history instead of overwriting impressions',async()=>{
    await page.fill('#quick-progress','7');await page.fill('#quick-note','Chapter seven. I keep returning to the tension between belonging and freedom.');
    await Promise.all([page.waitForNavigation(),page.getByRole('button',{name:'Save update'}).click()]);
    await page.goto(BASE+'/admin/shelf/'+bookID+'/history');
    assert(await page.locator('.progress-timeline > li').count()===2,'history was overwritten');
    assert((await page.locator('.progress-timeline').innerText()).includes('An opening'),'first impression lost');
  });
  await step('private notes remain private while progress updates normally',async()=>{
    await page.goto(BASE+'/admin/now?item='+bookID);await page.fill('#quick-progress','8');await page.fill('#quick-note','PRIVATE: an unpublished thought.');await page.uncheck('input[name="note_public"]');
    await Promise.all([page.waitForNavigation(),page.getByRole('button',{name:'Save update'}).click()]);
    await page.goto(BASE+'/shelf/'+bookID);
    assert(!(await page.locator('body').innerText()).includes('PRIVATE:'),'private note leaked');
    assert((await page.locator('.shelf-item-heading').innerText()).includes('Chapter 8 of 20'));
    assert(await page.locator('.progress-timeline > li').count()===2);
  });
  await step('spoilers stay collapsed and invalid progress preserves the draft note',async()=>{
    await page.goto(BASE+'/admin/now?item='+bookID);await page.fill('#quick-progress','9');await page.fill('#quick-note','SPOILER: a thought I would only share after this chapter.');await page.check('input[name="spoiler"]');
    await Promise.all([page.waitForNavigation(),page.getByRole('button',{name:'Save update'}).click()]);
    await page.goto(BASE+'/shelf/'+bookID);
    assert(await page.locator('.spoiler-note').count()===1);
    assert(!await page.locator('.spoiler-note p').isVisible(),'spoiler exposed');
    await page.goto(BASE+'/admin/now?item='+bookID);await page.fill('#quick-progress','999');await page.fill('#quick-note','Keep this unsaved thought.');
    await page.evaluate(()=>document.getElementById('progress-form').noValidate=true);
    await Promise.all([page.waitForNavigation(),page.getByRole('button',{name:'Save update'}).click()]);
    assert(await page.inputValue('#quick-note')==='Keep this unsaved thought.','invalid update lost the note');
    assert((await page.locator('.flash').innerText()).includes('not saved'));
    await page.fill('#quick-note','');
  });
  await step('private items are absent from public pages and direct URLs',async()=>{
    const id=await addItem({kind:'project',title:'PRIVATE ITEM',unit:'percent',note:'This should not be public.'});
    await page.goto(BASE+'/admin/shelf/'+id+'/edit');await page.uncheck('input[name="public"]');
    await Promise.all([page.waitForNavigation(),page.getByRole('button',{name:'Save changes',exact:true}).click()]);
    const response=await page.request.get(BASE+'/shelf/'+id);assert(response.status()===404,'private item URL exposed');
    await page.goto(BASE+'/shelf');assert(!(await page.locator('body').innerText()).includes('PRIVATE ITEM'));
  });
  await step('films have viewing dates and ratings; projects track percentage',async()=>{
    await addItem({kind:'film',title:'Perfect Days (2023)',creator:'Wim Wenders',status:'finished',rating:'4.5',note:'A film about attention. The small routines are what stayed with me.'});
    await addItem({kind:'project',title:'A small experiment with memory',creator:'Neuroscience notes',unit:'percent',progress:'35',note:'Following a paper into another paper, as usual.'});
    await page.goto(BASE+'/now');assert((await page.locator('#films-title').locator('..').locator('..').innerText()).includes('Perfect Days'));
    await page.goto(BASE+'/shelf?kind=film');assert(await page.locator('.shelf-card').count()===1);
    assert((await page.locator('.item-rating').innerText()).includes('4.5'));
  });

  await step('podcasts track minutes and keep elapsed durations in history',async()=>{
    const id=await addItem({kind:'podcast',title:'Much to listen to',unit:'minutes',progress:'55',total:'90'});
    const label=await page.locator('#quick-progress-label').innerText();
    assert(label==='Minutes listened',label);
    await page.fill('#quick-progress','65');
    await Promise.all([page.waitForNavigation(),page.getByRole('button',{name:'Save update'}).click()]);
    await page.goto(BASE+'/shelf/'+id);
    const current=await page.locator('.item-progress-line').innerText();
    const history=await page.locator('.progress-timeline').innerText();
    assert(current.includes('1 hr 5 min of 1 hr 30 min'),current);
    assert(history.includes('55 min of 1 hr 30 min'),history);
  });

  const reader=await browser.newContext({viewport:{width:1440,height:1000}});
  const pub=await reader.newPage();const errors=[];pub.on('pageerror',e=>errors.push(e.message));
  await pub.addInitScript(()=>{window.__csp=[];document.addEventListener('securitypolicyviolation',e=>window.__csp.push(e.violatedDirective));});
  await step('About follows the draft and contact icons have labelled links',async()=>{
    const response=await pub.goto(BASE+'/about');
    assert((await pub.locator('.about-story').innerText()).includes('public commonplace book'));
    assert((await pub.locator('.about-prose blockquote').innerText()).includes('I can never read all the books'));
    assert(await pub.locator('a[href="mailto:hello@example.test"]').count()===1);
    assert(await pub.locator('.contact-link svg').count()===2);
    assert(!response.headers()['set-cookie']);
    await pub.waitForFunction(()=>document.querySelector('.about-photo img')?.naturalWidth>0);
    await pub.screenshot({path:'/tmp/blog-about-desktop.png',fullPage:true});
  });
  await step('Now and Shelf link to actual notes and avoid private content',async()=>{
    await pub.goto(BASE+'/now');assert(await pub.locator('.shelf-card').count()===4);
    assert(!(await pub.locator('body').innerText()).includes('PRIVATE'));
    assert(await pub.locator('.book-progress').first().getAttribute('value')==='9');
    await pub.screenshot({path:'/tmp/blog-now-desktop.png',fullPage:true});
    await pub.goto(BASE+'/shelf');await pub.screenshot({path:'/tmp/blog-shelf-desktop.png',fullPage:true});
  });
  await step('Site pages changes appear on Home and About with an uploaded image',async()=>{
    await page.goto(BASE+'/admin/site-pages');
    const fields=['#site-author','#site-bio','#home-intro','#home-body','#about-body','#about-alt'];
    const originals=await Promise.all(fields.map(selector=>page.inputValue(selector)));
    const originalImage=await page.locator('[data-image-url]').inputValue();
    try {
      const values=['Test Writer','An updated bio.','A different welcome.','## A custom Home section','## A custom About section','Test image description'];
      for(let i=0;i<fields.length;i++)await page.fill(fields[i],values[i]);
      await page.setInputFiles('#about-image-file',testImage);
      await page.getByText('Image ready. Save to apply.',{exact:true}).waitFor();
      await Promise.all([page.waitForNavigation(),page.getByRole('button',{name:'Save pages'}).click()]);
      await pub.goto(BASE+'/');
      assert((await pub.locator('#welcome-title').innerText()).includes('Test Writer'));
      assert(await pub.getByRole('heading',{name:'A custom Home section'}).isVisible());
      assert(await pub.locator('a[href="/about"]').count()===1,'redundant About links');
      await pub.goto(BASE+'/about');
      assert(await pub.getByRole('heading',{name:'A custom About section'}).isVisible());
      const image=pub.getByAltText('Test image description');
      assert((await image.getAttribute('src')).startsWith('/media/'),'upload not displayed');
      await pub.waitForFunction(()=>document.querySelector('.about-photo img')?.naturalWidth>0);
    } finally {
      await page.goto(BASE+'/admin/site-pages');
      for(let i=0;i<fields.length;i++)await page.fill(fields[i],originals[i]);
      await page.locator('[data-image-url]').evaluate((el,value)=>{el.value=value;},originalImage);
      await Promise.all([page.waitForNavigation(),page.getByRole('button',{name:'Save pages'}).click()]);
    }
  });
  await step('shelf combines filters and sorts public items, and Home shows all categories',async()=>{
    await pub.goto(BASE+'/shelf?kind=film&status=finished&sort=rated');
    assert(await pub.locator('.shelf-card').count()===1,'wrong filtered result count');
    assert((await pub.locator('.shelf-statuses [aria-current]').innerText()).includes('Finished 1'),'finished count mismatch');
    assert(await pub.locator('#shelf-sort').inputValue()==='rated','sort lost');
    await pub.locator('.shelf-statuses a').filter({hasText:'In progress'}).click();
    assert(await pub.locator('.shelf-card').count()===0,'status filter was ignored');
    assert(new URL(pub.url()).searchParams.get('sort')==='rated','filter lost sort');
    await pub.goto(BASE+'/');
    assert(await pub.locator('.home-current-link').count()===4,'active category hidden from Home');
    assert(await pub.locator('.site-footer a[href="/shelf"]').count()===1,'Shelf missing from footer');
  });
  await step('the icon stays blank and disabled Spotify performs no public requests',async()=>{
    assert(await pub.locator('link[rel="icon"]').count()===0,'a site icon was added');
    const favicon=await reader.request.get(BASE+'/favicon.ico');assert(favicon.status()===204);
    const listening=await reader.request.get(BASE+'/api/listening');assert(listening.status()===204);
    assert(listening.headers()['cache-control']==='no-store');
    assert(!listening.headers()['set-cookie']);
    assert(await pub.locator('#listening-card').count()===0);
  });
  await step('new pages and quick entry fit narrow screens',async()=>{
    for(const width of [320,390,768,1440]){
      await pub.setViewportSize({width,height:844});
      for(const path of ['/about','/now','/shelf','/shelf/'+bookID]){
        await pub.goto(BASE+path);assert(await pub.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),'overflow '+width+' '+path);
      }
      await page.setViewportSize({width,height:844});await page.goto(BASE+'/admin/now?item='+bookID);
      assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),'admin overflow '+width);
    }
    await pub.setViewportSize({width:390,height:844});await pub.goto(BASE+'/about');await pub.screenshot({path:'/tmp/blog-about-mobile.png',fullPage:true});
    await pub.goto(BASE+'/now');await pub.screenshot({path:'/tmp/blog-now-mobile.png',fullPage:true});
    await page.setViewportSize({width:390,height:844});await page.goto(BASE+'/admin/now?item='+bookID);await page.screenshot({path:'/tmp/blog-progress-admin-mobile.png',fullPage:true});
  });
  await step('dark mode keeps the personal pages readable',async()=>{
    await pub.setViewportSize({width:1440,height:1000});await pub.goto(BASE+'/now');await pub.locator('#theme-toggle').click();await pub.locator('#theme-toggle').click();
    assert(await pub.evaluate(()=>getComputedStyle(document.body).backgroundColor)==='rgb(22, 21, 19)');
    await pub.screenshot({path:'/tmp/blog-now-dark.png',fullPage:true});
  });
  await step('no JavaScript errors or CSP violations',async()=>{
    assert(errors.length===0,JSON.stringify(errors));assert((await pub.evaluate(()=>window.__csp)).length===0);
    assert(problems.length===0,JSON.stringify(problems));
  });
  await reader.close();
}finally{
  await page.goto(BASE+'/admin/now');
  await page.evaluate(async ids=>{const csrf=document.querySelector('input[name="_csrf"]').value;for(const id of ids)await fetch('/admin/shelf/'+id+'/delete',{method:'POST',headers:{'X-CSRF-Token':csrf,Accept:'application/json'}});},ids);
  await browser.close();
}
process.exit(summary()?1:0);
