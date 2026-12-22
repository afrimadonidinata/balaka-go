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
    const slots = {};
    for (const select of form.querySelectorAll("[data-hint]")) {
      if (select.value) slots[select.dataset.hint] = select.value;
    }
    const data = {
      amount: form.elements.amount.value.replaceAll(".", "").replace(",", "."),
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
document.querySelector("#manual-journal")?.addEventListener("submit", async (event) => {
  event.preventDefault();
  const form = event.currentTarget;
  const { transactionDate, description, amount, Debit, Kredit } = Object.fromEntries(new FormData(form));
  const button = form.querySelector("button");
  button.disabled = true;
  try {
    const res = await fetch("/transactions/journal-entry", {
      method: "POST",
      headers: { "X-CSRF-TOKEN": csrf, "Content-Type": "application/json" },
      body: JSON.stringify({ transactionDate, description, lines: [
        { accountId: Debit, debit: amount, credit: 0 },
        { accountId: Kredit, debit: 0, credit: amount },
      ] }),
    });
    if (!res.ok) throw Error();
    location.assign("/transactions/" + (await res.json()).transactionId);
  } catch {
    button.disabled = false;
    form.querySelector("output").textContent = "Gagal menyimpan jurnal. Periksa akun, jumlah, dan periode.";
  }
});
