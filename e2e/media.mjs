import { launch, login, step, summary, assert, ser, track, BASE } from './lib.mjs';
import fs from 'fs';

const { browser, page, problems } = await launch();
track(page);
await login(page);
await page.goto(BASE + '/admin/posts/new');
await page.waitForFunction(() => document.documentElement.dataset.editorReady === '1');
const mod = process.platform === 'darwin' ? 'Meta' : 'Control';

await page.keyboard.type('Media test post');
await page.keyboard.press('Enter');
await page.keyboard.type('Before the picture.');
await page.keyboard.press('Enter');

const fig = '#editor figure.media';
const notDone = () => page.waitForFunction(() => !document.querySelector('#editor [data-uploading]'), null, { timeout: 15000 });

console.log('\nImage upload');
await step('uploading a 1800×1200 PNG inserts a figure with compressed JPEG + size attributes', async () => {
  await page.setInputFiles('#file-image', '/tmp/genimg/gradient.png');
  await page.waitForSelector(fig);
  await notDone();
  const img = page.locator(fig + ' img');
  const src = await img.getAttribute('src');
  assert(/^\/media\/[a-f0-9]{16}\.jpg$/.test(src), 'src was ' + src + ' (PNG should become JPEG)');
  assert(await img.getAttribute('width') === '1600', 'width attr ' + await img.getAttribute('width'));
  assert(await img.getAttribute('height') === '1067', 'height attr ' + await img.getAttribute('height'));
});
await step('a paragraph exists after the figure so the caret can continue', async () => {
  const tail = await page.evaluate(() => document.getElementById('editor').lastElementChild.tagName);
  assert(tail === 'P', tail);
});
await step('serialized HTML is clean (no editor-only attributes)', async () => {
  const h = await ser(page);
  assert(/<figure class="media a-center"><img src="\/media\/[a-f0-9]+\.jpg" alt="" width="1600" height="1067"><\/figure>/.test(h), h);
  assert(!/contenteditable|data-ui|is-selected|draggable|uploading/.test(h), h);
});

console.log('\nSelecting, resizing, aligning');
await step('clicking the image selects it and shows the bar + resize handles', async () => {
  await page.click(fig + ' img');
  await page.waitForSelector(fig + '.is-selected .media-bar');
  assert(await page.locator(fig + ' .rz').count() === 2, 'expected 2 handles');
});
await step('dragging the right handle changes the width', async () => {
  const before = await page.locator(fig + ' img').boundingBox();
  const h = await page.locator(fig + ' .rz-r').boundingBox();
  await page.mouse.move(h.x + h.width / 2, h.y + h.height / 2);
  await page.mouse.down();
  await page.mouse.move(h.x - 120, h.y + h.height / 2, { steps: 6 });
  await page.mouse.up();
  const after = await page.locator(fig + ' img').boundingBox();
  assert(after.width < before.width - 150, `width ${before.width} -> ${after.width}`);
  const attr = Number(await page.locator(fig + ' img').getAttribute('width'));
  assert(Math.abs(attr - after.width) < 3, `attr ${attr} vs rendered ${after.width}`);
  const hAttr = Number(await page.locator(fig + ' img').getAttribute('height'));
  assert(Math.abs(hAttr / attr - 1067 / 1600) < 0.01, 'aspect ratio broken');
});
await step('the 50% preset sets half the editor width', async () => {
  await page.click('.media-bar [data-do="w-50"]');
  const w = Number(await page.locator(fig + ' img').getAttribute('width'));
  const ew = await page.evaluate(() => document.getElementById('editor').clientWidth);
  assert(Math.abs(w - ew / 2) < 3, `width ${w}, editor ${ew}`);
});
await step('alignment buttons switch the figure class', async () => {
  await page.click('.media-bar [data-do="a-right"]');
  assert(await page.locator(fig + '.a-right').count() === 1);
  await page.click('.media-bar [data-do="a-left"]');
  assert(await page.locator(fig + '.a-left').count() === 1);
  await page.click('.media-bar [data-do="a-center"]');
});
await step('alt text can be set through the Alt button', async () => {
  await page.click('.media-bar [data-do="alt"]');
  await page.waitForSelector('.popover input');
  await page.keyboard.type('A colourful gradient');
  await page.keyboard.press('Enter');
  const h = await ser(page);
  assert(h.includes('alt="A colourful gradient"'), h);
});
await step('captions are editable and saved as <figcaption>', async () => {
  await page.click(fig + ' figcaption');
  await page.keyboard.type('Figure 1: a gradient');
  const h = await ser(page);
  assert(h.includes('<figcaption>Figure 1: a gradient</figcaption>'), h);
});
await step('Backspace on a selected image deletes it; undo brings it back', async () => {
  await page.click(fig + ' img');
  await page.waitForSelector(fig + '.is-selected');
  await page.keyboard.press('Backspace');
  assert(await page.locator(fig).count() === 0, 'figure not removed');
  await page.keyboard.press(mod + '+z');
  assert(await page.locator(fig).count() === 1, 'undo did not restore the figure');
  assert((await ser(page)).includes('Figure 1: a gradient'), 'caption lost on undo');
});

