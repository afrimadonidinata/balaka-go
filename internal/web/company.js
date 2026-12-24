(() => {
  const panel = document.querySelector('#logo-panel');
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
