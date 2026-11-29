import { launch, login, step, summary, assert, BASE } from './lib.mjs';
const { browser, page, problems } = await launch();
await step('login works', async () => { await login(page); assert(await page.locator('h1').innerText() === 'Posts'); });
await step('editor page loads and initialises', async () => {
  await page.goto(BASE + '/admin/posts/new');
  await page.waitForFunction(() => document.documentElement.dataset.editorReady === '1', null, { timeout: 5000 });
});
await step('no console errors / CSP violations', async () => {
  const csp = await page.evaluate(() => window.__csp);
  assert(problems.length === 0 && csp.length === 0, JSON.stringify({ problems, csp }));
});
await page.screenshot({ path: '/tmp/smoke-editor.png' });
await browser.close();
process.exit(summary() ? 1 : 0);
