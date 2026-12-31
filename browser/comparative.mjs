import assert from 'node:assert/strict';
import { chromium } from 'playwright';

const base=process.argv[2];
const browser=await chromium.launch();
try {
  const p=await browser.newPage();
  p.setDefaultTimeout(5000);
  await p.goto(base+'/login');
  await p.fill('#username','wizard');
  await p.fill('#password','wizardpass123');
  await p.click('#btn-login');
  await p.waitForURL(base+'/dashboard');
  assert.equal(await p.locator("#section-saldo-kas > p").innerText(), "Rp 1.550.020,10");
  const bank = p.locator('.balance-row[data-balance="1400020.10"]');
  assert.equal(await bank.locator("strong").innerText(), "Rp 1.400.020,10");
  assert.equal(await bank.locator("progress").evaluate(bar => bar.value), 1400020.10);
  await p.goto(base+'/reports/cash-flow?startDate=2024-01-01&endDate=2024-12-31');
  await p.getByText('Bandingkan tahun sebelumnya').click();
  assert.equal(await p.inputValue('[name=compareStart]'),'2023-01-01');
  assert.deepEqual(await p.locator('.ending-balance td').allInnerTexts(),['Saldo akhir kas','1.550.000','1.000.000']);
  assert.equal(await p.getByTestId('operating-receipts').innerText(),'500.000');
  await p.getByText('Perubahan ekuitas',{exact:true}).click();
  assert.equal(await p.getByTestId('total-equity').innerText(),'1.650.000');
  await p.locator('#report-sources summary').click();
  const href=await p.locator('#report-sources a').first().getAttribute('href');
  assert.match(href,/^\/transactions\//);
  assert.equal((await p.request.get(base+href)).status(),200);
  await p.click('#btn-print');
  assert.equal(await p.getByTestId('opening-equity').innerText(),'1.000.000');
  assert.match(await p.innerText('#report-period'),/2023-12-31/);
  await p.goto(base+"/settings/regional");
  assert.deepEqual(await p.evaluate(() => {
    const config = document.getElementById("regional-config").dataset;
    const original = config.places;
    config.places = "0";
    const cent = regionalNumbers.journal("0.01");
    config.places = original;
    return [cent, regionalNumbers.parse("1.5"), regionalNumbers.parse("12.34,56", true),
      regionalNumbers.parse("1.234"), regionalNumbers.parse("1.234,56", true)];
  }), ["0,01", null, null, "1234", "1234.56"]);
  const form=p.locator("#regional");
  assert.equal(await p.locator("#positive-example").innerText(),"Rp 1.234.567,89");
  for(const [locale,amount] of Object.entries({
    'en-IN':'12,34,567.89','fr-FR':'1 234 567,89','de-CH':'1’234’567.89',
    'ar-EG':'١٬٢٣٤٬٥٦٧٫٨٩','en-ZA':'1 234 567.89'
  })){
    await form.locator("[name=locale]").selectOption(locale);
    assert.equal(await p.locator("#positive-example").textContent(),"Rp "+amount);
  }
  await form.locator("[name=locale]").selectOption("en-US");
  await form.locator("[name=currency]").selectOption("after");
  await form.locator("[name=negative]").selectOption("leading");
  await form.locator("[name=trim]").uncheck();
  await form.locator("[name=zero]").selectOption("dash");
  assert.equal(await p.locator("#negative-example").innerText(),"-1,234,567.89 Rp");
  await p.setViewportSize({width:360,height:760});
  assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  await form.getByText("Simpan format").click();
  await p.waitForURL(base+"/settings/regional?saved=1");
  await p.goto(base+"/dashboard");
  assert.equal(await p.locator("#section-saldo-kas > p").innerText(),"1,550,020.10 Rp");
  await p.goto(base+"/journal-entries");
  assert.match(await p.innerText("tbody"),/1,000,000\.00/);
  await p.goto(base+"/reports/income-statement/print?startDate=2025-01-01&endDate=2025-12-31");
  assert.equal(await p.getByTestId("net-income").innerText(),"-50.25");
  assert.equal(await p.getByTestId("net-income").locator("span").getAttribute("data-negative"),"true");
} finally { await browser.close(); }
