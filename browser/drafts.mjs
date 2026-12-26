import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import { chromium } from "playwright";

const [base, raw, templateId] = process.argv.slice(2);
const ids = JSON.parse(raw);
const browser = await chromium.launch();
const p = await browser.newPage();
p.setDefaultTimeout(5000);
const url = base + "/drafts";
const go = async (suffix = "") => assert.equal((await p.goto(url + suffix)).status(), 200);
const row = name => p.locator("#draft-row-" + ids[name]);
const table = async (...names) => assert.deepEqual(
  await p.locator("#draft-table tbody tr").evaluateAll(rows => rows.map(r => r.id)),
  names.map(name => "draft-row-" + ids[name]),
);
try {
  await p.goto(base + "/login");
  await p.fill('[name="username"]', "wizard");
  await p.fill('[name="password"]', "wizardpass123");
  await p.click("#btn-login");
  await p.waitForURL(base + "/dashboard");
  await go();
  await p.setViewportSize({width:375,height:812});
  assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  await p.setViewportSize({width:1280,height:720});
  const csrf = await p.locator('meta[name="_csrf"]').getAttribute("content");
  const headers = { "X-CSRF-TOKEN": csrf };
  assert.equal(await p.innerText("#page-title"), "Draft Transaksi");
  assert.match(await p.innerText("#drafts-list-content"), /4 menunggu review/);
  assert.match(await row("Telkomsel").innerText(), /Telkomsel.*Menunggu Review/s);
  assert.match(await row("Toko").innerText(), /Disetujui/);
  assert.match(await row("Duplikat").innerText(), /Ditolak/);
  await p.selectOption("#filter-status", "PENDING");
  await p.waitForURL(/drafts\?status=PENDING/);
  await table("Telkomsel", "Api", "Indomaret", "Hapus");
  await go("?status=REJECTED");
  await table("Duplikat");
  await go("?status=PENDING&size=2");
  await table("Telkomsel", "Api");
  await p.click('a[href*="page=1"]');
  assert.deepEqual(Object.fromEntries(new URL(p.url()).searchParams), {status:"PENDING",size:"2",page:"1"});
  await table("Indomaret", "Hapus");
  await go("/" + ids.Telkomsel);
  await p.waitForSelector("#status-badge-pending");
  const detail = await p.innerText("#draft-detail-content");
  for (const text of ["Telkomsel","IDR 75,250","REF-6"]) assert.ok(detail.includes(text),detail);
  assert.equal(await p.inputValue("#description"), "Telkomsel");
  assert.equal(await p.locator('#templateId option[value="'+templateId+'"]').textContent(),"Bayar Beban Telekomunikasi");
  await p.selectOption("#templateId",templateId);
  await p.fill("#description","Pulsa kantor");
  await p.fill("#amount","88500");
  await p.click("#btn-approve");
  await p.waitForURL(/\/transactions\/[a-f0-9-]{36}\/edit$/);
  const tx = new URL(p.url()).pathname.replace("/edit","");
  assert.equal(await p.inputValue('[name="description"]'),"Pulsa kantor");
  await p.getByRole("button", { name: "Simpan" }).click();
  await p.waitForURL(base + tx);
  assert.match(await p.innerText("main"), /Pulsa kantor/);
  await go("/" + ids.Telkomsel);
  await p.waitForSelector("#status-badge-approved");
  assert.ok(await p.locator('a[href="'+tx+'"]').isVisible());
  assert.equal(await p.locator("#btn-approve").count(),0);
  assert.equal((await p.request.post(p.url()+"/approve",{form:{_csrf:csrf,templateId},maxRedirects:0})).status(),409);
  assert.equal((await (await p.request.get(url + "/api/" + ids.Telkomsel)).json()).transactionId, tx.split("/").pop());
  await go("/"+ids.Indomaret);
  await p.fill("#reason","Bukan pengeluaran kantor");
  await p.click("#btn-reject");
  await p.waitForURL(url);
  await go("/"+ids.Indomaret);
  assert.equal(await p.innerText("#status-badge-rejected"),"Ditolak oleh wizard");
  assert.match(await p.innerText("#draft-detail-content"),/Bukan pengeluaran kantor/);
  assert.equal(await p.locator("#btn-reject").count(),0);
  const api=url+"/api";
  assert.equal((await p.request.post(api+"/"+ids.Indomaret+"/reject",{headers,data:{reason:"Lagi"}})).status(),409);
  await go();
  assert.equal(await row("Duplikat").locator("button").count(),0);
  p.once("dialog",d=>d.accept());
  await row("Hapus").locator('button[title="Hapus"]').click();
  await row("Hapus").waitFor({state:"detached"});
  assert.equal((await p.request.delete(url+"/"+ids.Duplikat,{headers})).status(),409);
  for(const status of ["PENDING","REJECTED"]){
    const {content}=await (await p.request.get(api+"?status="+status+"&size=5")).json();
    assert.deepEqual(content.map(d=>d.id),status==="PENDING"?[ids.Api]:[ids.Indomaret,ids.Duplikat]);
  }
  const single=api+"/"+ids.Api;
  const d=await (await p.request.get(single)).json();
  assert.deepEqual([d.merchantName,d.amount,d.status,d.transactionDate],["Api",75250,"PENDING","2060-02-03"]);
  assert.equal((await p.request.post(single+"/approve",{data:{templateId}})).status(),403);
  assert.equal((await p.request.post(single+"/approve",{headers,data:{templateId}})).status(),200);
  assert.equal((await p.request.get(api+"/"+randomUUID())).status(),400);
} finally {
  await browser.close();
}
