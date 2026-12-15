'use strict';

// ---- helpers ---------------------------------------------------------------

const store = {
  get(key, def) {
    try { const v = localStorage.getItem('reoman.' + key); return v == null ? def : JSON.parse(v); }
    catch { return def; }
  },
  set(key, val) {
    try { localStorage.setItem('reoman.' + key, JSON.stringify(val)); } catch { /* private mode */ }
  },
};

const MS = window.ManagedMediaSource || window.MediaSource;
// iPhones: no classic MediaSource, and the managed one often shows a black
// picture with live streams. Their built-in HLS player works, a few seconds behind.
const useHLS = !window.MediaSource && document.createElement('video').canPlayType('application/vnd.apple.mpegurl') !== '';
const $ = (sel) => document.querySelector(sel);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function api(path, opts = {}) {
  const init = { cache: 'no-store', method: opts.method || 'GET', headers: {} };
  if (init.method !== 'GET') init.headers['X-ReoMan'] = '1';
  if (opts.body !== undefined) {
    init.headers['Content-Type'] = 'application/json';
    init.body = JSON.stringify(opts.body);
  }
  const res = await fetch(path, init);
  if (res.status === 401) { location.href = '/login'; throw new Error(tr('err.login')); }
  if (!res.ok) throw new Error(tServer((await res.text()).trim()) || tr('err.status', res.status));
  return res.json();
}

// Player events go to the server's client.log, so problems on a phone can be
// looked at on the computer. Limited, so a long session does not flood it.
const logQueue = [];
let logCount = 0;
function clientLog(cam, msg) {
  if (++logCount > 400) return;
  logQueue.push(`${new Date().toTimeString().slice(0, 8)} ${cam} ${msg}`);
}
setInterval(() => {
  if (!logQueue.length) return;
  const lines = logQueue.splice(0);
  api('/api/clientlog', { method: 'POST', body: { ua: navigator.userAgent, lines } }).catch(() => {});
}, 2000);

function el(tag, props = {}, ...children) {
  const e = document.createElement(tag);
  Object.assign(e, props);
  e.append(...children);
  return e;
}

// ---- state -----------------------------------------------------------------

let info = { ffmpeg: false, devices: 0 };
let cameras = [];
let selected = new Set(store.get('selected', []));
let soundOn = false;
const tiles = new Map();

// "mix" = the server mixes the sound into one stream that keeps playing with
// the phone locked; "video" = every tile plays its own video with sound.
const mode = () => (document.body.classList.contains('audio-only') && info.ffmpeg ? 'mix' : 'video');

// ---- audio for video mode: one AudioContext mixes all tiles ------------------

let audioCtx = null;
let masterGain = null;

function ensureAudioContext() {
  if (!audioCtx) {
    audioCtx = new (window.AudioContext || window.webkitAudioContext)();
    masterGain = audioCtx.createGain();
    masterGain.gain.value = Number($('#master').value);
    masterGain.connect(audioCtx.destination);
  }
  audioCtx.resume();
  for (const t of tiles.values()) t.player?.attachAudio();
}

// any tap: start the sound the browser held back until now, and give sound
// to videos that iOS only allowed to play muted
for (const ev of ['touchend', 'click']) {
  document.addEventListener(ev, () => {
    if (soundOn && (!audioCtx || audioCtx.state !== 'running')) ensureAudioContext();
    if (soundOn && mode() === 'mix' && mix.audio.paused) { mix.src = ''; mix.apply(); }
    for (const t of tiles.values()) if (t.player?.blocked) t.player.unlock();
  }, true);
}

document.addEventListener('visibilitychange', () => {
  if (!document.hidden && audioCtx && soundOn) audioCtx.resume();
});

// switch look: icon, label and knob show the state; the tooltip says what a tap does
function soundTexts() {
  const b = $('#sound');
  b.innerHTML = icon(soundOn ? 'sound' : 'mute') + `<span class="lbl">${tr('sound.label')}</span><span class="knob"></span>`;
  b.title = soundOn ? tr('sound.on') : tr('sound.off');
  b.classList.toggle('on', soundOn);
  b.setAttribute('aria-checked', soundOn);
}

function setSound(on) {
  soundOn = on;
  const b = $('#sound');
  soundTexts();
  if (on) ensureAudioContext();
  else if (audioCtx) audioCtx.suspend();
  for (const t of tiles.values()) if (t.player?.hls) t.player.applyGain();
  mix.update(true);
}

// ---- background sound mix (server side) -------------------------------------

