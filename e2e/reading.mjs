import { launch, login, step, summary, assert, track, BASE } from './lib.mjs';

const { browser, context, page, problems } = await launch();
track(page);
await login(page);
let postId, postURL;
const title = 'Reader experience regression';
const paragraph = 'Small, deliberate choices make a website easier to read. Clear typography, comfortable spacing, and useful navigation let the writing take the lead. A personal blog can feel welcoming without adding distractions or making the page heavy. ';
const article = '<p>' + paragraph.repeat(3) + '</p>' +
  '<h2>Start with the words</h2><p>' + paragraph.repeat(5) + '</p>' +
  '<p><span class="c-red bg-yellow">Color and highlighting survive publication.</span></p>' +
  '<h3>Leave room to breathe</h3><p>' + paragraph.repeat(4) + '</p>' +
  '<pre><code class="language-go">func main() {\n    fmt.Println("Hello, reader")\n}</code></pre>' +
  '<h2>Keep the details useful</h2><p>' + paragraph.repeat(5) + '</p>' +
  '<h2 dir="rtl">خواندن به زبان فارسی</h2><p dir="rtl">' + 'خواندن یک نوشته باید ساده و دلپذیر باشد. فاصلهٔ مناسب میان سطرها و انتخاب قلم خوانا به تمرکز بر متن کمک می‌کند. '.repeat(12) + '</p>' +
  '<h2>Start with the words</h2><p>' + paragraph.repeat(3) + '</p>';
