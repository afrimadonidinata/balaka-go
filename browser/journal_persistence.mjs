import assert from "node:assert/strict";
import { chromium } from "playwright";

const [base, raw] = process.argv.slice(2);
const accounts = JSON.parse(raw);
const bank = accounts["1.1.02"], revenue = accounts["4.1.02"], phone = accounts["5.1.06"];
const browser = await chromium.launch();
const p = await browser.newPage();
p.setDefaultTimeout(6000);
const root = base + "/journals";
const get = async (path) => {
  const res = await p.request.get(root + "/api" + path);
  assert.equal(res.status(), 200, path);
  return res.json();
};
const range = (start, end) => "?startDate=" + start + "&endDate=" + end;
const ledger = (account, dates) => get("/ledger/" + account + dates);
try {
  await p.goto(base + "/login");
  await p.fill('[name="username"]', "wizard");
  await p.fill('[name="password"]', "wizardpass123");
  await p.click("#btn-login");
  await p.waitForURL(base + "/dashboard");
  const headers = { "X-CSRF-TOKEN": await p.locator('meta[name="_csrf"]').getAttribute("content") };
  async function post(path, data) {
    const res = await p.request.post(base + "/transactions/" + path, { headers, data });
    assert.equal(res.status(), 200, path + " " + (await res.text()).slice(0, 100));
    return res.json();
  }
  async function record(day, description, amount, draft = false, expense = false) {
    const { transactionId } = await post("journal-entry", {
      transactionDate: "2059-" + day, description,
      lines: [
        { accountId: expense ? phone : bank, debit: amount, credit: 0 },
        { accountId: expense ? bank : revenue, debit: 0, credit: amount },
      ],
    });
    if (!draft) assert.equal((await post("api/" + transactionId + "/post")).status, "POSTED");
    return transactionId;
  }
  const a = await record("01-05", "GL A", 3000000);
  const b = await record("01-20", "GL B", 400000, false, true);
  await record("02-03", "GL C", 100000);
  await record("01-10", "GL draft", 999000, true);
  const voided = await record("01-12", "GL void", 777000);
  await post("api/" + voided + "/void", { reason: "DUPLICATE", notes: "Dobel" });
  const before = await ledger(bank, range("1900-01-01", "2058-12-31"));
  assert.equal(before.openingBalance, 0);
  assert.equal(before.closingBalance, 196200000);
  const dates = range("2059-01-01", "2059-01-31");
  const jan = await ledger(bank, dates);
  assert.deepEqual([jan.openingBalance, jan.totalDebit, jan.totalCredit, jan.closingBalance],
    [before.closingBalance, 3000000, 400000, 198800000]);
  assert.deepEqual(jan.entries.map(({ entry: e, runningBalance }) =>
    [e.transactionId, e.debitAmount, e.creditAmount, runningBalance]),
    [[a, 3000000, 0, 199200000], [b, 0, 400000, 198800000]]);
  assert.equal((await ledger(bank, range("2059-02-01", "2059-02-28"))).openingBalance, jan.closingBalance);
  const income = await ledger(revenue, dates);
  assert.equal(income.account.normalBalance, "CREDIT");
  assert.equal(income.totalCredit, 3000000);
  assert.equal(income.closingBalance, income.openingBalance + 3000000);
  assert.deepEqual((await get(dates)).content.map((e) => [e.debitAmount, e.creditAmount]),
    [[3000000, 0], [0, 3000000], [400000, 0], [0, 400000]]);

  const one = await record("03-01", "LP satu", 100000);
  const two = await record("03-02", "LP dua", 200000);
  const three = await record("03-03", "LP tiga", 300000);
  const march = root + range("2059-03-01", "2059-03-31");
  const links = p.locator("#entries-content a");
  await p.goto(march + "&accountId=" + bank + "&page=1&size=1");
  for (const dir of ["prev", "next"]) assert.ok(await p.isVisible('a[rel="' + dir + '"]'));
  assert.ok(await p.getByText("Halaman 2 dari 3").isVisible());
  assert.equal(await links.count(), 1);
  assert.equal(await links.getAttribute("href"), "/transactions/" + two);
  assert.equal(await p.innerText("#entries-content td:last-child"), "199,200,000");
  assert.equal(await p.innerText("#closing-balance"), "199,500,000");
  await p.goto(march);
  assert.ok(await p.isVisible("#no-account-message"));
  await p.selectOption("#account-filter", bank);
  await p.waitForSelector("#account-name");
  await p.setViewportSize({width:375,height:812});
  assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),p.url());
  await p.setViewportSize({width:1280,height:720});
  for (const [id, text] of Object.entries({
    "account-name": "1.1.02 - Bank BCA", "opening-balance": "198,900,000",
    "total-debit": "600,000", "total-credit": "0", "entry-count-debit": "3 entri",
    "closing-balance": "199,500,000",
  })) assert.equal(await p.innerText("#" + id), text);
  assert.deepEqual(await links.evaluateAll((els) => els.map((el) => el.pathname)),
    [one, two, three].map((id) => "/transactions/" + id));
  await p.fill("#search-input", "LP dua");
  await p.click("#btn-apply");
  assert.equal(await links.count(), 1);
  assert.equal(await p.innerText("#entries-content td:last-child"), "199,200,000");
  await links.click();
  await p.waitForURL(base + "/transactions/" + two);
  assert.ok(await p.getByTestId("status-posted").isVisible());
  assert.match(await p.innerText("#transaction-detail-content"), /LP dua/);
  await p.goto(root);
  await p.click("#btn-add-journal");
  await p.waitForURL(base + "/transactions/journal-entry/new");
  await p.fill('#manual-journal [name="transactionDate"]', "2059-03-04");
  await p.fill('#manual-journal [name="description"]', "Draf manual");
  await p.locator(".journal-line select").first().selectOption(bank);
  await p.locator(".journal-line select").last().selectOption(revenue);
  await p.locator("[name=debit]").first().fill("125000");
  await p.locator("[name=credit]").last().fill("125000");
  await p.click("#btn-save-draft");
  await p.getByTestId("status-draft").waitFor();
  assert.match(await p.innerText("#transaction-detail-content"), /Draf manual/);
  const posted = await record("04-07", "JA posted", 1250000);
  const draft = await record("04-08", "JA draft", 50000, true);
  const lines = await get("/by-transaction/" + posted);
  assert.equal(lines.length, 2);
  assert.match(lines[0].journalNumber, /-01$/);
  assert.equal(lines[1].journalNumber, lines[0].journalNumber.replace(/01$/, "02"));
  assert.equal(lines[0].debitAmount, 1250000);
  assert.equal(lines[1].creditAmount, 1250000);
  assert.deepEqual((await get("/by-transaction/" + draft)).map((e) => e.journalNumber), [null, null]);
  const april = range("2059-04-01", "2059-04-30");
  const data = await ledger(bank, april);
  assert.equal(data.account.accountCode, "1.1.02");
  assert.deepEqual([data.totalDebit, data.totalCredit, data.entries.length], [1250000, 0, 1]);
  assert.equal(data.entries[0].entry.journalNumber, lines[0].journalNumber);
  assert.equal(data.closingBalance, data.openingBalance + 1250000);
  assert.equal(data.entries[0].runningBalance, data.closingBalance);
  assert.equal((await p.request.get(root + "/api/ledger/00000000-0000-4000-8000-000000000000" + april)).status(), 404);
} finally {
  await browser.close();
}
