// The CMS editor in a real browser: write, translate, upload, publish and
// restore with JavaScript on and off; two editors saving at once; and every
// editor page accessible, translated and fitting a phone. Needs
// EDITOR_EMAILS=editor@example.com,editor2@example.com (task e2e sets it).
import assert from 'node:assert/strict';
import { deflateSync, crc32 } from 'node:zlib';
import { axePage, base, browser, problems, step, untranslated, url, watch } from './lib.mjs';

// png makes a w×h opaque PNG, so the test needs no image files.
function png(w, h) {
  const chunk = (type, data) => {
    const b = Buffer.alloc(12 + data.length);
    b.writeUInt32BE(data.length, 0);
    b.write(type, 4, 'latin1');
    data.copy(b, 8);
    b.writeUInt32BE(crc32(b.subarray(4, 8 + data.length)), 8 + data.length);
    return b;
  };
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(w, 0); ihdr.writeUInt32BE(h, 4); ihdr[8] = 8; ihdr[9] = 2;
  const row = Buffer.alloc(1 + w * 3);
  for (let x = 0; x < w; x++) row.set([30, 120 + (x % 100), 200], 1 + x * 3);
  const raw = Buffer.concat(Array.from({ length: h }, () => row));
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk('IHDR', ihdr), chunk('IDAT', deflateSync(raw)), chunk('IEND', Buffer.alloc(0))]);
}

async function editor(email, options = {}) {
  const ctx = await browser.newContext(options);
  const page = watch(await ctx.newPage(), `${email}${options.javaScriptEnabled === false ? ' (no JS)' : ''}`);
  await page.goto(url('/signup'));
  await page.fill('#email', email);
  await page.fill('#password', 'a long enough password for editing');
  await page.locator('form[action="/signup"] button').click();
  await page.waitForURL((u) => u.pathname === '/account');
  return page;
}

// With JavaScript, htmx boosts links and forms into in-page swaps, often
// back to the same URL. Tag the current <main>, then wait for one without the
// tag: that works for swaps and full page loads alike.
const submit = async (page, locator) => {
  await page.evaluate(() => { document.querySelector('main').dataset.old = '1'; });
  await locator.click();
  for (let i = 0; i < 200; i++) {
    const fresh = await page.evaluate(() => {
      const m = document.querySelector('main');
      return !!m && !m.dataset.old && document.readyState === 'complete';
    }).catch(() => false);
    if (fresh) return;
    await page.waitForTimeout(25);
  }
  throw new Error(`no new page after clicking ${locator}`);
};
const save = (page) => submit(page, page.locator('button[name="op"][value="save"]'));
const addBlock = async (page, type) => {
  await page.selectOption('#add-block', type);
  await submit(page, page.locator('button[name="op"][value="add"]'));
};
const field = (page, name) => page.locator(`[name^="t."][name$=".${name}"]`);
const status = (page) => page.locator('main > p.text-sm').first().textContent();

for (const js of [true, false]) {
  const email = js ? 'editor@example.com' : 'editor2@example.com';
  const page = await editor(email, { javaScriptEnabled: js });
  const slug = js ? 'about' : 'contact';

  await submit(page, page.getByRole('link', { name: "Edit the site's pages" }));
  await submit(page, page.getByRole('button', { name: 'New page' }));
  await page.fill('#f--slug', slug);
  await page.fill('#f--title', js ? 'About us' : 'Contact');
  await addBlock(page, 'text');
  await field(page, 'body').fill('We **fix** things.');
  await save(page);

  await submit(page, page.getByRole('button', { name: 'Publish this version' }));
  assert.match(await status(page), /Live/, 'English should be live once complete');

  await page.locator('#upload-file').setInputFiles({ name: 'bench.png', mimeType: 'image/png', buffer: png(1200, 800) });
  await submit(page, page.getByRole('button', { name: 'Upload' }));
  await addBlock(page, 'image');
  await page.locator('input[type="radio"][name$=".image"]').first().check({ force: true });
  await field(page, 'alt').fill('A blue workbench');
  await save(page);
  assert.equal(await page.locator('input[type="radio"][name$=".image"]:checked').count(), 1, 'the chosen image stays chosen');

  await submit(page, page.getByRole('link', { name: /Español/ }));
  assert.equal(await page.locator('button[value="add"]').count(), 0, 'the translate view has no structure controls');
  await page.fill('#f--slug', js ? 'sobre-nosotros' : 'contacto');
  await page.fill('#f--title', js ? 'Sobre nosotros' : 'Contacto');
  await field(page, 'body').fill('**Arreglamos** cosas.');
  await field(page, 'alt').fill('Un banco de trabajo azul');
  await save(page);
  assert.match(await status(page), /Ready to publish/);
  await submit(page, page.getByRole('button', { name: 'Publish this version' }));
  assert.match(await status(page), /Live/, 'Spanish should be live once complete');

  await submit(page, page.getByRole('link', { name: 'Preview' }));
  assert.equal(await page.locator('main').getAttribute('lang'), 'es');
  assert.ok(await page.locator('main strong', { hasText: 'Arreglamos' }).count(), 'Markdown renders');
  const img = page.locator('main img');
  await img.scrollIntoViewIfNeeded();
  await page.waitForFunction(() => document.querySelector('main img')?.complete);
  assert.ok(await img.evaluate((i) => i.naturalWidth > 0 && i.srcset.includes('640w')), 'the uploaded image loads with its resized copies');
  assert.equal(await img.getAttribute('alt'), 'Un banco de trabajo azul');
  step(`an editor writes, uploads, translates, previews and publishes a page, JavaScript ${js ? 'on' : 'off'}`);

  await submit(page, page.getByRole('link', { name: 'Edit page' }));
  await page.fill('#f--title', 'A mistake');
  await save(page);
  await submit(page, page.getByRole('link', { name: 'History' }));
  await submit(page, page.getByRole('button', { name: /Restore/ }).first());
  assert.equal(await page.inputValue('#f--title'), js ? 'About us' : 'Contact', 'restore brings the earlier title back');
  step(`history restores an earlier version as the newest draft, JavaScript ${js ? 'on' : 'off'}`);
}

