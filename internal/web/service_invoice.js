for(const form of document.querySelectorAll('form[data-confirm]')){
 form.addEventListener('submit',event=>{
  if(!window.confirm(form.dataset.confirm))event.preventDefault();
 });
}
if(document.querySelector('#clientLabel'))initializeInvoiceForm();

function initializeInvoiceForm(){
 const input=document.querySelector('#clientLabel');
 const selected=document.querySelector('[name="client.id"]');
 const results=document.querySelector('#client-results');
 const clients=Array.from(document.querySelector('#client-options').options);
 input.addEventListener('input',()=>{
  selected.value='';
  results.replaceChildren();
  const q=input.value.trim().toLowerCase();
  if(!q)return;
  for(const client of clients.filter(o=>o.text.toLowerCase().includes(q)).slice(0,20)){
   const button=document.createElement('button');
   button.type='button';
   button.dataset.testid='client-picker-result';
   button.textContent=client.text;
   button.onclick=()=>{
    input.value=client.text;
    selected.value=client.value;
    results.replaceChildren();
   };
   results.append(button);
  }
 });
 const items=document.querySelector('#items');
 function refresh(){
  document.querySelector('#simple').hidden=!!items.children.length;
  document.querySelector('#amount').disabled=!!items.children.length;
  Array.from(items.children).forEach((row,i)=>{
   for(const field of row.querySelectorAll('[data-field]'))field.id='inv-line'+field.dataset.field+'-'+i;
  });
 }
 document.querySelector('#add-item').onclick=()=>{
  items.append(document.querySelector('#item-template').content.cloneNode(true));
  refresh();
  items.lastElementChild.querySelector('[name=description]').focus();
 };
 items.onclick=e=>{
  if(e.target.matches('button.remove')){
   e.target.closest('fieldset').remove();
   refresh();
  }
 };
 refresh();
}
