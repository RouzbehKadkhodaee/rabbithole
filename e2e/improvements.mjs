import { launch, login, step, summary, assert, ser, track, BASE } from './lib.mjs';

const { browser, context, page, problems } = await launch();
track(page);
await login(page);
await page.goto(BASE + '/admin/posts/new');
await page.waitForFunction(() => document.documentElement.dataset.editorReady === '1');
let postId;
const save = page.locator('button[name="action"][value="save"]');

try {
  await step('publish a test post and fade Save when unchanged', async () => {
    await page.fill('#title', 'Editor improvement regression');
    await page.evaluate(() => { Ed.load('<p>Original paragraph.</p>'); Ed.changed(); });
    await Promise.all([page.waitForURL(/\/admin\/posts\/\d+\/edit$/), page.click('button[value="publish"]')]);
    await page.waitForFunction(() => document.documentElement.dataset.editorReady === '1');
    postId = await page.locator('#post-editor').getAttribute('data-post-id');
    assert(await save.isDisabled(), 'Save should be disabled on load');
    await page.waitForFunction(() => Number(getComputedStyle(document.querySelector('button[value="save"]')).opacity) < 1);
  });

  await step('changing and reverting the title restores the saved state', async () => {
    const original = await page.inputValue('#title');
    await page.fill('#title', original + ' changed');
    await page.waitForFunction(() => !document.querySelector('button[value="save"]').disabled);
    await page.fill('#title', original);
    await page.waitForFunction(() => document.querySelector('button[value="save"]').disabled);
  });

  await step('Persian numbered lists use the selected font for text and markers', async () => {
    await page.evaluate(() => {
      Ed.load('<ol dir="rtl"><li>یک مورد فارسی</li><li>مورد دوم</li></ol><p>English paragraph.</p>');
      Ed.changed();
      const range = document.createRange();
      range.selectNodeContents(document.querySelector('#editor li'));
      window.getSelection().removeAllRanges(); window.getSelection().addRange(range);
    });
    await page.click('[data-act="font"]');
    await page.getByRole('button', { name: 'Sahel (ساحل)', exact: true }).click();
    const li = page.locator('#editor li').first();
    assert((await li.getAttribute('class')).includes('f-sahel'), 'font is missing from list item');
    assert((await li.evaluate(el => getComputedStyle(el, '::marker').fontFamily)).includes('Sahel'), 'marker uses another font');
    assert(await page.locator('#editor ol').evaluate(el => getComputedStyle(el).listStyleType) === 'persian', 'numbers are not Persian');
    assert((await ser(page)).includes('class="f-sahel"'), 'list font missing from serialized HTML');
  });

  await step('the 12-tag limit is visible and overflow is retained with feedback', async () => {
    await page.fill('#tags', Array.from({length:12}, (_, i) => 'tag' + i).join(',') + ',');
    assert(await page.locator('.chip').count() === 12, 'expected 12 tags');
    assert((await page.locator('#tag-count').innerText()).includes('12 / 12'), 'missing tag count');
    await page.fill('#tags', 'overflow');
    await page.press('#tags', 'Enter');
    assert(await page.inputValue('#tags') === 'overflow', 'overflow was silently discarded');
    assert((await page.locator('#save-status').innerText()).includes('up to 12'), 'limit feedback missing');
    assert(await page.locator('.chip').count() === 12, 'overflow was accepted');
    await page.fill('#tags', '');
  });

  await step('upload animation remains visible while the server processes the file', async () => {
    await page.route('**/admin/media', async route => {
      await new Promise(resolve => setTimeout(resolve, 500));
      await route.continue();
    });
    await page.setInputFiles('#file-image', '/tmp/genimg/gradient.png');
    await page.waitForSelector('.upload-progress');
    assert(await page.locator('.upload-progress').getAttribute('role') === 'status', 'progress lacks accessible status');
    assert(await page.locator('.upload-progress').evaluate(el => getComputedStyle(el, '::before').animationName) === 'upload-spin', 'spinner missing');
    await page.waitForFunction(() => !document.querySelector('#editor [data-uploading]'));
    await page.unroute('**/admin/media');
    assert(await page.locator('#editor figure.media img').count() === 1, await page.locator('#save-status').innerText() + ' HTML: ' + await ser(page));
  });

  await step('image width shows the active preset and updates after resizing', async () => {
    await page.click('#editor figure.media img');
    await page.click('.media-bar [data-do="w-50"]');
    assert(await page.locator('.media-size').isHidden(), 'duplicate preset width shown');
    assert(await page.locator('[data-do="w-50"]').getAttribute('aria-pressed') === 'true', 'preset is not marked active');
    await page.click('.media-bar [data-do="w-75"]');
    assert(await page.locator('[data-do="w-75"]').getAttribute('aria-pressed') === 'true', 'size did not update');
    assert(await page.locator('[data-do="w-50"]').getAttribute('aria-pressed') === 'false', 'old preset remains active');
    await page.screenshot({path:'/tmp/blog-editor-improvements-desktop.png', fullPage:true});
  });

  await step('mobile controls stay visible and reduced motion stops the spinner', async () => {
    await page.setViewportSize({width:390,height:844});
    await page.click('#editor figure.media img');
    const bar = await page.locator('.media-bar').boundingBox();
    assert(bar.x >= -1 && bar.x + bar.width <= 391, 'media toolbar overflows screen: ' + JSON.stringify(bar));
    await page.screenshot({path:'/tmp/blog-editor-improvements-mobile.png', fullPage:true});
    await page.emulateMedia({reducedMotion:'reduce'});
    assert(await page.evaluate(() => {
      const el = document.createElement('div'); el.className='upload-progress'; document.body.appendChild(el);
      const animation = getComputedStyle(el,'::before').animationName; el.remove(); return animation;
    }) === 'none', 'reduced motion ignored');
  });

  await step('no browser errors or CSP violations', async () => {
    assert(problems.length === 0, JSON.stringify(problems));
    assert((await page.evaluate(() => window.__csp)).length === 0, 'CSP violations');
  });
} finally {
  if (postId) {
    await page.evaluate(async id => {
      await fetch('/admin/posts/' + id + '/delete', {method:'POST',headers:{'X-CSRF-Token':Ed.csrf,Accept:'application/json'}});
    }, postId);
  }
  await browser.close();
}
process.exit(summary() ? 1 : 0);
