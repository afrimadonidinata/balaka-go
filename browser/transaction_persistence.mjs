import assert from "node:assert/strict";
import { chromium } from "playwright";

const [base, phase, raw] = process.argv.slice(2);
const { accounts, templates, ids, period } = JSON.parse(raw);
const tax = templates["Pendapatan Jasa + PPN + PPh 23"];
const phone = templates["Bayar Beban Telekomunikasi"];
const training = templates["Pendapatan Jasa Training"];
const root = base + "/transactions",
  api = root + "/api";
const browser = await chromium.launch();
const p = await browser.newPage();
p.setDefaultTimeout(6000);
let csrf;
const go = async (path) =>
  assert.equal((await p.goto(root + path)).status(), 200, path);
const call = async (method, url, status, data, form) => {
  const res = await p.request.fetch(url, {
    method,
    data,
    form,
    maxRedirects: 0,
    headers: { "X-CSRF-TOKEN": csrf },
  });
  assert.equal(
    res.status(),
    status,
    url + " " + (await res.text()).slice(0, 180),
  );
  return res;
};
const dataFor = (description, date, amount, t = phone) => ({
  description,
  transactionDate: "2058-" + date,
  amount,
  templateId: t.id,
  accountMappings: { [t.bank]: accounts["1.1.02"] },
});
const create = async (...args) =>
  (await (await call("POST", api, 200, dataFor(...args))).json()).id;
const post = (id, status = 200) =>
  call("POST", api + "/" + id + "/post", status);
const read = async (id) => (await call("GET", api + "/" + id, 200)).json();
const cancel = (id, status) =>
  call("POST", api + "/" + id + "/void", status, {
    reason: "INPUT_ERROR",
    notes: "Salah input",
  });
const form = (url, body, status = 303) =>
  call("POST", base + url, status, undefined, { ...body, _csrf: csrf });
const accept = () => p.once("dialog", (d) => d.accept());
const text = async (selector, value) =>
  assert.equal(await p.innerText(selector), value);
