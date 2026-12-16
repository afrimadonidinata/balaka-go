const filter=document.querySelector('#client-filter');
let pending,timer;
function refresh(delay){
 clearTimeout(timer);
 pending?.abort();
 const controller=new AbortController();
 pending=controller;
 timer=setTimeout(async()=>{
  const url=new URL(filter.action);
  url.search=new URLSearchParams(new FormData(filter));
  try{
   const response=await fetch(url,{headers:{'HX-Request':'true'},signal:controller.signal});
   const fragment=new DOMParser().parseFromString(await response.text(),'text/html').querySelector('#client-table');
   if(controller.signal.aborted)return;
   if(!response.ok||!fragment){location.assign(url);return}
   document.querySelector('#client-table').replaceWith(fragment);
   history.replaceState(null,'',url);
  }catch(error){
   if(!controller.signal.aborted)location.assign(url);
  }
 },delay);
}
filter.elements.search.addEventListener('input',()=>refresh(200));
filter.elements.active.addEventListener('change',()=>refresh(0));
filter.addEventListener('submit',event=>{event.preventDefault();refresh(0)});
