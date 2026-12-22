const search = document.querySelector("#search-input");
search?.addEventListener("input", () => {
  const term = search.value.trim().toLowerCase();
  for (const row of document.querySelectorAll("#tag-type-table tbody tr")) {
    row.hidden = ![row.cells[0], row.cells[1]].some((cell) =>
      cell.textContent.toLowerCase().includes(term),
    );
  }
});
for (const form of document.querySelectorAll(".delete-tag")) {
  form.addEventListener("submit", (event) => {
    if (!confirm("Hapus " + form.dataset.name + "?")) event.preventDefault();
  });
}
