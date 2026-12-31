import assert from "node:assert/strict";
import { chromium } from "playwright";

const [base, raw] = process.argv.slice(2);
const { tags, bank, templates } = JSON.parse(raw);
const browser = await chromium.launch();
const p = await browser.newPage();
p.setDefaultTimeout(6000);
const report = base + "/reports/tag-summary";
try {
  await p.goto(base + "/login");
  await p.fill('[name="username"]', "wizard");
  await p.fill('[name="password"]', "wizardpass123");
  await p.click("#btn-login");
  await p.waitForURL(base + "/dashboard");
  const headers = {
    "X-CSRF-TOKEN": await p.locator('meta[name="_csrf"]').getAttribute("content"),
  };
  const api = base + "/transactions/api";
  async function record(tag, template, date, amount, post = true) {
    const { id, line } = templates[template];
    const res = await p.request.post(api, {
      headers,
      data: {
        templateId: id, transactionDate: "2094-" + date, amount,
        description: template + " " + tag, tagIds: [tags[tag]],
        accountMappings: { [line]: bank },
      },
    });
    assert.equal(res.status(), 200);
    if (post) {
      const url = api + "/" + (await res.json()).id + "/post";
      assert.equal((await p.request.post(url, { headers })).status(), 200);
    }
  }
  const income = "Pendapatan Jasa Training";
  const expense = "Bayar Beban Listrik";
  await record("Alpha", income, "03-05", 5000000);
  await record("Alpha", expense, "03-12", 1200000);
  await record("Beta", expense, "03-20", 800000);
  await record("Alpha", income, "03-25", 9999999, false);
  await record("Alpha", income, "04-01", 7000000);

  const title = "Ringkasan per Label";
  await p.goto(report + "?startDate=2094-03-01&endDate=2094-03-31");
  assert.equal(await p.innerText("#page-title"), title);
  assert.equal(await p.inputValue("#startDate"), "2094-03-01");
  assert.equal(await p.inputValue("#endDate"), "2094-03-31");
  const groups = p.locator("section div.border-b:has(h3)");
  assert.deepEqual(await groups.locator("h3").allInnerTexts(), ["Proyek 47"]);
  const rows = groups.locator("tbody tr");
  assert.equal(await rows.count(), 2);
  assert.deepEqual(await rows.first().locator("td").allInnerTexts(),
    ["Alpha 47", "2", "5.000.000", "1.200.000", "3.800.000"]);
  assert.deepEqual(await rows.last().locator("td").allInnerTexts(),
    ["Beta 47", "1", "0", "800.000", "(800.000)"]);
  assert.deepEqual(await groups.locator("tfoot td").allInnerTexts(),
    ["Subtotal", "3", "5.000.000", "2.000.000", "3.000.000"]);

  await p.goto(report + "?startDate=2000-01-01&endDate=2000-12-31");
  assert.equal(await groups.count(), 0);
  assert.ok(await p.getByText("Tidak ada data transaksi dengan label pada periode ini").isVisible());
  await p.goto(base + "/reports");
  const link = p.locator('a[href="/reports/tag-summary"]');
  assert.equal(await link.innerText(), title);
  await link.click();
  await p.waitForURL(report);
  assert.equal(await p.innerText("#page-title"), title);
} finally {
  await browser.close();
}
