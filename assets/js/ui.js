// The UI kit's few behaviours that HTML can't do alone. Everything here is an
// enhancement: without it, galleries link to each picture's own page.
(() => {
  // A dialog marked data-ui-open-on-swap opens when htmx swaps content into it,
  // so a link can fetch a picture and show it in one step. htmx 4 fires
  // after:swap on the requesting element; after:settle fires on the target.
  document.addEventListener('htmx:after:settle', (e) => {
    const dialog = e.target.closest?.('dialog[data-ui-open-on-swap]');
    if (dialog && !dialog.open) dialog.showModal();
  });

  // Arrow keys step through an open lightbox by following its rel links.
  document.addEventListener('keydown', (e) => {
    if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
    const box = document.querySelector('dialog.ui-lightbox[open]');
    if (!box || e.target.matches('input, textarea, select')) return;
    box.querySelector(`a[rel="${e.key === 'ArrowLeft' ? 'prev' : 'next'}"]`)?.click();
  });
})();
