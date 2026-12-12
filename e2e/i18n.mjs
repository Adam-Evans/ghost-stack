// Languages: the picker keeps you on your page with JavaScript on and off,
// the page says which language it is in, and the right-to-left pretend
// language (ar-XB, on with PSEUDO_LOCALES=true) mirrors the layout.
import assert from 'node:assert/strict';
import { browser, problems, step, url, watch } from './lib.mjs';

const lang = (page) => page.evaluate(() => [document.documentElement.lang, document.documentElement.dir]);

async function choose(page, code) {
  await page.locator('#ui-language').selectOption(code);
  await Promise.all([page.waitForNavigation(), page.locator('.ui-language-picker button').click()]);
}

try {
  for (const javaScriptEnabled of [true, false]) {
    const how = javaScriptEnabled ? 'with JavaScript' : 'without JavaScript';
    const ctx = await browser.newContext({ javaScriptEnabled, locale: 'en-GB' });
    const page = watch(await ctx.newPage(), `i18n ${how}`);
    await page.goto(url('/ui/table?page=2'));
    assert.deepEqual(await lang(page), ['en', 'ltr']);

    await choose(page, 'es');
    assert.equal(new URL(page.url()).pathname + new URL(page.url()).search, '/ui/table?page=2', 'stays on the page');
    assert.deepEqual(await lang(page), ['es', 'ltr']);
    assert.match(await page.locator('.ui-pager').innerText(), /Página 2 de \d+/);
    assert.equal(await page.getByLabel('Idioma').first().inputValue(), 'es');

    await page.goto(url('/architecture'));
    assert.deepEqual(await lang(page), ['es', 'ltr'], 'the choice sticks across pages');
    await choose(page, 'en');
    assert.equal(new URL(page.url()).pathname, '/architecture');
    assert.deepEqual(await lang(page), ['en', 'ltr']);
    step(`the language picker switches language and keeps you on the page, ${how}`);
    await ctx.close();
  }

  const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const page = watch(await ctx.newPage(), 'i18n rtl');
  await page.goto(url('/ui/table'));
  const box = async (sel) => (await page.locator(sel).first().boundingBox());
  const ltr = { picker: await box('.ui-language-picker'), first: await box('#invoices thead th:nth-child(2)'), last: await box('#invoices thead th:last-child') };
  await choose(page, 'ar-XB');
  assert.deepEqual(await lang(page), ['ar-XB', 'rtl']);
  const rtl = { picker: await box('.ui-language-picker'), first: await box('#invoices thead th:nth-child(2)'), last: await box('#invoices thead th:last-child') };
  assert.ok(ltr.picker.x > 640 && rtl.picker.x < 640, `account bar moves to the other side (${ltr.picker.x} → ${rtl.picker.x})`);
  assert.ok(ltr.first.x < ltr.last.x && rtl.first.x > rtl.last.x, 'table columns run right to left');
  assert.equal(await page.locator('.ui-pager').evaluate((e) => getComputedStyle(e).direction), 'rtl');
  step('the right-to-left pretend language mirrors the account bar and the table');

  assert.deepEqual(problems, [], 'no console errors or CSP violations');
  step('no console errors or CSP violations');
} finally {
  await browser.close();
}