try {
  await step('introductions autosave and survive reload', async () => {
    await page.goto(BASE + '/admin/posts/new');
    await page.waitForFunction(() => document.documentElement.dataset.editorReady === '1');
    await page.fill('#title', title);
    await page.fill('#intro', 'An optional opening, written separately from the article. مقدمهٔ کوتاه');
    await page.evaluate(() => { Ed.load('<p>Select this sentence.</p><p>Another paragraph.</p>'); Ed.changed(); });
    await page.waitForURL(/\/admin\/posts\/\d+\/edit$/);
    postId = await page.locator('#post-editor').getAttribute('data-post-id');
    await page.reload();
    await page.waitForFunction(() => document.documentElement.dataset.editorReady === '1');
    assert((await page.inputValue('#intro')).includes('مقدمهٔ کوتاه'), 'introduction was lost');
  });

  await step('font choices show the current font and identify mixed selections', async () => {
    await page.evaluate(() => {
      const range = document.createRange(); range.selectNodeContents(document.querySelector('#editor p'));
      getSelection().removeAllRanges(); getSelection().addRange(range);
      Ed.saveSel(); Ed.applyClass('f','sahel');
    });
    await page.click('[data-act="font"]');
    assert(await page.locator('.font-options [data-font="sahel"]').getAttribute('aria-pressed') === 'true', 'Sahel is not highlighted');
    assert((await page.locator('.font-current').innerText()).includes('Sahel'), 'current-font label missing');
    await page.keyboard.press('Escape');
    await page.evaluate(() => {
      const range = document.createRange(); range.selectNodeContents(document.getElementById('editor'));
      getSelection().removeAllRanges(); getSelection().addRange(range); Ed.saveSel();
    });
    await page.click('[data-act="font"]');
    assert(await page.locator('.font-current').innerText() === 'Mixed fonts', 'mixed fonts were misidentified');
    assert(await page.locator('.font-options [aria-pressed="true"]').count() === 0, 'mixed selection highlights a font');
    await page.keyboard.press('Escape');
  });

  await step('preview and published post show the authored introduction', async () => {
    await page.evaluate(html => { Ed.load(html); Ed.changed(); }, article);
    await page.setInputFiles('#file-image', '/tmp/genimg/gradient.png');
    await page.waitForSelector('#editor figure.media img');
    await page.waitForFunction(() => !document.querySelector('#editor [data-uploading]'));
    await page.evaluate(()=>{
      const figure=Ed.editor.querySelector('figure.media');
      const copy=figure.cloneNode(true);
      copy.querySelector('img').alt='Second gallery image';
      const gallery=document.createElement('div');
      gallery.className='gallery';
      figure.replaceWith(gallery);
      gallery.append(figure,copy);
      Ed.changed();
    });
    await page.click('#preview-btn');
    await page.waitForSelector('#preview-surface:not([hidden])');
    assert((await page.locator('#pv-intro').innerText()).includes('optional opening'), 'preview introduction missing');
    await page.click('#preview-btn');
    await Promise.all([page.waitForNavigation(), page.click('button[value="publish"]')]);
    await page.waitForFunction(() => document.documentElement.dataset.editorReady === '1');
    postURL = await page.locator('.permalink a').getAttribute('href');
  });

  const reader = await browser.newContext({viewport:{width:1440,height:1000},permissions:['clipboard-read','clipboard-write']});
  const publicPage = await reader.newPage();
  track(publicPage);
  const readerProblems=[];
  publicPage.on('pageerror', error => readerProblems.push(error.message));
  await publicPage.addInitScript(() => { window.__csp=[]; document.addEventListener('securitypolicyviolation', e => window.__csp.push(e.violatedDirective)); });

  await step('the welcome page and archive are separate and cookie-free', async () => {
    const response = await publicPage.goto(BASE + '/');
    assert(await publicPage.locator('#welcome-title').isVisible(), 'welcome missing');
    assert((await publicPage.locator('#welcome-title').innerText()).includes('Rouzbeh'), 'author name missing');
    assert(!response.headers()['set-cookie'], 'anonymous welcome created a session');
    await publicPage.screenshot({path:'/tmp/blog-welcome-desktop.png',fullPage:true});
    await publicPage.getByRole('link',{name:'All posts'}).click();
    assert(new URL(publicPage.url()).pathname === '/posts', 'archive route missing');
    assert(await publicPage.getByRole('heading',{name:'Posts',exact:true}).isVisible());
  });

  await step('the magnifier opens search and submits to results', async () => {
    await publicPage.locator('.nav-search summary').click();
    await publicPage.fill('#nav-query', title);
    await publicPage.press('#nav-query','Enter');
    await publicPage.waitForURL(/\/search\?q=/);
    assert(await publicPage.locator('.post-list a').filter({hasText:title}).count() === 1, 'search did not find the post');
    await publicPage.locator('.nav-search summary').click();
    await publicPage.keyboard.press('Escape');
    assert(!await publicPage.locator('.nav-search').evaluate(el=>el.open), 'Escape did not close search');
  });

  await step('article hierarchy, sidebar contents, and bilingual heading links are present', async () => {
    await publicPage.goto(BASE + postURL);
    assert(await publicPage.locator('.post-header .post-introduction').isVisible());
    const contents = publicPage.locator('.article-sidebar .table-of-contents nav');
    const hasHorizontalOverflow = await contents.evaluate(el => el.scrollWidth > el.clientWidth);
    assert(!hasHorizontalOverflow, 'desktop contents scrolls horizontally');
    assert(await publicPage.locator('.post-header .tag').count() === 0, 'tags crowd the heading');
    assert(await publicPage.locator('.author-note').isVisible());
    assert(await publicPage.locator('.article-sidebar').isVisible());
    assert(await publicPage.locator('.article-sidebar .table-of-contents a').count() === 5);
    const ids = await publicPage.locator('#article-body h2, #article-body h3').evaluateAll(headings=>headings.map(h=>h.id));
    assert(ids.length===new Set(ids).size && ids.some(id=>id.includes('فارسی')), JSON.stringify(ids));
    await publicPage.screenshot({path:'/tmp/blog-reading-desktop.png',fullPage:false});
  });

  await step('published text keeps both color and highlight in light and dark mode', async () => {
    for (const colorScheme of ['light','dark']) {
      await publicPage.emulateMedia({colorScheme});
      const styled = await publicPage.locator('#article-body .c-red.bg-yellow').evaluate(el=>{
        const style=getComputedStyle(el);
        return style.color!==getComputedStyle(el.parentElement).color &&
          style.backgroundColor!=='rgba(0, 0, 0, 0)';
      });
      assert(styled,'saved formatting not visible in '+colorScheme);
    }
    await publicPage.emulateMedia({colorScheme:'light'});
  });
  await step('reading progress follows the article and current section is highlighted', async () => {
    assert(Number(await publicPage.locator('#reading-progress').getAttribute('value')) === 0, 'progress does not start at zero');
    const link = publicPage.locator('.article-sidebar a').filter({hasText:'Keep the details useful'});
    await link.click();
    await publicPage.waitForFunction(()=>document.querySelector('.article-sidebar a[aria-current="location"]')?.textContent==='Keep the details useful');
    const value=await publicPage.locator('#reading-progress').evaluate(el=>el.value);
    assert(value>0 && value<100,'invalid mid-article progress: '+value);
    assert(await publicPage.locator('.article-sidebar').evaluate(el=>getComputedStyle(el).position)==='sticky');
    const sidebar = await publicPage.locator('.article-sidebar').boundingBox();
    assert(sidebar.y > 0 && sidebar.y < 200, 'sidebar scrolled out of view: ' + JSON.stringify(sidebar));
    await publicPage.evaluate(()=>{ const r=document.getElementById('article-body').getBoundingClientRect(); scrollTo(0,scrollY+r.bottom-innerHeight+20); });
    await publicPage.waitForFunction(()=>document.getElementById('reading-progress').value>=99);
  });

  await step('code copy excludes the toolbar and keeps syntax highlighting', async () => {
    const block=publicPage.locator('.code-block');
    assert((await block.locator('.code-tools > span').innerText())==='go');
    assert(await block.locator('.chroma .kd').count()>0,'syntax highlighting missing');
    await block.getByRole('button',{name:'Copy code'}).click();
    await publicPage.waitForFunction(()=>document.querySelector('.code-copy').textContent==='Copied');
    const copied=await publicPage.evaluate(()=>navigator.clipboard.readText());
    assert(copied.includes('fmt.Println') && !copied.includes('Copied'),'copied toolbar text');
  });

  await step('image enlargement supports Escape and restores keyboard focus', async () => {
    const image=publicPage.locator('.image-zoom').first();
    await image.click();
    assert(await publicPage.locator('.image-viewer').isVisible());
    await publicPage.keyboard.press('ArrowRight');
    assert(await publicPage.locator('.viewer-media img').getAttribute('alt')==='Second gallery image','next image did not open');
    await publicPage.getByRole('button',{name:'Previous'}).click();
    assert((await publicPage.locator('.viewer-navigation').innerText()).includes('1 of 2'),'previous image did not open');
    await publicPage.keyboard.press('Escape');
    await publicPage.waitForFunction(()=>!document.querySelector('.image-viewer').open);
    assert(await image.evaluate(el=>el===document.activeElement),'focus was not restored');
  });

  await step('copy link shares the canonical post URL', async () => {
    await publicPage.locator('#copy-post-link').click();
    assert(await publicPage.evaluate(async()=>new URL(await navigator.clipboard.readText()).pathname)===postURL,'incorrect copied link');
  });

  await step('mobile contents collapse and all reader pages fit narrow screens', async () => {
    for (const width of [320,390,768]) {
      await publicPage.setViewportSize({width,height:844});
      for (const route of ['/', '/posts', postURL]) {
        await publicPage.goto(BASE+route);
        assert(await publicPage.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),'overflow at '+width+' '+route);
      }
    }
    await publicPage.setViewportSize({width:390,height:844});
    await publicPage.goto(BASE+postURL);
    assert(!await publicPage.locator('.article-sidebar').isVisible());
    assert(!await publicPage.locator('.mobile-contents details').evaluate(el=>el.open));
    await publicPage.locator('.mobile-contents summary').click();
    await publicPage.locator('.mobile-contents a').filter({hasText:'خواندن به زبان فارسی'}).click();
    assert(!await publicPage.locator('.mobile-contents details').evaluate(el=>el.open));
    await publicPage.goto(BASE+postURL);
    await publicPage.screenshot({path:'/tmp/blog-reading-mobile.png',fullPage:false});
    await publicPage.goto(BASE+'/');
    await publicPage.screenshot({path:'/tmp/blog-welcome-mobile.png',fullPage:true});
  });

  await step('dark mode and reduced motion retain the reading tools', async () => {
    await publicPage.setViewportSize({width:1440,height:1000});
    await publicPage.emulateMedia({colorScheme:'light',reducedMotion:'reduce'});
    await publicPage.goto(BASE+postURL);
    await publicPage.locator('#theme-toggle').click();
    await publicPage.locator('#theme-toggle').click();
    assert(await publicPage.evaluate(()=>document.documentElement.dataset.theme)==='dark','theme did not change');
    assert(await publicPage.evaluate(()=>getComputedStyle(document.body).backgroundColor)==='rgb(22, 21, 19)','dark background missing');
    assert(await publicPage.locator('.article-sidebar').isVisible());
    await publicPage.screenshot({path:'/tmp/blog-reading-dark.png',fullPage:false});
    await publicPage.locator('.article-sidebar a').filter({hasText:'Keep the details useful'}).click();
    await publicPage.waitForFunction(()=>document.getElementById('reading-progress').value>0);
    await publicPage.locator('#theme-toggle').click();
    assert(await publicPage.evaluate(()=>!document.documentElement.hasAttribute('data-theme')&&!localStorage.getItem('theme')),'System reset did not clear override');
    await publicPage.emulateMedia({colorScheme:'dark'});
    assert(await publicPage.evaluate(()=>getComputedStyle(document.body).backgroundColor)==='rgb(22, 21, 19)','System did not follow OS');
  });

  await step('reading and table of contents also work with JavaScript disabled', async () => {
    const noJS=await browser.newContext({javaScriptEnabled:false,viewport:{width:1440,height:1000}});
    const p=await noJS.newPage(); await p.goto(BASE+postURL);
    assert(await p.locator('#article-body').isVisible());
    const href=await p.locator('.article-sidebar a').first().getAttribute('href');
    assert(await p.locator('[id="'+decodeURIComponent(href.slice(1))+'"]').count()===1,'server-rendered anchor missing');
    await p.locator('.nav-search summary').click();
    assert(await p.locator('#nav-query').isVisible(),'search requires JS');
    await noJS.close();
  });

  await step('reader enhancements produce no script or CSP errors', async () => {
    assert(readerProblems.length===0,JSON.stringify(readerProblems));
    assert((await publicPage.evaluate(()=>window.__csp)).length===0,'reader CSP violations');
    assert(problems.length===0,JSON.stringify(problems));
  });
  await reader.close();
} finally {
  if(postId) await page.evaluate(async id=>fetch('/admin/posts/'+id+'/delete',{method:'POST',headers:{'X-CSRF-Token':Ed.csrf,Accept:'application/json'}}),postId);
  await browser.close();
}
process.exit(summary()?1:0);