const mix = {
  audio: $('#mix'),
  src: '',
  lastTime: 0,
  stuckSince: 0,
  timer: 0,

  url() {
    const ids = [], vols = [];
    for (const t of tiles.values()) {
      ids.push(t.cam.id);
      vols.push(t.muted ? 0 : t.volume);
    }
    if (!ids.length) return '';
    return `/audio/mix?ids=${ids.map(encodeURIComponent).join(',')}&v=${vols.join(',')}`;
  },

  // (re)start the stream when what should play changed; debounced for sliders.
  // "now" must be used from click handlers: iOS only allows play() right there.
  update(now) {
    clearTimeout(this.timer);
    if (now) this.apply();
    else this.timer = setTimeout(() => this.apply(), 700);
  },

  apply() {
    const want = soundOn && mode() === 'mix' ? this.url() : '';
    if (!want) {
      if (this.src) { this.audio.pause(); this.audio.removeAttribute('src'); this.audio.load(); this.src = ''; }
      return;
    }
    if (want === this.src && !this.audio.paused) return;
    this.src = want;
    this.audio.src = want;
    this.audio.volume = Number($('#master').value);
    this.audio.play().catch(() => {});
    this.lastTime = 0;
    this.stuckSince = 0;
    if ('mediaSession' in navigator) {
      navigator.mediaSession.metadata = new MediaMetadata({
        title: 'ReoMan',
        artist: [...tiles.values()].map((t) => t.cam.name).join(', '),
      });
      navigator.mediaSession.setActionHandler('play', () => setSound(true));
      navigator.mediaSession.setActionHandler('pause', () => setSound(false));
    }
  },

  // reconnect if the stream broke or hangs
  watch() {
    if (!this.src) return;
    // the browser buffers ahead; jump close to live so it stays a babyphone, not a recording
    const b = this.audio.buffered;
    if (b.length && b.end(b.length - 1) - this.audio.currentTime > 2) {
      try { this.audio.currentTime = b.end(b.length - 1) - 0.7; } catch { /* not seekable */ }
    }
    const t = this.audio.currentTime;
    if (t !== this.lastTime) { this.lastTime = t; this.stuckSince = 0; return; }
    this.stuckSince = this.stuckSince || Date.now();
    if (Date.now() - this.stuckSince > 6000) { this.src = ''; this.apply(); }
  },
};
const restartMix = (ms) => { if (mix.src) setTimeout(() => { mix.src = ''; mix.apply(); }, ms); };
mix.audio.addEventListener('error', () => restartMix(1000));
mix.audio.addEventListener('ended', () => restartMix(500));
setInterval(() => mix.watch(), 2000);

// levels for the mix mode come from the server
setInterval(async () => {
  if (mode() !== 'mix' || !tiles.size || document.hidden) return;
  try {
    const levels = await api('/api/levels');
    const now = performance.now();
    for (const t of tiles.values()) {
      const db = levels[t.cam.id] ?? -100;
      t.showLevel(db, now);
      if (db > -100) t.setState('live', '');
      else if (t.el.dataset.state === 'live') t.setState('connecting', tr('tile.quiet'));
    }
  } catch { /* next time */ }
}, 300);

// ---- tile: name, state, level meter and controls of one camera ----------------

class Tile {
  constructor(cam) {
    this.cam = cam;
    this.el = $('#tile-tpl').content.firstElementChild.cloneNode(true);
    applyI18n(this.el);
    this.video = this.el.querySelector('video');
    // a cloned <video muted> is not muted (the attribute only counts when the
    // page is parsed), and Chrome on Android then refuses to start it without a tap
    this.video.muted = true;
    this.levelEl = this.el.querySelector('.level');
    this.lastEl = this.el.querySelector('.last');

    this.volume = store.get('vol.' + cam.id, 1);
    this.muted = store.get('mute.' + cam.id, false);
    const vol = this.el.querySelector('.vol');
    vol.value = this.volume;
    vol.addEventListener('input', () => {
      this.volume = Number(vol.value);
      store.set('vol.' + cam.id, this.volume);
      this.applyGain();
      mix.update();
    });
    this.muteBtn = this.el.querySelector('.mute');
    this.muteBtn.addEventListener('click', () => {
      this.muted = !this.muted;
      store.set('mute.' + cam.id, this.muted);
      this.applyGain();
      mix.update(true);
    });
    this.keepBtn = this.el.querySelector('.keep');
    this.keepBtn.addEventListener('click', () => this.toggleKeep());
    this.video.addEventListener('click', () => { this.el.classList.toggle('big'); fitGrid(); });

    this.noiseFloor = -60;
    this.loudSince = 0;
    this.lastLoud = 0;
    this.applyGain();
    this.setState('connecting', '');
    this.update(cam);
  }

  update(cam) {
    this.cam = cam;
    this.el.querySelector('.name').textContent = cam.name;
    const badges = this.el.querySelector('.badges');
    badges.replaceChildren();
    if (cam.battery) badges.append(batteryBadge(cam.battery));
    if (cam.sleeping) badges.append(el('span', { className: 'badge', textContent: '💤', title: tr('tile.sleeping') }));
    this.keepTexts();
    if (mode() === 'mix') {
      const live = cam.live && !cam.sleeping;
      this.setState(live ? 'live' : 'connecting', live ? '' : cam.online ? tr('tile.waitSound') : tr('tile.off'));
    }
  }

  async toggleKeep() {
    const on = !this.cam.keep_alive;
    if (on && this.cam.battery && !confirm(tr('tile.keepAsk'))) return;
    try {
      await api(`/api/cameras/${encodeURIComponent(this.cam.id)}/keepalive`, { method: 'POST', body: { on } });
      this.cam.keep_alive = on;
      this.keepTexts();
    } catch (err) { alert(err.message); }
  }

  keepTexts() {
    const on = !!this.cam.keep_alive;
    this.keepBtn.innerHTML = icon(on ? 'sun' : 'moon') + `<span class="lbl">${tr(on ? 'tile.keepOn' : 'tile.keepOff')}</span>`;
    this.keepBtn.classList.toggle('on', on);
    this.keepBtn.setAttribute('aria-pressed', on);
  }

  setState(state, text) {
    this.el.dataset.state = state;
    this.el.querySelector('.state').textContent = text;
  }

  applyGain() {
    this.muteBtn.innerHTML = icon(this.muted ? 'mute' : 'sound');
    this.muteBtn.classList.toggle('off', this.muted);
    this.muteBtn.setAttribute('aria-pressed', !this.muted);
    this.player?.applyGain();
  }

