// liar's docs ship two themes, light and coal. mdBook offers five and has no setting to drop
// one, so the others leave the picker here. Hiding them in CSS would leave them in the arrow-key
// order, where focus fails silently on a hidden item. A reader who saved one of them before is
// moved to Auto, since book.js would otherwise look for a button that is gone.
(function () {
  const dropped = ['rust', 'navy', 'ayu'];
  const html = document.documentElement;

  dropped.forEach(function (name) {
    const button = document.getElementById('mdbook-theme-' + name);
    if (button && button.parentElement) {
      button.parentElement.remove();
    }
    if (html.classList.contains(name)) {
      html.classList.remove(name);
      html.classList.add(window.matchMedia('(prefers-color-scheme: dark)').matches ? 'coal' : 'light');
    }
  });

  try {
    if (dropped.includes(localStorage.getItem('mdbook-theme'))) {
      localStorage.removeItem('mdbook-theme');
    }
  } catch (e) {
    // No storage: nothing was saved.
  }
})();

// Added here and not written into each page, so the markdown stays what GitHub and an agent read
// and a page cannot be left without it. docs/README.md says the same for a reader without scripts.
(function () {
  const main = document.querySelector('#mdbook-content main');
  if (!main) {
    return;
  }
  const link = document.createElement('a');
  link.href = path_to_root + 'reference/features.html';
  link.textContent = 'Features and maturity';
  const note = document.createElement('p');
  note.className = 'liar-experimental';
  note.setAttribute('role', 'note');
  note.append('liar is experimental: any feature may change or be removed in any release. ', link);
  main.prepend(note);
})();

// The docs of main are published under docs/dev/, beside the docs of the latest release under
// docs/ (pages.yml). A reader who lands on main's docs from a search or a link is told so, and
// where the released docs are. The path decides, so the build is the same for both.
(function () {
  if (!/\/docs\/dev\//.test(window.location.pathname)) {
    return;
  }
  const main = document.querySelector('#mdbook-content main');
  if (!main) {
    return;
  }
  const link = document.createElement('a');
  link.href = path_to_root + '../';
  link.textContent = 'the docs of the latest release';
  const note = document.createElement('p');
  note.className = 'liar-experimental liar-unreleased';
  note.setAttribute('role', 'note');
  note.append('These docs describe liar as it is on main, which is not released yet. Read ', link, ' for the version you install.');
  main.prepend(note);
})();
