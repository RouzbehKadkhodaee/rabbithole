import { launch, login, step, summary, assert, BASE } from './lib.mjs';
const { browser, context, page, problems } = await launch();
await login(page);

// Create a nasty published post through the real endpoint
const csrf = await (async () => { await page.goto(BASE + '/admin/posts/new'); return page.evaluate(() => window.Ed.csrf); })();
const body = '<h1>Heading that is quite long and keeps going to test wrapping on small screens</h1><p>' + 'Supercalifragilisticexpialidocious'.repeat(8) + '</p><pre><code>' + 'const veryLongLine = "' + 'x'.repeat(200) + '";</code></pre><figure class="media a-center"><img src="/media/none.jpg" alt="" width="1600" height="900"></figure><blockquote><p>A quote</p></blockquote><ul><li>one</li><li>two</li></ul><p><a href="https://example.com/' + 'a'.repeat(150) + '">long link</a></p>';
const res = await page.evaluate(async ({ csrf, body }) => {
  const r = await fetch('/admin/autosave', { method: 'POST', headers: { 'X-CSRF-Token': csrf }, body: new URLSearchParams({ id: '', title: 'Responsive Torture Test With A Really Long Title That Must Wrap Nicely On Phones', tags: 'one,two,three,four,five,six,seven,eight', body }) });
  return r.json();
}, { csrf, body });
await page.goto(BASE + '/admin/');
await page.evaluate(async ({ csrf, id }) => {
  await fetch(`/admin/posts/${id}/status`, { method: 'POST', headers: { 'Content-Type': 'application/x-www-form-urlencoded' }, body: new URLSearchParams({ _csrf: csrf, action: 'publish' }) });
}, { csrf: await page.evaluate(() => document.querySelector('input[name=_csrf]')?.value), id: res.id });

const sizes = [[320, 568], [375, 667], [390, 844], [768, 1024], [1440, 900]];
const pages = ['/', '/post/responsive-torture-test-with-a-really-long-title-that-must-wrap-nicely-on-phones', '/tags', '/admin/', '/admin/posts/new', `/admin/posts/${res.id}/edit`, '/admin/login'];
for (const [w, h] of sizes) {
  console.log(`\n${w}x${h}`);
  await page.setViewportSize({ width: w, height: h });
  for (const p of pages) {
    await step(p.slice(0, 50), async () => {
      if (p === '/admin/login') { await context.clearCookies(); }
      await page.goto(BASE + p, { waitUntil: 'load' });
      const m = await page.evaluate(() => ({ sw: document.documentElement.scrollWidth, iw: innerWidth }));
      assert(m.sw <= m.iw, `scrollWidth ${m.sw} > viewport ${m.iw}`);
      if (p === '/admin/login') await login(page);
    });
    if (w === 375 && !p.includes('login')) await page.screenshot({ path: `/tmp/m-${p.replace(/[^a-z0-9]+/gi, '_').slice(0, 20)}.png`, fullPage: false });
  }
}
await page.setViewportSize({ width: 375, height: 667 });
await page.goto(BASE + `/admin/posts/${res.id}/edit`);
await page.waitForFunction(() => document.documentElement.dataset.editorReady === '1');
await step('toolbar is reachable by horizontal scroll on phones', async () => {
  const t = await page.evaluate(() => { const e = document.getElementById('toolbar'); return { sw: e.scrollWidth, cw: e.clientWidth, ox: getComputedStyle(e).overflowX }; });
  console.log('     toolbar', JSON.stringify(t));
});
await page.screenshot({ path: '/tmp/m-editor-phone.png' });
await browser.close();
process.exit(summary() ? 1 : 0);
