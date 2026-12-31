const find = (selector) => document.querySelector(selector);
find("#form-delete")?.addEventListener("submit", (e) => {
  if (!confirm("Apakah Anda yakin ingin menghapus template ini?"))
    e.preventDefault();
});
async function post(path, data) {
  const response = await fetch(path === "/transactions/api" ? path : "/templates/api/" + path, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      "X-CSRF-TOKEN": find("input[name=_csrf]").value,
    },
    body: JSON.stringify(data),
  });
  if (!response.ok) throw Error("Permintaan gagal");
  return response.json();
}
find("#execute")?.addEventListener("submit", async (e) => {
  e.preventDefault();
  const form = e.target,
    button = form.querySelector("button"),
    output = form.querySelector("output");
  button.disabled = true;
  const { amount, transactionDate, description } = Object.fromEntries(
    new FormData(form),
  );
  const accountSlots = Object.fromEntries(
    [...form.querySelectorAll("[data-hint]")].map((el) => [
      el.dataset.hint,
      el.value,
    ]),
  );
  try {
    const result = await post("/transactions/api", {
      templateId: form.dataset.id,
      amount,
      transactionDate,
      description,
      tagIds: new FormData(form).getAll("tagIds"),
      accountSlots,
    });
    location.assign("/transactions/" + result.id);
  } catch {
    output.textContent =
      "Draf gagal dibuat. Periksa tanggal, akun, dan jumlah.";
    button.disabled = false;
  }
});
const lines = find("#lines");
if (lines) {
  const amount = find("#previewAmount"),
    format = (n) => regionalNumbers.format(n);
  const rows = () => Array.from(lines.children);
  const blank = lines.firstElementChild.cloneNode(true);
  blank
    .querySelectorAll("input")
    .forEach((el) => (el.value = el.name === "formula" ? "amount" : ""));
  blank.querySelectorAll("select").forEach((el) => (el.selectedIndex = 0));
  find("[data-testid=btn-add-line]").onclick = () => {
    const row = blank.cloneNode(true);
    lines.append(row);
    preview(row);
  };
  lines.onclick = (e) => {
    if (e.target.matches("[data-remove]") && rows().length > 2)
      e.target.closest("fieldset").remove();
  };
  const number = () => Number(regionalNumbers.parse(amount.value) ?? 0);
  amount.value = regionalNumbers.integer('10000000');
  async function preview(row) {
    if (!amount.validity.valid) return;
    const output = row.querySelector("output"),
      formula = row.querySelector("[name=formula]").value;
    const key = Symbol();
    output.request = key;
    let result;
    try {
      result = await post("formula/preview", { formula, amount: number() });
    } catch {
      result = { errors: ["Permintaan gagal"] };
    }
    if (output.request !== key) return;
    output.title = result.errors?.[0] || "";
    output.textContent = result.result == null ? "Error" : format(result.result);
    return result.result;
  }
  amount.addEventListener("beforeinput", regionalNumbers.prepareIntegerEdit);
  amount.oninput = () => {
    const digits = regionalNumbers.parse(amount.value);
    amount.setCustomValidity(digits === null ? "Masukkan jumlah rupiah bulat dengan pemisah ribuan yang benar." : "");
    if (digits === null) {
      amount.reportValidity();
      return;
    }
    amount.value = regionalNumbers.integer(digits);
    rows().forEach(preview);
  };
  lines.oninput = (e) => {
    if (e.target.name === "formula") preview(e.target.closest("fieldset"));
  };
  rows().forEach(preview);
  find("#btn-preview").onclick = async () => {
    if (!amount.reportValidity()) return;
    const dialog = document.createElement("dialog");
    dialog.id = "previewModal";
    dialog.innerHTML =
      '<h2></h2><p></p><table><thead><tr><th>Akun</th><th>Debit</th><th>Kredit</th></tr></thead><tbody id="preview-tbody"></tbody></table><strong></strong><button id="btn-preview-close">Tutup</button>';
    dialog.querySelector("h2").textContent =
      "Preview Template: " + find("#templateName").value;
    dialog.querySelector("p").textContent = regionalNumbers.format(number(),true);
    const entries = rows();
    const values = await Promise.all(entries.map(preview));
    let debit = 0,
      credit = 0;
    const add = (cells) => {
      const tr = dialog.querySelector("tbody").insertRow();
      for (const value of cells) tr.insertCell().textContent = value;
    };
    entries.forEach((row, i) => {
      const account = row.querySelector("[name=accountId]"),
        d = row.querySelector("[name=position]").value === "DEBIT",
        value = values[i];
      const text = value == null ? "Error" : format(value);
      add([
        account.value
          ? account.selectedOptions[0].text
          : row.querySelector("[name=accountHint]").value,
        d ? text : "-",
        d ? "-" : text,
      ]);
      if (d) debit += value;
      else credit += value;
    });
    add(["Total", format(debit), format(credit)]);
    dialog.querySelector("strong").textContent =
      debit === credit ? "Jurnal seimbang" : "Jurnal tidak seimbang";
    dialog.querySelector("button").onclick = () => dialog.close();
    dialog.onclose = () => dialog.remove();
    document.body.append(dialog);
    dialog.showModal();
  };
}

const journalPreview = find("#journal-preview");
if (journalPreview) {
  const form = find("#execute");
  let timer, request;
  form.elements.amount.addEventListener("input", () => {
    clearTimeout(timer);
    request?.abort();
    journalPreview.replaceChildren();
    const amount = form.elements.amount.value;
    if (!amount || !form.elements.amount.validity.valid) return;
    const query = new URLSearchParams({ templateId: form.dataset.id, amount });
    request = new AbortController();
    const { signal } = request;
    timer = setTimeout(async () => {
      try {
        const response = await fetch("/transactions/preview?" + query, { signal });
        if (!response.ok || response.redirected) throw Error();
        const html = await response.text();
        if (signal.aborted) return;
        const doc = new DOMParser().parseFromString(html, "text/html");
        journalPreview.replaceChildren(doc.querySelector("table"));
      } catch {
        if (!signal.aborted) journalPreview.textContent = "Pratinjau jurnal tidak tersedia.";
      }
    }, 180);
  });
}
