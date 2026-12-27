(() => {
  const panel = document.querySelector('#logo-panel');
  if (!panel) return;
  const image = panel.querySelector('img');
  const status = panel.querySelector('#logo-status');
  function message(text, error = false) {
    status.textContent = text;
    status.classList.toggle('logo-error', error);
  }
  function previewError() {
    if (!image.hidden) message('Pratinjau logo tidak dapat dimuat.', true);
  }
  image.addEventListener('error', previewError);
  if (image.complete && !image.naturalWidth) previewError();

  const form = panel.querySelector('#logo-form');
  if (!form) return;
  const file = form.elements.logo;
  const upload = panel.querySelector('#upload-logo');
  const remove = panel.querySelector('#remove-logo');
  const details = document.querySelector('#company-details');
  const save = details.querySelector('#save-company');
  const version = details.elements.version;
  remove.hidden = image.hidden;
  if (!status.textContent) message('Perubahan logo tersimpan otomatis.');
  file.hidden = true;
  file.required = false;
  upload.type = 'button';
  upload.onclick = () => file.click();
  file.onchange = () => {
    const selected = file.files[0];
    if (!selected) return;
    if (selected.size > 2097152 || !['image/png', 'image/jpeg'].includes(selected.type)) {
      file.value = '';
      message('Pilih berkas PNG atau JPEG maksimal 2 MiB.', true);
      return;
    }
    update(form);
  };
  remove.onsubmit = event => {
    event.preventDefault();
    if (window.confirm('Hapus logo perusahaan?')) update(remove);
  };
  details.addEventListener('submit', event => {
    if (save.disabled) event.preventDefault();
  });

  async function update(target) {
    if (upload.disabled) return;
    const body = new FormData(target);
    body.set('version', version.value);
    const deleting = target === remove;
    const replacing = !image.hidden;
    upload.disabled = remove.querySelector('button').disabled = save.disabled = true;
    message(deleting ? 'Menghapus logo…' : 'Mengunggah logo…');
    try {
      const response = await fetch(target.action, {
        method: 'POST', headers: {Accept: 'application/json'}, redirect: 'error',
        body: deleting ? new URLSearchParams(body) : body
      });
      if (!response.ok) {
        const errors = {
          400: 'Gambar tidak valid. Periksa format dan dimensi logo.',
          403: 'Anda tidak memiliki akses untuk mengubah logo.',
          409: 'Data perusahaan telah berubah. Muat ulang halaman sebelum mencoba lagi.',
          413: 'Ukuran berkas melebihi batas.'
        };
        message(errors[response.status] || 'Perubahan logo gagal disimpan. Coba lagi.', true);
        return;
      }
      const result = await response.json();
      version.value = result.version;
      image.hidden = remove.hidden = !result.hasLogo;
      panel.querySelector('#logo-empty').hidden = result.hasLogo;
      upload.textContent = result.hasLogo ? 'Ganti logo' : 'Unggah logo';
      if (result.hasLogo) image.src = form.action + '?v=' + result.version;
      else image.removeAttribute('src');
      message(deleting ? 'Logo berhasil dihapus.' : replacing ? 'Logo berhasil diganti.' : 'Logo berhasil diunggah.');
    } catch {
      message('Periksa koneksi dan sesi Anda, lalu muat ulang halaman.', true);
    } finally {
      file.value = '';
      upload.disabled = remove.querySelector('button').disabled = save.disabled = false;
    }
  }
})();

// Keep the original selects as the only submitted values and as a no-script fallback.
document.querySelectorAll('#company-details select:enabled').forEach(select => {
  const label = select.closest('label');
  const input = document.createElement('input');
  const list = document.createElement('div');
  const options = Array.from(select.options);
  list.id = 'accounts-' + select.name;
  list.className = 'account-results';
  list.setAttribute('role', 'listbox');
  list.setAttribute('aria-label', label.firstChild.textContent);
  input.setAttribute('role', 'combobox');
  input.setAttribute('aria-controls', list.id);
  input.setAttribute('aria-autocomplete', 'list');
  input.autocomplete = 'off';
  input.placeholder = 'Cari kode atau nama akun';
  input.id = list.id + '-search';
  label.htmlFor = input.id;
  select.before(input);
  label.after(select, list);
  select.hidden = true;

  let active;
  function close() {
    list.hidden = true;
    input.setAttribute('aria-expanded', 'false');
    input.removeAttribute('aria-activedescendant');
    input.value = select.value ? select.selectedOptions[0].text : '';
    active = null;
  }
  function highlight(item) {
    active?.classList.remove('highlight');
    active = item;
    if (!item) {
      input.removeAttribute('aria-activedescendant');
      return;
    }
    item.classList.add('highlight');
    input.setAttribute('aria-activedescendant', item.id);
    list.scrollTop = item.offsetTop - list.clientHeight / 2;
  }
  function show(query = '') {
    const term = query.trim().toLowerCase();
    const matches = options.filter(option =>
      !term || (option.value && option.text.toLowerCase().includes(term))
    );
    const rows = matches.map(option => {
      const row = document.createElement('div');
      row.id = list.id + '-' + option.index;
      row.setAttribute('role', 'option');
      row.setAttribute('aria-selected', option.selected);
      row.textContent = option.value ? option.text : 'Tanpa akun';
      row.onclick = () => {
        select.value = option.value;
        select.dispatchEvent(new Event('change', {bubbles:true}));
        close();
      };
      return row;
    });
    list.replaceChildren(...rows);
    if (!rows.length) list.textContent = 'Akun tidak ditemukan';
    list.hidden = false;
    // The account fields are near the bottom of the settings page.
    const bounds = input.getBoundingClientRect();
    const above = innerHeight - bounds.bottom < list.offsetHeight && bounds.top >= list.offsetHeight;
    list.style.top = (input.offsetTop + label.offsetTop + (above ? -list.offsetHeight : input.offsetHeight)) + 'px';
    input.setAttribute('aria-expanded', 'true');
    highlight(term ? rows[0] : rows[select.selectedIndex]);
  }
  close();
  list.onmousedown = event => event.preventDefault();
  input.onblur = close;
  input.onclick = () => {
    if (list.hidden) {
      input.select();
      show();
    }
  };
  input.onfocus = () => input.select();
  input.oninput = () => show(input.value);
  input.onkeydown = event => {
    if (event.isComposing) return;
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      if (list.hidden) show();
      else if (active) {
        const next = event.key === 'ArrowDown' ? active.nextElementSibling : active.previousElementSibling;
        highlight(next || active);
      }
    } else if (!list.hidden && event.key === 'Enter') {
      event.preventDefault();
      active?.click();
    } else if (!list.hidden && event.key === 'Escape') {
      event.preventDefault();
      close();
      input.select();
    }
  };
});
