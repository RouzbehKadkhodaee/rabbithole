import { launch, login, step, summary, assert, ser, track, BASE } from './lib.mjs';
import fs from 'fs';

const { browser, page, problems } = await launch();
track(page);
await login(page);
await page.goto(BASE + '/admin/posts/new');
await page.waitForFunction(() => document.documentElement.dataset.editorReady === '1');

const ed = page.locator('#editor');
const mod = process.platform === 'darwin' ? 'Meta' : 'Control';
const word = process.platform === 'darwin' ? 'Alt' : 'Control';
const lineStart = process.platform === 'darwin' ? 'Meta+ArrowLeft' : 'Home';
const lineEnd = process.platform === 'darwin' ? 'Meta+ArrowRight' : 'End';

console.log('\nTitle & typing');
await step('Enter in title jumps into the editor', async () => {
  await page.keyboard.type('My Notion Style Post');
  await page.keyboard.press('Enter');
  assert(await page.evaluate(() => document.activeElement.id) === 'editor', 'focus not in editor');
});

console.log('\nMarkdown shortcuts');
await step('"# " makes a heading 1', async () => {
  await page.keyboard.type('# Big heading');
  await page.keyboard.press('Enter');
  const h = await ser(page);
  assert(h.startsWith('<h1>Big heading</h1>'), h);
});
await step('Enter after heading starts a plain paragraph', async () => {
  await page.keyboard.type('Intro paragraph with ');
  await page.keyboard.type('**bold**');
  await page.keyboard.type(' and ');
  await page.keyboard.type('*italic*');
  await page.keyboard.type(' and ');
  await page.keyboard.type('`code`');
  await page.keyboard.type(' and ');
  await page.keyboard.type('==marked==');
  await page.keyboard.type(' and ');
  await page.keyboard.type('~~gone~~');
  await page.keyboard.type(' text.');
  const h = await ser(page);
  assert(h.includes('<p>Intro paragraph with <strong>bold</strong> and <em>italic</em> and <code>code</code> and <mark>marked</mark> and <s>gone</s> text.</p>'), h);
});
await step('"- " makes a bullet list and double Enter leaves it', async () => {
  await page.keyboard.press('Enter');
  await page.keyboard.type('- first');
  await page.keyboard.press('Enter');
  await page.keyboard.type('second');
  await page.keyboard.press('Enter');
  await page.keyboard.press('Enter');
  await page.keyboard.type('after list');
  const h = await ser(page);
  assert(h.includes('<ul><li>first</li><li>second</li></ul><p>after list</p>'), h);
});
await step('"1. " makes a numbered list', async () => {
  await page.keyboard.press('Enter');
  await page.keyboard.type('1. one');
  await page.keyboard.press('Enter');
  await page.keyboard.type('two');
  await page.keyboard.press('Enter');
  await page.keyboard.press('Enter');
  const h = await ser(page);
  assert(h.includes('<ol><li>one</li><li>two</li></ol>'), h);
});
await step('"> " makes a quote and Enter twice leaves it', async () => {
  await page.keyboard.type('> wise words');
  await page.keyboard.press('Enter');
  await page.keyboard.press('Enter');
  await page.keyboard.type('outside quote');
  const h = await ser(page);
  assert(h.includes('<blockquote><p>wise words</p></blockquote><p>outside quote</p>'), h);
});
await step('"---" + Enter makes a divider', async () => {
  await page.keyboard.press('Enter');
  await page.keyboard.type('---');
  await page.keyboard.press('Enter');
  await page.keyboard.type('after divider');
  const h = await ser(page);
  assert(h.includes('<hr><p>after divider</p>'), h);
});
await step('``` + Enter makes a code block; Enter,Enter leaves it', async () => {
  await page.keyboard.press('Enter');
  await page.keyboard.type('```');
  await page.keyboard.press('Enter');
  await page.keyboard.type('let x = 1;');
  await page.keyboard.press('Enter');
  await page.keyboard.type('let y = 2;');
  await page.keyboard.press('Enter');
  await page.keyboard.press('Enter');
  await page.keyboard.type('after code');
  const h = await ser(page);
  assert(h.includes('<pre><code>let x = 1;\nlet y = 2;</code></pre><p>after code</p>'), h);
});
await step('Shift+Enter inserts a soft line break inside a paragraph', async () => {
  await page.keyboard.press('Enter');
  await page.keyboard.type('line one');
  await page.keyboard.press('Shift+Enter');
  await page.keyboard.type('line two');
  const h = await ser(page);
  assert(h.includes('<p>line one<br>line two</p>'), h);
});
await step('pressing Enter on an empty line keeps a blank paragraph (spacing)', async () => {
  await page.keyboard.press('Enter');
  await page.keyboard.press('Enter');
  await page.keyboard.type('spaced out');
  const h = await ser(page);
  assert(/<p>line one<br>line two<\/p><p><br><\/p><p>spaced out<\/p>/.test(h), h);
});

