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
