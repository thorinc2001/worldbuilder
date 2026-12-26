// All artwork is drawn here in code: textures, the title landscape, and stand-in world pictures.
'use strict';
function rng(seed) {
  let a = 2166136261;
  for (const c of String(seed)) a = Math.imul(a ^ c.charCodeAt(0), 16777619);
  return () => { a = (a + 0x6D2B79F5) | 0; let t = Math.imul(a ^ (a >>> 15), 1 | a); t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t; return ((t ^ (t >>> 14)) >>> 0) / 4294967296; };
}
function canvas(w, h) { const c = document.createElement('canvas'); c.width = w; c.height = h; return c; }
function tile(seed, colors, size = 16) {
  const c = canvas(size, size), g = c.getContext('2d'), r = rng(seed);
  for (let y = 0; y < size; y++) for (let x = 0; x < size; x++) {
    g.fillStyle = colors[Math.floor(r() * colors.length)]; g.fillRect(x, y, 1, 1);
  }
  return c;
}
function css(name, c, k) {
  const b = canvas(c.width * k, c.height * k), g = b.getContext('2d');
  g.imageSmoothingEnabled = false; g.drawImage(c, 0, 0, b.width, b.height);
  document.documentElement.style.setProperty(name, `url(${b.toDataURL()})`);
}
// Wooden planks for the walls.
css('--wall', (() => {
  const c = tile('planks', ['#5d4629', '#624a2c', '#584226', '#664e2f']), g = c.getContext('2d');
  g.fillStyle = '#3d2d19'; for (const y of [3, 7, 11, 15]) g.fillRect(0, y, 16, 1);
  g.fillRect(5, 0, 1, 3); g.fillRect(12, 4, 1, 3); g.fillRect(3, 8, 1, 3); g.fillRect(9, 12, 1, 3);
  return c;
})(), 4);
css('--stone', tile('stone', ['#6e6e6e', '#727272', '#696969', '#757575', '#6b6b6b', '#707070']), 3);

