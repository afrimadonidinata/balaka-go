const filters = document.querySelector("#tag-directory .user-search");
if (filters) {
  const table = document.querySelector("#tag-directory table");
  function filterTags() {
    const term = filters.elements.search.value.trim().toLowerCase();
    const status = filters.elements.status.value;
    let count = 0;
    for (const row of table.tBodies[0].rows) {
      const matches = [row.cells[0], row.cells[1]].some(cell =>
        cell.textContent.toLowerCase().includes(term)
      );
      row.hidden = !matches || (status !== "" && status !== row.dataset.status);
      if (!row.hidden) count++;
    }
    table.hidden = count === 0;
    document.querySelector("#tag-empty").hidden = count > 0;
    document.querySelector("#tag-count").textContent = count;
  }
  filters.addEventListener("input", filterTags);
  window.addEventListener("pageshow", filterTags);
}
for (const form of document.querySelectorAll(".delete-tag")) {
  form.addEventListener("submit", (event) => {
    if (!confirm("Hapus " + form.dataset.name + "?")) event.preventDefault();
  });
}
