import { chromium } from 'playwright-core';

export const BASE = process.env.BASE || 'http://localhost:4100';
export const PASSWORD = process.env.PW || 'e2e-password-1';
const CHROME = '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome';

export async function launch(opts = {}) {
  const browser = await chromium.launch({ executablePath: CHROME, headless: true });
  const context = await browser.newContext({ viewport: opts.viewport || { width: 1280, height: 900 }, acceptDownloads: false, ...opts.context });
  const page = await context.newPage();
  const problems = [];
  page.on('console', m => { if (['error', 'warning'].includes(m.type())) problems.push(`[console.${m.type()}] ${m.text()}`); });
  page.on('pageerror', e => problems.push(`[pageerror] ${e.message}`));
  page.on('requestfailed', r => problems.push(`[requestfailed] ${r.url()} ${r.failure()?.errorText}`));
  await page.addInitScript(() => {
    window.__csp = [];
    document.addEventListener('securitypolicyviolation', e => window.__csp.push(`${e.violatedDirective} ${e.blockedURI}`));
  });
  return { browser, context, page, problems };
}

export async function login(page) {
  await page.goto(BASE + '/admin/login');
  await page.fill('#password', PASSWORD);
  await Promise.all([page.waitForURL(/\/admin\/$/), page.click('form[action="/admin/login"] button[type=submit]')]);
}

let passed = 0, failed = 0, tracked = null, seenCsp = 0;
export function track(page) { tracked = page; }
export async function step(name, fn) {
  try {
    await fn(); passed++; console.log('  ✓', name);
    if (tracked) { const c = await tracked.evaluate(() => window.__csp || []); if (c.length > seenCsp) { console.log('      ! new CSP events:', JSON.stringify(c.slice(seenCsp))); seenCsp = c.length; } }
  }
  catch (e) { failed++; console.log('  ✗', name, '\n     ', String(e.message).split('\n').slice(0, 4).join('\n      ')); }
}
export function summary() { console.log(`\n${passed} passed, ${failed} failed`); return failed; }
export function assert(cond, msg) { if (!cond) throw new Error(msg || 'assertion failed'); }
export const ser = page => page.evaluate(() => window.Ed.serialize());
