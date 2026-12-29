import {chromium} from 'playwright';
import assert from 'node:assert/strict';
import {readFile, writeFile} from 'node:fs/promises';

const [, , phase, sha, dir] = process.argv;
const base = 'http://127.0.0.1:10000';
const range = '?startDate=2025-01-01&endDate=2025-12-31';
const csv = await readFile('internal/web/testdata/annual/it-service/expected-balances.csv', 'utf8');
const expected = {};
for (const row of csv.split('\n').filter(line => /^\d/.test(line))) {
  const [code, , side, amount] = row.split(',');
  expected[code] = side === 'DEBIT' ? [Number(amount), 0] : [0, Number(amount)];
}
assert.equal(Object.keys(expected).length, 18);
const balances = report => Object.fromEntries(report.items.map(item =>
  [item.account.accountCode, [item.debitBalance, item.creditBalance]]));

const browser = await chromium.launch();
try {
  const p = await browser.newPage();
  p.setDefaultTimeout(8000);
  const go = async path => assert.equal((await p.goto(base + path)).status(), 200, path);
  await go('/login');
  await p.fill('#username', 'wizard');
  await p.fill('#password', 'wizardpass123');
  await p.click('#btn-login');
  await p.waitForURL(base + '/dashboard');
  await go('/about');
  assert.equal(await p.innerText('#commit-id'), sha);

  const logo = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64');
  const logoURL = base + '/settings/company/logo';
  if (phase === 'baseline') {
    await go('/settings');
    const automatic = await p.locator('#logo-panel').count();
    const result = p.waitForResponse(r => r.url() === logoURL && r.request().method() === 'POST');
    await p.setInputFiles('[name=logo]', {name:'test.png', mimeType:'image/png', buffer:logo});
    if (!automatic) await p.click('#upload-logo');
    assert.equal((await result).status(), automatic ? 200 : 303);
  }
  assert.deepEqual(await (await p.request.get(logoURL)).body(), logo);

  const report = async kind => (await p.request.get(base + '/reports/api/' + kind + range)).json();
  const snapshot = {};
  for (const [kind, id, value] of [
    ['trial-balance', 'trial'],
    ['income-statement', 'net-income', '793.679.140'],
    ['balance-sheet', 'total-assets', '1.365.787.140'],
    ['cash-flow', 'net-cash', '1.274.812.140'],
  ]) {
    await go('/reports/' + kind + range);
    if (value) {
      const cents = phase === 'candidate' && kind !== 'cash-flow' ? ',04' : '';
      assert.equal(await p.getByTestId(id).textContent(), value + cents, kind);
    }
    else {
      const cells = await p.locator('tr.trial td').allTextContents();
      assert.ok(cells[1] && cells[1] === cells[2]);
    }
    snapshot[kind] = await report(kind);
  }
  assert.deepEqual(balances(snapshot['trial-balance']), expected);
  assert.equal(snapshot['income-statement'].netIncome, 793679140.04);
  assert.equal(snapshot['balance-sheet'].totalAssets, 1365787140.04);
  assert.equal(snapshot['cash-flow'].netCashFlow, 1274812140);
  const file = dir + '/reports.json';
  if (phase === 'baseline') await writeFile(file, JSON.stringify(snapshot));
  else {
    const baseline = JSON.parse(await readFile(file, 'utf8'));
    if (phase === 'candidate') {
      for (const [kind, old] of Object.entries(baseline)) {
        const current = snapshot[kind];
        // Preserve every pre-upgrade value, including the original template-only split.
        for (const [field, value] of Object.entries(old)) {
          const legacy = current.templateCashFlow?.[field] ?? current[field];
          assert.deepEqual(legacy, value, kind + '.' + field);
        }
        const cents = amount => Math.round(amount * 100);
        assert.equal([current.operating, current.investing, current.financing, current.unclassified ?? 0].map(cents).reduce((a,b) => a+b), cents(current.netCashFlow));
        assert.equal(cents(current.endingCashBalance) - cents(current.beginningCashBalance), cents(current.netCashFlow));
      }
    } else assert.deepEqual(snapshot, baseline);
  }
  console.log(phase, sha, 'verified logo, 18 balances and four statements');

  await go('/fixed-assets');
  assert.doesNotMatch(await p.innerText('#records'), /STAGE25/);
  if (phase === 'candidate') {
    const form = p.locator('#new');
    if (!await form.isVisible()) await form.locator('..').locator('summary').click();
    for (const [k,v] of Object.entries({code:'STAGE25', name:'Staging', date:'2025-12-31', amount:'48000000', residual:'0'}))
      await form.locator('[name=' + k + ']').fill(v);
    await form.locator('[name=category]').selectOption({label:'KOMPUTER'});
    await form.locator('[name=bank]').selectOption({label:'1.1.02 · Bank BCA'});
    await form.locator('button').click();
    await p.waitForSelector('[role=status]');
    assert.match(await p.innerText('#records'), /STAGE25/);
    expected['1.1.02'][0] -= 48000000;
    expected['1.2.01'][0] += 48000000;
    assert.deepEqual(balances(await report('trial-balance')), expected);
  }
} finally {
  await browser.close();
}