console.log('\nSlash menu');
await step('"/" opens the menu; typing filters; Enter applies', async () => {
  await page.keyboard.press('Enter');
  await page.keyboard.type('/h2');
  await page.waitForSelector('.menu .menu-item');
  const first = await page.locator('.menu .menu-item.is-active').innerText();
  assert(/Heading 2/.test(first), first);
  await page.keyboard.press('Enter');
  await page.keyboard.type('Second level');
  const h = await ser(page);
  assert(h.includes('<h2>Second level</h2>'), h);
  assert(await page.locator('.menu').count() === 0, 'menu still open');
});
await step('slash menu closes on Escape and leaves text alone', async () => {
  await page.keyboard.press('Enter');
  await page.keyboard.type('/cal');
  await page.waitForSelector('.menu');
  await page.keyboard.press('Escape');
  assert(await page.locator('.menu').count() === 0);
  const h = await ser(page);
  assert(h.includes('/cal'), h);
  for (let i = 0; i < 4; i++) await page.keyboard.press('Backspace');
});
await step('callout via slash menu', async () => {
  await page.keyboard.type('/callout');
  await page.keyboard.press('Enter');
  await page.keyboard.type('Remember this');
  const h = await ser(page);
  assert(h.includes('<aside class="callout"><p>Remember this</p></aside>'), h);
  await page.keyboard.press('Enter');
  await page.keyboard.press('Enter');
});

console.log('\nFormatting toolbar');
await step('select text + Ctrl/Cmd+B bolds it', async () => {
  await page.keyboard.type('format me please');
  await page.keyboard.press(lineStart);
  await page.keyboard.press('Shift+' + word + '+ArrowRight');
  await page.keyboard.press(mod + '+b');
  const h = await ser(page);
  assert(/<strong>format ?<\/strong> ?me please|<strong>format<\/strong> me please/.test(h) || h.includes('<strong>format'), h);
});
await step('bubble toolbar appears over a selection', async () => {
  await page.waitForSelector('.bubble:not([hidden])', { timeout: 2000 });
});
await step('text colour palette applies a class (not inline style)', async () => {
  await page.click('.bubble [data-act="color"]');
  await page.waitForSelector('.popover .swatch.c-red');
  const swatch = page.locator('.popover .swatch.c-red');
  assert(await swatch.evaluate(el=>getComputedStyle(el).color!==getComputedStyle(el.parentElement).color),'text color missing from swatch');
  await swatch.click();
  const h = await ser(page);
  assert(h.includes('<span class="c-red">'), h);
  assert(!/style=/.test(h), 'inline style leaked: ' + h);
});
await step('highlight palette applies a bg class', async () => {
  await page.click('.editor-toolbar [data-act="highlight"]');
  await page.waitForSelector('.popover .swatch.bg-yellow');
  const swatch = page.locator('.popover .swatch.bg-yellow');
  assert(await swatch.evaluate(el=>getComputedStyle(el).backgroundColor!==getComputedStyle(el.previousElementSibling).backgroundColor),'highlight swatches have the same background');
  await swatch.click();
  const h = await ser(page);
  assert(/class="bg-yellow"|bg-yellow/.test(h), h);
});
await step('font popover applies a font class', async () => {
  await page.click('.editor-toolbar [data-act="font"]');
  await page.waitForSelector('.popover .f-mono');
  await page.click('.popover .f-mono');
  const h = await ser(page);
  assert(h.includes('f-mono'), h);
});
await step('clearing colour removes the class', async () => {
  await page.click('.editor-toolbar [data-act="color"]');
  await page.click('.popover .swatch.reset');
  const h = await ser(page);
  assert(!h.includes('c-red'), h);
});
await step('link: Ctrl/Cmd+K popover creates an https link', async () => {
  await page.keyboard.press(mod + '+k');
  await page.waitForSelector('.popover input');
  await page.keyboard.type('example.com/page');
  await page.keyboard.press('Enter');
  const h = await ser(page);
  assert(h.includes('href="https://example.com/page"'), h);
});
await step('javascript: links are refused', async () => {
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('Shift+' + lineEnd);
  await page.keyboard.press(mod + '+k');
  await page.waitForSelector('.popover input');
  await page.keyboard.type('javascript:alert(1)');
  await page.keyboard.press('Enter');
  const h = await ser(page);
  assert(!/javascript:/i.test(h), h);
});

