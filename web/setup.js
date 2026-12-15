// First start: set the password of the web page (see setup.go).
const e = new URLSearchParams(location.search).get('e');
const form = document.getElementById('setup');
const err = document.getElementById('err');

function showErr(key) {
  err.textContent = key ? tr(key) : '';
  err.hidden = !key;
}

function texts() {
  document.title = 'ReoMan – ' + tr('setup.title');
  if (e) showErr(e === 'wait' ? 'login.wait' : 'setup.e.' + e);
}
texts();
document.addEventListener('langchange', texts);

fetch('/api/setup', { cache: 'no-store' })
  .then((r) => r.json())
  .then((s) => {
    if (!s.needed) { location.replace('/login'); return; }
    const box = document.getElementById('codebox');
    box.hidden = !s.need_code;
    form.code.required = s.need_code;
  })
  .catch(() => {});

form.addEventListener('submit', (ev) => {
  if (form.password.value !== form.password2.value) {
    ev.preventDefault();
    showErr('setup.e.same');
    form.password2.focus();
  }
});