async function prepare() {
  await go("/new?templateId=" + tax.id);
  await p.fill("#transactionDate", "2058-01-10");
  await p.fill("#amount", "10000000");
  await p.fill("#description", "Jasa PPN PPh23");
  for (const [hint, code] of [
    ["BANK", "1.1.02"],
    ["PENDAPATAN", "4.1.02"],
  ])
    await p.selectOption('[data-hint="' + hint + '"]', accounts[code]);
  assert.equal(
    (await p.locator("input[name=_csrf]").first().inputValue()) === csrf,
    true,
  );
  await p.click("#btn-simpan-draft");
  await p.getByTestId("status-draft").waitFor();
  assert.match(p.url(), /transactions\/[a-f0-9-]{36}$/);
  for (const [i, code, side, value] of [
    [0, "1.1.02", "debit", "10.900.000"],
    [1, "1.1.26", "debit", "200.000"],
    [2, "4.1.02", "credit", "10.000.000"],
    [3, "2.1.03", "credit", "1.100.000"],
  ]) {
    await text("#entry-account-code-" + i, code);
    await text("#entry-" + side + "-" + i, value);
  }
  await text("#total-debit", "Rp 11.100.000");
  await text("#total-credit", "Rp 11.100.000");
  await post(await create("Internet Feb", "02-05", 750000));
  const june = (
    await (
      await form("/fiscal-periods/new", { year: 2058, month: 6 }, 201)
    ).json()
  ).id;
  await form("/fiscal-periods/" + june + "/close-month", {});
  const blocked = await create("Periode tutup", "06-15", 210000);
  const message =
    "Cannot post journal entry. Fiscal period Juni 2058 is Tutup Bulan";
  assert.equal((await (await post(blocked, 409)).json()).message, message);
  await go("/" + blocked);
  const dialogs = [];
  const listen = async (d) => {
    dialogs.push(d.message());
    await d.accept();
  };
  p.on("dialog", listen);
  await p.click("#btn-post");
  await p.waitForSelector("#btn-post:enabled");
  p.off("dialog", listen);
  assert.deepEqual(dialogs, [
    "Posting transaksi ini? Setelah diposting tidak dapat diedit.",
    "Gagal posting: " + message,
  ]);
}
async function review() {
  const id = ids["Jasa PPN PPh23"];
  await go("/" + id);
  accept();
  await p.click("#btn-post");
  await p.getByTestId("status-posted").waitFor();
  await text("#transaction-number", (await read(id)).transactionNumber);
  for (const side of ["debit", "credit"])
    await text("#total-" + side, "Rp 11.100.000");
  await text("#entry-account-code-0", "1.1.02");
  await text("#entry-account-code-3", "2.1.03");
  await post(await create("Telepon A", "01-15", 120000));
  await post(await create("Telepon B", "01-15", 130000));
  const feb = ids["Internet Feb"];
  await go("/" + feb);
  await p.click('a[href$="/void"]');
  await p.selectOption('[name="reason"]', "INPUT_ERROR");
  await p.fill("#voidNotes", "Salah input nominal");
  await p.check('[name="confirmVoid"]');
  accept();
  await p.click("#btn-void");
  await p.getByTestId("status-void").waitFor();
  assert.match(
    await p.innerText("#transaction-detail-content"),
    /Alasan: Kesalahan Input/,
  );
  await form("/fiscal-periods/" + period + "/reopen", { reason: "Koreksi" });
  await post(ids["Periode tutup"]);
  const draft = await create("Status draft", "01-22", 90000);
  const posted = await create("Status posted", "01-22", 95000);
  await post(posted);
  const original = await read(posted);
  await cancel(draft, 409);
  assert.equal((await read(draft)).status, "DRAFT");
  await post(posted, 409);
  await call("DELETE", api + "/" + posted, 409);
  await call("PUT", api + "/" + posted, 409, dataFor("Ubah", "01-22", 1));
  assert.deepEqual(await read(posted), original);
  await go("/" + posted + "/edit");
  assert.equal(p.url(), root + "/" + posted);
  assert.equal(await p.locator("#btn-delete,#btn-post").count(), 0);
  await go("/" + draft + "/void");
  assert.equal(p.url(), root + "/" + draft);
  await cancel(posted, 200);
  await cancel(posted, 409);
  const remove = await create("Hapus draft", "01-25", 45000);
  await go("/" + remove);
  accept();
  await p.click("#btn-delete");
  await p.waitForURL(root);
  const edit = await create("Telepon Jan", "01-20", 500000);
  await go("/" + edit + "/edit");
  assert.equal(await p.inputValue("#amount"), "500.000");
  await p.fill("#amount", "650000");
  await p.fill("#description", "Telepon Jan revisi");
  await p.selectOption('[data-hint="BANK"]', accounts["1.1.03"]);
  assert.equal(
    (await p.locator("input[name=_csrf]").first().inputValue()) === csrf,
    true,
  );
  await p.click("#btn-simpan-draft");
  await p.waitForURL(root + "/" + edit);
}
async function filters() {
  await post(ids["Telepon Jan revisi"]);
  const income = await create("FLT training", "03-03", 2000000, training);
  await post(income);
  const expense = await create("FLT telepon", "03-04", 300000);
  const april = await create("FLT april", "04-01", 310000);
  const march = "?startDate=2058-03-01&endDate=2058-03-31";
  const rows = async (want) =>
    assert.deepEqual(
      (
        await p
          .locator('[id^="trx-row-"]')
          .evaluateAll((els) => els.map((el) => el.id.slice(8)))
      ).sort(),
      want.slice().sort(),
    );
  for (const [q, want] of [
    [march, [expense, income]],
    [march + "&status=POSTED", [income]],
    [march + "&category=EXPENSE", [expense]],
    ["?startDate=2058-04-01&endDate=2058-04-30&status=DRAFT", [april]],
    ["?search=FLT", [income, expense, april]],
  ]) {
    await go(q);
    await rows(want);
    const path = q === "?search=FLT" ? "/search?q=FLT" : q;
    const result = await (
      await call("GET", api + path + "&size=100", 200)
    ).json();
    assert.deepEqual(result.content.map((r) => r.id).sort(), want.sort());
    if (q === march) {
      await p.selectOption("#filter-status", "DRAFT");
      await p.waitForURL(/status=DRAFT/);
      await rows([expense]);
    }
  }
  const single = await read(income);
  assert.deepEqual(
    [single.description, single.status, single.amount],
    ["FLT training", "POSTED", 2000000],
  );
  assert.match(single.transactionNumber, /^TRX-2058-\d{4}$/);
  const results = await (
    await call("GET", root + "/templates/search?q=PPN%20%2B%20PPh%2023", 200)
  ).text();
  assert.ok(
    results.includes("template-search-result-" + tax.id) &&
      !results.includes("template-search-result-" + phone.id),
  );
  await create("Auditor draft", "01-28", 60000);
  await post(await create("Auditor posted", "01-28", 61000));
}
async function auditor() {
  const draft = ids["Auditor draft"],
    posted = ids["Auditor posted"];
  const data = dataFor("Auditor baru", "01-28", 1000);
  await call("POST", api, 403, data);
  await call("PUT", api + "/" + draft, 403, data);
  await post(draft, 403);
  await call("POST", root + "/" + draft + "/post", 403);
  await cancel(posted, 403);
  for (const prefix of [api, root])
    await call("DELETE", prefix + "/" + draft, 403);
  await call("POST", root + "/journal-entry", 403, {
    transactionDate: data.transactionDate,
    description: data.description,
    lines: [
      { accountId: accounts["1.1.02"], debit: 1000, credit: 0 },
      { accountId: accounts["4.1.02"], debit: 0, credit: 1000 },
    ],
  });
  await form(
    "/transactions/quick",
    { templateId: phone.id, amount: 1000, description: data.description },
    403,
  );
  for (const id of [draft, posted]) {
    await go("/" + id);
    await p
      .getByTestId(id === draft ? "status-draft" : "status-posted")
      .waitFor();
    assert.equal(
      await p
        .locator('#btn-post,#btn-delete,a[href$="/edit"],a[href$="/void"]')
        .count(),
      0,
    );
  }
}
try {
  await p.goto(base + "/login");
  await p.fill(
    '[name="username"]',
    phase === "auditor" ? "trx-auditor" : "wizard",
  );
  await p.fill('[name="password"]', "wizardpass123");
  await p.click("#btn-login");
  await p.waitForURL(base + "/dashboard");
  csrf = await p.locator('meta[name="_csrf"]').getAttribute("content");
  await { prepare, review, postEdit: filters, auditor }[phase]();
} finally {
  await browser.close();
}