  // db = loudness in dBFS
  showLevel(db, now) {
    // slowly adapting noise floor; "loud" = clearly above the room's usual noise
    if (db > -100) this.noiseFloor += (db < this.noiseFloor ? 0.2 : 0.005) * (db - this.noiseFloor);
    const loud = db > Math.max(this.noiseFloor + 15, -50);
    if (loud) {
      this.loudSince = this.loudSince || now;
      if (now - this.loudSince > 400) this.lastLoud = now;
    } else {
      this.loudSince = 0;
    }
    this.el.classList.toggle('loud', now - this.lastLoud < 3000);
    this.levelEl.style.width = Math.max(0, Math.min(100, (db + 70) * 1.6)) + '%';
    if (this.lastLoud) {
      const min = Math.floor((now - this.lastLoud) / 60000);
      this.lastEl.textContent = min < 1 ? tr('tile.loudNow') : tr('tile.loudAgo', min);
    }
  }

  destroy() {
    this.player?.destroy();
    this.el.remove();
  }
}

function batteryBadge(b) {
  const icon = b.charging ? '⚡' : b.adapter ? '🔌' : b.percent <= 20 ? '🪫' : '🔋';
  return el('span', {
    className: 'badge' + (b.percent <= 20 && !b.charging && !b.adapter ? ' low' : ''),
    textContent: `${icon} ${b.percent}%`,
    title: b.charging ? tr('bat.charging') : b.adapter ? tr('bat.adapter') : tr('bat.battery'),
  });
}

// ---- player: streams video + sound of one tile via MediaSource ---------------

class Player {
  constructor(tile) {
    this.tile = tile;
    this.video = tile.video;
    this.video.disableRemotePlayback = true; // required by ManagedMediaSource (iOS)
    this.hls = useHLS;
    this.stopped = false;
    this.retry = 0;
    tile.setState('connecting', tr('st.connecting'));
    this.attachAudio();
    this.loop();
  }

  // audio graph: video -> analyser -> gain -> master. The graph of an element
  // can only be created once, so it is kept on the tile.
  attachAudio() {
    const t = this.tile;
    if (!audioCtx) return;
    if (this.hls) { this.applyGain(); return; } // iOS gives no sound from HLS to WebAudio
    if (!t.source) {
      t.source = audioCtx.createMediaElementSource(this.video);
      t.analyser = audioCtx.createAnalyser();
      t.analyser.fftSize = 1024;
      t.gain = audioCtx.createGain();
      t.source.connect(t.analyser);
      t.analyser.connect(t.gain);
      t.samples = new Float32Array(t.analyser.fftSize);
    }
    t.gain.connect(masterGain);
    this.unlock();
    this.applyGain();
  }

  // iOS only lets an element play with sound when play() is called during a
  // tap. Called from tap handlers; without a tap the video plays muted.
  unlock() {
    if (audioCtx && !(this.hls && (this.tile.muted || !soundOn))) this.video.muted = false;
    this.blocked = false;
    this.video.play().then(() => this.log('play ok (tap)'), (err) => this.log('play after tap: ' + err.name));
  }

  play() {
    const v = this.video;
    v.play().catch((err) => {
      this.log(`play rejected: ${err.name} (muted ${v.muted})`);
      if (err.name !== 'NotAllowedError') return;
      // Not allowed without a tap (some browsers even when muted): try muted,
      // otherwise wait for the next tap anywhere on the page.
      this.blocked = true;
      if (!v.muted) {
        v.muted = true;
        v.play().catch(() => {});
      }
    });
  }

  log(msg) { clientLog(this.tile.cam.id, msg); }

  state() {
    const v = this.video;
    const b = v.buffered;
    const ranges = [];
    for (let i = 0; i < b.length; i++) ranges.push(b.start(i).toFixed(1) + '-' + b.end(i).toFixed(1));
    return `ready ${v.readyState} net ${v.networkState} t ${v.currentTime.toFixed(1)} ${v.paused ? 'paused' : 'playing'} muted ${v.muted} size ${v.videoWidth}x${v.videoHeight} buf [${ranges.join(' ')}]${v.error ? ' error ' + v.error.code : ''}`;
  }

  applyGain() {
    const t = this.tile;
    if (this.hls) {
      // the element plays the sound itself; iOS ignores its volume, only mute works
      if (!soundOn || t.muted) this.video.muted = true;
      else if (this.video.muted && audioCtx) this.unlock();
      return;
    }
    if (t.gain) t.gain.gain.value = t.muted ? 0 : t.volume;
  }

  meter(now) {
    const t = this.tile;
    if (!t.analyser) return;
    t.analyser.getFloatTimeDomainData(t.samples);
    let sum = 0;
    for (const s of t.samples) sum += s * s;
    t.showLevel(10 * Math.log10(sum / t.samples.length + 1e-12), now);
  }

  async loop() {
    while (!this.stopped) {
      try {
        await (this.hls ? this.connectHLS() : this.connect());
        // stream ended normally, e.g. the camera went to sleep: reconnect right away
        this.retry = 0;
        this.tile.setState('connecting', tr('st.reconnecting'));
      } catch (err) {
        if (this.stopped) return;
        this.retry = Math.min(this.retry + 1, 5);
        this.tile.setState('error', err.message || tr('st.interrupted'));
      }
      if (this.stopped) return;
      await sleep(500 + this.retry * 1000);
    }
  }

