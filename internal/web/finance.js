for (const form of document.querySelectorAll('form[data-month]')) {
  form.addEventListener('submit', event => {
    if (!event.submitter || !confirm(event.submitter.textContent + ' · ' + form.dataset.month + '?')) event.preventDefault();
  });
}

const filter = document.querySelector('#finance-filter');
if (filter) {
  const rows = [...document.querySelectorAll('#records article')];
  const {search, state} = filter.elements;
  for (const value of new Set(rows.map(row => row.dataset.state))) state.add(new Option(value, value));
  function apply() {
    const query = search.value.trim().toLowerCase();
    for (const row of rows) {
      row.hidden = (state.value && row.dataset.state !== state.value) || !row.textContent.toLowerCase().includes(query);
    }
    document.querySelector('#finance-empty').hidden = rows.some(row => !row.hidden);
  }
  filter.hidden = false;
  filter.addEventListener('input', apply);
  filter.addEventListener('reset', () => queueMicrotask(apply));
  filter.addEventListener('submit', event => event.preventDefault());
}

function clearPreview(img) {
  img.reader?.abort();
  img.hidden = true;
  img.removeAttribute('src');
}

function preview(file, img) {
  clearPreview(img);
  if (!file || !['image/png','image/jpeg'].includes(file.type) || file.size > 2 * 1024 * 1024) return;
  const reader = new FileReader();
  img.reader = reader;
  img.onload = () => { img.hidden = false; };
  reader.onload = () => { img.src = reader.result; };
  reader.readAsDataURL(file);
}
const input = document.querySelector('#upload input[type=file]');
if (input) {
  const drop = input.closest('label');
  input.onchange = () => preview(input.files[0], document.querySelector('#proof-preview'));
  drop.ondragover = event => event.preventDefault();
  drop.ondrop = event => {
    event.preventDefault();
    if (event.dataTransfer.files.length === 1) input.files = event.dataTransfer.files;
    else input.value = '';
    input.onchange();
  };
}

const dialog = document.querySelector('#proof-dialog');
for (const button of document.querySelectorAll('.preview-proof')) {
  button.hidden = false;
  button.onclick = async () => {
    const image = dialog.querySelector('img');
    const message = dialog.querySelector('p');
    const controller = new AbortController();
    dialog.onclose = () => {
      controller.abort();
      clearPreview(image);
    };
    message.textContent = 'Memuat dokumen…';
    dialog.showModal();
    try {
      const response = await fetch(button.previousElementSibling.href, {signal:controller.signal});
      if (!response.ok) throw Error();
      const file = await response.blob();
      if (!['image/png','image/jpeg'].includes(file.type)) throw Error();
      preview(file, image);
      message.textContent = '';
    } catch {
      if (!controller.signal.aborted) message.textContent = 'Dokumen tidak dapat ditampilkan.';
    }
  };
}
