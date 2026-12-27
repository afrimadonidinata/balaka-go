import assert from 'node:assert/strict';

export async function checkAccessLayout(page) {
  const original = page.viewportSize();
  await page.locator('.access-ui').waitFor();
  await page.setViewportSize({width:375, height:812});
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), new URL(page.url()).pathname);
  await page.setViewportSize(original);
}