  // iPhone: the server cuts the stream into HLS segments, Safari plays them.
  // Resolves when playback is stuck for long, so the loop starts over.
  async connectHLS() {
    const v = this.video;
    this.abort = new AbortController();
    const signal = this.abort.signal;
    if (!this.traced) {
      this.traced = true;
      for (const ev of ['loadedmetadata', 'loadeddata', 'playing', 'pause', 'waiting', 'stalled', 'emptied']) {
        v.addEventListener(ev, () => this.log(`hls ${ev}: ${this.state()}`));
      }
    }
    this.log('hls start');
    v.src = `/hls/${encodeURIComponent(this.tile.cam.id)}/index.m3u8`;
    this.applyGain();
    this.play();

    let onError;
    let timer;
    let started = false;
    this.wakeTries ??= 0;
    try {
      await new Promise((resolve, reject) => {
        onError = () => {
          const e = v.error;
          const err = new Error(tr('st.cantPlay', `${e?.code ?? '?'}${e?.message ? ': ' + e.message : ''}`));
          this.log(err.message);
          // no picture yet: usually a battery camera still waking up, and
          // Safari gave up waiting for the playlist. Ask again a few times.
          if (!started && ++this.wakeTries <= 8) {
            this.tile.setState('connecting', tr('st.waking'));
            resolve();
            return;
          }
          reject(err);
        };
        v.addEventListener('error', onError);
        signal.addEventListener('abort', resolve);
        let lastT = -1;
        let moved = Date.now();
        let ticks = 0;
        timer = setInterval(() => {
          const now = Date.now();
          if (++ticks % 5 === 0 && ticks <= 30) this.log(`hls nach ${ticks} s: ${this.state()}`);
          if (v.currentTime !== lastT) { lastT = v.currentTime; moved = now; }
          const stuck = now - moved;
          if (stuck > 40000) { this.log('hls haengt, neu laden'); resolve(); return; }
          if (v.readyState >= 2 && stuck < 2500) {
            started = true;
            this.wakeTries = 0;
            this.tile.setState('live', '');
          } else if (this.tile.el.dataset.state === 'live' && stuck > 3000) {
            this.tile.setState('connecting', tr('st.waking'));
          }
          if (v.paused && !this.blocked) this.play();
          // stay close to live: jump ahead when far behind
          const s = v.seekable;
          if (s.length && s.end(s.length - 1) - v.currentTime > 10) v.currentTime = s.end(s.length - 1) - 5;
        }, 1000);
      });
    } finally {
      clearInterval(timer);
      v.removeEventListener('error', onError);
      v.removeAttribute('src');
      v.load();
    }
  }

  async connect() {
    this.abort = new AbortController();
    const res = await fetch('/stream/' + encodeURIComponent(this.tile.cam.id), { signal: this.abort.signal, cache: 'no-store' });
    if (res.status === 401) { location.href = '/login'; return; }
    if (!res.ok) throw new Error(tServer((await res.text()).trim()) || tr('err.status', res.status));

    const mime = `video/mp4; codecs="${res.headers.get('X-Codecs')}"`;
    this.log(`connect: ${mime}, ${window.ManagedMediaSource ? 'ManagedMediaSource' : MS ? 'MediaSource' : 'kein MediaSource'}, supported ${!!MS && MS.isTypeSupported(mime)}`);
    if (!MS || !MS.isTypeSupported(mime)) {
      this.abort.abort();
      throw new Error(tr('st.format'));
    }

    const ms = new MS();
    const url = URL.createObjectURL(ms);
    this.video.src = url;
    await new Promise((r) => ms.addEventListener('sourceopen', r, { once: true }));
    URL.revokeObjectURL(url);
    const sb = ms.addSourceBuffer(mime);
    sb.mode = 'segments';
    this.log('sourceopen, SourceBuffer ok');
    if (!this.traced) {
      this.traced = true;
      for (const ev of ['loadedmetadata', 'loadeddata', 'canplay', 'playing', 'pause', 'waiting', 'stalled', 'emptied']) {
        this.video.addEventListener(ev, () => this.log(`video ${ev}: ${this.state()}`));
      }
    }
    ms.addEventListener('sourceclose', () => this.log('sourceclose'));
    sb.addEventListener('error', () => this.log('SourceBuffer error'));

    const queue = [];
    const pump = () => {
      if (sb.updating || !queue.length || ms.readyState !== 'open') return;
      let len = 0;
      for (const q of queue) len += q.length;
      const buf = new Uint8Array(len);
      let off = 0;
      for (const q of queue) { buf.set(q, off); off += q.length; }
      queue.length = 0;
      try {
        sb.appendBuffer(buf);
      } catch (err) {
        if (err.name === 'QuotaExceededError') this.trim(sb, true);
        else { this.log(`appendBuffer: ${err.name} ${err.message}`); throw err; }
      }
    };
    sb.addEventListener('updateend', () => { this.keepLive(sb); pump(); });

    // The server reconnects to the camera by itself and keeps this stream open
    // meanwhile (a waking camera takes up to ~10 s), so only give up much later.
    // The browser can reject the stream (e.g. a codec detail Safari does not
    // like). Show that instead of a silent black picture, and start over.
    let mediaError = null;
    const onError = () => {
      const e = this.video.error;
      mediaError = new Error(tr('st.cantPlay', `${e?.code ?? '?'}${e?.message ? ': ' + e.message : ''}`));
      this.log(mediaError.message);
      this.abort.abort();
    };
    this.video.addEventListener('error', onError);

    const started = Date.now();
    let lastData = started;
    let ticks = 0;
    let received = 0;
    const watchdog = setInterval(() => {
      const now = Date.now();
      if (++ticks % 5 === 0 && ticks <= 30) this.log(`nach ${ticks} s: ${this.state()}, ${received} Bytes`);
      const gap = now - lastData;
      const v = this.video;
      if (gap > 20000) this.abort.abort(); // really stuck: reconnect
      else if (gap > 2500 && this.tile.el.dataset.state === 'live') this.tile.setState('connecting', tr('st.waking'));
      else if (this.tile.el.dataset.state === 'live') {
        // data arrives but no picture: say why, so it can be reported
        const b = v.buffered;
        const hint = !this.blocked && now - started > 6000 && v.readyState < 2 ? tr('st.noPicture', v.readyState,
            b.length ? tr('st.buf', b.start(0).toFixed(1), b.end(b.length - 1).toFixed(1)) : tr('st.bufEmpty'),
            v.paused ? tr('st.paused') : tr('st.running'))
          : '';
        this.tile.setState('live', hint);
      }
      this.keepLive(sb);
    }, 1000);

    this.tile.setState('live', '');
    const reader = res.body.getReader();
    try {
      for (;;) {
        const { done, value } = await reader.read();
        if (done) break;
        lastData = Date.now();
        if (!received) this.log(`erste Daten: ${value.length} Bytes`);
        received += value.length;
        if (this.tile.el.dataset.state !== 'live') this.tile.setState('live', '');
        queue.push(value);
        pump();
      }
    } catch (err) {
      if (err.name !== 'AbortError') throw err;
    } finally {
      clearInterval(watchdog);
      this.video.removeEventListener('error', onError);
      this.abort.abort();
    }
    if (mediaError) throw mediaError;
  }

