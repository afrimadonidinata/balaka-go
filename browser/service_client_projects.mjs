import assert from 'node:assert/strict';
import {chromium} from 'playwright';

const [base, raw] = process.argv.slice(2);
const projects = JSON.parse(raw);
const clients = [
  ['MANDIRI', 'PT Bank Mandiri Tbk', 'Budi Gunawan', 'info@mandiri.co.id'],
  ['TELKOM', 'PT Telkom Indonesia Tbk', 'Ririek Adriansyah', 'info@telkom.co.id'],
  ['PERTAMINA', 'PT Pertamina', 'Nicke Widyawati', 'pcc@pertamina.com'],
];
const browser = await chromium.launch();
const page = await browser.newPage();
page.setDefaultTimeout(5000);
const detail = page.getByTestId('client-detail');
const links = detail.locator('a[href^="/projects/"]');

async function search(code) {
  const old = await page.locator('#client-table').elementHandle();
  await page.fill('#search-input', code);
  await page.press('#search-input', 'End');
  await old.waitForElementState('hidden');
  await page.getByTestId('client-row-' + code).waitFor();
}

async function checkProject(code, name, status) {
  const link = detail.locator('a[href="/projects/' + code + '"]');
  const text = await link.innerText();
  assert.ok(text.includes(code) && text.includes(name), text);
  assert.equal(await link.locator('span.rounded-full').innerText(), status);
}

try {
  await page.goto(base + '/login');
  await page.fill('#username', 'wizard');
  await page.fill('#password', 'wizardpass123');
  await page.click('#btn-login');
  await page.waitForURL(base + '/dashboard');

  await page.goto(base + '/clients');
  assert.equal(await page.innerText('#page-title'), 'Daftar Klien');
  for (const client of clients) {
    const [code] = client;
    await search(code);
    const rows = page.getByTestId('client-table').locator('tbody tr');
    assert.equal(await rows.count(), 1);
    assert.deepEqual((await rows.locator('td').allInnerTexts()).slice(0, 5), [...client, 'Aktif']);
    assert.equal(await page.getByTestId('client-name-' + code).getAttribute('href'), '/clients/' + code);
  }

  for (const [code] of clients) {
    await page.goto(base + '/clients');
    await search(code);
    await page.getByTestId('client-name-' + code).click();
    assert.equal(page.url(), base + '/clients/' + code);
    assert.equal(await page.getByTestId('client-code').innerText(), code);
    const paths = await links.evaluateAll(nodes => nodes.map(a => a.pathname));
    assert.deepEqual(paths.sort(), projects[code].map(id => '/projects/' + id));
    if (code === 'MANDIRI') {
      await checkProject('PRJ-2024-001', 'Core Banking System Consultation', 'Aktif');
      await checkProject('PRJ-2024-002', 'IT Security Training', 'Selesai');
    } else if (code === 'PERTAMINA') {
      await checkProject('PRJ-2024-004', 'ERP Implementation Support', 'Aktif');
    }
  }

  await page.goto(base + '/clients/TELKOM');
  await detail.locator('a[href="/projects/PRJ-2024-003"]').click();
  assert.equal(page.url(), base + '/projects/PRJ-2024-003');
  const project = page.getByTestId('project-detail');
  assert.equal(await project.locator('h2').innerText(), 'Digital Transformation Roadmap');
  const client = project.locator('a[href="/clients/TELKOM"]');
  assert.equal(await client.innerText(), 'PT Telkom Indonesia Tbk');
  await client.click();
  assert.equal(page.url(), base + '/clients/TELKOM');
  assert.equal(await detail.locator('h2').innerText(), 'PT Telkom Indonesia Tbk');
} finally {
  await browser.close();
}