const THEMES = [
  { sky: ['#6fb2ea', '#a5d2f2'], far: '#7f9fb0', land: ['#58a03f', '#4a8c34'], soil: ['#7a5638', '#6b4a2f'], leaf: '#2f6b2a', sun: '#fff3b8' },
  { sky: ['#f2a65e', '#f8d08c'], far: '#a5674e', land: ['#7c9a3c', '#6c8932'], soil: ['#74492d', '#643d25'], leaf: '#4d6b25', sun: '#fff0c4' },
  { sky: ['#1b2350', '#3b4684'], far: '#2c3566', land: ['#2f6240', '#275437'], soil: ['#43352e', '#392c26'], leaf: '#1b402a', sun: '#e8ecff' },
  { sky: ['#a9cfe6', '#dcebf4'], far: '#93aebf', land: ['#eef4f7', '#dde8ee'], soil: ['#75604f', '#665343'], leaf: '#355c4d', sun: '#ffffff' },
  { sky: ['#6cbbe8', '#c2e4ee'], far: '#c49a5e', land: ['#e2cc88', '#d6be78'], soil: ['#c9a964', '#b99a58'], leaf: '#4f8a3a', sun: '#fff6cf' },
];
// One landscape column set, reused by the title screen and the stand-in pictures.
function heights(r, n, base, amp) {
  const out = []; let h = base;
  for (let i = 0; i < n; i++) { if (r() < .45) h += r() < .5 ? -1 : 1; h = Math.max(base - amp, Math.min(base + amp, h)); out.push(h); }
  for (let i = 0; i < 12 && i < n; i++) out[n - 1 - i] = Math.round(out[n - 1 - i] + (out[0] - out[n - 1 - i]) * (1 - i / 12)); // loops without a jump
  return out;
}
function thumb(seed) {
  const r = rng(seed), t = THEMES[Math.floor(r() * THEMES.length)], c = canvas(32, 32), g = c.getContext('2d');
  g.fillStyle = t.sky[0]; g.fillRect(0, 0, 32, 32); g.fillStyle = t.sky[1]; g.fillRect(0, 9, 32, 12);
  g.fillStyle = t.sun; g.fillRect(3 + Math.floor(r() * 24), 3, 4, 4);
  const f = heights(r, 32, 14, 4), n = heights(r, 32, 20, 3);
  for (let x = 0; x < 32; x++) {
    g.fillStyle = t.far; g.fillRect(x, f[x], 1, 32);
    g.fillStyle = t.soil[x % 2]; g.fillRect(x, n[x], 1, 32);
    g.fillStyle = t.land[Math.floor(r() * 2)]; g.fillRect(x, n[x], 1, 2);
  }
  for (let i = 0; i < 3; i++) { const x = 3 + Math.floor(r() * 25), y = n[x]; g.fillStyle = t.soil[1]; g.fillRect(x, y - 4, 1, 4); g.fillStyle = t.leaf; g.fillRect(x - 2, y - 7, 5, 3); g.fillRect(x - 1, y - 8, 3, 1); }
  return c;
}
// Server icons, drawn on a 16 x 16 grid: background, then [colour, x, y, width, height, ...].
const ICONS = {
  castle: ['#7ec0ee', ['#8c8c92', 2, 6, 12, 9, 2, 4, 2, 2, 5, 4, 2, 2, 9, 4, 2, 2, 12, 4, 2, 2], ['#6f6f76', 2, 9, 12, 1, 2, 13, 12, 1], ['#3a2a1a', 7, 11, 2, 4], ['#d8433b', 8, 1, 3, 2], ['#4a4a50', 7, 1, 1, 5]],
  house: ['#a8dcf5', ['#58a03f', 0, 13, 16, 3], ['#b98a52', 3, 7, 10, 7], ['#8f3b2e', 2, 6, 12, 1, 3, 5, 10, 1, 4, 4, 8, 1, 5, 3, 6, 1], ['#5a3d22', 7, 10, 2, 4], ['#ffe27a', 4, 9, 2, 2, 10, 9, 2, 2]],
  tree: ['#8fd0f0', ['#58a03f', 0, 13, 16, 3], ['#6b4a2a', 7, 9, 2, 5], ['#2f7a2c', 3, 4, 10, 5, 5, 2, 6, 2], ['#45993f', 4, 5, 2, 2, 8, 3, 2, 2, 10, 6, 2, 2]],
  sun: ['#3f8fd6', ['#ffcf3f', 4, 4, 8, 8], ['#ffe98a', 5, 5, 6, 6], ['#ffb52e', 7, 1, 2, 2, 7, 13, 2, 2, 1, 7, 2, 2, 13, 7, 2, 2]],
  heart: ['#2b2030', ['#e23b4e', 3, 4, 4, 5, 9, 4, 4, 5, 2, 5, 12, 3, 4, 9, 8, 2, 5, 11, 6, 1, 6, 12, 4, 1, 7, 13, 2, 1], ['#ff9aa6', 4, 5, 2, 1, 3, 6, 1, 1]],
  star: ['#26205a', ['#ffd94a', 7, 2, 2, 12, 2, 6, 12, 3, 5, 4, 6, 7, 4, 11, 3, 2, 9, 11, 3, 2], ['#fff3b0', 7, 4, 1, 3]],
  gem: ['#1e2a38', ['#2fc4b8', 4, 4, 8, 3, 3, 6, 10, 3, 4, 9, 8, 1, 5, 10, 6, 1, 6, 11, 4, 1, 7, 12, 2, 1], ['#9ff5ec', 5, 5, 3, 1, 4, 6, 2, 2], ['#1c8f8a', 9, 8, 3, 1, 8, 9, 3, 2]],
  cat: ['#f2b6c8', ['#e8903a', 3, 5, 10, 8, 3, 3, 2, 2, 11, 3, 2, 2], ['#c06f24', 7, 5, 2, 2, 3, 9, 1, 1, 12, 9, 1, 1], ['#223', 5, 8, 1, 2, 10, 8, 1, 2], ['#ffd9e2', 7, 10, 2, 1], ['#fff', 6, 11, 4, 1]],
  rocket: ['#141a3a', ['#e9edf2', 6, 3, 4, 8, 7, 1, 2, 2], ['#d8433b', 4, 9, 2, 3, 10, 9, 2, 3, 7, 1, 2, 1], ['#4aa3df', 7, 5, 2, 2], ['#ffb52e', 6, 12, 4, 1, 7, 13, 2, 2], ['#fff', 2, 3, 1, 1, 13, 5, 1, 1, 12, 13, 1, 1, 2, 11, 1, 1]],
  volcano: ['#5b2f55', ['#4a3a3a', 5, 6, 6, 2, 4, 8, 8, 2, 3, 10, 10, 2, 2, 12, 12, 4], ['#ff7a2e', 6, 5, 4, 1, 7, 6, 1, 5, 9, 6, 1, 3, 6, 11, 1, 3], ['#ffd24a', 7, 3, 1, 2, 9, 2, 1, 2, 5, 3, 1, 1]],
  boat: ['#9fdcf7', ['#2f79c4', 0, 12, 16, 4], ['#5a9fe0', 1, 13, 3, 1, 8, 14, 4, 1], ['#8a5a30', 2, 10, 12, 2, 3, 12, 10, 1], ['#5a3d22', 7, 2, 1, 8], ['#fff', 8, 3, 4, 1, 8, 4, 5, 4], ['#e6e6e6', 8, 7, 5, 1]],
  cake: ['#c9a7e8', ['#c98b4e', 2, 8, 12, 6], ['#fff', 2, 6, 12, 3, 3, 9, 1, 1, 6, 9, 2, 1, 11, 9, 1, 2], ['#d8433b', 4, 6, 1, 1, 8, 7, 1, 1, 11, 6, 1, 1], ['#ffe27a', 8, 2, 1, 1], ['#6fc3ff', 8, 3, 1, 3]],
};
function icon(name, size = 16) {
  const [bg, ...parts] = ICONS[name] || ICONS.castle, k = size / 16, c = canvas(size, size), g = c.getContext('2d');
  g.fillStyle = bg; g.fillRect(0, 0, size, size);
  for (const [col, ...r] of parts) { g.fillStyle = col; for (let i = 0; i < r.length; i += 4) g.fillRect(r[i] * k, r[i + 1] * k, r[i + 2] * k, r[i + 3] * k); }
  return c;
}
const pngOf = c => c.toDataURL('image/png').split(',')[1];
// A chosen photo, cut to a square.
async function photo(file) {
  const b = await createImageBitmap(file), n = Math.min(b.width, b.height), c = canvas(256, 256);
  c.getContext('2d').drawImage(b, (b.width - n) / 2, (b.height - n) / 2, n, n, 0, 0, 256, 256); return c;
}
// Title landscape: three layers sliding at different speeds.
const Sky = (() => {
  const el = document.getElementById('sky'), g = el.getContext('2d'), P = 6, N = 256;
  const r = rng('world builder'), H = 90, t = THEMES[1];
  const layer = (seed, base, amp, near) => {
    const c = canvas(N * 2, H * 2), q = c.getContext('2d'), rr = rng(seed), hs = heights(rr, N, base, amp);
    for (let k = 0; k < 2; k++) {
      const z = rng(seed + 'px');
      for (let x = 0; x < N; x++) {
        const X = x + k * N, y = hs[x];
        if (!near) { q.fillStyle = t.far; q.globalAlpha = .75; q.fillRect(X, y, 1, H * 2); q.globalAlpha = 1; continue; }
        for (let yy = y; yy < H * 2; yy++) {
          const d = yy - y;
          q.fillStyle = d < 2 ? t.land[z() < .5 ? 0 : 1] : d < 10 ? ['#7a5638', '#6b4a2f', '#74502f'][Math.floor(z() * 3)] : ['#77777a', '#6d6d70', '#7f7f83', '#717174'][Math.floor(z() * 4)];
          q.fillRect(X, yy, 1, 1);
        }
      }
      const tr = rng(seed + 'trees');
      if (near) for (let x = 6; x < N - 8; x += 9 + Math.floor(tr() * 22)) {
        const X = x + k * N, y = hs[x], h = 6 + Math.floor(tr() * 4);
        q.fillStyle = '#5a3d22'; q.fillRect(X, y - h, 2, h);
        for (const [a, b, w, hh] of [[-4, -h - 3, 10, 5], [-2, -h - 6, 6, 3]]) for (let i = 0; i < w; i++) for (let j = 0; j < hh; j++) { q.fillStyle = tr() < .5 ? '#2f6b2a' : '#397a32'; q.fillRect(X + a + i, y + b + j, 1, 1); }
      }
    }
    return c;
  };
  const siteY = heights(rng('near'), N, 62, 9)[140] - 38;
  const far = layer('far', 44, 12, false), near = layer('near', 62, 9, true);
  // A house being built, with scaffolding.
  const site = (() => {
    const c = canvas(46, 40), q = c.getContext('2d'), p = (col, ...r) => { q.fillStyle = col; for (let i = 0; i < r.length; i += 4) q.fillRect(...r.slice(i, i + 4)); };
    p('#a87842', 8, 16, 22, 24); p('#8f6334', 8, 20, 22, 1, 8, 25, 22, 1, 8, 30, 22, 1, 8, 35, 22, 1); p('#4a321b', 16, 30, 6, 10); p('#ffe08a', 11, 21, 4, 5, 23, 21, 4, 5);
    p('#8f3b2e', 6, 14, 14, 2, 8, 12, 12, 2, 10, 10, 10, 2, 12, 8, 8, 2); p('#5a3d22', 20, 8, 1, 8, 25, 11, 1, 5, 29, 14, 1, 2);
    p('#d9b26a', 32, 4, 1, 36, 42, 4, 1, 36, 32, 4, 11, 1, 32, 16, 11, 1, 32, 28, 11, 1); for (let i = 0; i < 10; i++) p('#b8924e', 32 + i, 17 + i, 1, 1, 42 - i, 29 + i, 1, 1);
    p('#7d7d83', 34, 12, 4, 4, 38, 24, 4, 4); return c;
  })();
  const clouds = Array.from({ length: 14 }, () => [r() * N, 5 + r() * 26, 10 + Math.floor(r() * 16)]);
  let on = false, last = 0;
  const still = matchMedia('(prefers-reduced-motion: reduce)').matches;
  function draw(ms) {
    const w = Math.ceil(innerWidth / P), h = Math.ceil(innerHeight / P);
    if (el.width !== w || el.height !== h) { el.width = w; el.height = h; }
    const s = still ? 0 : ms / 1000, off = h - H;
    ['#5b4a8c', '#8c5a94', '#c8708a', '#ec9470', '#f8c27c'].forEach((c, i) => { g.fillStyle = c; g.fillRect(0, Math.floor(i * h / 6), w, h); });
    g.fillStyle = '#fff6c9'; g.fillRect(Math.floor(w * .8), 8, 12, 12);
    g.fillStyle = 'rgba(255,226,214,.7)';
    for (const [x, y, cw] of clouds) { const X = Math.floor((x + s * .6) % N) - 26; for (let k = 0; k <= Math.ceil(w / N); k++) { g.fillRect(X + k * N, Math.floor(y), cw, 3); g.fillRect(X + k * N + 3, Math.floor(y) - 2, cw - 8, 2); } }
    for (const [c, v] of [[far, .8], [near, 2]]) { const X = -Math.floor((s * v) % N); for (let k = 0; X + k * N < w; k += 2) g.drawImage(c, X + k * N, off); if (c === near) for (let k = 0; X + k * N < w; k++) g.drawImage(site, X + k * N + 118, off + siteY); }
  }
  function loop(ms) { if (!on) return; if (ms - last > 100) { last = ms; draw(ms); } if (!still) requestAnimationFrame(loop); }
  addEventListener('resize', () => on && draw(last));
  return { show(v) { el.style.display = v ? '' : 'none'; if (v && !on) { on = true; draw(last); requestAnimationFrame(loop); } on = v; } };
})();
