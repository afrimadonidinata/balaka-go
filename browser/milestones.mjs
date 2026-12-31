import assert from 'node:assert/strict';
import {randomUUID} from 'node:crypto';
import {chromium} from 'playwright';

const [base,raw,today,target] = process.argv.slice(2);
const ids = JSON.parse(raw);
const browser = await chromium.launch();
const p = await browser.newPage();
p.setDefaultTimeout(6000);
const path = key => '/projects/MS-'+key;
const edit = (key,name) => path(key)+'/milestones/'+ids[name];
const row = name => p.locator('[data-milestone-id="'+ids[name]+'"]');
const section = p.getByTestId('milestone-section');
const go = async (url,status=200) => assert.equal((await p.goto(base+url)).status(),status,url);
const url = v => assert.equal(p.url(),base+v);
const text = async (s,v) => assert.equal(await p.innerText(s),v,s);
const flash = v => text('[data-testid=flash-success]','Milestone '+v);
const title = v => text('#page-title',v);
async function action(v) {
  assert.equal(await p.locator('form:has(#btn-simpan)').getAttribute('action'),v);
}
async function fill(fields) {
  for (const [k,v] of Object.entries(fields)) await p.fill('#'+k,v);
}
async function values(fields) {
  for (const [k,v] of Object.entries(fields)) assert.equal(await p.inputValue('#'+k),v,k);
}
const submit = () => p.click('#btn-simpan');
const sequenceError = v => text('#sequence ~ p.text-red-500',v);
const hint = p.getByText('Kosongkan untuk urutan otomatis',{exact:true});
async function invalid(fields) {
  await go(path('Invalid')+'/milestones/new');
  assert.equal(await p.getAttribute('#weightPercent','required'),'');
  await p.locator('#btn-simpan').evaluate(b=>b.form.noValidate=true);
  await fill(fields);
  await submit();
  await title('Milestone Baru');
  await values(fields);
}
const button = (name,verb) => row(name).locator('form[action$="/'+verb+'"] button');
async function transition(name,verb,message,label,next) {
  await go(path(name));
  await button(name,verb).click();
  url(path(name));
  await flash(message);
  assert.equal(await row(name).locator('span.text-xs').innerText(),label);
  assert.equal(await button(name,verb).count(),0);
  assert.equal(await button(name,next).count(),1);
}
async function remove(name,accept) {
  await go(path(name));
  let message;
  p.once('dialog',async d=>{
    message=d.message();
    await (accept?d.accept():d.dismiss());
  });
  await button(name,'delete').click();
  assert.equal(message,'Hapus milestone ini?');
  assert.equal(await row(name).count(),accept?0:1);
}

