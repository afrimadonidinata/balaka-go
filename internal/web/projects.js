for (const form of document.querySelectorAll('form[data-confirm]')) {
  form.addEventListener('submit', event => {
    if (!confirm(form.dataset.confirm)) event.preventDefault();
  });
}

const filter = document.querySelector('#project-filter');
let timer, pending;
function refresh(delay = 0) {
  clearTimeout(timer);
  pending?.abort();
  const controller = new AbortController();
  pending = controller;
  timer = setTimeout(async () => {
    const url = new URL(filter.action);
    url.search = new URLSearchParams(new FormData(filter));
    try {
      const response = await fetch(url, {signal: controller.signal});
      const doc = new DOMParser().parseFromString(await response.text(), 'text/html');
      if (controller.signal.aborted) return;
      const table = doc.querySelector('#records');
      if (!response.ok || !table) return location.assign(url);
      document.querySelector('#records').replaceWith(table);
      history.replaceState(null, '', url);
    } catch {
      if (!controller.signal.aborted) location.assign(url);
    }
  }, delay);
}
if (filter) {
  filter.elements.search.addEventListener('input', () => refresh(200));
  filter.elements.status.addEventListener('change', () => refresh());
  filter.addEventListener('submit', event => {
    event.preventDefault();
    refresh();
  });
}
const picker = document.querySelector('#project-picker');
if (picker) {
  const input = picker.querySelector('input');
  const id = picker.querySelector('input[type=hidden]');
  const results = picker.querySelector('#client-results');
  input.addEventListener('input', () => {
    id.value = '';
    const term = input.value.trim().toLowerCase();
    results.hidden = !term;
    for (const button of results.children) {
      button.hidden = !button.textContent.toLowerCase().includes(term);
    }
    input.setCustomValidity(term ? 'Pilih klien dari daftar' : '');
    if (!term && filter) refresh();
  });
  results.addEventListener('click', event => {
    const button = event.target.closest('button');
    if (!button) return;
    input.value = button.textContent;
    input.setCustomValidity('');
    id.value = button.dataset.id;
    results.hidden = true;
    if (filter) refresh();
  });
}
