import assert from 'node:assert/strict';
import { chromium } from 'playwright';
const [base,path]=process.argv.slice(2);
const browser=await chromium.launch();
try {
 const p=await browser.newPage();
 p.setDefaultTimeout(5000);
 await p.goto(base+'/login');
 await p.fill('#username','wizard');
 await p.fill('#password','wizardpass123');
 await p.click('#btn-login');
 await p.waitForURL(base+'/dashboard');
 await p.goto(base+path);
 const text=await p.innerText('main');
 assert.match(text,/2024-12-20/);
 assert.match(text,/12000.00/);
 assert.match(text,/BUKTI-/);
 assert.match(text,/PAID/);
 const row=p.locator("section").filter({hasText:"P2"}).last();
 await row.locator("[name=date]").fill("2025-04-01");
 await row.locator("[name=reason]").fill("Correction");
 await row.getByRole("button",{name:"Posting pembalikan"}).click();
 await p.getByText(/Dibalik 2025-04-01/).waitFor();
} finally {await browser.close()}
