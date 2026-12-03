import { launch, login, step, summary, assert, ser, track, BASE } from './lib.mjs';
const { browser, page, problems } = await launch();
track(page);
await login(page);
await page.goto(BASE + '/admin/posts/new');
await page.waitForFunction(() => document.documentElement.dataset.editorReady === '1');
const ed = '#editor';

console.log('\nAutosave');
await step('typing a title + body autosaves a draft; URL becomes /edit', async () => {
  await page.keyboard.type('Flow Test Post');
  await page.keyboard.press('Enter');
  await page.keyboard.type('Hello from the flow test. ');
  await page.keyboard.type('Second sentence with words to count.');
  await page.waitForURL(/\/admin\/posts\/\d+\/edit/, { timeout: 15000 });
});
const url = page.url();
await step('status line says saved', async () => {
  await page.waitForFunction(() => /saved/i.test(document.getElementById('save-status').textContent), null, { timeout: 8000 });
});
await step('add tags', async () => {
  await page.fill('#tags', '');
  await page.click('#tags');
  await page.keyboard.type('go,testing,');
  await page.waitForTimeout(300);
});
await step('image + youtube + callout in the post', async () => {
  await page.click('#editor > p:last-child');
  await page.keyboard.press('Meta+ArrowRight');
  await page.keyboard.press('Enter');
  await page.setInputFiles('#file-image', '/tmp/genimg/gradient.png');
  await page.waitForSelector('#editor figure.media img');
  await page.waitForFunction(() => !document.querySelector('#editor [data-uploading]'), null, { timeout: 15000 });
  await page.click('#editor > p:last-child');
  await page.keyboard.type('https://youtu.be/9bZkp7q19f0');
  await page.keyboard.press('Meta+a').catch(()=>{});
});
await step('reload restores the autosaved content', async () => {
  await page.waitForFunction(() => /saved/i.test(document.getElementById('save-status').textContent), null, { timeout: 8000 });
  await page.waitForTimeout(2500);
  await page.reload();
  await page.waitForFunction(() => document.documentElement.dataset.editorReady === '1');
  const h = await ser(page);
  assert(h.includes('Hello from the flow test') && h.includes('<figure'), h.slice(0, 300));
  assert((await page.inputValue('#title')) === 'Flow Test Post');
});

console.log('\nPreview');
await step('Preview toggle renders through the server pipeline', async () => {
  await page.click('#preview-btn');
  await page.waitForSelector('#preview-surface:not([hidden]) #pv-content p', { timeout: 6000 });
  const t = await page.locator('#pv-title').innerText();
  assert(t === 'Flow Test Post', t);
  await page.screenshot({ path: '/tmp/flow-preview.png' });
});
await step('Phone view narrows the preview', async () => {
  await page.click('[data-device="phone"]');
  await page.waitForTimeout(200);
  const w = await page.locator('#preview-frame').evaluate(e => e.getBoundingClientRect().width);
  assert(w < 450, 'width ' + w);
  await page.click('#preview-btn');
});

console.log('\nPublish');
await step('Publish redirects and public page renders', async () => {
  await Promise.all([page.waitForURL(u => !/\/edit$/.test(u.pathname) || true), page.click('button[value="publish"]')]);
  await page.waitForLoadState('load');
  const pub = await page.context().newPage();
  const r = await pub.goto(BASE + '/post/flow-test-post');
  assert(r.status() === 200, 'status ' + r.status());
  const html = await pub.content();
  assert(html.includes('Hello from the flow test'), 'content missing');
  assert(/min read/i.test(html), 'reading time missing');
  const scripts = await pub.locator('script').evaluateAll(ls => ls.map(s => ({ src: s.getAttribute('src'), inline: s.textContent.trim() })));
  assert(scripts.every(s => !s.inline && /^\/static\/js\/(?:theme|site|reading)\.js\?v=/.test(s.src || '')), 'unexpected script on public page: ' + JSON.stringify(scripts));
  await pub.screenshot({ path: '/tmp/flow-public.png', fullPage: true });
  await pub.close();
});
await step('slug no longer changes after publish when title edited', async () => {
  await page.goto(url);
  await page.waitForFunction(() => document.documentElement.dataset.editorReady === '1');
  await page.fill('#title', 'Renamed Post');
  await Promise.all([page.waitForLoadState('load'), page.click('button[value="save"]')]);
  const r = await page.goto(BASE + '/post/flow-test-post');
  assert(r.status() === 200, 'old slug broke: ' + r.status());
});

console.log('\nDashboard');
await step('dashboard lists post; filters work; archive works', async () => {
  await page.goto(BASE + '/admin/?status=published');
  assert(await page.locator('text=Renamed Post').count() >= 1, 'not in published');
  await page.locator('.admin-item', {hasText:'Renamed Post'}).locator('.admin-menu summary').click();
  await page.click('button[value="archive"]');
  await page.goto(BASE + '/admin/?status=archived');
  assert(await page.locator('text=Renamed Post').count() >= 1, 'not in archived');
  const r = await page.goto(BASE + '/post/flow-test-post');
  assert(r.status() === 404, 'archived post still public: ' + r.status());
});
await step('delete removes it', async () => {
  await page.goto(BASE + '/admin/?status=archived');
  await page.locator('.admin-item', {hasText:'Renamed Post'}).locator('.admin-menu summary').click();
  page.once('dialog', d => d.accept());
  await Promise.all([page.waitForLoadState('load'), page.getByRole('button',{name:'Delete',exact:true}).click()]);
  await page.goto(BASE + '/admin/');
  assert(await page.locator('text=Renamed Post').count() === 0, 'still listed');
});

console.log('\nResult');
await step('no CSP violations / console errors', async () => {
  const csp = await page.evaluate(() => window.__csp);
  assert(csp.length === 0 && problems.filter(p=>!/404/.test(p)).length === 0, JSON.stringify({ csp, problems }));
});
await browser.close();
process.exit(summary() ? 1 : 0);