  // Stay close to the live edge and keep the buffer small.
  keepLive(sb) {
    const v = this.video;
    const b = v.buffered;
    if (!b.length) return;
    const end = b.end(b.length - 1);
    if (end - v.currentTime > 1.5 || v.currentTime < b.start(0)) v.currentTime = Math.max(b.start(b.length - 1), end - 0.3);
    if (v.paused) this.play();
    this.trim(sb, false);
  }

  trim(sb, force) {
    const v = this.video;
    if (sb.updating || !v.buffered.length) return;
    const start = v.buffered.start(0);
    if (force || v.currentTime - start > 30) {
      try { sb.remove(start, Math.max(start + 0.1, v.currentTime - 5)); } catch { /* ignore */ }
    }
  }

  destroy() {
    this.stopped = true;
    if (this.abort) this.abort.abort();
    this.tile.gain?.disconnect();
    this.video.removeAttribute('src');
    this.video.load();
  }
}

// ---- camera list and selection ----------------------------------------------

async function loadCameras() {
  try {
    cameras = await api('/api/cameras');
  } catch { return; }
  renderPicker();
  sync();
}

function renderPicker() {
  const ul = $('#camlist');
  ul.replaceChildren();
  if (!cameras.length) {
    ul.append(el('li', { className: 'hint', textContent: tr('picker.none') }));
  }
  for (const cam of cameras) {
    const box = el('input', { type: 'checkbox', checked: selected.has(cam.id) });
    box.addEventListener('change', () => {
      if (box.checked) selected.add(cam.id); else selected.delete(cam.id);
      store.set('selected', [...selected]);
      sync();
    });
    const extra = [];
    if (cam.battery) extra.push(batteryBadge(cam.battery));
    if (cam.sleeping) extra.push(el('span', { className: 'badge', textContent: '💤' }));
    const name = cam.channel ? tr('picker.channel', cam.name, cam.channel) : cam.name;
    ul.append(el('li', {}, el('label', { className: cam.online ? 'on' : 'off' }, box, el('span', { className: 'grow', textContent: name }), ...extra, el('span', { className: 'dot' }))));
  }
}

// Create tiles for selected cameras, remove the others, start/stop video players
// depending on the mode, and keep the tiles in list order.
function sync() {
  const grid = $('#grid');
  for (const [id, t] of tiles) {
    if (!selected.has(id) || !cameras.some((c) => c.id === id)) { t.destroy(); tiles.delete(id); }
  }
  let pos = 1; // grid.children[0] is the "empty" hint
  const m = mode();
  for (const cam of cameras) {
    if (!selected.has(cam.id)) continue;
    let t = tiles.get(cam.id);
    if (!t) { t = new Tile(cam); tiles.set(cam.id, t); }
    t.update(cam);
    if (m === 'video' && !t.player) t.player = new Player(t);
    if (m === 'mix' && t.player) { t.player.destroy(); t.player = null; }
    // only move tiles that are out of place: moving a playing <video> can pause it
    if (grid.children[pos] !== t.el) grid.insertBefore(t.el, grid.children[pos] || null);
    pos++;
  }
  $('#empty').hidden = tiles.size > 0;
  mix.update();
  fitGrid();
}

// Choose the number of columns so that all video tiles fit on the screen at the
// largest size (a 2×2 view on a tablet would otherwise cut off the lower row).
// A zoomed tile and the audio-only cards keep the free flowing layout.
function fitGrid() {
  const grid = $('#grid');
  const n = tiles.size;
  if (!n || mode() !== 'video' || grid.querySelector('.tile.big')) {
    grid.style.gridTemplateColumns = '';
    grid.style.justifyContent = '';
    return;
  }
  const cs = getComputedStyle(grid);
  const gap = parseFloat(cs.columnGap) || 0;
  const W = grid.clientWidth - parseFloat(cs.paddingLeft) - parseFloat(cs.paddingRight);
  const H = window.innerHeight - (grid.getBoundingClientRect().top + window.scrollY)
    - parseFloat(cs.paddingTop) - parseFloat(cs.paddingBottom);
  let best = 0, cols = 1;
  for (let c = 1; c <= n; c++) {
    const r = Math.ceil(n / c);
    const w = Math.min((W - (c - 1) * gap) / c, ((H - (r - 1) * gap) / r) * 16 / 9);
    if (w > best + 0.5) { best = w; cols = c; }
  }
  // too small for the buttons (a phone with several cameras): scroll instead
  const fits = best >= Math.min(W, 320);
  grid.style.gridTemplateColumns = fits ? `repeat(${cols}, ${Math.floor(best)}px)` : '';
  grid.style.justifyContent = fits ? 'center' : '';
}
window.addEventListener('resize', fitGrid);
new ResizeObserver(() => fitGrid()).observe(document.querySelector('header'));

