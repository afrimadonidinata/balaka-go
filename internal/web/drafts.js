const filter = document.querySelector("#filter-status");
filter.addEventListener("change", () => filter.form.requestSubmit());
for (const button of document.querySelectorAll("[data-delete]")) {
  button.addEventListener("click", async () => {
    if (!confirm("Hapus draf ini?")) return;
    button.disabled = true;
    try {
      const result = await fetch("/drafts/" + button.dataset.delete, {
        method: "DELETE",
        headers: { "X-CSRF-TOKEN": document.querySelector('meta[name="_csrf"]').content },
      });
      if (result.status !== 204) throw new Error();
      location.reload();
    } catch {
      button.disabled = false;
      document.querySelector('[role="alert"]').textContent = "Draf gagal dihapus. Muat ulang daftar dan coba lagi.";
    }
  });
}
