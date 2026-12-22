import assert from 'node:assert/strict';
import { chromium } from 'playwright';

const base = process.argv[2];
const browser = await chromium.launch();
try {
  const page = await browser.newPage();
  page.setDefaultTimeout(5000);
  const login = async username => {
    await page.goto(base + '/login');
    assert.equal(await page.locator('#sidebar, #topbar').count(), 0);
    await page.fill('#username', username);
    await page.fill('#password', 'wizardpass123');
    await page.click('#btn-login');
  };
  await login('wizard');
  await page.waitForURL(base + '/dashboard');
  assert.equal(await page.locator('#sidebar [aria-current]').getAttribute('href'), '/dashboard');
  const toggle = page.locator('#sidebar-toggle');
  const group = page.locator('#nav-group-akuntansi');
  const tip = page.getByRole('tooltip');
  await toggle.click();
  assert.ok((await page.locator('#sidebar').boundingBox()).width < 100);
  await group.hover();
  assert.equal(await tip.innerText(), 'Akuntansi');
  await group.click();
  assert.ok(await tip.isHidden());
  await page.keyboard.press('Tab');
  assert.ok(await page.locator('.submenu a:focus').count());
  await page.keyboard.press('Escape');
  assert.ok(await page.locator('#nav-group-akuntansi:focus').count());
  await group.click();
  await page.hover("#nav-group-laporan");
  assert.equal(await tip.innerText(), "Laporan");
  await page.click('#nav-group-laporan');
  assert.equal(await page.locator('#sidebar details[open]').count(), 1);
  await page.click('#topbar strong');
  assert.equal(await page.locator('#sidebar details[open]').count(), 0);
  await page.setViewportSize({width:1100, height:480});
  const links = await page.locator('#sidebar details').evaluateAll(groups =>
    groups.flatMap(item => [...item.querySelectorAll('a')].map(link =>
      ({id: item.querySelector('summary').id, href: link.getAttribute('href')}))));
  assert.ok(links.length > 10);
  for (const {id, href} of links) {
    await page.click('#' + id);
    const panel = await page.locator('#sidebar details[open] .submenu').boundingBox();
    assert.ok(panel.x >= (await page.locator('#sidebar').boundingBox()).width);
    assert.ok(panel.y >= 0 && panel.y + panel.height <= 480);
    await page.locator('#sidebar .submenu a[href="' + href + '"]').click();
    assert.equal(new URL(page.url()).pathname, href);
    await toggle.waitFor({state: "visible"});
    assert.equal(await toggle.getAttribute('aria-expanded'), 'false');
  }
  await page.click('#sidebar-nav > a');
  await toggle.click();
  assert.equal(await toggle.getAttribute('aria-expanded'), 'true');
  await toggle.click();
  await page.setViewportSize({width:375, height:740});
  const sidebar = page.locator('#sidebar');
  assert.ok(await sidebar.isHidden());
  await page.click('#menu-open');
  assert.ok(await sidebar.isVisible());
  await page.keyboard.press('Escape');
  assert.ok(await sidebar.isHidden());
  assert.ok(await page.locator('#menu-open:focus').count());
  await page.click('#menu-open');
  await page.click('#nav-group-personal');
  await sidebar.locator('[href="/settings/mfa"]').click();
  assert.ok(await sidebar.isHidden());
  assert.equal(await page.locator('#sidebar [aria-current]').getAttribute('href'), '/settings/mfa');
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  await page.click('#menu-open');
  await page.getByTestId('mfa-logout').click();
  await login('employee');
  await page.waitForURL(base + '/self-service/payslips');
  await page.click('#menu-open');
  assert.ok(await sidebar.locator('[href="/self-service/payslips"]').isVisible());
  assert.equal(await sidebar.locator('[href="/users"], [href="/transactions"], [href="/dashboard"]').count(), 0);
} finally {
  await browser.close();
}