setInterval(() => {
  if (mode() !== 'video') return;
  const now = performance.now();
  for (const t of tiles.values()) t.player?.meter(now);
}, 66);

// ---- header controls ---------------------------------------------------------

$('#sound').addEventListener('click', () => setSound(!soundOn));
$('#master').value = store.get('master', 1);
$('#master').addEventListener('input', (e) => {
  const v = Number(e.target.value);
  store.set('master', v);
  if (masterGain) masterGain.gain.value = v;
  mix.audio.volume = v;
});

function modeTexts() {
  const audioOnly = document.body.classList.contains('audio-only');
  for (const b of $('#mode').querySelectorAll('button')) {
    const on = (b.dataset.mode === 'audio') === audioOnly;
    b.classList.toggle('on', on);
    b.setAttribute('aria-pressed', on);
  }
  const hint = $('#bghint');
  hint.hidden = !audioOnly;
  hint.textContent = info.ffmpeg ? tr('mode.hintMix') : tr('mode.hintNoFfmpeg');
}

function setMode(audioOnly) {
  document.body.classList.toggle('audio-only', audioOnly);
  store.set('audioOnly', audioOnly);
  modeTexts();
  sync();
  mix.update(true);
}
for (const b of $('#mode').querySelectorAll('button')) b.addEventListener('click', () => setMode(b.dataset.mode === 'audio'));

$('#pick').addEventListener('click', () => $('#picker').showModal());

// ---- devices dialog --------------------------------------------------------------

const devform = $('#devform');

function devMsg(text, ok) {
  const p = $('#devmsg');
  p.textContent = text;
  p.className = 'msg ' + (ok === true ? 'ok' : ok === false ? 'bad' : '');
  p.hidden = !text;
}

function formData() {
  const f = new FormData(devform);
  return { host: f.get('host').trim(), name: f.get('name').trim(), user: f.get('user').trim(), password: f.get('password') };
}

function describe(i) {
  const kind = i.type === 'NVR' ? 'NVR' : i.type === 'HOMEHUB' ? 'Home Hub' : tr('dev.camera');
  return `${i.model || kind} „${i.name}“ · ${kind}${i.channels > 1 ? ' · ' + tr('dev.channels', i.channels) : ''}`;
}

async function loadDevices() {
  const ul = $('#devlist');
  let list = [];
  try { list = await api('/api/devices'); } catch { /* shown empty */ }
  ul.replaceChildren();
  if (!list.length) ul.append(el('li', { className: 'hint', textContent: tr('dev.none') }));
  for (const d of list) {
    const edit = el('button', { type: 'button', textContent: '✎', title: tr('dev.edit') });
    edit.addEventListener('click', () => {
      devform.host.value = d.host;
      devform.name.value = d.name || '';
      devform.user.value = d.user;
      devform.password.value = '';
      devform.password.placeholder = tr('dev.unchanged');
      devMsg('');
    });
    const del = el('button', { type: 'button', textContent: '🗑', title: tr('dev.remove') });
    del.addEventListener('click', async () => {
      if (!confirm(tr('dev.removeAsk', d.name || d.host))) return;
      await api('/api/devices/' + encodeURIComponent(d.host), { method: 'DELETE' }).catch((e) => alert(e.message));
      loadDevices();
      loadCameras();
    });
    const status = d.ok ? '✓ ' + describe(d.info) : '✗ ' + (tServer(d.error) || tr('dev.notConnected'));
    ul.append(el('li', { className: 'dev' },
      el('div', { className: 'grow' }, el('b', { textContent: d.name || d.host }), el('br'),
        el('small', { className: d.ok ? 'ok' : 'bad', textContent: `${d.host} · ${status}` })),
      edit, del));
  }
}

$('#devbtn').addEventListener('click', () => { loadDevices(); loadAutostart(); $('#devices').showModal(); });

// ---- start with the computer ------------------------------------------------------

let autostart = { supported: false, enabled: false };

function autoMsg(text, ok) {
  const p = $('#automsg');
  p.textContent = text;
  p.className = 'msg ' + (ok === true ? 'ok' : ok === false ? 'bad' : '');
  p.hidden = !text;
}

function autoTexts() {
  const b = $('#autostart');
  const on = autostart.enabled;
  b.innerHTML = icon('power') + `<span class="lbl">${tr('auto.title')}</span><span class="knob"></span>`;
  b.classList.toggle('on', on);
  b.setAttribute('aria-checked', on);
  b.disabled = !autostart.supported;
  const hint = autostart.supported ? [tr('auto.' + autostart.kind)] : [tr('auto.unsupported')];
  if (autostart.note === 'no-linger') hint.push(tr('auto.noLinger'));
  $('#autohint').textContent = hint.join(' ');
}

async function loadAutostart() {
  try { autostart = await api('/api/autostart'); } catch { /* keep the last state */ }
  autoTexts();
}

$('#autostart').addEventListener('click', async () => {
  const b = $('#autostart');
  const on = !autostart.enabled;
  b.disabled = true;
  autoMsg(on && autostart.kind === 'windows-service' && !autostart.managed ? tr('auto.confirm') : tr('auto.working'));
  try {
    const r = await api('/api/autostart', { method: 'POST', body: { on } });
    autostart = r;
    autoTexts();
    if (!r.ok) {
      autoMsg(r.error === 'cancelled' ? tr('auto.cancelled') : tr('auto.failed', r.error), false);
    } else if (r.restart) {
      // the service takes over the port: wait for it, then reload
      autoMsg(tr('auto.restarting'), true);
      await sleep(3000);
      for (let i = 0; i < 40; i++) {
        try { await api('/api/info'); location.reload(); return; } catch { await sleep(1000); }
      }
      autoMsg(tr('upd.noAnswer'), false);
    } else {
      autoMsg(on ? tr('auto.on') : tr('auto.off'), true);
    }
  } catch (err) { autoMsg('✗ ' + err.message, false); }
  b.disabled = !autostart.supported;
});