try {
  await go('/login');
  await fill({username:'wizard',password:'wizardpass123'});
  await p.click('#btn-login');
  await p.waitForURL(base+'/dashboard');

  // shouldDisplayNewMilestoneForm
  await go(path('New'));
  await section.waitFor();
  await p.click('#btn-new-milestone');
  url(path('New')+'/milestones/new');
  await title('Milestone Baru');
  await text('nav a[href="/projects/MS-New"]','Proyek Milestone New');
  await action(path('New')+'/milestones/new');
  await values({sequence:'',name:'',weightPercent:'',targetDate:'',description:''});
  assert.equal(await hint.count(),1);
  assert.equal(await p.getByText('Batal',{exact:true}).getAttribute('href'),path('New'));

  // shouldCreateMilestoneWithAllFields
  await fill({sequence:'3',name:'Analisis',weightPercent:'40',targetDate:target,description:'Workshop dan dokumen kebutuhan'});
  await submit();
  url(path('New'));
  await flash('berhasil ditambahkan');
  const created = section.locator('[data-milestone-id]');
  assert.equal(await created.locator('p.font-medium').innerText(),'Analisis');
  assert.ok((await created.innerText()).includes('40,00% · Target: 15 Mar '+target.slice(0,4)));
  assert.equal(await created.locator('span.text-xs').innerText(),'Pending');
  assert.equal(await created.locator('form[action$="/start"]').count(),1);

  // shouldAutoAssignSequenceWhenBlank
  await go(path('Auto')+'/milestones/new');
  await fill({name:'Auto',weightPercent:'10'});
  await submit();
  await flash('berhasil ditambahkan');
  assert.deepEqual(await section.locator('article > span:first-child').allInnerTexts(),['5','6']);

  // shouldRejectMilestoneWithoutName
  await invalid({sequence:'1',weightPercent:'10'});
  await text('#name + p.text-red-500','Nama milestone wajib diisi');
  // shouldRejectZeroSequence
  await invalid({sequence:'0',name:'Invalid Sequence',weightPercent:'10'});
  await sequenceError('Urutan minimal 1');
  // shouldRejectMilestoneWithoutWeight
  await invalid({name:'No Weight'});
  await text('#weightPercent ~ p.text-red-500','Bobot wajib diisi');

  // shouldRejectDuplicateSequenceOnCreate
  await go(path('Edit')+'/milestones/new');
  await fill({sequence:'1',name:'Duplicate Sequence',weightPercent:'10'});
  await submit();
  await title('Milestone Baru');
  await sequenceError('Milestone with sequence 1 already exists');

  // shouldDisplayEditFormPrefilled
  await go(path('Edit'));
  await row('Desain').locator('a[title=Edit]').click();
  url(edit('Edit','Desain')+'/edit');
  await title('Edit Milestone');
  await action(edit('Edit','Desain'));
  await values({sequence:'2',name:'Desain',weightPercent:'35',targetDate:'2027-06-30',description:'Desain arsitektur'});

  // shouldUpdateMilestone
  await go(edit('Update','Draft')+'/edit');
  await fill({sequence:'4',name:'Implementasi',weightPercent:'50',targetDate:'2027-09-01',description:'Deskripsi baru'});
  await submit();
  url(path('Update'));
  await flash('berhasil diperbarui');
  assert.equal(await row('Draft').locator('p.font-medium').innerText(),'Implementasi');
  assert.match(await row('Draft').innerText(),/50,00%.*Target: 01 Sep 2027/);

  // shouldRejectDuplicateSequenceOnUpdate
  await go(edit('Edit','Desain')+'/edit');
  await fill({sequence:'1',name:'Renamed'});
  await submit();
  await title('Edit Milestone');
  await sequenceError('Milestone with sequence 1 already exists');
  await action(edit('Edit','Desain'));

  // shouldRejectBlankSequenceOnUpdate
  await go(edit('Edit','Third')+'/edit');
  assert.equal(await hint.count(),0);
  await fill({sequence:'',name:'Renamed'});
  await submit();
  await title('Edit Milestone');
  await sequenceError('Urutan wajib diisi');

  // shouldStartMilestone
  await transition('Start','start','dimulai','Proses','complete');
  // shouldCompleteMilestone
  await transition('Complete','complete','selesai','Selesai','reset');
  const date = new Intl.DateTimeFormat('id-ID',{day:'2-digit',month:'short',year:'numeric',timeZone:'UTC'}).format(new Date(today));
  assert.ok((await row('Complete').innerText()).includes('Selesai: '+date),date);
  await text('[data-testid=project-progress]','100%');
  // shouldResetMilestone
  await transition('Reset','reset','direset','Pending','start');
  assert.doesNotMatch(await row('Reset').innerText(),/Selesai:/);
  await text('[data-testid=project-progress]','0%');

  // shouldKeepMilestoneWhenDeleteDismissed
  await remove('Keep',false);
  // shouldDeleteMilestone
  await remove('Delete',true);
  await flash('berhasil dihapus');
  assert.match(await section.innerText(),/Belum ada milestone/);

  // shouldReturn404ForUnknownMilestone
  await go(path('Edit'));
  const csrf = await p.locator('input[name=_csrf]').first().inputValue();
  const denied = await p.request.post(base+edit('Edit','Keep')+'/delete',{form:{_csrf:csrf}});
  assert.equal(denied.status(),404);
  await go(path('Edit')+'/milestones/'+randomUUID()+'/edit',404);
  await go(edit('Edit','Keep')+'/edit',404);
} finally {
  await browser.close();
}