console.log('\nDrag & drop, paste, other media');
await step('dropping an image file uploads it at the drop position', async () => {
  const before = await page.locator(fig).count();
  await page.evaluate(async () => {
    const bytes = Uint8Array.from(atob('R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7'), c => c.charCodeAt(0));
    const dt = new DataTransfer();
    dt.items.add(new File([bytes], 'dot.gif', { type: 'image/gif' }));
    const surface = document.getElementById('edit-surface');
    surface.dispatchEvent(new DragEvent('dragover', { dataTransfer: dt, bubbles: true, cancelable: true }));
    surface.dispatchEvent(new DragEvent('drop', { dataTransfer: dt, bubbles: true, cancelable: true, clientX: 300, clientY: 200 }));
  });
  await page.waitForFunction(n => document.querySelectorAll('#editor figure.media').length === n + 1, before, { timeout: 8000 });
  await notDone();
  const srcs = await page.locator(fig + ' img').evaluateAll(l => l.map(i => i.getAttribute('src')));
  assert(srcs.some(x => /\.gif$/.test(x)), 'gif not kept as gif: ' + srcs.join(','));
});
await step('pasting a screenshot from the clipboard uploads it', async () => {
  const before = await page.locator(fig).count();
  await page.click('#editor > p:last-child');
  await page.evaluate(() => {
    const bytes = Uint8Array.from(atob('R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7'), c => c.charCodeAt(0));
    const dt = new DataTransfer();
    dt.items.add(new File([bytes], 'image.gif', { type: 'image/gif' }));
    document.getElementById('editor').dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true }));
  });
  await page.waitForFunction(n => document.querySelectorAll('#editor figure.media').length === n + 1, before, { timeout: 8000 });
  await notDone();
});
await step('a real-looking MP4 is accepted and becomes a <video>', async () => {
  await page.click('#editor > p:last-child');
  await page.setInputFiles('#file-video', '/tmp/genimg/fake.mp4');
  await page.waitForSelector(fig + ' video', { timeout: 8000 });
  await notDone();
  const src = await page.locator(fig + ' video').getAttribute('src');
  assert(/^\/media\/[a-f0-9]{16}\.mp4$/.test(src), src);
});
await step('a script disguised as .mp4 is rejected', async () => {
  const before = await page.locator(fig).count();
  await page.click('#editor > p:last-child');
  await page.setInputFiles('#file-video', '/tmp/genimg/evil.mp4');
  await page.waitForFunction(() => /failed|supported/i.test(document.getElementById('save-status').textContent), null, { timeout: 8000 });
  assert(await page.locator(fig).count() === before, 'placeholder was not removed');
});
await step('a script disguised as .png is rejected', async () => {
  await page.setInputFiles('#file-image', '/tmp/genimg/evil.png');
  await page.waitForFunction(() => /failed/i.test(document.getElementById('save-status').textContent), null, { timeout: 8000 });
});

console.log('\nYouTube');
await step('toolbar button embeds a YouTube video via the nocookie domain', async () => {
  await page.click('#editor > p:last-child');
  await page.click('.editor-toolbar [data-act="youtube"]');
  await page.waitForSelector('.popover input');
  await page.keyboard.type('https://www.youtube.com/watch?v=dQw4w9WgXcQ');
  await page.keyboard.press('Enter');
  await page.waitForSelector('#editor .embed iframe');
  const h = await ser(page);
  assert(h.includes('<div class="embed"><iframe src="https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ"'), h.slice(-300));
});
await step('pasting a bare YouTube URL into an empty line embeds it', async () => {
  await page.click('#editor > p:last-child');
  const before = await page.locator('#editor .embed').count();
  await page.evaluate(() => {
    const dt = new DataTransfer();
    dt.setData('text/plain', 'https://youtu.be/9bZkp7q19f0');
    document.getElementById('editor').dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true }));
  });
  await page.waitForFunction(n => document.querySelectorAll('#editor .embed').length === n + 1, before, { timeout: 3000 });
});
await step('an invalid YouTube link is refused with a message', async () => {
  await page.click('#editor > p:last-child');
  await page.click('.editor-toolbar [data-act="youtube"]');
  await page.waitForSelector('.popover input');
  await page.keyboard.type('https://example.com/video');
  await page.keyboard.press('Enter');
  await page.waitForFunction(() => /does not look like/i.test(document.getElementById('save-status').textContent));
});

console.log('\nDivider & block menu');
await step('the toolbar divider button inserts an <hr>', async () => {
  await page.click('#editor > p:last-child');
  await page.click('.editor-toolbar [data-act="divider"]');
  assert((await ser(page)).includes('<hr>'));
});
await step('hovering a block shows the gutter; the block menu moves a block', async () => {
  const p = page.locator('#editor > p').first();
  await p.scrollIntoViewIfNeeded();
  const box = await p.boundingBox();
  await page.mouse.move(box.x + 40, box.y + 8);
  await page.waitForSelector('.gutter.is-visible');
  await page.click('.gutter [data-g="menu"]');
  await page.waitForSelector('.menu');
  const titles = await page.locator('.menu .menu-item').allInnerTexts();
  assert(titles.some(t => /Duplicate/.test(t)) && titles.some(t => /Heading 1/.test(t)), titles.join('|'));
  await page.keyboard.press('Escape');
});

console.log('\nResult');
await step('no CSP violations or console errors during the whole session', async () => {
  const csp = await page.evaluate(() => window.__csp);
  const real = problems.filter(p => !/Failed to load resource.*(415|404)/.test(p));
  assert(csp.length === 0 && real.length === 0, JSON.stringify({ csp, real }));
});

await page.screenshot({ path: '/tmp/editor-media.png', fullPage: true });
await browser.close();
process.exit(summary() ? 1 : 0);