$('#scan').addEventListener('click', async () => {
  const btn = $('#scan');
  const ul = $('#scanlist');
  btn.disabled = true;
  btn.textContent = tr('dev.scanning');
  ul.replaceChildren();
  try {
    const { subnets, found } = await api('/api/scan');
    const where = subnets.length ? tr('scan.where', subnets.join(', ')) : tr('scan.noNet');
    if (!found.length) ul.append(el('li', { className: 'hint', textContent: where + ' ' + tr('scan.nothing') }));
    else ul.append(el('li', { className: 'hint', textContent: where }));
    for (const f of found) {
      const use = el('button', { type: 'button', textContent: f.configured ? tr('scan.configured') : tr('scan.use'), disabled: f.configured });
      use.addEventListener('click', () => {
        devform.host.value = f.host;
        devform.password.value = '';
        devform.password.placeholder = '';
        devform.password.focus();
        devMsg(tr('scan.enterLogin'));
      });
      ul.append(el('li', { className: 'dev' },
        el('div', { className: 'grow' }, el('b', { textContent: f.host }), el('br'),
          el('small', { textContent: f.reolink ? tr('scan.reolink') : tr('scan.maybe') })),
        use));
    }
  } catch (err) {
    ul.append(el('li', { className: 'bad', textContent: err.message }));
  }
  btn.disabled = false;
  btn.textContent = tr('dev.scan');
});

$('#devtest').addEventListener('click', async () => {
  devMsg(tr('dev.testing'));
  try {
    const r = await api('/api/devices/test', { method: 'POST', body: formData() });
    devMsg(r.ok ? tr('dev.connected', describe(r.info)) : '✗ ' + tServer(r.error), r.ok);
  } catch (err) { devMsg('✗ ' + err.message, false); }
});

devform.addEventListener('submit', async (e) => {
  e.preventDefault();
  devMsg(tr('dev.saving'));
  try {
    const r = await api('/api/devices', { method: 'POST', body: formData() });
    if (!r.ok) { devMsg('✗ ' + tServer(r.error), false); return; }
    devMsg(tr('dev.saved', describe(r.info)), true);
    devform.reset();
    devform.password.placeholder = '';
    loadDevices();
    loadCameras();
  } catch (err) { devMsg('✗ ' + err.message, false); }
});

// ---- version and updates -------------------------------------------------------

let lastUpdate = null;

function showUpdate(u) {
  if (!u) return;
  lastUpdate = u;
  const v = u.version === 'dev' ? tr('upd.dev') : u.version;
  $('#version').textContent = 'ReoMan ' + v;
  document.title = 'ReoMan ' + v;
  const latest = u.latest;
  const badge = $('#updbadge');
  const inst = $('#updinstall');
  badge.hidden = inst.hidden = !latest;
  if (latest && !updating) {
    badge.innerHTML = icon('download') + `<span>${tr(u.can_update ? 'upd.badge' : 'upd.badgeManual', latest.version)}</span>`;
    badge.title = tr('upd.available', latest.version);
    inst.textContent = tr('upd.install', latest.version);
    inst.hidden = !u.can_update;
  }
  const text = [tr('upd.version', v)];
  if (latest) text.push(tr(u.can_update ? 'upd.new' : 'upd.newManual', latest.version));
  else if (u.checked && !u.error) text.push(tr('upd.current'));
  if (u.checked) text.push(tr('upd.checked', u.checked));
  if (u.error) text.push(tr('upd.error', tServer(u.error)));
  $('#updinfo').textContent = text.join(' ');

  const auto = $('#autoupd');
  $('#autoupdrow').hidden = !u.can_update || u.version === 'dev';
  auto.innerHTML = icon('download') + `<span class="lbl">${tr('upd.auto')}</span><span class="knob"></span>`;
  auto.title = tr('upd.autoHint');
  auto.classList.toggle('on', !!u.auto);
  auto.setAttribute('aria-checked', !!u.auto);
}

$('#autoupd').addEventListener('click', async () => {
  const b = $('#autoupd');
  b.disabled = true;
  try {
    showUpdate(await api('/api/update/auto', { method: 'POST', body: { on: !lastUpdate?.auto } }));
    updMsg(tr(lastUpdate.auto ? 'upd.autoOn' : 'upd.autoOff'), true);
  } catch (err) { updMsg('✗ ' + err.message, false); }
  b.disabled = false;
});

function updMsg(text, ok) {
  const p = $('#updmsg');
  p.textContent = text;
  p.className = 'msg ' + (ok === true ? 'ok' : ok === false ? 'bad' : '');
  p.hidden = !text;
}

// One click installs it: download, check, restart, reload the page.
let updating = false;

async function runUpdate(say) {
  if (updating) return;
  updating = true;
  say(tr('upd.downloading'));
  try {
    const r = await api('/api/update/install', { method: 'POST' });
    say(tr('upd.restarting'), true);
    // wait for the new version, then reload the page with its files
    for (let i = 0; i < 60; i++) {
      await sleep(1000);
      try {
        const now = await api('/api/info');
        if (now.update?.version === r.version) { location.reload(); return; }
      } catch { /* still restarting */ }
    }
    say(tr('upd.noAnswer'), false);
  } catch (err) { say('✗ ' + err.message, false); }
  updating = false;
}

