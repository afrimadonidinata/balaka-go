const csrf = document.querySelector('meta[name="_csrf"]').content;
const api = "/transactions/api/";
async function send(path, method, data) {
  const res = await fetch(path, {
    method,
    headers: { "X-CSRF-TOKEN": csrf, "Content-Type": "application/json" },
    body: JSON.stringify(data),
  });
  if (!res.ok) {
    const error = await res.json().catch(() => ({}));
    throw new Error(error.message || "Periksa data dan periode transaksi.");
  }
}
for (const filter of document.querySelectorAll("#filter-status, #filter-tag, #account-filter")) {
  filter.addEventListener("change", () => filter.form.requestSubmit());
}
document
  .querySelector("#transaction-void")
  ?.addEventListener("submit", (event) => {
    if (!confirm("Batalkan transaksi ini?")) event.preventDefault();
  });
for (const button of document.querySelectorAll("[data-trx-action]")) {
  button.addEventListener("click", async () => {
    const post = button.dataset.trxAction === "post";
    if (
      !confirm(
        post
          ? "Posting transaksi ini? Setelah diposting tidak dapat diedit."
          : "Hapus draf ini?",
      )
    )
      return;
    button.disabled = true;
    try {
      await send(
        api + button.dataset.id + (post ? "/post" : ""),
        post ? "POST" : "DELETE",
      );
      if (post) location.reload();
      else location.assign("/transactions");
    } catch (error) {
      button.disabled = false;
      alert((post ? "Gagal posting: " : "Gagal menghapus: ") + error.message);
    }
  });
}
document
  .querySelector("#transaction-edit")
  ?.addEventListener("submit", async (event) => {
    event.preventDefault();
    const form = event.currentTarget;
    const amount = regionalNumbers.parse(form.elements.amount.value, true);
    if (amount === null) {
      form.elements.amount.setCustomValidity("Periksa pemisah ribuan dan desimal.");
      form.elements.amount.reportValidity();
      form.elements.amount.oninput = () => form.elements.amount.setCustomValidity("");
      return;
    }
    const slots = {};
    for (const select of form.querySelectorAll("[data-hint]")) {
      if (select.value) slots[select.dataset.hint] = select.value;
    }
    const data = {
      amount,
      description: form.elements.description.value,
      tagIds: new FormData(form).getAll("tagIds"),
      accountSlots: slots,
    };
    try {
      await send(api + form.dataset.id, "PUT", data);
      location.assign("/transactions/" + form.dataset.id);
    } catch (error) {
      alert("Gagal menyimpan: " + error.message);
    }
  });
function manualJournal(form) {
  const rows = form.querySelector("#journal-lines");
  const error = form.querySelector('[role="alert"]');
  const now = new Date();
  form.elements.transactionDate.value = [now.getFullYear(), now.getMonth()+1, now.getDate()]
    .map(n => String(n).padStart(2, "0")).join("-");
  function cents(value) {
    const [whole, fraction = ""] = value.split(".");
    return BigInt(whole + fraction.padEnd(2, "0"));
  }
  function format(amount) {
    return regionalNumbers.journal(String(amount / 100n) + "." + String(amount % 100n).padStart(2, "0"));
  }
  function calculate() {
    let debit = 0n, credit = 0n;
    const lines = [];
    let issue = "";
    for (const row of rows.children) {
      const [d,c] = [...row.querySelectorAll("input")].map(input => input.value.trim().replace(",", ".") || "0");
      const accountId = row.querySelector("select").value;
      const prefix = "Baris " + (lines.length + 1) + ": ";
      if (!accountId) issue ||= prefix + "pilih akun";
      if (![d,c].every(v => /^\d{1,17}(\.\d{1,2})?$/.test(v))) {
        issue ||= prefix + "jumlah tidak valid";
      } else {
        const left = cents(d), right = cents(c);
        if ((left === 0n) === (right === 0n)) issue ||= prefix + "isi debit atau kredit";
        debit += left;
        credit += right;
      }
      lines.push({accountId, debit:d, credit:c});
    }
    form.querySelector("#total-debit").textContent = format(debit);
    form.querySelector("#total-credit").textContent = format(credit);
    const diff = form.querySelector("#difference");
    diff.hidden = debit === credit;
    diff.textContent = "Selisih: " + format(debit > credit ? debit-credit : credit-debit);
    if (!diff.hidden) issue ||= "Jurnal tidak seimbang. Total debit harus sama dengan total kredit.";
    return {lines, issue};
  }
  function refresh() {
    [...rows.children].forEach((row,i) => {
      const remove = row.querySelector("button");
      remove.hidden = rows.children.length <= 2;
      remove.dataset.testid = "remove-line-" + i;
      remove.setAttribute("aria-label", "Hapus baris " + (i+1));
    });
    error.textContent = "";
    calculate();
  }
  function add() {
    const row = form.querySelector("template").content.firstElementChild.cloneNode(true);
    row.querySelector("button").addEventListener("click", () => { row.remove(); refresh(); });
    rows.append(row);
    refresh();
  }
  add();
  add();
  form.querySelector("#add-line").addEventListener("click", add);
  form.addEventListener("input", () => { error.textContent = ""; calculate(); });
  form.addEventListener("submit", async event => {
    event.preventDefault();
    const {transactionDate, description, category} = Object.fromEntries(new FormData(form));
    const {lines, issue} = calculate();
    error.textContent = !transactionDate ? "Tanggal wajib diisi" : !description.trim() ? "Deskripsi wajib diisi" : issue;
    if (error.textContent || form.inert) return;
    form.inert = true;
    try {
      const post = event.submitter?.id === "btn-save-post";
      const res = await fetch("/transactions/journal-entry" + (post ? "?post=true" : ""), {
        method:"POST", headers:{"X-CSRF-TOKEN":csrf,"Content-Type":"application/json"},
        body:JSON.stringify({transactionDate, description, category, lines}),
      });
      if (!res.ok || res.redirected) throw Error();
      location.assign("/transactions/" + (await res.json()).transactionId);
    } catch {
      form.inert = false;
      error.textContent = "Gagal menyimpan jurnal. Periksa akun, jumlah, dan periode.";
    }
  });
}
const manual = document.querySelector("#manual-journal");
if (manual) manualJournal(manual);
