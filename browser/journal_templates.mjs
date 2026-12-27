import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import { chromium } from "playwright";
const [base, raw] = process.argv.slice(2),
  ids = JSON.parse(raw);
const browser = await chromium.launch(),
  p = await browser.newPage();
p.setDefaultTimeout(5000);
const url = base + "/templates",
  api = url + "/api";
const go = async (path = "", status = 200) =>
  assert.equal((await p.goto(url + path)).status(), status, path);
const test = (id) => p.getByTestId(id),
  card = (name) => test("template-card").filter({ hasText: name });
const count = async (el, n) => assert.equal(await el.count(), n, el.toString());
const includes = async (el, ...values) => {
  const text = await el.innerText();
  for (const v of values) assert.ok(text.includes(v), text + " missing " + v);
};
const field = (name, i = 0) => p.locator("[name=" + name + "]").nth(i);
const fill = (name, value, i) => field(name, i).fill(value);
const select = (name, value, i) => field(name, i).selectOption(value);
const lines = test("template-line");
const save = async () => {
  await p.click("#btn-simpan");
  await p.waitForLoadState();
};
const detail = (k) => go("/" + ids[k]);
const edit = (k) => go("/" + ids[k] + "/edit");
const current = () => p.url().split("/").pop();
const get = async (path) => {
  const r = await p.request.get(api + path);
  assert.equal(r.status(), 200, path);
  return r.json();
};
let headers;
async function login(username) {
  await p.context().clearCookies();
  await p.goto(base + "/login");
  await fill("username", username);
  await fill("password", "wizardpass123");
  await p.click("#btn-login");
  await p.waitForURL(base + "/dashboard");
  await go();
  headers = { "X-CSRF-TOKEN": await field("_csrf").inputValue() };
}
const post = async (path, data) => {
  const r = await p.request.post(api + path, { headers, data });
  assert.equal(r.status(), 200, path);
  return r.json();
};
const execute = async (k, amount) =>
  assert.match(
    (
      await post("/" + ids[k] + "/execute", {
        amount,
        description: "JT execution",
        transactionDate: "2030-06-15",
      })
    ).transactionId,
    /^[a-f0-9-]{36}$/,
  );