$('#updbadge').addEventListener('click', () => {
  if (!lastUpdate?.can_update) {
    window.open('https://github.com/pgadient/ReoMan/releases/latest', '_blank', 'noopener');
    return;
  }
  const badge = $('#updbadge');
  badge.disabled = true;
  runUpdate((text, ok) => {
    badge.textContent = text;
    if (ok === false) { badge.disabled = false; setTimeout(() => { updating = false; showUpdate(lastUpdate); }, 6000); }
  });
});

$('#updcheck').addEventListener('click', async () => {
  updMsg(tr('upd.searching'));
  try {
    const u = await api('/api/update/check', { method: 'POST' });
    showUpdate(u);
    updMsg(u.latest ? tr('upd.available', u.latest.version) : tr('upd.upToDate'), true);
  } catch (err) { updMsg('✗ ' + err.message, false); }
});

$('#updinstall').addEventListener('click', () => runUpdate(updMsg));

// ---- bug report ------------------------------------------------------------------

const ISSUE_URL = 'https://github.com/pgadient/ReoMan/issues/new';
const MAIL_BODY_LIMIT = 12000;

async function fetchLogs() {
  const r = await fetch('/api/logs', { credentials: 'same-origin' });
  if (!r.ok) throw new Error(tServer((await r.text()).trim()) || r.statusText);
  return r.text();
}

function bugMsg(text, ok) {
  const p = $('#bugmsg');
  p.textContent = text;
  p.className = 'msg ' + (ok === true ? 'ok' : ok === false ? 'bad' : '');
  p.hidden = !text;
}

function issueLink() {
  // only the version goes into the link; the logs are pasted by hand after a look at them
  const params = new URLSearchParams({ template: 'bug_report.yml', version: info.system || 'ReoMan ' + (lastUpdate?.version || '') });
  return `${ISSUE_URL}?${params}`;
}

async function copyLogs() {
  try {
    await navigator.clipboard.writeText(await fetchLogs());
    bugMsg(tr('bug.copied'), true);
  } catch (err) { bugMsg('✗ ' + err.message, false); }
}

async function mailLogs() {
  try {
    let text = await fetchLogs();
    if (text.length > MAIL_BODY_LIMIT) {
      // keep the header (versions, devices, cameras) and the most recent lines
      const head = text.slice(0, text.indexOf('Server-Log:'));
      text = `${head}${tr('bug.truncated')}
…${text.slice(-(MAIL_BODY_LIMIT - head.length))}`;
    }
    const subject = `ReoMan logs ${new Date().toISOString().slice(0, 16).replace('T', ' ')}`;
    location.href = `mailto:${encodeURIComponent(info.support_email || '')}?subject=${encodeURIComponent(subject)}&body=${encodeURIComponent(text)}`;
    $('#bugdlg').close();
  } catch (err) { bugMsg('✗ ' + err.message, false); }
}

async function shareLogs() {
  try {
    const text = await fetchLogs();
    const name = `reoman-logs-${new Date().toISOString().slice(0, 19).replace(/[:T]/g, '-')}.txt`;
    const file = new File([text], name, { type: 'text/plain' });
    if (navigator.canShare && navigator.canShare({ files: [file] })) {
      await navigator.share({ files: [file], title: 'ReoMan logs' });
    } else {
      const url = URL.createObjectURL(file);
      const a = el('a', { href: url, download: name });
      document.body.append(a);
      a.click();
      a.remove();
      setTimeout(() => URL.revokeObjectURL(url), 10000);
    }
    $('#bugdlg').close();
  } catch (err) {
    if (err?.name !== 'AbortError') bugMsg('✗ ' + err.message, false);
  }
}

function renderBugActions() {
  const issue = el('a', { className: 'button primary', href: issueLink(), target: '_blank', rel: 'noopener noreferrer', textContent: tr('bug.issue') });
  const copy = el('button', { type: 'button', textContent: tr('bug.copy') });
  copy.addEventListener('click', copyLogs);
  const mail = el('button', { type: 'button', textContent: info.support_email ? tr('bug.mail', info.support_email) : tr('bug.mailNo') });
  mail.addEventListener('click', mailLogs);
  const share = el('button', { type: 'button', textContent: tr('bug.share') });
  share.addEventListener('click', shareLogs);
  $('#bugactions').replaceChildren(issue, copy, mail, share);
}

$('#bugbtn').addEventListener('click', () => {
  bugMsg('');
  renderBugActions();
  $('#bugdlg').showModal();
});

// ---- language ------------------------------------------------------------------

// After a language switch: everything that was built in code.
function refreshTexts() {
  soundTexts();
  modeTexts();
  autoTexts();
  showUpdate(lastUpdate);
  renderPicker();
  if ($('#devices').open) loadDevices();
  if ($('#bugdlg').open) renderBugActions();
  for (const t of tiles.values()) { applyI18n(t.el); t.update(t.cam); }
}
document.addEventListener('langchange', refreshTexts);

// ---- start ---------------------------------------------------------------------

(async () => {
  try { info = await api('/api/info'); } catch { /* defaults */ }
  showUpdate(info.update);
  soundTexts();
  setInterval(async () => { try { showUpdate((await api('/api/info')).update); } catch { /* offline */ } }, 10 * 60000);
  setMode(store.get('audioOnly', false));
  await loadCameras();
  if (!info.devices && !cameras.length) { loadDevices(); $('#devices').showModal(); }
  else if (!tiles.size && cameras.length) $('#picker').showModal();
})();
setInterval(loadCameras, 15000);
