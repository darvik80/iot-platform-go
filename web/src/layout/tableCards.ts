// Makes every data table render as stacked cards on narrow screens.
//
// Tables are rendered all over the app, so instead of touching each one we
// label them from the DOM: header texts become data-label on the matching
// body cells, and the table gets the .table-card-view class. CSS in
// styles/theme.scss only applies that layout below the md breakpoint.
//
// Rows that do not line up with the header (colspan rows such as empty states
// or expanded details) keep no label and span the full card width.

const CARD_CLASS = 'table-card-view';

function labelTable(table: HTMLTableElement) {
  const headRow = table.tHead?.rows[0];
  if (!headRow || headRow.cells.length === 0) {
    // Key/value tables without a header stay plain tables.
    table.classList.remove(CARD_CLASS);
    return;
  }
  const headers = Array.from(headRow.cells, th => (th.textContent ?? '').replace(/\s+/g, ' ').trim());
  table.classList.add(CARD_CLASS);

  for (const body of Array.from(table.tBodies)) {
    for (const row of Array.from(body.rows)) {
      const cells = Array.from(row.cells);
      const aligned = cells.length === headers.length && cells.every(cell => cell.colSpan === 1);
      cells.forEach((cell, index) => {
        const label = aligned ? headers[index] : '';
        if (label) {
          cell.setAttribute('data-label', label);
        } else {
          cell.removeAttribute('data-label');
        }
      });
    }
  }
}

function labelAllTables() {
  document.querySelectorAll<HTMLTableElement>('table').forEach(labelTable);
}

// Call once at startup. Re-labels after React changes the DOM (once per frame at most).
export function installTableCards() {
  let frame = 0;
  const schedule = () => {
    if (frame) return;
    frame = requestAnimationFrame(() => {
      frame = 0;
      labelAllTables();
    });
  };
  new MutationObserver(schedule).observe(document.body, {
    childList: true,
    subtree: true,
    characterData: true,
  });
  schedule();
}
