import assert from "node:assert/strict";
import { chromium } from "playwright";

const [base, raw, today] = process.argv.slice(2);
const { ids, bank, line } = JSON.parse(raw);
const [fixed, picker] = ids;
const browser = await chromium.launch();
const p = await browser.newPage();
p.setDefaultTimeout(6000);
const dashboard = base + "/dashboard";
const modal = p.getByTestId("quick-transaction-modal");
const button = p.getByTestId("quick-transaction-fab");
const amount = p.locator("#quick-amount-display");
const description = p.getByTestId("quick-description");
const drafts = [];
async function open() {
  await button.click();
  await modal.waitFor();
  await p.getByTestId("template-frequent-" + fixed).waitFor();
}
async function choose(id) {
  await open();
  await p.getByTestId("template-frequent-" + id).click();
  await p.getByTestId("quick-transaction-form").waitFor();
  assert.equal(await p.inputValue("#quick-amount"), "0");
}
async function submit(value, text, date) {
  await amount.pressSequentially(value);
  assert.equal(await p.inputValue("#quick-amount"), value);
  await description.fill(text);
  await p.fill("#quick-date", date);
  assert.equal(await description.inputValue(), text);
  assert.equal(await p.inputValue("#quick-amount"), value);
  await p.getByTestId("quick-submit-button").click();
  await p.waitForURL(/\/transactions\/[0-9a-f-]{36}$/);
  await p.getByTestId("status-draft").waitFor();
  drafts.push(p.url().split("/").at(-1));
}
try {
  await p.goto(base + "/login");
  await p.fill('[name="username"]', "wizard");
  await p.fill('[name="password"]', "wizardpass123");
  await p.click("#btn-login");
  await p.waitForURL(dashboard);
  assert.equal(await button.innerText(), "Transaksi Cepat");
  await p.route("**/transactions/quick/templates", route => route.fulfill({status:503}), {times:1});
  await button.click();
  await modal.getByText("Coba lagi").click();
  await p.getByTestId("template-frequent-" + fixed).waitFor();
  await p.keyboard.press("Escape");
  await modal.waitFor({state:"hidden"});
  await open();
  for (const [group, limit] of [["frequent", 6], ["recent", 5]]) {
    const prefix = "template-" + group + "-";
    const entries = p.locator('[data-testid^="' + prefix + '"]');
    assert.deepEqual(await entries.evaluateAll((els) => els.map((el) => el.dataset.testid)),
      (group === "frequent" ? ids.slice(0, limit) : [ids[0], ids[1], ids[7], ids[2], ids[3]]).map((id) => prefix + id));
    assert.match(await entries.first().innerText(), /Cepat Tetap/);
    assert.match(await entries.first().innerText(), group === "frequent" ? /10000x/ : /5 Agu 14:30/);
  }
  await p.keyboard.press("Escape");
  await modal.waitFor({ state: "hidden" });

  await choose(fixed);
  assert.equal(await p.innerText("#quick-transaction-content h3"), "Cepat Tetap");
  assert.equal(await p.inputValue("#quick-template-id"), fixed);
  assert.equal(await description.inputValue(), "Cepat Tetap");
  assert.equal(await p.inputValue("#quick-date"), today);
  assert.equal(await p.locator('[id^="quick-accountMapping_"]').count(), 0);
  await amount.pressSequentially("1000000");
  await description.fill("Transaksi batal");
  await p.getByTestId("quick-cancel-button").click();
  await modal.waitFor({ state: "hidden" });
  assert.equal(p.url(), dashboard);

  await choose(fixed);
  await amount.pressSequentially("7500000");
  assert.equal(await p.inputValue("#quick-amount"), "7500000");
  await p.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))));
  assert.equal(await amount.inputValue(), "7.500.000");
  assert.equal(await p.inputValue("#quick-amount"), "7500000");
  await p.keyboard.press("Escape");
  await modal.waitFor({ state: "hidden" });
  await choose(fixed);
  await submit("7500000", "Transaksi cepat", "2098-02-10");

  await p.goto(dashboard);
  await choose(picker);
  const account = p.locator("#quick-accountMapping_" + line);
  await account.selectOption({ label: "1.1.03 - Bank Mandiri" });
  assert.equal(await account.inputValue(), bank);
  await submit("250000", "Transaksi cepat bank", "2098-02-11");

  await p.goto(base + "/transactions/new?templateId=" + fixed);
  await p.fill("#amount", "5000000");
  await p.waitForSelector("#total-debit");
  assert.equal(await p.innerText("#entry-account-code-0"), "5.1.07");
  assert.equal(await p.innerText("#entry-account-code-1"), "1.1.02");
  for (const id of ["entry-debit-0", "entry-credit-1", "total-debit", "total-credit"]) {
    assert.equal(await p.innerText("#" + id), "5.000.000");
  }
  process.stdout.write(JSON.stringify(drafts));
} finally {
  await browser.close();
}
