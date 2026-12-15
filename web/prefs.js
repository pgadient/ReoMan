// Icons, the design toggle and the language menu, shared by the login page
// and the main page. Loaded in <head> so the theme is set before the first paint.

const THEME_KEY = 'reoman.theme';
const THEMES = [['auto', 'contrast'], ['light', 'sun'], ['dark', 'moon']];

function themeChoice() {
  let t = null;
  try { t = localStorage.getItem(THEME_KEY); } catch { /* private mode */ }
  return THEMES.some(([k]) => k === t) ? t : 'auto';
}

// "auto" leaves the attribute off, so the CSS follows the system setting
function applyTheme() {
  const t = themeChoice();
  const root = document.documentElement;
  if (t === 'auto') root.removeAttribute('data-theme');
  else root.dataset.theme = t;
  const light = t === 'light' || (t === 'auto' && matchMedia('(prefers-color-scheme: light)').matches);
  document.querySelector('meta[name=theme-color]')?.setAttribute('content', light ? '#eef2f7' : '#0b0f17');
}
applyTheme();
matchMedia('(prefers-color-scheme: light)').addEventListener('change', applyTheme);

// Line icons (24×24, stroke = text colour), used for every on/off control.
const ICONS = {
  sound: '<path d="M11 5 6 9H3v6h3l5 4z"/><path d="M15.5 8.5a5 5 0 0 1 0 7"/><path d="M18.5 5.5a9 9 0 0 1 0 13"/>',
  mute: '<path d="M11 5 6 9H3v6h3l5 4z"/><path d="m16 9 6 6"/><path d="m22 9-6 6"/>',
  video: '<rect x="2" y="6" width="14" height="12" rx="2"/><path d="m16 10 6-3v10l-6-3"/>',
  ear: '<path d="M3 14v-2a9 9 0 0 1 18 0v2"/><rect x="2" y="14" width="5" height="7" rx="2"/><rect x="17" y="14" width="5" height="7" rx="2"/>',
  sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/>',
  moon: '<path d="M20 14.5A8 8 0 0 1 9.5 4 8 8 0 1 0 20 14.5z"/>',
  gear: '<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z"/>',
  logout: '<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><path d="m16 17 5-5-5-5"/><path d="M21 12H9"/>',
  coffee: '<path d="M4 9h12v5a5 5 0 0 1-5 5H9a5 5 0 0 1-5-5Z"/><path d="M16 11h1.5a2.5 2.5 0 0 1 0 5H16"/><path d="M8 3c-.6.8-.6 1.7 0 2.5M12 3c-.6.8-.6 1.7 0 2.5"/>',
  bug: '<rect x="7" y="8" width="10" height="12" rx="5"/><path d="M9.5 8a2.5 2.5 0 0 1 5 0M12 12v8M7 13H3M21 13h-4M7 17l-3 2M17 17l3 2M7 9.5 4.5 7M17 9.5 19.5 7"/>',
  download: '<path d="M12 3v12"/><path d="m7 10 5 5 5-5"/><path d="M5 21h14"/>',
  contrast: '<circle cx="12" cy="12" r="9"/><path d="M12 3a9 9 0 0 1 0 18z" fill="currentColor"/>',
  power: '<path d="M12 2v10"/><path d="M18.4 6.6a9 9 0 1 1-12.8 0"/>',
  camera: '<path d="M14.5 4h-5L7 7H4a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2V9a2 2 0 0 0-2-2h-3z"/><circle cx="12" cy="13" r="3"/>',
};

function icon(name) {
  return `<svg class="ico" viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${ICONS[name]}</svg>`;
}

// Fill <div id="prefs"></div> with the language menu and the design toggle.
// A language change fires a 'langchange' event on document for the page's own texts.
function renderPrefs() {
  const box = document.getElementById('prefs');
  if (!box) return;
  box.replaceChildren();

  const menu = document.createElement('details');
  menu.className = 'langmenu';
  const choice = langChoice();
  const sum = document.createElement('summary');
  sum.title = tr('lang.title');
  sum.innerHTML = flagSVG(LANG) + `<span class="lbl">${LANG === 'gsw' ? 'CH' : LANG.toUpperCase()}</span>`;
  const list = document.createElement('div');
  list.className = 'langlist';
  for (const [code, name] of LANGS) {
    const b = document.createElement('button');
    b.type = 'button';
    b.className = code === choice ? 'on' : '';
    b.innerHTML = flagSVG(code); // fixed markup from i18n.js
    b.append(name || tr('lang.auto'));
    b.addEventListener('click', () => {
      setLang(code);
      menu.open = false;
      renderPrefs();
      document.dispatchEvent(new Event('langchange'));
    });
    list.append(b);
  }
  menu.append(sum, list);

  const seg = document.createElement('div');
  seg.className = 'seg themes';
  seg.setAttribute('role', 'group');
  seg.title = tr('theme.title');
  const theme = themeChoice();
  for (const [t, ic] of THEMES) {
    const b = document.createElement('button');
    b.type = 'button';
    b.className = t === theme ? 'on' : '';
    b.setAttribute('aria-pressed', t === theme);
    b.title = tr('theme.title') + ': ' + tr('theme.' + t);
    b.setAttribute('aria-label', b.title);
    b.innerHTML = icon(ic);
    b.addEventListener('click', () => {
      try { localStorage.setItem(THEME_KEY, t); } catch { /* private mode */ }
      applyTheme();
      renderPrefs();
    });
    seg.append(b);
  }
  box.append(menu, seg);
}

document.addEventListener('click', (e) => {
  for (const d of document.querySelectorAll('details.langmenu[open]')) if (!d.contains(e.target)) d.open = false;
});
document.addEventListener('DOMContentLoaded', () => {
  for (const e of document.querySelectorAll('[data-icon]')) e.insertAdjacentHTML('afterbegin', icon(e.dataset.icon));
  renderPrefs();
});
