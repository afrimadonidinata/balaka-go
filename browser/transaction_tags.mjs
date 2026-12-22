import assert from "node:assert/strict";
import { chromium } from "playwright";

const [base, phase, raw] = process.argv.slice(2);
const { templateId, bank, line, tags, id } = JSON.parse(raw);
const root = base + "/transactions";
const browser = await chromium.launch();
const p = await browser.newPage();
p.setDefaultTimeout(6000);
const go = async (path) =>
  assert.equal((await p.goto(root + path)).status(), 200, path);
const box = (value) => p.locator(`input[name=tagIds][value="${value}"]`);
const label = p.locator('div:has(> p:text-is("Label"))');
const badges = label.locator("span.rounded-full");
const save = async () => {
  await p.click("#btn-simpan-draft");
  await p.waitForURL(/\/transactions\/[a-f0-9-]{36}$/);
};
async function assign() {
  for (const tagged of [true, false]) {
    await go("/new?templateId=" + templateId);
    const group = p.locator('div:has(> p:text-is("Departemen assign")) label');
    assert.deepEqual(await group.allInnerTexts(), ["Finance", "Marketing"]);
    await p.fill("#transactionDate", tagged ? "2094-01-15" : "2094-01-16");
    await p.fill("#amount", tagged ? "100000" : "200000");
    const description = tagged ? "Transaksi berlabel" : "Transaksi tanpa label";
    await p.fill("#description", description);
    await p.selectOption('[data-hint="BANK"]', bank);
    for (const value of [tags.FIN, tags.MKT]) {
      assert.equal(await box(value).isChecked(), false);
      if (tagged) await box(value).check();
    }
    await save();
    assert.ok((await p.innerText("body")).includes(description));
    if (tagged) {
      assert.deepEqual(await badges.allInnerTexts(), [
        "Departemen assign: Finance",
        "Departemen assign: Marketing",
      ]);
    } else assert.equal(await label.count(), 0);
  }
}
async function edit(headers) {
  await go("/" + id + "/edit");
  assert.ok(await box(tags.FIN).isChecked());
  assert.ok(await box(tags.MKT).isChecked());
  await box(tags.FIN).uncheck();
  await save();
  assert.equal(p.url(), root + "/" + id);
  assert.deepEqual(await badges.allInnerTexts(), ["Departemen assign: Marketing"]);
  const res = await p.request.put(root + "/api/" + id, {
    headers,
    data: { description: "Invalid", tagIds: [tags.OLD] },
  });
  assert.equal(res.status(), 400);
}
async function filter(headers) {
  const select = p.locator("#filter-tag");
  await go("");
  assert.equal(await select.locator("option").first().innerText(), "Semua Label");
  const option = select.locator(`optgroup[label="Departemen filter"] option[value="${tags.FIN}"]`);
  assert.equal(await option.innerText(), "Finance");
  async function create(description, tagIds) {
    const res = await p.request.post(root + "/api", {
      headers,
      data: {
        templateId, description, tagIds, transactionDate: "2062-01-10",
        amount: 150000, accountMappings: { [line]: bank },
      },
    });
    assert.equal(res.status(), 200);
    return p.locator("#trx-row-" + (await res.json()).id);
  }
  const tagged = await create("Tag berlabel", [tags.FIN]);
  const plain = await create("Tag polos", []);
  const dates = "?startDate=2062-01-01&endDate=2062-01-31";
  async function check(value) {
    const query = new URL(p.url()).searchParams;
    assert.equal(query.get("tagId") || "", value);
    assert.equal(query.get("startDate"), "2062-01-01");
    assert.equal(query.get("endDate"), "2062-01-31");
    assert.equal(await select.inputValue(), value);
    assert.ok(await tagged.isVisible());
    assert.equal(await plain.isVisible(), !value);
  }
  await go(dates);
  await check("");
  for (const value of [tags.FIN, ""]) {
    await Promise.all([
      p.waitForURL((url) => url.searchParams.get("tagId") === value),
      select.selectOption(value),
    ]);
    await check(value);
  }
  await go(dates + "&tagId=" + tags.FIN);
  await check(tags.FIN);
}
try {
  await p.goto(base + "/login");
  await p.fill('[name="username"]', "wizard");
  await p.fill('[name="password"]', "wizardpass123");
  await p.click("#btn-login");
  await p.waitForURL(base + "/dashboard");
  const csrf = await p.locator('meta[name="_csrf"]').getAttribute("content");
  await { assign, edit, filter }[phase]({ "X-CSRF-TOKEN": csrf });
} finally {
  await browser.close();
}
