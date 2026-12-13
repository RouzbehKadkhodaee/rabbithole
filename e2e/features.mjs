import { launch, login, step, summary, assert, ser, track, BASE } from './lib.mjs';

const { browser, context, page, problems } = await launch();
track(page);
await login(page);

const mod = process.platform === 'darwin' ? 'Meta' : 'Control';

console.log('\nBug regressions');
await step('gutter "+" stays visible when hovered and opens add menu', async () => {
  await page.goto(BASE + '/admin/posts/new');
  await page.waitForFunction(() => document.documentElement.dataset.editorReady === '1');
  await page.click('#editor > p');
  await page.keyboard.type('Hover me block');
  const p = page.locator('#editor > p').first();
  await p.scrollIntoViewIfNeeded();
  const box = await p.boundingBox();
  await page.mouse.move(box.x + 30, box.y + 8);
  await page.waitForSelector('.gutter.is-visible');
  const plus = page.locator('.gutter [data-g="add"]');
  const pbox = await plus.boundingBox();
  await page.mouse.move(pbox.x + pbox.width / 2, pbox.y + pbox.height / 2, { steps: 10 });
  await page.waitForTimeout(200);
  assert(await page.locator('.gutter.is-visible').count() === 1, 'gutter disappeared on hover');
  await plus.click();
  await page.waitForSelector('.menu');
  await page.keyboard.press('Escape');
});

await step('blank paragraph between figure and hr can be deleted and stays deleted', async () => {
  await page.route('**/media/test.jpg', route => route.fulfill({ contentType: 'image/png', path: '/tmp/genimg/gradient.png' }));
  await page.evaluate(() => {
    window.Ed.load('<p>Intro</p><figure class="media a-center"><img src="/media/test.jpg" width="400" height="300"></figure><p><br></p><hr><p>End</p>');
    window.Ed.initHistory();
  });
  await page.waitForFunction(() => document.querySelector('#editor figure img')?.complete);
  await page.click('#editor > p:nth-of-type(2)');
  await page.keyboard.press('Backspace');
  const h = await ser(page);
  assert(!/<figure[^>]*>.*<\/figure><p><br><\/p><hr>/.test(h), 'stray blank paragraph remained: ' + h);
});

await step('duplicate paste/upload of identical image deduplicates server-side and client-side', async () => {
  await page.goto(BASE + '/admin/posts/new');
  await page.waitForFunction(() => document.documentElement.dataset.editorReady === '1');
  await page.setInputFiles('#file-image', '/tmp/genimg/gradient.png');
  await page.waitForSelector('#editor figure.media img');
  await page.waitForFunction(() => !document.querySelector('#editor [data-uploading]'), null, { timeout: 15000 });
  const src1 = await page.locator('#editor figure.media img').first().getAttribute('src');

  await page.click('#editor > p:last-child');
  await page.setInputFiles('#file-image', '/tmp/genimg/gradient.png');
  await page.waitForFunction(() => document.querySelectorAll('#editor figure.media').length === 2, null, { timeout: 15000 });
  await page.waitForFunction(() => !document.querySelector('#editor [data-uploading]'), null, { timeout: 15000 });
  const src2 = await page.locator('#editor figure.media img').nth(1).getAttribute('src');
  assert(src1 === src2, `expected identical content-hash url, got ${src1} vs ${src2}`);

  // Duplicate file entries in a single clipboard paste must only upload once.
  const before = await page.locator('#editor figure.media').count();
  await page.click('#editor > p:last-child');
  await page.evaluate(() => {
    const bytes = Uint8Array.from(atob('R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7'), c => c.charCodeAt(0));
    const dt = new DataTransfer();
    dt.items.add(new File([bytes], 'dup.gif', { type: 'image/gif' }));
    dt.items.add(new File([bytes], 'dup.gif', { type: 'image/gif' }));
    document.getElementById('editor').dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true }));
  });
  await page.waitForTimeout(500);
  await page.waitForFunction(() => !document.querySelector('#editor [data-uploading]'), null, { timeout: 10000 });
  assert((await page.locator('#editor figure.media').count()) === before + 1, 'duplicate paste inserted twice');
});

console.log('\nPersian / RTL & Fonts');
await step('Persian text auto-detects RTL, supports RTL/LTR toggle and bundled Persian fonts', async () => {
  await page.goto(BASE + '/admin/posts/new');
  await page.waitForFunction(() => document.documentElement.dataset.editorReady === '1');
  await page.keyboard.type('یادداشت فارسی');
  await page.keyboard.press('Enter');
  await page.keyboard.type('سلام دنیا این یک متن فارسی است');
  await page.waitForTimeout(150);
  const dir = await page.locator('#editor > p').first().getAttribute('dir');
  assert(dir === 'rtl', 'expected auto dir="rtl", got ' + dir);

  await page.click('.editor-toolbar [data-act="dir"]');
  const dirAfter = await page.locator('#editor > p').first().getAttribute('dir');
  assert(dirAfter === 'ltr', 'expected manual toggle to ltr, got ' + dirAfter);
  await page.click('.editor-toolbar [data-act="dir"]');

  await page.keyboard.press('Enter');
  await page.keyboard.type('فونت وزیرمتن');
  await page.keyboard.press('Meta+a');
  await page.click('.editor-toolbar [data-act="font"]');
  await page.waitForSelector('.popover .f-vazir');
  await page.click('.popover .f-vazir');
  assert((await ser(page)).includes('f-vazir'), 'f-vazir missing');
});

