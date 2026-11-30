import { launch, login, step, summary, assert, track, BASE } from './lib.mjs';

const { browser, page, problems } = await launch();
track(page);
await login(page);
const ids=[];
async function create(title,body,intro=''){
  await page.goto(BASE+'/admin/posts/new');
  await page.waitForFunction(()=>document.documentElement.dataset.editorReady==='1');
  await page.fill('#title',title);
  await page.fill('#intro',intro);
  await page.evaluate(value=>{Ed.load(value);Ed.changed();},body);
  await Promise.all([page.waitForNavigation(),page.click('button[value="publish"]')]);
  ids.push(await page.locator('#post-editor').getAttribute('data-post-id'));
}
async function results(q){
  await page.goto(BASE+'/search?q='+encodeURIComponent(q));
  return page.locator('.post-list h2 a').allTextContents();
}
try{
  await step('wide-screen tabs have no horizontal or vertical overflow',async()=>{
    await page.setViewportSize({width:1440,height:900});
    await page.goto(BASE+'/admin/');
    const box=await page.locator('.tabs').evaluate(el=>({sw:el.scrollWidth,cw:el.clientWidth,sh:el.scrollHeight,ch:el.clientHeight}));
    assert(box.sw<=box.cw&&box.sh<=box.ch,JSON.stringify(box));
    await page.screenshot({path:'/tmp/blog-admin-tabs-desktop.png'});
  });
  await step('narrow-screen tabs scroll horizontally without vertical overflow',async()=>{
    await page.setViewportSize({width:320,height:680});
    const tab=page.locator('.tabs');
    const box=await tab.evaluate(el=>({sh:el.scrollHeight,ch:el.clientHeight,sw:el.scrollWidth,cw:el.clientWidth}));
    assert(box.sh<=box.ch,'vertical overflow: '+JSON.stringify(box));
    await page.getByRole('link',{name:'Archived',exact:true}).click();
    await page.waitForURL(/status=archived/);
    assert(await page.locator('.tabs a.live').innerText()==='Archived','last tab unreachable');
    await page.screenshot({path:'/tmp/blog-admin-tabs-mobile.png'});
    await page.setViewportSize({width:1440,height:900});
  });
  await step('create distinct titles with body-only and introduction-only terms',async()=>{
    await create('Nebula Concurrency in Go','<p>bodyneedle and another topic.</p>','introneedle in the introduction.');
    await create('Nebula Go Services','<p>Another body.</p>');
    await create('Nebula کتاب‌های پزشكي','<p dir="rtl">متن فارسی</p>');
  });
  await step('search requires all title terms in any order',async()=>{
    assert((await results('NEBULA go')).length===2,'case-insensitive matches missing');
    assert((await results('Go Nebula concurrency')).length===1,'reordered terms missing');
    assert((await results('Nebula Go unicorn')).length===0,'unrelated query broadened');
    assert((await page.locator('.search-summary').innerText()).includes('0 results'),'zero-result state missing');
    assert((await page.locator('.empty').innerText()).includes('No matching titles'),'search guidance missing');
  });
  await step('body HTML and introduction terms produce no false matches',async()=>{
    for(const q of ['bodyneedle','introneedle','<p>','%','_'])assert((await results(q)).length===0,'irrelevant match: '+q);
  });
  await step('Persian half-spaces and Arabic letter variants match',async()=>{
    assert((await results('کتابهاي پزشکی')).length===1,'normalized Persian query missing');
  });
  await step('RSS routes and links are removed and analytics scripts are absent',async()=>{
    for(const path of ['/feed.xml','/rss.xml']){
      const response=await page.request.get(BASE+path);assert(response.status()===404,path+' still enabled');
    }
    for(const path of ['/','/posts','/about','/now','/search']){
      await page.goto(BASE+path);
      assert(await page.locator('link[type="application/rss+xml"],a[href="/feed.xml"],script[data-domain]').count()===0,'removed markup at '+path);
      assert(!(await page.content()).includes('plausible.io'),'analytics still present');
    }
  });
  await step('no browser errors or CSP violations',async()=>{
    assert(problems.length===0,JSON.stringify(problems));
    assert((await page.evaluate(()=>window.__csp||[])).length===0,'CSP violation');
  });
}finally{
  await page.goto(BASE+'/admin/');
  const csrf=await page.locator('input[name="_csrf"]').first().inputValue();
  for(const id of ids)await page.request.post(BASE+'/admin/posts/'+id+'/delete',{form:{_csrf:csrf}});
  await browser.close();
}
process.exit(summary()?1:0);