// Two editors open the same page; the second to save sees a conflict with
// their own text still in the form, and nothing of the first's is lost.
const ed1 = await (async () => {
  const ctx = await browser.newContext();
  const p = watch(await ctx.newPage(), 'editor (again)');
  await p.goto(url('/login'));
  await p.fill('#email', 'editor@example.com');
  await p.fill('#password', 'a long enough password for editing');
  await submit(p, p.locator('form[action="/login"] button'));
  return p;
})();
const ed2 = await (async () => {
  const ctx = await browser.newContext();
  const p = watch(await ctx.newPage(), 'editor2 (again)');
  await p.goto(url('/login'));
  await p.fill('#email', 'editor2@example.com');
  await p.fill('#password', 'a long enough password for editing');
  await submit(p, p.locator('form[action="/login"] button'));
  return p;
})();
await ed1.goto(url('/admin/cms/pages/1'));
await ed2.goto(url('/admin/cms/pages/1'));
await ed1.fill('#f--title', 'Title from one');
await save(ed1);
await ed2.fill('#f--title', 'Title from two');
const posted = ed2.waitForResponse((r) => r.request().method() === 'POST');
await save(ed2);
const res = await posted;
assert.equal(res.status(), 409);
assert.ok(await ed2.getByRole('alert').filter({ hasText: 'editor@example.com' }).count(), 'the conflict names who saved');
assert.equal(await ed2.inputValue('#f--title'), 'Title from two', 'the second editor keeps their text');
await ed1.reload();
assert.equal(await ed1.inputValue('#f--title'), 'Title from one', 'the first save was not overwritten');
step('a second editor saving an older version gets a conflict, with their text kept and nothing overwritten');

// Every editor page: axe-core, the en-XA catalogue audit, and a 360px phone.
const pages = ['/admin/cms', '/admin/cms/pages/1', '/admin/cms/pages/1?lang=es', '/admin/cms/pages/1/history', '/admin/cms/pages/1/preview?rev=1&lang=en'];
const audit = watch(await (await browser.newContext({ bypassCSP: true })).newPage(), 'audit');
await audit.context().addCookies(await ed1.context().cookies());
for (const p of pages) {
  await audit.goto(url(p));
  assert.deepEqual(await axePage(audit, p), [], `${p}: axe-core violations`);
}
const xa = watch(await (await browser.newContext({ viewport: { width: 360, height: 740 } })).newPage(), 'audit en-XA');
await xa.context().addCookies([...(await ed1.context().cookies()), { name: 'lang', value: 'en-XA', url: base }]);
for (const p of pages) {
  await xa.goto(url(p));
  assert.deepEqual(await untranslated(xa), [], `${p}: text that skipped the catalogue`);
  const over = await xa.evaluate(() => document.documentElement.scrollWidth - innerWidth);
  assert.ok(over <= 0, `${p} scrolls sideways by ${over}px at 360px in en-XA`);
}
step(`${pages.length} editor pages pass axe-core, have no untranslated text in en-XA, and fit 360px`);

assert.deepEqual(problems.filter((m) => !m.includes('status of 409') && !m.includes('status of 422')), [], 'console errors or CSP violations');
await browser.close();