console.log('\nUndo / redo');
await step('undo reverts typed text, redo restores it', async () => {
  await page.keyboard.press(lineEnd);
  await page.keyboard.press('Enter');
  await page.keyboard.type('undo me please');
  await page.waitForTimeout(700);
  assert((await ser(page)).includes('undo me please'));
  await page.keyboard.press(mod + '+z');
  const undone = await ser(page);
  assert(!undone.includes('undo me please'), 'undo failed: ' + undone.slice(-160));
  await page.keyboard.press(mod + '+Shift+z');
  assert((await ser(page)).includes('undo me please'), 'redo failed');
});
await step('undo also reverts a structural change (block conversion)', async () => {
  await page.keyboard.press('Enter');
  await page.keyboard.type('## convert me ');
  await page.waitForTimeout(100);
  assert((await ser(page)).includes('<h2>'), 'no h2 created');
  await page.keyboard.press(mod + '+z');
  assert(!(await ser(page)).includes('<h2></h2>'), 'conversion not undone: ' + (await ser(page)).slice(-120));
});

console.log('\nSecurity: pasted content');
await step('pasting hostile HTML is cleaned (no script / handlers / styles / iframes)', async () => {
  await page.evaluate(() => {
    const el = document.getElementById('editor');
    el.focus();
    const dt = new DataTransfer();
    dt.setData('text/html', '<p onclick="alert(1)">hello <b>bold</b><script>alert(2)</script><img src=x onerror="alert(3)"><iframe src="https://evil.example"></iframe><a href="javascript:alert(4)">bad</a><span style="color:red">red</span></p>');
    dt.setData('text/plain', 'hello bold bad red');
    el.dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true }));
  });
  await page.waitForTimeout(200);
  const live = await page.evaluate(() => document.getElementById('editor').innerHTML);
  assert(!/<script|\son\w+=|<iframe|href="javascript|<img/i.test(live), live);
  const h = await ser(page);
  assert(h.includes('hello') && h.includes('strong'), h.slice(-300));
});
await step('pasting markdown text converts to real blocks', async () => {
  await page.keyboard.press('Enter');
  await page.evaluate(() => {
    const el = document.getElementById('editor');
    el.focus();
    const dt = new DataTransfer();
    dt.setData('text/plain', '## From markdown\n\n- alpha\n- beta\n\nSome **strong** text and a [link](https://go.dev).');
    el.dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true }));
  });
  await page.waitForFunction(() => window.Ed.serialize().includes('From markdown'), null, { timeout: 4000 });
  const h = await ser(page);
  assert(h.includes('<h2>From markdown</h2>') && h.includes('<li>alpha</li>') && h.includes('<strong>strong</strong>'), h.slice(-400));
});

await step('undo restores the text selection and recoloring replaces only the selected color', async () => {
  await page.evaluate(()=>{
    Ed.load('<p><span class="c-red"><strong>Before selected after</strong></span></p>');
    Ed.initHistory();
    const text=document.querySelector('#editor strong').firstChild;
    window.getSelection().setBaseAndExtent(text,7,text,15);
    Ed.saveSel();
  });
  await page.click('.editor-toolbar [data-act="highlight"]');
  await page.click('.popover .swatch.bg-yellow');
  assert((await ser(page)).includes('bg-yellow'),'highlight not applied');
  await page.click('.editor-toolbar [data-act="undo"]');
  assert(await page.evaluate(()=>window.getSelection().toString())==='selected','undo lost the selection');
  await page.click('.editor-toolbar [data-act="color"]');
  await page.click('.popover .swatch.c-blue');
  const colors=await page.locator('#editor p strong').evaluateAll(nodes=>nodes.map(el=>[el.textContent, getComputedStyle(el).color]));
  assert(colors.length===3&&colors[0][1]===colors[2][1]&&colors[0][1]!==colors[1][1],JSON.stringify(colors));
  assert((await ser(page)).includes('<span class="c-blue"><strong>selected</strong></span>'),'selected text kept stale color');
});

console.log('\nResult');
const csp = await page.evaluate(() => window.__csp);
await step('no CSP violations or console errors during the whole session', async () => {
  assert(csp.length === 0 && problems.length === 0, JSON.stringify({ csp, problems }));
});

await page.screenshot({ path: '/tmp/editor-text.png', fullPage: false });
fs.writeFileSync('/tmp/final.html', await ser(page));
await browser.close();
process.exit(summary() ? 1 : 0);
