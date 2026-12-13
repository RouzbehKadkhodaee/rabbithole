// Screenshot every page (public + admin, light + dark) into /tmp/shots for
// visual consistency review. Dev-only tooling; not part of the site.
// Usage: node scripts/shoot.mjs [baseURL]
import { chromium } from '../e2e/node_modules/playwright-core/index.mjs';
import { mkdirSync } from 'node:fs';

const BASE = process.argv[2] || 'http://localhost:4100';
const PASSWORD = process.env.PW || 'visual-check-pass-1';
const CHROME = '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome';
const OUT = '/tmp/shots';
mkdirSync(OUT, { recursive: true });

const publicPages = [
  ['home', '/'],
  ['posts', '/posts'],
  ['post-en', '/post/commonplace-book'],
  ['post-go', '/post/go-concurrency-goroutines'],
  ['post-fa', '/post/yadadashti-darbareye-khandan'],
  ['about', '/about'],
  ['now', '/now'],
  ['shelf', '/shelf'],
  ['tags', '/tags'],
  ['tag-books', '/tag/books'],
  ['search', '/search?q=go'],
  ['notfound', '/no-such-page'],
  ['feed', '/feed.xml'],
];

const browser = await chromium.launch({ executablePath: CHROME, headless: true });

async function shoot(name, url, opts = {}) {
  const ctx = await browser.newContext({
    viewport: { width: 1280, height: 900 },
    colorScheme: opts.dark ? 'dark' : 'light',
    ...opts.context,
  });
  const page = await ctx.newPage();
  const resp = await page.goto(url, { waitUntil: 'networkidle' }).catch(() => null);
  const status = resp ? resp.status() : 'ERR';
  await page.screenshot({ path: `${OUT}/${name}${opts.dark ? '-dark' : ''}.png`, fullPage: opts.full ?? false });
  console.log(`${name}: ${status}`);
  await ctx.close();
}

// Public pages, light + dark.
for (const [name, path] of publicPages) {
  await shoot(name, BASE + path, { full: ['home', 'post-en', 'post-fa', 'shelf', 'now'].includes(name) });
  if (['home', 'post-en', 'post-fa', 'now', 'shelf'].includes(name)) {
    await shoot(name, BASE + path, { dark: true, full: ['home', 'post-en', 'post-fa', 'shelf', 'now'].includes(name) });
  }
}

// Admin pages (light). Login first, keep cookies in one context.
const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 } });
const page = await ctx.newPage();
await page.goto(BASE + '/admin/login');
await page.fill('#password', PASSWORD);
await Promise.all([page.waitForURL(/\/admin\/$/), page.click('form[action="/admin/login"] button[type=submit]')]);

const adminPages = [
  ['admin-dashboard', '/admin/'],
  ['admin-editor', '/admin/posts/new'],
  ['admin-post-list-drafts', '/admin/?status=draft'],
];
for (const [name, path] of adminPages) {
  await page.goto(BASE + path, { waitUntil: 'networkidle' });
  await page.screenshot({ path: `${OUT}/${name}.png`, fullPage: false });
  console.log(`${name}: ok`);
}

// Edit an existing post (has History button) + its revision pages.
const editId = process.env.POST_ID || '44';
await page.goto(`${BASE}/admin/posts/${editId}/edit`, { waitUntil: 'networkidle' });

await page.goto(`${BASE}/admin/posts/${editId}/edit`, { waitUntil: 'networkidle' });
await page.screenshot({ path: `${OUT}/admin-editor-existing.png` });
console.log('admin-editor-existing: ok');

await page.goto(`${BASE}/admin/posts/${editId}/revisions`, { waitUntil: 'networkidle' });
await page.screenshot({ path: `${OUT}/admin-revisions.png` });
console.log('admin-revisions: ok');

const viewLink = page.locator('.admin-item .title').first();
if (await viewLink.count()) {
  await viewLink.click();
  await page.waitForLoadState('networkidle');
  await page.screenshot({ path: `${OUT}/admin-revision-view.png` });
  console.log('admin-revision-view: ok');
}

const moreAdmin = [
  ['admin-media', '/admin/media'],
  ['admin-site-pages', '/admin/site-pages'],
  ['admin-now', '/admin/now'],
  ['admin-shelf-new', '/admin/shelf/new'],
  ['admin-security', '/admin/security'],
];
for (const [name, path] of moreAdmin) {
  await page.goto(BASE + path, { waitUntil: 'networkidle' });
  await page.screenshot({ path: `${OUT}/${name}.png` });
  console.log(`${name}: ok`);
}

await browser.close();
console.log('done');