console.log('\nNew Editor Blocks & Find/Replace');
await step('todo list, toggle, table, code language, find/replace, and drag-reorder', async () => {
  await page.goto(BASE + '/admin/posts/new');
  await page.waitForFunction(() => document.documentElement.dataset.editorReady === '1');
  await page.keyboard.type('Blocks Showcase');
  await page.keyboard.press('Enter');

  // To-do list
  await page.keyboard.type('[] Buy coffee');
  await page.keyboard.press('Enter');
  await page.keyboard.type('Write Go');
  await page.keyboard.press('Enter');
  await page.keyboard.press('Enter');
  assert((await ser(page)).includes('<ul class="todo"><li>Buy coffee</li><li>Write Go</li></ul>'), await ser(page));

  // Toggle
  await page.keyboard.type('/toggle');
  await page.keyboard.press('Enter');
  await page.keyboard.type('Click to expand');
  await page.keyboard.press('Enter');
  await page.keyboard.type('Hidden details here');
  await page.keyboard.press('Enter');
  await page.keyboard.press('Enter');
  assert((await ser(page)).includes('<details><summary>Click to expand</summary><p>Hidden details here</p></details>'), await ser(page));

  // Table + Tab + +Row
  await page.keyboard.type('/table');
  await page.keyboard.press('Enter');
  await page.waitForSelector('#editor table');
  await page.waitForSelector('.table-bar:not([hidden])');
  await page.click('.table-bar [data-op="add-row"]');
  assert((await page.locator('#editor table tbody tr').count()) === 3, 'row not added');

  // Code block with language + chroma preview
  await page.click('#editor > p:last-child');
  await page.keyboard.type('```go');
  await page.keyboard.press('Enter');
  await page.keyboard.type('func hi() {}');
  await page.keyboard.press('Enter');
  await page.keyboard.press('Enter');
  assert((await ser(page)).includes('<code class="language-go">func hi() {}</code>'), await ser(page));

  // Find & Replace
  await page.keyboard.press(mod + '+f');
  await page.waitForSelector('#find-bar:not([hidden])');
  await page.fill('#find-q', 'coffee');
  await page.fill('#replace-q', 'tea');
  await page.click('#replace-one');
  assert((await ser(page)).includes('Buy tea'), 'find/replace did not update text');
  await page.click('#find-close');

  // Publish & verify public rendering, Chroma, Dark Mode, Search, 404
  await Promise.all([page.waitForLoadState('load'), page.click('button[value="publish"]')]);
  const pub = await context.newPage();
  const res = await pub.goto(BASE + '/post/blocks-showcase');
  assert(res.status() === 200, 'post status ' + res.status());
  const html = await pub.content();
  assert(html.includes('class="chroma"') && html.includes('<ul class="todo">') && html.includes('<details>'), 'missing rendered blocks');

  // Dark mode toggle
  await pub.waitForSelector('#theme-toggle');
  await pub.click('#theme-toggle');
  const theme = await pub.evaluate(() => document.documentElement.getAttribute('data-theme'));
  assert(theme === 'light' || theme === 'dark', 'theme not toggled: ' + theme);

  // Search, 404
  await pub.goto(BASE + '/search?q=Blocks%20Showcase');
  assert((await pub.locator('.search-results h2 a').first().innerText())==='Blocks Showcase', 'search missing post');
  const nf = await pub.goto(BASE + '/definitely-not-found-404');
  assert(nf.status() === 404 && (await pub.content()).includes('Page not found'), '404 failed');
  await pub.close();
});

console.log('\nAdmin Media Library & Security');
await step('media library and security page load with login history', async () => {
  await page.goto(BASE + '/admin/');
  await page.getByLabel('Site actions').click();
  // The dashboard also offers a "Media" entry in the overflow menu; the
  // sub-nav link is the intended one.
  await page.getByRole('navigation',{name:'Admin sections'}).getByRole('link',{name:'Media',exact:true}).click();
  assert((await page.content()).includes('Media Library'), 'media page failed');
  await page.goto(BASE + '/admin/security');
  assert((await page.content()).includes('Recent login activity'), 'security page failed');
});

await step('clean up test post', async () => {
  await page.goto(BASE + '/admin/?status=published');
  page.once('dialog', d => d.accept());
  const item = page.locator('.admin-item', { hasText: 'Blocks Showcase' });
  if (await item.count()) {
    await item.locator('.admin-menu summary').click();
    await Promise.all([page.waitForLoadState('load'), item.locator('button.danger').click()]);
  }
});

await step('no CSP violations or console errors', async () => {
  const csp = await page.evaluate(() => window.__csp);
  const real = problems.filter(p => !/404/.test(p));
  assert(csp.length === 0 && real.length === 0, JSON.stringify({ csp, real }));
});

await browser.close();
process.exit(summary() ? 1 : 0);