const accounts = [
  "5.1.05 - Beban Sewa",
  "1.1.02 - Bank BCA",
  "2.1.21 - Hutang PPh 23",
];
async function start(name) {
  await go("/new");
  await fill("templateName", "JT " + name);
  await select("category", "EXPENSE");
  await select("cashFlowCategory", "OPERATING");
  for (let i = 0; i < 2; i++)
    await select("accountId", { label: accounts[i] }, i);
}
async function split(a, b, hint = false) {
  await fill("formula", "amount * " + a, 1);
  await test("btn-add-line").click();
  await select("position", "CREDIT", 2);
  if (hint) await fill("accountHint", "Hutang PPh", 2);
  else await select("accountId", { label: accounts[2] }, 2);
  await fill("formula", "amount * " + b, 2);
}
const preview = async (values) => {
  for (const [i, v] of values.entries())
    await p
      .locator("fieldset output")
      .nth(i)
      .filter({ hasText: new RegExp("^" + v.replaceAll(".", "\\.") + "$") })
      .waitFor();
};
try {
  await login("wizard");
  await p.setViewportSize({width:375,height:812});
  assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),p.url());
  await p.setViewportSize({width:1280,height:720});
  await count(p.locator('script[src="/transactions.js"]'), 0);
  assert.equal(await p.innerText("#page-title"), "Template Jurnal");
  await count(p.locator("#btn-new-template"), 1);
  await includes(card("Setoran Modal"), "FINANCING");
  await includes(
    card("JT Search"),
    "OPERATING",
    "Beban Sewa",
    "Bank BCA",
    "amount * 0.98",
    "v1",
  );
  assert.equal(
    await p.getAttribute("#btn-use-" + ids.Search, "href"),
    "/transactions/new?templateId=" + ids.Search,
  );
  await includes(card("JT System"), "Sistem");
  await count(card("JT Inactive"), 0);
  await p.click('[href="/templates?category=EXPENSE"]');
  await count(card("Bayar Beban Sewa"), 1);
  await count(card("Setoran Modal"), 0);
  await count(card("Pendapatan Jasa Konsultasi"), 0);
  await go("?category=RECEIPT");
  await count(card("Setoran Modal"), 1);
  await count(card("Bayar Beban Sewa"), 0);
  await count(p.locator("main [aria-current=page]"), 1);
  await fill("search", "jt search");
  await test("search-button").click();
  for (const path of ["", "?search=URAIAN-UNIK-SEARCH"]) {
    if (path) await go(path);
    await count(test("template-card"), 1);
    await count(card("JT Search"), 1);
  }
  await go("?search=missing-jt-xyz");
  await includes(p.locator("#template-grid"), "Tidak ada template yang cocok");
  const fragment = await p.request.get(url + "?category=INCOME", {
    headers: { "HX-Request": "true" },
  });
  assert.equal(fragment.status(), 200);
  const html = await fragment.text();
  assert.match(html, /<div id="template-grid">/);
  assert.match(html, /Pendapatan Jasa Konsultasi/);
  assert.doesNotMatch(html, /Bayar Beban Sewa|page-title|<html/);
  const income = "Pendapatan Jasa Konsultasi";
  await detail(income);
  for (const selector of ["#template-name", "#template-name-breadcrumb"])
    assert.equal(await p.innerText(selector), income);
  await includes(test("template-category-label"), "Pendapatan");
  await includes(test("template-cash-flow"), "OPERATING");
  await includes(test("template-type"), "Custom");
  await count(lines, 2);
  await includes(
    lines.first(),
    "BANK",
    "Dipilih saat input transaksi",
    "Debit",
    "Penerimaan kas/bank",
    "amount",
  );
  await includes(lines.last(), "4.1.02", income, "Akun tetap", "Kredit");
  await includes(test("semantic-description"), "konsultasi");
  await includes(test("keywords-badges"), "konsultasi");
  await includes(test("example-merchants-badges"), "PT Client A");
  await includes(test("amount-range"), "Rp 5.000.000 - Rp 500.000.000");
  await count(
    p.locator("#btn-edit,#btn-duplicate,#btn-execute,#form-delete"),
    4,
  );
  await start("Created");
  assert.equal(await field("position").inputValue(), "DEBIT");
  assert.equal(await field("position", 1).inputValue(), "CREDIT");
  assert.equal(await p.inputValue("#previewAmount"), "10.000.000");
  await fill("description", "Sewa kantor dipotong PPh");
  await split("0.9", "0.1", true);
  await preview(["10.000.000", "9.000.000", "1.000.000"]);
  await p.fill("#previewAmount", "2000000");
  await preview(["2.000.000", "1.800.000", "200.000"]);
  await p.click("main summary");
  await fill("semanticDescription", "New template with metadata");
  await fill("keywordsText", "new, test, , create");
  await fill("typicalAmountMin", "50000");
  await fill("typicalAmountMax", "1000000");
  await save();
  await includes(test("flash-success"), "Template berhasil dibuat");
  await count(lines, 3);
  await includes(
    lines.last(),
    "Hutang PPh",
    "Dipilih saat input transaksi",
    "amount * 0.1",
  );
  await includes(test("semantic-description"), "New template with metadata");
  assert.deepEqual(
    await test("keywords-badges").locator("span").allTextContents(),
    ["new", "test", "create"],
  );
  await includes(test("amount-range"), "Rp 50.000 - Rp 1.000.000");
  await count(test("example-merchants-badges"), 0);
  const created = await get("/" + current());
  assert.equal(created.description, "Sewa kantor dipotong PPh");
  assert.deepEqual(
    created.lines.map((l) => [l.position, l.formula]),
    [
      ["DEBIT", "amount"],
      ["CREDIT", "amount * 0.9"],
      ["CREDIT", "amount * 0.1"],
    ],
  );
  await start("Invalid");
  await fill("formula", "amount > 5000000 ? amount * 0.02 : 0", 1);
  await preview(["10.000.000", "200.000"]);
  for (const [expr, error] of [
    ["amount * * 2", "Syntax error"],
    ['new java.io.File("/tmp").length()', "constructor"],
    ["@journalTemplateService.findAll().size()", "bean reference"],
    ["T(java.lang.System).exit(0)", "type reference"],
  ]) {
    await fill("formula", expr, 1);
    await p.locator('fieldset output[title*="' + error + '"]').waitFor();
  }
  const valid = await post("/formula/preview", {
    amount: 1000000,
    formula: "amount * 0.11",
  });
  assert.deepEqual(valid, {
    valid: true,
    result: 110000,
    formattedResult: "110.000",
  });
  assert.deepEqual(
    (await post("/formula/preview", { amount: 1000000, formula: "fee * 0.11" }))
      .errors,
    ["Formula evaluation failed"],
  );
  await save();
  await includes(
    test("form-error"),
    "Invalid formula on line 2",
    "type reference",
  );
  assert.equal(
    await field("formula", 1).inputValue(),
    "T(java.lang.System).exit(0)",
  );
  await fill("formula", "amount", 1);
  await select("position", "DEBIT", 1);
  await save();
  await includes(test("form-error"), "at least one debit and one credit");
  assert.equal(await field("templateName").inputValue(), "JT Invalid");
  assert.equal(
    await field("accountId", 1).inputValue(),
    created.lines[1].accountId,
  );
  assert.equal((await get("/search?q=JT%20Invalid")).content.length, 0);
  await select("position", "CREDIT", 1);
  await save();
  await includes(test("flash-success"), "berhasil dibuat");
  await start("Preview");
  await split("0.98", "0.02");
  await p.fill("#previewAmount", "5000000");
  await p.click("#btn-preview");
  await includes(
    p.locator("dialog"),
    "Preview Template: JT Preview",
    "Rp 5.000.000",
    "Jurnal seimbang",
  );
  assert.deepEqual(await p.locator("#preview-tbody td").allTextContents(), [
    accounts[0],
    "5.000.000",
    "-",
    accounts[1],
    "-",
    "4.900.000",
    accounts[2],
    "-",
    "100.000",
    "Total",
    "5.000.000",
    "5.000.000",
  ]);
  await p.click("#btn-preview-close");
  await p.locator("dialog").waitFor({ state: "detached" });

  for (const [key, a, b] of [
    ["Edit", "0.97", "0.03"],
    ["Version", "0.975", "0.025"],
  ]) {
    if (key === "Version") await execute(key, 1000000);
    await edit(key);
    assert.equal(await field("templateName").inputValue(), "JT " + key);
    assert.equal(await field("formula", 1).inputValue(), "amount * 0.98");
    assert.equal(
      await field("accountId", 1).inputValue(),
      created.lines[1].accountId,
    );
    await fill("templateName", "JT " + key + " revised");
    await fill("formula", "amount * " + a, 1);
    await fill("formula", "amount * " + b, 2);
    await save();
    await includes(test("flash-success"), "berhasil diperbarui (versi 2)");
    assert.equal(current() === ids[key], key === "Edit");
    const revised = await get("/" + current());
    assert.equal(revised.version, 2);
    assert.deepEqual(
      revised.lines.map((l) => l.formula),
      ["amount", "amount * " + a, "amount * " + b],
    );
    if (key === "Version") assert.deepEqual(revised.tagNames, ["versi"]);
  }
  await execute("Execute", 1234567);
  const recent = await get("/recent");
  assert.ok(
    recent.every((v) => v.lastUsedAt) &&
      recent.some((v) => v.id === ids.Execute),
  );
  await go();
  assert.equal(
    await test("recent-template")
      .filter({ hasText: "JT Execute" })
      .getAttribute("href"),
    "/transactions/new?templateId=" + ids.Execute,
  );
  await go("/" + ids.Execute + "/execute");
  assert.equal(p.url(), base + "/transactions/new?templateId=" + ids.Execute);
  await includes(p.locator("h3"), "Template: JT Execute");
  await detail("Source");
  await p.click("#btn-duplicate");
  assert.equal(await field("templateName").inputValue(), "JT Source");
  assert.equal(await field("semanticDescription").inputValue(), "AI Source");
  assert.equal(await field("formula", 2).inputValue(), "amount * 0.02");
  await fill("templateName", "JT Copy");
  await save();
  assert.notEqual(current(), ids.Source);
  await includes(test("semantic-description"), "AI Source");
  assert.deepEqual(
    (await get("/" + current())).lines,
    (await get("/" + ids.Source)).lines,
  );
  await detail("Delete");
  p.once("dialog", async (d) => {
    assert.equal(
      d.message(),
      "Apakah Anda yakin ingin menghapus template ini?",
    );
    await d.dismiss();
  });
  await p.click("#btn-delete");
  assert.equal(current(), ids.Delete);
  const remove = async () => {
    p.once("dialog", (d) => d.accept());
    await p.click("#btn-delete");
  };
  await remove();
  await includes(test("flash-success"), "berhasil dihapus");
  await count(card("JT Delete"), 0);
  await execute("Used", 500000);
  await detail("Used");
  await remove();
  await includes(test("flash-error"), "sudah digunakan");
  await count(lines, 3);
  await detail("System");
  await count(p.locator("#btn-edit,#form-delete"), 0);
  await includes(test("template-type"), "Sistem");
  await edit("System");
  await fill("templateName", "JT Illegal");
  await save();
  await includes(test("form-error"), "Cannot modify system template");
  const form = () => ({
    _csrf: headers["X-CSRF-TOKEN"],
    templateName: "JT Illegal",
    tag: "illegal",
  });
  const deletion = await p.request.post(url + "/" + ids.System + "/delete", {
    form: form(),
  });
  assert.match(await deletion.text(), /Cannot delete system template/);
  const body = { ...created, templateName: "JT Illegal" };
  async function mutations(key, status) {
    for (const [method, path] of [
      ["PUT", ""],
      ["DELETE", ""],
      ["POST", "/deactivate"],
    ]) {
      const r = await p.request.fetch(api + "/" + ids[key] + path, {
        method,
        headers,
        data: body,
      });
      assert.equal(r.status(), status, method + path);
    }
  }
  await mutations("System", 409);
  assert.equal((await p.request.delete(api + "/" + ids.Search)).status(), 403);
  await detail("Tag");
  const star = test("favorite-button");
  assert.equal(await star.getAttribute("aria-pressed"), "false");
  await star.click();
  assert.equal(await star.getAttribute("aria-pressed"), "true");
  await go();
  await test("filter-favorites").click();
  await count(card("Setoran Modal"), 0);
  await count(card("JT Tag"), 1);
  await card("JT Tag").getByTestId("favorite-button").click();
  await go("?favorites=true");
  await count(card("JT Tag"), 0);
  await detail("Tag");
  await fill("tag", "  UJI-JT  ");
  await test("add-tag-button").click();
  await includes(test("detail-tag"), "uji-jt");
  await go("?tag=uji-jt");
  await count(test("template-card"), 1);
  await includes(test("template-tag"), "uji-jt");
  await detail("Tag");
  await test("remove-tag-button").click();
  await count(test("detail-tag"), 0);
  await go("?tag=uji-jt");
  await count(test("template-card"), 0);
  await edit("Tag");
  await p.click("main summary");
  for (const [k, v] of Object.entries({
    semanticDescription: "Test semantic description",
    keywordsText: "test, automation, metadata",
    exampleMerchantsText: "Merchant A, Merchant B",
    merchantPatternsText: ".*test.*, .*auto.*",
    typicalAmountMin: "100000",
    typicalAmountMax: "5000000",
  }))
    await fill(k, v);
  await save();
  assert.equal(current(), ids.Tag);
  await includes(test("semantic-description"), "Test semantic description");
  await includes(test("keywords-badges"), "test", "automation", "metadata");
  await includes(test("example-merchants-badges"), "Merchant A", "Merchant B");
  await includes(test("merchant-patterns-badges"), ".*test.*", ".*auto.*");
  await includes(test("amount-range"), "Rp 100.000 - Rp 5.000.000");
  const list = await get("?category=INCOME");
  assert.ok(
    list.every((v) => v.category === "INCOME") &&
      list.some((v) => v.templateName === income),
  );
  assert.deepEqual(
    (await get("/search?q=jt%20audit")).content.map((v) => v.id),
    [ids.Audit],
  );
  const audit = await get("/" + ids.Audit);
  assert.equal(audit.templateName, "JT Audit");
  assert.equal(audit.category, "EXPENSE");
  assert.equal(audit.cashFlowCategory, "OPERATING");
  assert.equal(audit.version, 1);
  assert.deepEqual(audit.tagNames, ["audit"]);
  assert.equal((await p.request.get(api + "/" + randomUUID())).status(), 404);
  await login("audit-jt");
  await count(card("JT Audit"), 1);
  await count(p.locator("#btn-new-template"), 0);
  await detail("Audit");
  await includes(test("detail-tag"), "audit");
  await count(
    p.locator(
      "#btn-edit,#form-delete,#btn-duplicate,[name=tag],[data-testid=remove-tag-button]",
    ),
    0,
  );
  const id = "/" + ids.Audit;
  for (const path of ["/new", id + "/edit", id + "/duplicate"]) {
    await go(path, 403);
    await count(p.locator("#access-denied-page"), 1);
  }
  for (const path of [
    "",
    id,
    id + "/delete",
    id + "/tags",
    id + "/tags/audit/delete",
  ])
    assert.equal(
      (await p.request.post(url + path, { form: form() })).status(),
      403,
      path,
    );
  await mutations("Audit", 403);
  for (const path of ["", id + "/execute"])
    assert.equal(
      (await p.request.post(api + path, { headers, data: body })).status(),
      403,
    );
  assert.deepEqual(await get(id), audit);
} finally {
  await browser.close();
}
