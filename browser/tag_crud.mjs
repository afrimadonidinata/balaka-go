import assert from "node:assert/strict";
import { chromium } from "playwright";

const [base, mode, raw] = process.argv.slice(2);
const { templateId, line, bank } = JSON.parse(raw);
const types = base + "/tags/types";
const browser = await chromium.launch();
const p = await browser.newPage();
p.setDefaultTimeout(5000);
p.on("dialog", (dialog) => dialog.accept());
const row = (code) => p.getByTestId(/^(TC|LC)47/.test(code) ? "tag-type-row-" + code : "tag-row-" + code);
const go = async (url) => assert.equal((await p.goto(url)).status(), 200, url);
const title = async (text) => assert.equal(await p.innerText("#page-title"), text);
const headers = async () => ({
  "X-CSRF-TOKEN": await p.locator('meta[name="_csrf"]').getAttribute("content"),
});
async function login(user) {
  await go(base + "/login");
  await p.fill('[name="username"]', user);
  await p.fill('[name="password"]', "wizardpass123");
  await p.click("#btn-login");
  await p.waitForURL(base + "/dashboard");
}
async function save(url, message) {
  await p.click("#btn-save");
  await p.waitForURL(url);
  assert.equal(await p.innerText("[role=status]"), message);
}
async function create(url, code, name, description = "") {
  await go(url + "/new");
  await title(url === types ? "Tipe Label Baru" : "Label Baru");
  assert.ok(await p.isChecked("#active"));
  await p.fill("#code", code);
  await p.fill("#name", name);
  await p.fill("#description", description);
  await save(url, (url === types ? "Tipe label" : "Label") + " berhasil ditambahkan");
}
async function edit(url, code) {
  await row(code).getByText("Edit", { exact: true }).click();
  await title(url === types ? "Edit Tipe Label" : "Edit Label");
  assert.equal(await p.inputValue("#code"), code);
  assert.equal(await p.inputValue("#name"), "Untuk Edit");
  await p.fill("#name", "Sudah Diedit");
  await p.fill("#description", "Baru");
  await p.uncheck("#active");
  await save(url, (url === types ? "Tipe label" : "Label") + " berhasil diubah");
  assert.deepEqual((await row(code).locator("td").allInnerTexts()).slice(0, 4),
    [code, "Sudah Diedit", "Baru", "Nonaktif"]);
}
async function remove(code, message, blocked = false) {
  await row(code).getByText("Hapus").click();
  assert.equal(await p.innerText("[role=status]"), message);
  assert.equal(await row(code).count(), blocked ? 1 : 0);
}
async function invalid(code, name, field, error) {
  await p.fill("#code", code);
  await p.fill("#name", name);
  await p.click("#btn-save");
  assert.equal(await p.innerText("#" + field + " ~ p.text-red-600"), error);
  assert.equal(await p.inputValue("#name"), name);
}
const manage = async (code) => base + await p.getByTestId("tag-type-manage-" + code).getAttribute("href");
const editURL = async (code) => base + await row(code).locator('a[href$="/edit"]').getAttribute("href");
async function staff(url, code) {
  const editPath = await editURL(code);
  await p.context().clearCookies();
  await login("staff");
  await go(url);
  assert.equal(await row(code).locator("td").nth(1).innerText(), "Hanya Lihat");
  assert.equal(await p.locator('[id^="btn-new-tag"]').count(), 0);
  assert.equal(await row(code).locator('a[href$="/edit"], button').count(), 0);
  for (const target of [url + "/new", editPath, editPath.replace(/edit$/, "delete")]) {
    const res = await p.request.post(target, {
      headers: await headers(), maxRedirects: 0,
      form: { code: target.endsWith("/new") ? "TC47BAD" : code, name: "Diubah", active: "true" },
    });
    assert.equal(res.status(), 403, target);
  }
}
async function typeTests() {
  await p.click("#nav-group-master");
  await p.click("#nav-tags");
  await p.waitForURL(types);
  await title("Label Transaksi");
  assert.equal(await p.getAttribute("#btn-new-tag-type", "href"), "/tags/types/new");
  await create(types, "TC47A", "Daftar Tipe", "Deskripsi daftar");
  await go(types + "?search=TC47A");
  assert.deepEqual((await row("TC47A").locator("td").allTextContents()).map((s) => s.trim().replace(/\s+/g, " ")),
    ["TC47A", "Daftar Tipe", "Deskripsi daftar", "Aktif", "Kelola Label Edit Hapus"]);
  const child = await manage("TC47A");
  assert.equal(await editURL("TC47A"), child.replace(/tags$/, "edit"));
  await create(types, "TC47B", "Hanya Lihat");
  const visible = p.locator("#tag-type-table tbody tr:visible");
  await p.fill("#search-input", "TC47");
  assert.equal(await visible.count(), 2);
  await p.fill("#search-input", "TC47B");
  assert.equal(await visible.count(), 1);
  assert.ok(await row("TC47B").isVisible());
  await p.click(".user-search button");
  await p.waitForURL(/search=TC47B/);
  await p.fill("#search-input", "daftar tipe");
  assert.ok(await row("TC47A").isVisible());
  await p.selectOption(".user-search select", "inactive");
  assert.equal(await p.innerText("#tag-count"), "0");
  assert.ok(await p.isVisible("#tag-empty"));
  await p.getByRole("link",{name:"Reset",exact:true}).click();
  await p.waitForURL(types);
  assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  await p.setViewportSize({width:375,height:812});
  assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  await p.setViewportSize({width:1280,height:800});
  await create(types, "TC47NEW", "Tipe Baru TC47NEW", "Tipe label baru untuk test");
  await go(types + "/new");
  await invalid("", "Tanpa kode", "code", "Kode tipe label wajib diisi");
  await invalid("TC47X", "", "name", "Nama tipe label wajib diisi");
  await invalid("TC47A", "Duplikat", "code", "Kode tipe label sudah digunakan: TC47A");
  await create(types, "TC47EDIT", "Untuk Edit");
  await edit(types, "TC47EDIT");
  await p.selectOption(".user-search select","inactive");
  assert.ok(await row("TC47EDIT").isVisible());
  assert.ok(await row("TC47A").isHidden());
  await p.selectOption(".user-search select","");
  await create(types, "TC47DEL", "Kosong");
  await remove("TC47DEL", "Tipe label berhasil dihapus");
  await create(child, "FIN", "Finance");
  await go(types);
  await remove("TC47A", "Tipe label tidak dapat dihapus karena masih memiliki 1 label", true);
  await staff(types, "TC47B");
}
async function tagTests() {
  await create(types, "LC47A", "Departemen");
  await create(types, "LC47B", "Proyek");
  const other = await manage("LC47B");
  const url = await manage("LC47A");
  await p.getByTestId("tag-type-manage-LC47A").click();
  await p.waitForURL(url);
  await title("Label: Departemen");
  assert.equal(await p.innerText("section nav a"), "Label Transaksi");
  assert.equal(await p.getAttribute("section nav a", "href"), "/tags/types");
  assert.equal(await p.innerText("section nav span"), "Departemen");
  assert.equal(base + await p.getAttribute("#btn-new-tag", "href"), url + "/new");
  await create(url, "LST", "Daftar Label", "Deskripsi label");
  assert.equal(await p.locator("#tag-table tbody tr").count(), 1);
  assert.deepEqual((await row("LST").locator("td").allInnerTexts()).slice(0, 4),
    ["LST", "Daftar Label", "Deskripsi label", "Aktif"]);
  await create(url, "MKT", "Marketing", "Departemen Marketing");
  await p.fill("#search-input","marketing");
  assert.equal(await p.innerText("#tag-count"),"1");
  await create(url, "DUPTAG", "Duplikat 1");
  await go(url + "/new");
  await invalid("DUPTAG", "Duplikat 2", "code", "Kode label sudah digunakan dalam tipe ini: DUPTAG");
  await create(other, "DUPTAG", "Duplikat Tipe Lain");
  await create(url, "EDTAG", "Untuk Edit");
  await edit(url, "EDTAG");
  const wrong = (await editURL("EDTAG")).replace(url, other);
  for (const path of [wrong, wrong.replace(/edit$/, "delete")]) {
    const denied = await p.request.post(path, {
      headers: await headers(), maxRedirects: 0,
      form: { code: "EDTAG", name: "Tidak boleh" },
    });
    assert.equal(denied.status(), 404);
  }
  await create(url, "DELTAG", "Kosong");
  await create(url, "USED", "Dipakai");
  const id = (await editURL("USED")).split("/").at(-2);
  const res = await p.request.post(base + "/transactions/api", {
    headers: await headers(),
    data: { templateId, transactionDate: "2094-01-10", amount: 50000,
      description: "Transaksi berlabel USED", accountMappings: { [line]: bank }, tagIds: [id] },
  });
  assert.equal(res.status(), 200);
  await remove("DELTAG", "Label berhasil dihapus");
  await remove("USED", "Label tidak dapat dihapus karena digunakan oleh 1 transaksi", true);
  await create(url, "VIEW", "Hanya Lihat");
  await staff(url, "VIEW");
}
try {
  await login("wizard");
  await (mode === "types" ? typeTests() : tagTests());
} finally {
  await browser.close();
}
