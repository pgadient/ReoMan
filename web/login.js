const e = new URLSearchParams(location.search).get('e');

function texts() {
  document.title = 'ReoMan – ' + tr('login.title');
  if (e) {
    const p = document.getElementById('err');
    p.textContent = e === 'wait' ? tr('login.wait') : tr('login.wrong');
    p.hidden = false;
  }
}
texts();
document.addEventListener('langchange', texts);
