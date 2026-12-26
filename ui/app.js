'use strict';
const app = document.getElementById('app'), layer = document.getElementById('layer'), toastEl = document.getElementById('toast');
let S = null, FIELDS = [], where = { page: 'home' }, last = '';
// HOST is the remote server being looked after, or null for this PC. Remote people have a role.
let HOST = null, missed = 0;
const RANK = { kid: 1, builder: 2, parent: 3 }, ROLES = [['kid', 'Kid'], ['builder', 'Kid who can build'], ['parent', 'Parent']];
const may = role => !HOST || RANK[S.me.role] >= RANK[role];
const base = () => HOST ? `/api/host/${HOST.id}/` : '/api/';

// ------------------------------------------------------------ helpers
function h(tag, props, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k.startsWith('on')) e.addEventListener(k.slice(2), v);
    else if (k === 'class') e.className = v;
    else if (k in e && k !== 'list') e[k] = v; else e.setAttribute(k, v === true ? '' : v);
  }
  e.append(...kids.flat(3).filter(x => x !== null && x !== undefined && x !== false && x !== ''));
  return e;
}
const btn = (label, onclick, cls = '', more = {}) => h('button', { type: 'button', class: 'btn ' + cls, onclick, ...more }, label);
const api = (path, body) => call(base() + path, body), pc = (path, body) => call('/api/' + path, body);
async function call(url, body) {
  const r = await fetch(url, body === undefined ? {} : { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  const j = await r.json().catch(() => ({ error: 'World Builder stopped answering. Close it and open it again.' }));
  if (!r.ok) throw Object.assign(new Error(j.error), { code: r.status });
  return j;
}
let toastT;
function toast(msg, bad) { toastEl.textContent = msg; toastEl.className = 'show ' + (bad ? 'bad' : ''); clearTimeout(toastT); toastT = setTimeout(() => toastEl.className = '', bad ? 9000 : 3500); }
const run = f => async (...a) => { try { await f(...a); } catch (e) { if (e.code === 401 && HOST) return signIn(HOST); toast(e.message, true); } };
const plural = (n, one) => `${n} ${one}${n === 1 ? '' : 's'}`;
const when = ms => new Date(ms).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });
const cap = s => s ? s[0].toUpperCase() + s.slice(1) : s;
const server = () => S.servers.find(s => s.id === where.id);
const live = s => ['starting', 'running', 'stopping'].includes(s.state);
const WORD = { running: 'On', starting: 'Starting…', stopping: 'Stopping…', stopped: 'Off', crashed: 'Stopped by itself' };
const status = s => h('span', {}, h('span', { class: 'dot ' + s.state }), s.state === 'running' ? `On · ${plural(s.players.length, 'player')}` : WORD[s.state]);
function pic(s) {
  if (!s.picture) { const c = icon(s.icon); c.className = 'pic'; return c; }
  return h('img', { class: 'pic', alt: '', src: `${base()}icon/${s.id}?v=${s.picture}` });
}
function dialog(title, ...kids) {
  const d = h('div', { class: 'dialog', role: 'dialog', 'aria-modal': 'true', 'aria-label': title, tabIndex: -1 }, h('h2', {}, title), ...kids);
  layer.replaceChildren(h('div', { class: 'veil' }, d)); app.inert = true; (d.querySelector('input,button') || d).focus(); return d;
}
function closeDialog() { layer.replaceChildren(); app.inert = false; }
const cancel = (label = 'Cancel') => btn(label, closeDialog, '', { 'data-esc': '1' });
function sure(title, text, yes, cls, f) { dialog(title, h('p', {}, text), h('div', { class: 'choices' }, btn(yes, run(async () => { closeDialog(); await f(); }), cls), cancel())); }
addEventListener('keydown', e => { if (e.key === 'Escape') { const b = layer.querySelector('[data-esc]'); if (b) b.click(); else if (!layer.firstChild) back(); } });
function back() { if (where.page === 'new' && where.step > 0) { where.step--; draw(); } else if (where.page === 'server' || where.page === 'new') go('list'); else if (HOST && where.page === 'list') leave('hosts'); else if (HOST) go('list'); else if (where.page !== 'home') go('home'); }

async function refresh() {
  const h = HOST, [s, me] = await Promise.all([api('state'), h ? api('me') : null]);
  if (h !== HOST) return; // moved to another page meanwhile
  s.me = me; S = s; missed = 0;
}
// Home and the list of remote servers are always about this PC.
const leave = run(async page => { const old = HOST; HOST = null; try { await refresh(); } catch (e) { HOST = old; throw e; } go(page); });
function go(page, more = {}) { where = { page, ...more }; draw(); }
function draw() {
  last = keyOf(); Sky.show(where.page === 'home');
  ({ home, list, new: wizard, server: serverPage, settings: appSettings, hosts: hostsPage, hostset: hostSettings, logins: loginsPage })[where.page]();
}
function shell(title, tools, body, bottom) {
  app.replaceChildren(h('div', { class: 'screen' }, h('header', { class: 'top' }, h('h1', {}, title), tools), h('div', { class: 'body' }, h('div', { class: 'col' }, body)), h('footer', { class: 'bottom' }, bottom)));
}

// Shows a job until it ends. Resolves with the result, or null if it didn't work.
function follow(title) {
  return new Promise(done => {
    const text = h('p', { style: 'text-align:center' }, 'Getting ready…'), fill = h('i'), stop = btn('Cancel', run(async () => { stop.disabled = true; await api('cancel', {}); }));
    dialog(title, text, h('div', { class: 'bar', role: 'progressbar' }, fill), h('div', { class: 'choices' }, stop));
    const tick = async () => {
      let j; try { j = await api('job'); } catch (e) { text.textContent = e.message; return; }
      fill.style.width = j.percent + '%'; text.textContent = j.text;
      if (j.state === 'running') return setTimeout(tick, 250);
      await run(refresh)();
      if (!j.error) { closeDialog(); draw(); return done(j.result || true); }
      draw();
      if (j.stopped) { closeDialog(); done(null); return; }
      dialog('That didn’t work', h('p', {}, j.error), h('div', { class: 'choices' }, btn('OK', () => { closeDialog(); done(null); }, '', { 'data-esc': '1' })));
    };
    tick();
  });
}
const play = async s => { await api('play', { id: s.id }); await follow('Starting ' + s.name); };
const stopServer = async s => { toast('Saving the world and stopping…'); s.state = 'stopping'; draw(); await api('stop', { id: s.id }); await refresh(); draw(); };
const needsUpdate = s => s.update || s.broken;
const checkUpdates = run(async () => { toast('Looking for updates…'); const j = await api('check-updates', {}); await refresh(); draw(); toast(j.count ? `Minecraft server ${j.version} is out` : `Everything is up to date (${j.version})`); });
const update = s => { const f = async () => { await api('update', { id: s.id }); if (await follow('Updating ' + s.name)) toast('Updated!'); }; return live(s) ? sure(`Update ${s.name} now?`, `${s.players.length ? plural(s.players.length, 'player') + ' will be disconnected for a moment. ' : ''}The world is saved and backed up, then the server updates and starts again.`, 'Update', 'go', f) : run(f)(); };
function updateAll() {
  const l = S.servers.filter(needsUpdate), on = l.filter(live), f = async () => { await api('update-all', {}); if (await follow('Updating Servers')) toast('All servers are up to date!'); };
  return on.length ? sure('Update all servers?', `${on.map(s => s.name).join(', ')} will stop for a moment and start again. Worlds are saved first.`, 'Update All', 'go', f) : run(f)();
}
const askStop = s => s.players.length ? sure(`Stop ${s.name}?`, `${plural(s.players.length, 'player')} will be disconnected. The world is saved first.`, 'Stop', 'danger', () => stopServer(s)) : run(stopServer)(s);
function startStop(s, cls = '') {
  if (s.state === 'running') return btn('Stop', () => askStop(s), 'danger ' + cls);
  if (s.state === 'starting') return btn('Starting…', null, cls, { disabled: true });
  if (s.state === 'stopping') return btn('Stopping…', null, cls, { disabled: true });
  return btn(cls ? 'Start Server' : 'Start', run(() => play(s)), 'go ' + cls);
}

// ------------------------------------------------------------ title and list
function home() {
  const on = S.servers.filter(live).length;
  app.replaceChildren(h('div', { class: 'home' },
    h('div', {}, h('h1', { class: 'logo' }, 'World Builder'), h('p', { class: 'tag' }, 'Your own Minecraft server.')),
    h('div', { class: 'menu' },
      S.servers.length ? btn('My Servers', () => go('list'), 'wide go') : null,
      btn('Make a New Server', startWizard, 'wide ' + (S.servers.length ? '' : 'go')),
      btn('Remote Servers', () => go('hosts'), 'wide'), btn('Settings', () => go('settings'), 'wide')),
    h('p', { class: 'tag', style: 'margin:0;min-height:1.3em' }, on ? `${plural(on, 'server')} on right now` : ''),
    h('div', { class: 'foot' }, h('span', {}, 'World Builder ' + S.version), h('span', {}, 'Not an official Minecraft product'))));
}
function list() {
  shell(HOST ? HOST.name : 'My Servers', HOST ? h('div', { class: 'steps' }, `Remote · signed in as ${S.me.name}`) : null, S.servers.length ? S.servers.map(s => h('div', { class: 'srow' },
    h('button', { type: 'button', class: 'open', onclick: () => go('server', { id: s.id, tab: 'play' }) }, pic(s),
      h('span', { class: 'grow' }, h('div', { class: 'name' }, s.name), h('div', { class: 'sub' }, `${cap(s.mode)} · ${cap(s.difficulty)}`), h('div', { class: 'sub' }, status(s), needsUpdate(s) ? h('span', { class: 'warn' }, ' · Update ready') : ''))),
    needsUpdate(s) ? btn('Update', () => update(s), '', { disabled: ['starting', 'stopping'].includes(s.state) }) : null, startStop(s))) : h('div', { class: 'empty' }, h('p', {}, may('builder') ? 'You don’t have a server yet.' : 'There are no servers yet. Ask a parent to make one.'), may('builder') ? btn('Make a New Server', startWizard, 'go') : null),
    [may('builder') ? btn('Make a New Server', startWizard, 'go') : null, !S.servers.length ? null : S.servers.some(needsUpdate) && may('builder') ? btn('Update All', updateAll) : btn('Check for Updates', checkUpdates),
      HOST && may('parent') ? [btn('Logins', () => go('logins')), btn('Settings', () => go('hostset'))] : null, btn('Back', back)].flat().filter(x => x));
}

// ------------------------------------------------------------ new server
let W = null;
const STYLES = [
  ['Adventure', 'Explore, craft and fight monsters.', 'survival', 'normal'],
  ['Creative', 'Build anything you like, and fly.', 'creative', 'easy'],
  ['Relaxed', 'Survival without any monsters.', 'survival', 'peaceful'],
  ['Hard', 'Strong monsters. For experts!', 'survival', 'hard'],
];
function startWizard() { W = { name: '', icon: 'castle', canvas: null, style: 0, from: 'new', world: '', seed: '', inviteOnly: true, invites: [], sources: null }; go('new', { step: 0 }); }
const choices = (items, cur, set) => h('div', { class: 'cards', role: 'radiogroup' }, items.map(([id, title, text]) => h('button', { type: 'button', class: 'card', role: 'radio', 'aria-checked': String(cur === id), onclick: () => set(id) }, h('b', {}, title), h('span', { class: 'dim' }, text))));
function iconPicker(cur, custom, set) {
  const file = h('input', { type: 'file', accept: 'image/*', onchange: run(async () => { if (file.files[0]) { try { set('picture', await photo(file.files[0])); } catch { throw new Error('That picture can’t be used. Try a PNG or JPG.'); } } }) });
  return h('div', {}, h('div', { class: 'icons', role: 'radiogroup', 'aria-label': 'Icon' },
    Object.keys(ICONS).map(n => h('button', { type: 'button', role: 'radio', 'aria-label': n, 'aria-checked': String(cur === n), onclick: () => set(n, null) }, icon(n))),
    custom ? h('button', { type: 'button', role: 'radio', 'aria-label': 'your picture', 'aria-checked': String(cur === 'picture') }, custom) : null),
    h('div', { class: 'line', style: 'margin-top:10px' }, btn('Use My Own Picture', () => file.click(), 'small'), file));
}
const copyCanvas = c => { const d = canvas(256, 256); d.getContext('2d').drawImage(c, 0, 0); return d; };
function invitesBox(names, add, remove) {
  const box = h('input', { class: 'field grow', placeholder: 'Gamertag', 'aria-label': 'Gamertag', maxLength: 32, spellcheck: false });
  const f = run(async () => { if (box.value.trim()) { await add(box.value.trim()); } });
  box.addEventListener('keydown', e => { if (e.key === 'Enter') f(); });
  return [h('div', { class: 'line' }, box, btn('Add', f, 'small')), names.length ? h('div', { class: 'line' }, names.map(n => h('span', { class: 'tag-chip' }, n, h('button', { type: 'button', 'aria-label': 'Remove ' + n, onclick: run(() => remove(n)) }, 'X')))) : null];
}
function sourcePicker(src, cur, set) {
  const row = (from, w, sub) => h('button', { type: 'button', role: 'radio', 'aria-checked': String(cur === from + w.id), class: 'ver' + (cur === from + w.id ? ' on' : ''), onclick: () => set(from, w.id) }, h('span', { class: 'grow' }, h('div', { class: 'name' }, w.name), h('div', { class: 'sub' }, sub)));
  return [
    HOST ? null : h('div', { class: 'panel' }, h('h2', {}, 'Worlds on this PC'), src.worlds.length ? src.worlds.map(w => row('pc', w, `${w.mode} · last played ${when(w.lastPlayed)}`)) : h('p', { class: 'dim' }, 'No Bedrock worlds were found.')),
    src.backups.length ? h('div', { class: 'panel' }, h('h2', {}, HOST ? 'Backups on this remote server' : 'From World Saver and World Builder backups'), src.backups.map(b => row('backup', b, `${b.source} · backed up ${when(b.created)}`))) : HOST ? h('p', { class: 'dim' }, 'This remote server has no backups yet. To bring a world from your PC, make a new world first, then open a .mcworld file on the server’s World page.') : null];
}
function wizard() {
  const st = where.step, set = o => { Object.assign(W, o); const y = app.querySelector('.body').scrollTop; draw(); app.querySelector('.body').scrollTop = y; };
  const steps = [
    ['What is your server called?', () => {
      const n = h('input', { class: 'field name-in wide', id: 'sname', maxLength: 40, value: W.name, placeholder: 'My Awesome Server', oninput: () => { W.name = n.value; next.disabled = !n.value.trim(); } });
      n.addEventListener('keydown', e => { if (e.key === 'Enter' && n.value.trim()) next.click(); }); setTimeout(() => n.focus());
      return [h('div', { class: 'panel' }, h('label', { htmlFor: 'sname' }, 'Name'), n), h('div', { class: 'panel' }, h('h2', {}, 'Pick an icon'), iconPicker(W.icon, W.canvas && copyCanvas(W.canvas), (i, c) => set({ icon: i, canvas: c })))];
    }, () => W.name.trim()],
    ['How do you want to play?', () => choices(STYLES.map((s, i) => [i, s[0], s[1]]), W.style, i => set({ style: i })), () => true],
    ['Which world?', () => [
      choices([['new', 'A brand new world', 'Minecraft makes a new one.'], ['old', 'A world I already have', 'It’s copied. Your own world stays as it is.']], W.from === 'new' ? 'new' : 'old', run(async v => { if (v === 'new') return set({ from: 'new', world: '' }); if (!W.sources) W.sources = await api('sources'); set({ from: 'pc', world: '' }); })),
      W.from === 'new' ? h('div', { class: 'panel', style: 'margin-top:12px' }, h('label', { htmlFor: 'seed' }, 'World seed (you can leave this empty)'), h('input', { class: 'field wide', id: 'seed', maxLength: 60, value: W.seed, oninput: e => W.seed = e.target.value }))
        : h('div', { style: 'margin-top:12px' }, sourcePicker(W.sources, W.from + W.world, (from, world) => set({ from, world })))], () => W.from === 'new' || W.world],
    ['Who can play?', () => [
      choices([[true, 'Only people I invite', 'The safest choice.'], ...(may('parent') ? [[false, 'Anyone who can find it', 'Everyone on your home network can join.']] : [])], W.inviteOnly, v => set({ inviteOnly: v })),
      W.inviteOnly ? h('div', { class: 'panel', style: 'margin-top:12px' }, h('h2', {}, 'Who is invited?'), h('p', { class: 'dim' }, 'Type each player’s Minecraft gamertag. Add yourself too!'), invitesBox(W.invites, n => { if (!W.invites.some(x => x.toLowerCase() === n.toLowerCase())) set({ invites: [...W.invites, n] }); app.querySelector('.panel input').focus(); }, n => set({ invites: W.invites.filter(x => x !== n) }))) : null], () => !W.inviteOnly || W.invites.length],
  ];
  const [title, body, ok] = steps[st], end = st === steps.length - 1;
  const next = btn(end ? 'Create Server' : 'Next', run(async () => {
    if (end) { const b = app.querySelector('.panel input'); if (b && b.value.trim()) { W.invites.push(b.value.trim()); } if (!ok()) return draw(); return makeServer(); }
    where.step++; draw();
  }), 'go', { disabled: !ok() && !end });
  shell(title, h('div', { class: 'steps' }, `Step ${st + 1} of ${steps.length}`), body(), [next, btn('Back', back)]);
}
function agree(then) {
  dialog('Ask a grown-up', h('p', {}, 'World Builder downloads Minecraft’s official server from Mojang. A grown-up has to agree to Mojang’s rules first.'),
    h('div', { class: 'line' }, btn('Read the EULA', run(() => pc('link', { name: 'eula' })), 'small'), btn('Read the Privacy Policy', run(() => pc('link', { name: 'privacy' })), 'small')),
    h('div', { class: 'choices' }, btn('I’m a grown-up and I agree', run(async () => { await api('agree', {}); await refresh(); closeDialog(); await then(); }), 'go'), cancel()));
}
async function makeServer() {
  if (!S.settings.agreed) { if (!may('parent')) throw new Error('A parent has to sign in and make the first server.'); return agree(makeServer); }
  const s = STYLES[W.style];
  await api('create', { new: { name: W.name, icon: W.icon, png: pngOf(W.canvas || icon(W.icon, 256)), mode: s[2], difficulty: s[3], seed: W.seed, inviteOnly: W.inviteOnly, invites: W.invites, from: W.from, world: W.world } });
  const id = await follow('Making ' + W.name);
  if (id) { go('server', { id, tab: 'play' }); toast('Your server is ready!'); }
}

// ------------------------------------------------------------ one server
const TABS = [['play', 'Start', 'kid'], ['players', 'Players', 'kid'], ['world', 'World', 'kid'], ['magic', 'Magic', 'kid'], ['addons', 'Add-ons', 'builder'], ['settings', 'Settings', 'builder'], ['console', 'Console', 'parent']];
let D = null, C = null; // details of the open server; changed settings
function serverPage() {
  const s = server(); if (!s) return go('list');
  const head = h('div', { class: 'head', id: 'head' }), body = h('div', { class: 'col', id: 'tab' });
  app.replaceChildren(h('div', { class: 'screen tabs' }, head, h('nav', { class: 'tabbar' }, TABS.filter(t => may(t[2])).map(([id, n]) => btn(n, () => { where.tab = id; draw(); }, 'small', { 'aria-pressed': String(where.tab === id) }))), h('div', { class: 'body' }, body)));
  drawHead(); drawTab();
}
function drawHead() {
  const s = server(), el = document.getElementById('head'); if (!s || !el) return;
  el.replaceChildren(pic(s), h('div', { class: 'grow' }, h('h1', {}, s.name), h('div', {}, status(s))), where.tab === 'play' ? '' : startStop(s), btn('Back', () => go('list')));
}
const put = (...k) => { const t = document.getElementById('tab'); if (!t) return; const b = t.parentNode, y = b.scrollTop; t.replaceChildren(...k.flat(3).filter(x => x)); b.scrollTop = y; };
const drawTab = () => run(TAB[where.tab])(server());
const details = async s => { D = await api('server/' + s.id); };
const notOn = text => h('div', { class: 'empty' }, h('p', {}, text));
const banner = s => [
  s.state === 'crashed' && s.problem ? h('div', { class: 'banner bad' }, h('span', { class: 'grow' }, s.problem), may('parent') ? btn('Look at the console', () => { where.tab = 'console'; draw(); }, 'small') : null) : null,
  s.restart ? h('div', { class: 'banner' }, h('span', { class: 'grow' }, 'You changed some settings. Restart the server to use them.'), btn('Restart Now', run(async () => { await stopServer(s); await play(s); }), 'small')) : null];

const TAB = {
  play(s) {
    const addr = HOST && /^[\d.]+$/.test(HOST.ip) ? HOST.ip : S.home[0];
    put(banner(s),
      startStop(s, 'big'),
      h('div', { class: 'panel', style: 'margin-top:12px' }, h('h2', {}, 'How to join'),
        s.lan ? h('p', {}, 'On your home network: open Minecraft, choose Play, and look for ', h('span', { class: 'warn' }, s.name), ' in the list of LAN games.') : null,
        h('p', { style: 'margin-top:8px' }, s.lan ? 'Not there? Add it yourself: ' : 'In Minecraft: ', 'Play > Servers > Add Server, and type this:'),
        h('div', { class: 'line' }, h('span', {}, 'Address'), h('span', { class: 'addr' }, addr || 'No network found'), h('span', {}, 'Port'), h('span', { class: 'addr' }, s.port)),
        HOST ? null : h('p', { class: 'dim', style: 'margin-top:8px' }, 'Playing on this same PC? Use the address 127.0.0.1.', S.tailscale ? ` Friends on your Tailscale network can use ${S.tailscale}.` : ''),
        h('div', { class: 'line' }, btn('Add to Minecraft on This PC', run(async () => { await (HOST ? pc('add-remote-to-game', { name: s.name, path: `${addr}:${s.port}` }) : api('add-to-game', { id: s.id })); toast(`If Minecraft doesn’t show the server, add it with the address ${HOST ? addr : '127.0.0.1'}.`); }), 'small'))),
      s.allowed || HOST ? null : h('div', { class: 'panel' }, h('h2', {}, 'Can’t join yet?'), h('p', {}, 'Windows blocks new servers until a grown-up allows them. You only need to do this once for each server.'), h('div', { class: 'line' }, btn('Let Players In', run(async () => { toast('Windows will ask a grown-up to choose Yes.'); await api('allow', { id: s.id }); await refresh(); draw(); toast('Done! Players on your home network can join.'); }), 'go small'))),
      s.inviteOnly && !s.invited ? h('div', { class: 'banner' }, h('span', { class: 'grow' }, 'Nobody is invited yet, so nobody can join.'), !may('parent') ? null : btn('Invite Players', () => { where.tab = 'players'; draw(); }, 'small')) : null,
      h('div', { class: 'panel' }, h('h2', {}, 'Minecraft version'),
        h('div', { class: 'line' }, h('span', { class: 'grow' }, s.version === '0' ? 'Unknown' : s.version, s.update ? h('span', { class: 'warn' }, `  ·  ${s.update} is out`) : s.version !== '0' && S.newest ? h('span', { class: 'good' }, '  ·  Newest') : ''),
          needsUpdate(s) ? btn('Update Now', () => update(s), 'go small', { disabled: ['starting', 'stopping'].includes(s.state) }) : btn('Check for Updates', checkUpdates, 'small')),
        h('p', { class: 'dim' }, S.settings.autoUpdate ? 'Servers also update by themselves when you choose Start.' : 'Players can’t join if their game is newer than the server.')));
  },

  async players(s) {
    await details(s); s = server();
    const level = x => (D.permissions.find(p => p.xuid === x) || {}).permission || '', online = new Set(s.players.map(p => p.name)), known = [...s.players, ...s.friends.filter(f => !online.has(f.name))];
    const invited = new Set(D.invites.map(i => i.name.toLowerCase()));
    const act = (p, d, msg) => run(async () => { await api('player', { id: s.id, name: p.name, do: d }); toast(msg); });
    const more = p => dialog(p.name, h('div', { class: 'choices' },
      online.has(p.name) ? [btn('Heal and feed', () => { closeDialog(); act(p, 'heal', 'Healed!')(); }), btn('Survival mode', () => { closeDialog(); act(p, 'survival', 'Now in Survival')(); }), btn('Creative mode', () => { closeDialog(); act(p, 'creative', 'Now in Creative')(); }), btn('Adventure mode', () => { closeDialog(); act(p, 'adventure', 'Now in Adventure')(); }), may('builder') ? btn('Send away', () => { closeDialog(); act(p, 'kick', 'Sent away')(); }, 'danger') : null] : null, cancel('Close')));
    put(banner(s),
      !may('parent') ? null : h('div', { class: 'panel' }, h('h2', {}, 'Who can join'), h('div', { class: 'line' }, [[true, 'Only invited players'], [false, 'Anyone who can find it']].map(([v, l]) => btn(l, run(async () => { await api('settings', { id: s.id, values: { 'allow-list': String(v) } }); await refresh(); drawTab(); }), 'small', { 'aria-pressed': String(s.inviteOnly === v) }))),
        s.inviteOnly ? h('div', { style: 'margin-top:12px' }, h('p', { class: 'dim' }, 'Invite players by gamertag. Don’t forget yourself!'), invitesBox(D.invites.map(i => i.name), async n => { await api('invite', { id: s.id, name: n, on: true }); await refresh(); await TAB.players(server()); document.querySelector('#tab input').focus(); }, async n => { await api('invite', { id: s.id, name: n, on: false }); await refresh(); await TAB.players(server()); })) : null),
      h('div', { class: 'panel' }, h('h2', {}, 'Players'), known.length ? known.map(p => h('div', { class: 'opt' },
        h('div', {}, h('div', { class: 'name' }, h('span', { class: 'dot ' + (online.has(p.name) ? 'running' : '') }), p.name), h('div', { class: 'sub' }, online.has(p.name) ? 'Playing now' : `Last here ${when(p.last)}`, s.inviteOnly && !invited.has(p.name.toLowerCase()) ? ' · not invited' : '')),
        h('div', { class: 'line' }, h('select', { class: 'field', 'aria-label': 'What ' + p.name + ' can do', disabled: !p.xuid || !may('parent'), onchange: run(async e => { await api('permission', { id: s.id, xuid: p.xuid, level: e.target.value }); toast('Saved'); }) }, [['', 'Same as everyone'], ['operator', 'Helper'], ['member', 'Player'], ['visitor', 'Only looks']].map(([v, l]) => h('option', { value: v, selected: level(p.xuid) === v }, l))),
          online.has(p.name) ? btn('More…', () => more(p), 'small') : null))) : h('p', { class: 'dim' }, 'Players show up here after they join for the first time.'),
        known.length ? h('p', { class: 'dim', style: 'margin-top:10px' }, s.cheats ? 'Helpers can use commands in the game.' : 'Helpers can only use commands in the game when Cheats is on in Settings.') : null));
  },

  async world(s) {
    const w = await api('worlds/' + s.id), off = live(s); if (where.tab !== 'world') return;
    const saveIt = run(async () => { await api('backup', { id: s.id }); if (await follow('Saving a Backup')) toast('Backup saved'); });
    put(banner(s),
      h('div', { class: 'panel' }, h('h2', {}, 'Backups'), h('p', { class: 'dim' }, S.settings.autoBackup ? 'A backup is saved by itself before the server starts, if the world changed.' : 'Automatic backups are off in Settings.'),
        h('div', { class: 'line' }, btn('Save a Backup Now', saveIt, 'go small'), HOST ? null : btn('Open Backup Folder', run(() => api('open-backups', {})), 'small')),
        w.backups.length ? h('div', { style: 'margin-top:10px' }, w.backups.slice(0, 12).map(b => h('div', { class: 'opt' }, h('div', {}, when(b.created), h('div', { class: 'sub' }, { manual: 'Made by you', scheduled: 'Automatic', 'before-restore': 'Saved before going back' }[b.trigger])),
          btn('Go Back to This', () => sure('Go back in time?', `The world will be just like it was on ${when(b.created)}. Today’s world is backed up first, so you can change your mind.`, 'Go Back', 'go', async () => { await api('rewind', { id: s.id, world: b.id }); if (await follow('Going Back in Time')) toast('The world is back to how it was'); }), 'small', { disabled: off || !may('builder') })))) : null),
      !may('builder') ? null : h('div', { class: 'panel' }, h('h2', {}, 'Worlds on this server'), off ? h('p', { class: 'warn' }, 'Stop the server to change worlds.') : null,
        w.worlds.some(x => x.folder === w.current) ? null : h('div', { class: 'opt' }, h('div', { class: 'name' }, w.current), h('span', { class: 'dim' }, 'Made when you choose Start')),
        w.worlds.map(x => h('div', { class: 'opt' }, h('div', {}, h('div', { class: 'name' }, x.folder), h('div', { class: 'sub' }, 'Last played ' + when(x.lastPlayed))), x.folder === w.current ? h('span', { class: 'good' }, 'Playing this one') : btn('Play This One', run(async () => { await api('world', { id: s.id, do: 'use', world: x.folder }); await refresh(); draw(); }), 'small', { disabled: off }))),
        h('div', { class: 'line', style: 'margin-top:10px' }, btn('New World…', () => newWorld(s), 'small', { disabled: off }), btn('Copy One of My Worlds…', run(() => copyWorld(s)), 'small', { disabled: off }), upload('Open a .mcworld File…', '.mcworld,.zip', 'world', s, 'World added', off))));
  },

  magic(s) {
    if (s.state !== 'running') return put(banner(s), notOn('Magic works while the server is on. Choose Start first!'));
    const cmd = (t, msg) => run(async () => { await api('command', { id: s.id, text: t }); toast(msg || 'Done!'); });
    const say = h('input', { class: 'field grow', maxLength: 200, placeholder: 'Dinner in 5 minutes!', 'aria-label': 'Message' }), send = run(async () => { if (say.value.trim()) { await api('command', { id: s.id, text: 'say ' + say.value.trim() }); say.value = ''; toast('Sent!'); } });
    say.addEventListener('keydown', e => { if (e.key === 'Enter') send(); });
    const grid = l => h('div', { class: 'magic' }, l.map(([n, c]) => btn(n, cmd(c), 'small')));
    const RULES = [['keepinventory', 'Keep your things when you die'], ['pvp', 'Players can hurt each other'], ['mobgriefing', 'Creepers break blocks'], ['domobspawning', 'Animals and monsters appear'], ['dodaylightcycle', 'Day turns into night'], ['doweathercycle', 'Weather changes'], ['showcoordinates', 'Show where you are (coordinates)'], ['tntexplodes', 'TNT explodes'], ['dofiretick', 'Fire spreads'], ['falldamage', 'Falling hurts'], ['drowningdamage', 'You can drown'], ['naturalregeneration', 'Hearts grow back'], ['doimmediaterespawn', 'Come back right away'], ['doinsomnia', 'Phantoms come if you don’t sleep']];
    put(banner(s),
      h('div', { class: 'panel' }, h('h2', {}, 'Tell everyone'), h('div', { class: 'line' }, say, btn('Send', send, 'small'))),
      h('div', { class: 'panel' }, h('h2', {}, 'Time'), grid([['Sunrise', 'time set sunrise'], ['Day', 'time set day'], ['Sunset', 'time set sunset'], ['Night', 'time set night']])),
      h('div', { class: 'panel' }, h('h2', {}, 'Weather'), grid([['Sunny', 'weather clear'], ['Rain', 'weather rain'], ['Thunder', 'weather thunder']])),
      h('div', { class: 'panel' }, h('h2', {}, 'Difficulty right now'), grid([['Peaceful', 'difficulty peaceful'], ['Easy', 'difficulty easy'], ['Normal', 'difficulty normal'], ['Hard', 'difficulty hard']]), h('p', { class: 'dim', style: 'margin-top:8px' }, 'To keep it after a restart, change it in Settings too.')),
      h('div', { class: 'panel' }, h('h2', {}, 'World rules'), RULES.map(([k, l]) => h('div', { class: 'opt' }, h('span', {}, l), h('div', { class: 'two' }, ['true', 'false'].map(v => btn(v === 'true' ? 'On' : 'Off', run(async () => { await api('command', { id: s.id, text: `gamerule ${k} ${v}` }); await refresh(); drawTab(); }), 'small', { 'aria-label': `${l}: ${v === 'true' ? 'on' : 'off'}`, 'aria-pressed': String(s.rules[k] === v) })))))));
  },

  async addons(s) {
    await details(s); if (where.tab !== 'addons') return; const off = live(s), kind = { behavior: 'Changes how things work', resource: 'Changes how things look' };
    put(banner(s), h('div', { class: 'panel' }, h('h2', {}, 'Add-ons for ' + s.world), h('p', { class: 'dim' }, 'Add-ons change the game with new blocks, creatures, looks or stories.'), off ? h('p', { class: 'warn' }, 'Stop the server to change add-ons.') : null,
      h('div', { class: 'line' }, upload('Add a .mcpack or .mcaddon File…', '.mcpack,.mcaddon,.zip', 'pack', s, 'Add-on installed and turned on', off)),
      D.packs.map(p => h('div', { class: 'opt' }, h('div', {}, h('div', { class: 'name' }, p.name), h('div', { class: 'sub' }, p.about || kind[p.kind])), h('div', { class: 'line' }, h('div', { class: 'two grow' }, [true, false].map(v => btn(v ? 'On' : 'Off', run(async () => { await api('pack', { id: s.id, world: p.uuid, do: 'switch', on: v }); drawTab(); }), 'small', { disabled: off, 'aria-label': `${p.name}: ${v ? 'on' : 'off'}`, 'aria-pressed': String(p.on === v) }))),
        p.mine ? btn('Remove', () => sure('Remove this add-on?', `${p.name} will be deleted from this server.`, 'Remove', 'danger', async () => { await api('pack', { id: s.id, world: p.uuid, do: 'remove' }); drawTab(); }), 'small', { disabled: off }) : null))),
      D.packs.length ? null : h('p', { class: 'dim', style: 'margin-top:12px' }, 'No add-ons yet.')),
      h('p', { class: 'dim', style: 'padding:0 4px' }, 'Only add files a grown-up trusts. To force everyone to use the looks, turn on “Must use this server’s textures” in Settings.'));
  },

  async settings(s) {
    await details(s); if (where.tab !== 'settings') return; C = {}; where.group = where.group || 'look';
    const groups = [['look', 'Name & Icon'], ['game', 'Game'], ['players', 'Players'], ['speed', 'Speed'], ['network', 'Network'], ['fair', 'Fair Play'], ['expert', 'Expert']].filter(g => may('parent') || ['look', 'game', 'speed'].includes(g[0]));
    const nav = h('div', { class: 'line', style: 'margin-bottom:12px' }, groups.map(([id, n]) => btn(n, () => { const f = () => { where.group = id; drawTab(); }; Object.keys(C).length ? sure('Leave without saving?', 'The settings you changed on this page will be lost.', 'Don’t Save', 'danger', f) : f(); }, 'small', { 'aria-pressed': String(where.group === id) })));
    if (where.group === 'look') {
      let pick = s.icon, custom = null; const n = h('input', { class: 'field name-in wide', id: 'nm', value: s.name, maxLength: 40 }), box = h('div');
      const old = s.icon === 'picture' ? h('img', { alt: '', src: `${base()}icon/${s.id}?v=${s.picture}` }) : null;
      const drawIcons = () => box.replaceChildren(iconPicker(pick, custom ? copyCanvas(custom) : old, (i, c) => { pick = i; custom = c; drawIcons(); })); drawIcons();
      return put(banner(s), nav, h('div', { class: 'panel' }, h('label', { htmlFor: 'nm' }, 'Name'), n), h('div', { class: 'panel' }, h('h2', {}, 'Icon'), box),
        h('div', { class: 'line', style: 'margin-bottom:12px' }, btn('Save', run(async () => { const c = custom || (pick !== 'picture' && pick !== s.icon ? icon(pick, 256) : null); await api('look', { id: s.id, name: n.value, icon: pick, png: c ? pngOf(c) : '' }); await refresh(); draw(); toast('Saved'); }), 'go')),
        !may('parent') ? null : h('div', { class: 'panel' }, h('h2', {}, 'This server'), HOST ? null : h('p', { class: 'dim pathtext' }, s.dir), h('div', { class: 'line' }, HOST ? null : btn('Put an Icon on the Desktop', run(async () => { await api('shortcut', { id: s.id }); toast('Double-click the new desktop icon to start this server'); }), 'small'), HOST ? null : btn('Open Folder', run(() => api('open', { id: s.id })), 'small'),
          btn(s.added ? 'Take Off This List' : 'Delete Server', () => sure(s.added ? `Take ${s.name} off the list?` : `Delete ${s.name}?`, s.added ? 'Its folder and world stay where they are.' : 'The server moves to the “Deleted Servers” folder, so a grown-up can still bring it back.', s.added ? 'Take Off' : 'Delete', 'danger', async () => { await api('delete', { id: s.id }); await refresh(); go('list'); }), 'danger small', { disabled: live(s) }))));
    }
    const fs = [...FIELDS.filter(f => f.group === where.group), ...(where.group === 'expert' ? D.extra : [])], save = btn('Save', run(async () => { await api('settings', { id: s.id, values: C }); await refresh(); draw(); toast(server().state === 'running' ? 'Saved. Restart the server to use it.' : 'Saved'); }), 'go', { disabled: true });
    const change = (f, v) => { v === D.values[f.key] ? delete C[f.key] : C[f.key] = v; save.disabled = !Object.keys(C).length; };
    const control = f => {
      const id = 'f-' + f.key, v = D.values[f.key];
      if (f.type === 'bool') { const two = h('div', { class: 'two', role: 'group', 'aria-labelledby': id }), d = cur => two.replaceChildren(...['true', 'false'].map(x => btn(x === 'true' ? 'On' : 'Off', () => { change(f, x); d(x); }, 'small', { 'aria-pressed': String(cur === x) }))); d(v); return two; }
      if (f.type === 'choice') { const o = f.options.some(x => x[0] === v) ? f.options : [[v, v], ...f.options]; return h('select', { class: 'field', 'aria-labelledby': id, onchange: e => change(f, e.target.value) }, o.map(([x, l]) => h('option', { value: x, selected: x === v }, l))); }
      return h('input', { class: 'field', 'aria-labelledby': id, value: v, spellcheck: false, ...(f.type === 'int' ? { type: 'number', min: f.min, max: f.max } : {}), oninput: e => change(f, e.target.value.trim()) });
    };
    put(banner(s), nav, where.group === 'expert' ? h('div', { class: 'banner' }, 'These are for add-on makers and experts. The server works best if you leave them alone.') : null,
      h('div', { class: 'panel' }, fs.map(f => h('div', { class: 'opt' }, h('div', {}, h('div', { id: 'f-' + f.key }, f.label), f.help ? h('div', { class: 'sub' }, f.help) : null), control(f)))), h('div', { class: 'line' }, save));
  },

  console(s) {
    const log = h('div', { class: 'log', tabIndex: 0, 'aria-label': 'Server messages' }), box = h('input', { class: 'field grow', placeholder: 'Type a command, like: list', 'aria-label': 'Command', spellcheck: false, autocomplete: 'off' });
    const send = run(async () => { if (!box.value.trim()) return; const t = box.value; box.value = ''; log.append('> ' + t + '\n'); await api('command', { id: s.id, text: t }); });
    box.addEventListener('keydown', e => { if (e.key === 'Enter') send(); });
    put(banner(s), h('p', { class: 'dim', style: 'margin-bottom:8px' }, 'This is what the server says. Commands typed here go straight to it.'), log, h('div', { class: 'line', style: 'margin-top:10px' }, box, btn('Send', send, 'small')));
    let seq = 0, busy = false;
    const pull = async () => {
      if (!log.isConnected) return clearInterval(t); if (busy) return; busy = true;
      try { const j = await api(`log/${s.id}?after=${seq}`); if (j.seq < seq) log.textContent = ''; if (j.lines.length) { const end = log.scrollTop + log.clientHeight > log.scrollHeight - 30; log.append(j.lines.join('\n') + '\n'); while (log.childNodes.length > 1500) log.firstChild.remove(); if (end) log.scrollTop = log.scrollHeight; } seq = j.seq; } catch { } busy = false;
    };
    const t = setInterval(pull, 800); pull();
  },
};
function newWorld(s) {
  const n = h('input', { class: 'field wide', id: 'wn', maxLength: 40 }), sd = h('input', { class: 'field wide', id: 'ws', maxLength: 60 });
  dialog('New World', h('div', {}, h('label', { htmlFor: 'wn' }, 'Name'), n), h('div', {}, h('label', { htmlFor: 'ws' }, 'Seed (you can leave this empty)'), sd), h('p', { class: 'dim' }, 'Your other worlds stay on this server.'),
    h('div', { class: 'choices' }, btn('Make It', run(async () => { await api('world', { id: s.id, do: 'new', name: n.value, seed: sd.value }); closeDialog(); await refresh(); draw(); toast('Choose Start to build the new world'); }), 'go'), cancel()));
}
async function copyWorld(s) {
  const src = await api('sources'); let cur = '';
  const box = h('div', { class: 'body', style: 'max-height:46vh' }), ok = btn('Copy It', run(async () => { const from = cur.startsWith('pc') ? 'pc' : 'backup'; await api('world', { id: s.id, do: 'import', from, world: cur.slice(from.length) }); if (await follow('Copying the World')) toast('World added'); }), 'go', { disabled: true });
  const d = () => { box.replaceChildren(...sourcePicker(src, cur, (f, id) => { cur = f + id; ok.disabled = false; d(); }).filter(x => x)); }; d();
  dialog('Copy One of My Worlds', box, h('div', { class: 'choices' }, ok, cancel()));
}
function upload(label, accept, kind, s, msg, disabled) {
  const f = h('input', { type: 'file', accept, onchange: run(async () => {
    const x = f.files[0]; if (!x) return; f.value = ''; toast('Adding ' + x.name + '…');
    const r = await fetch(`${base()}upload/${kind}/${s ? s.id : '-'}?name=${encodeURIComponent(x.name)}`, { method: 'POST', body: x }), j = await r.json(); if (!r.ok) throw new Error(j.error);
    await refresh(); draw(); toast(msg);
  }) });
  return h('span', {}, btn(label, () => f.click(), 'small', { disabled }), f);
}

// ------------------------------------------------------------ settings
function appSettings() {
  const s = S.settings, put = async p => { await api('app-settings', { settings: { ...s, ...p } }); await refresh(); draw(); toast('Saved'); };
  const onOff = (k, l, help) => h('div', { class: 'opt' }, h('div', {}, l, h('div', { class: 'sub' }, help)), h('div', { class: 'two' }, [true, false].map(v => btn(v ? 'On' : 'Off', run(() => put({ [k]: v })), 'small', { 'aria-label': `${l}: ${v ? 'on' : 'off'}`, 'aria-pressed': String(s[k] === v) }))));
  const addOld = run(async () => { if (!S.settings.agreed) return agree(addOld); const { path } = await api('pick-folder', { title: 'Choose the folder with bedrock_server.exe' }); if (!path) return; const { id } = await api('add-existing', { path }); await refresh(); go('server', { id, tab: 'play' }); toast('Server added'); });
  shell('Settings', null, [
    h('div', { class: 'panel' }, onOff('autoUpdate', 'Update servers by themselves', 'Players’ games update by themselves, so servers need to as well. Happens when you choose Start.'), onOff('autoBackup', 'Back up before starting', 'Saves a copy of the world each time you choose Start, if it changed.'),
      h('div', { class: 'opt' }, h('div', { id: 'kp' }, 'Automatic backups to keep', h('div', { class: 'sub' }, 'For each world. Backups you make yourself are never removed.')), h('select', { class: 'field', 'aria-labelledby': 'kp', onchange: run(e => put({ keep: +e.target.value })) }, [...new Set([3, 5, 10, 20, 50, s.keep])].sort((a, b) => a - b).map(n => h('option', { value: n, selected: n === s.keep }, 'Newest ' + n))))),
    h('div', { class: 'panel' }, h('h2', {}, 'Folders'), h('p', { class: 'dim pathtext' }, 'New servers: ' + s.folder), h('p', { class: 'dim pathtext' }, 'Backups: ' + S.backupDir), h('div', { class: 'line' }, btn('Change Server Folder…', run(async () => { const { path } = await api('pick-folder', { title: 'Choose where new servers are kept', path: s.folder }); if (path) await put({ folder: path }); }), 'small'), btn('Open Backups', run(() => api('open-backups', {})), 'small')),
      h('p', { class: 'dim' }, 'Backups share World Saver’s folder, so both apps can use them.')),
    h('div', { class: 'panel' }, h('h2', {}, 'Already have a server?'), h('p', { class: 'dim' }, 'Add its folder, the one with bedrock_server.exe in it. It stays where it is. World Builder brings it up to date when you first choose Start.'), h('div', { class: 'line' }, btn('Add My Server…', addOld, 'small'))),
    h('div', { class: 'panel' }, h('h2', {}, 'Download not working?'), h('p', { class: 'dim' }, 'A grown-up can get the Windows server from minecraft.net and open the zip here.'), h('div', { class: 'line' }, btn('Go to minecraft.net', run(() => pc('link', { name: 'download' })), 'small'), upload('Open Server Zip…', '.zip', 'server', null, 'Got it! Now make or update your server'))),
    h('div', { class: 'panel' }, h('h2', {}, 'This app'), h('div', { class: 'line' }, btn(S.installed ? 'Reinstall' : 'Install on This PC', run(async () => { await pc('install', {}); await refresh(); draw(); toast('Installed. Look for World Builder in the Start menu.'); }), 'small'), h('span', { class: 'dim grow' }, S.installed ? 'Installed. Remove it from Windows Settings > Apps.' : 'Adds World Builder to the Start menu and desktop.'))),
    h('p', { class: 'dim', style: 'padding:4px' }, 'Not an official Minecraft product. Not approved by or associated with Mojang or Microsoft.')], btn('Back', () => go('home')));
}

// ------------------------------------------------------------ remote servers
function hostsPage() {
  const box = h('div', {}, h('p', { class: 'dim' }, 'Loading…'));
  shell('Remote Servers', null, box, [btn('Connect to a Server', connect, 'go'), btn('Back', () => go('home'))]);
  run(async () => {
    const l = await pc('hosts'); if (where.page !== 'hosts') return;
    box.replaceChildren(...(l.length ? l.map(x => h('div', { class: 'srow' },
      h('button', { type: 'button', class: 'open', onclick: run(() => openHost(x)) }, Object.assign(icon('rocket'), { className: 'pic' }), h('span', { class: 'grow' }, h('div', { class: 'name' }, x.name), h('div', { class: 'sub' }, x.address), h('div', { class: 'sub' }, 'Signed in as ' + x.user))),
      btn('More…', () => hostMore(x)), btn('Open', run(() => openHost(x)), 'go'))) :
      [h('div', { class: 'empty' }, h('p', {}, 'A remote server runs on another computer in your home, so it can stay on when this PC is off.'), h('p', { class: 'dim' }, 'A grown-up sets it up once with Docker. Then connect to it here with a username and password.'))]));
  })();
}
async function openHost(x) {
  const old = S; HOST = x;
  try { toast('Connecting…'); await refresh(); toastEl.className = ''; go('list'); }
  catch (e) { HOST = null; S = old; if (e.code === 401) return signIn(x); throw e; }
}
const hostMore = x => dialog(x.name, h('p', {}, `Address: ${x.address}`), h('p', {}, `Security code: ${x.code}`), h('div', { class: 'choices' },
  btn('Sign In as Someone Else', () => signIn(x)), btn('Remove from This List', () => sure(`Remove ${x.name}?`, 'The remote server and its worlds stay as they are. You can connect again any time.', 'Remove', 'danger', async () => { await pc('hosts/forget', { id: x.id }); draw(); }), 'danger'), cancel('Close')));
const input = (id, label, more = {}) => { const e = h('input', { class: 'field wide', id, spellcheck: false, autocomplete: 'off', ...more }); return [h('div', {}, h('label', { htmlFor: id }, label), e), e]; };
const formKeys = (ok, ...e) => e.forEach(x => x.addEventListener('keydown', k => { if (k.key === 'Enter') ok.click(); }));
// Shows problems inside the dialog, so what was typed stays there.
function dialogForm(title, parts, label, f) {
  const msg = h('p', { class: 'bad', role: 'alert' }), ok = btn(label, async () => { ok.disabled = true; msg.textContent = ''; try { await f(); } catch (e) { msg.textContent = e.message; } ok.disabled = false; }, 'go');
  dialog(title, ...parts, msg, h('div', { class: 'choices' }, ok, cancel())); return ok;
}
function connect() {
  const [n, nm] = input('hn', 'What do you want to call it?', { placeholder: 'Basement Server', maxLength: 40 }), [a, ad] = input('ha', 'Address of the Docker server', { placeholder: '192.168.1.50' });
  const ok = dialogForm('Connect to a Server', [n, a], 'Next', async () => {
    const x = await pc('hosts/look', { path: ad.value });
    const known = (await pc('hosts')).find(k => k.address === x.address);
    if (known) { if (known.code !== x.code) throw new Error('This isn’t the same remote server as before. If you set it up again on purpose, remove it from the list and connect again.'); return signIn(known); }
    dialog('Is this your server?', h('p', {}, 'Its security code is'), h('p', { class: 'addr', style: 'text-align:center' }, x.code), h('p', {}, 'It should match the code shown when the container was set up. It’s also in the container’s log.'),
      h('div', { class: 'choices' }, btn('Yes, It Matches', () => signIn({ name: nm.value.trim() || x.address.replace(/:\d+$/, ''), fresh: x }), 'go'), cancel('No, Stop')));
  });
  formKeys(ok, nm, ad);
}
function signIn(x) {
  const [a, u] = input('hu', 'Username', { value: x.user || '', maxLength: 32 }), [b, p] = input('hp', 'Password', { type: 'password', maxLength: 200 });
  const ok = dialogForm('Sign In to ' + x.name, [a, b], 'Sign In', async () => {
    const { id } = await pc('hosts/login', x.fresh ? { title: x.name, path: x.fresh.address, value: x.fresh.pin, name: u.value, password: p.value } : { id: x.id, name: u.value, password: p.value });
    const l = await pc('hosts'); closeDialog(); await openHost(l.find(k => k.id === id));
  });
  formKeys(ok, u, p); if (x.user) p.focus();
  if (HOST) layer.querySelector('[data-esc]').addEventListener('click', () => leave('hosts')); // can't stay without a sign-in
}
function hostSettings() {
  const s = S.settings, put = async p => { await api('app-settings', { settings: { ...s, ...p } }); await refresh(); draw(); toast('Saved'); };
  const onOff = (k, l, help) => h('div', { class: 'opt' }, h('div', {}, l, h('div', { class: 'sub' }, help)), h('div', { class: 'two' }, [true, false].map(v => btn(v ? 'On' : 'Off', run(() => put({ [k]: v })), 'small', { 'aria-label': `${l}: ${v ? 'on' : 'off'}`, 'aria-pressed': String(s[k] === v) }))));
  shell(HOST.name + ' Settings', null, [
    h('div', { class: 'panel' }, onOff('autoUpdate', 'Update servers by themselves', 'When you choose Start, and while a server is on but nobody is playing.'), onOff('autoBackup', 'Back up by itself', 'Before each start, and once a day while a server is on.'),
      h('div', { class: 'opt' }, h('div', { id: 'kp' }, 'Automatic backups to keep', h('div', { class: 'sub' }, 'For each world. Backups you make yourself are never removed.')), h('select', { class: 'field', 'aria-labelledby': 'kp', onchange: run(e => put({ keep: +e.target.value })) }, [...new Set([3, 5, 10, 20, 50, s.keep])].sort((a, b) => a - b).map(n => h('option', { value: n, selected: n === s.keep }, 'Newest ' + n))))),
    h('div', { class: 'panel' }, h('h2', {}, 'Download not working?'), h('p', { class: 'dim' }, 'Get the Ubuntu server from minecraft.net and open the zip here.'), h('div', { class: 'line' }, btn('Go to minecraft.net', run(() => pc('link', { name: 'download' })), 'small'), upload('Open Server Zip…', '.zip', 'server', null, 'Got it! Now make or update your server'))),
    h('div', { class: 'panel' }, h('h2', {}, 'About'), h('p', {}, `World Builder Remote ${S.version}`), h('p', { class: 'dim' }, `${HOST.address} · security code ${HOST.code}`))], btn('Back', back));
}
function loginsPage() {
  const box = h('div', {});
  shell('Logins', null, box, [btn('Add a Login', () => editLogin(), 'go'), btn('Back', back)]);
  run(async () => {
    const l = await api('logins'); if (where.page !== 'logins') return;
    const about = (n, t) => h('p', { style: 'margin-top:6px' }, h('span', { class: 'warn' }, n + ': '), t);
    box.replaceChildren(h('div', { class: 'panel' }, l.map(x => h('div', { class: 'opt' }, h('div', { class: 'name' }, x.name, x.name === S.me.name ? h('span', { class: 'dim' }, ' (you)') : ''),
      h('div', {}, h('select', { class: 'field', 'aria-label': 'What ' + x.name + ' may do', disabled: x.name === S.me.name, onchange: run(async e => { try { await api('logins', { do: 'role', name: x.name, level: e.target.value }); toast('Saved'); } finally { loginsPage(); } }) }, ROLES.map(([v, t]) => h('option', { value: v, selected: v === x.role }, t))),
        h('div', { class: 'line', style: 'margin-top:6px' }, btn('Password', () => editLogin(x), 'small'), x.name === S.me.name ? null : btn('Remove', () => sure(`Remove ${x.name}?`, 'They are signed out and can’t sign in any more. Servers and worlds stay.', 'Remove', 'danger', async () => { await api('logins', { do: 'remove', name: x.name }); loginsPage(); }), 'danger small')))))),
      h('div', { class: 'panel' }, h('h2', {}, 'What each login may do'), about('Kid', 'start, stop and update servers, save backups, use Magic, and help players.'), about('Kid who can build', 'also make servers, change game and speed settings, worlds and add-ons, and send players away.'), about('Parent', 'everything, including invites, logins, network settings and deleting.')));
  })();
}
function editLogin(x) {
  const [a, u] = input('lu', 'Username', { maxLength: 32 }), [b, p] = input('lp', 'Password (at least 8 characters)', { type: 'password', maxLength: 200, autocomplete: 'new-password' }), role = h('select', { class: 'field wide', id: 'lr' }, ROLES.map(([v, t]) => h('option', { value: v }, t)));
  const ok = dialogForm(x ? 'New Password for ' + x.name : 'Add a Login', x ? [b, h('p', {}, 'They have to sign in again everywhere.')] : [a, b, h('div', {}, h('label', { htmlFor: 'lr' }, 'This person is a'), role)], 'Save', async () => {
    if (!x && (await api('logins')).some(k => k.name.toLowerCase() === u.value.trim().toLowerCase())) throw new Error('That username is already used.');
    await api('logins', { do: 'set', name: x ? x.name : u.value, password: p.value, level: x ? x.role : role.value }); closeDialog(); toast('Saved');
    if (x && x.name === S.me.name) return signIn(HOST); loginsPage();
  });
  formKeys(ok, u, p);
}

// ------------------------------------------------------------ start
const keyOf = () => JSON.stringify(where.page === 'server' ? server() : [S.me, S.servers.map(s => [s.id, s.state, s.players.length, s.name, s.update])]);
async function poll() {
  const h0 = HOST;
  try {
    await refresh();
    const key = keyOf();
    if (key !== last && !layer.firstChild) {
      if (where.page === 'home' || where.page === 'list') draw();
      else if (where.page === 'server') { if (!server()) return go('list'); drawHead(); const typing = document.activeElement && document.activeElement.matches('#tab input,#tab select'); if (['play', 'players', 'magic'].includes(where.tab) && !typing) drawTab(); }
    }
    last = key;
    // A desktop shortcut can start a server while the window is already open.
    if (S.job.state === 'running' && !layer.firstChild) { if (S.servers.some(s => s.id === S.job.result)) return; follow('World Builder'); }
  } catch (e) {
    if (!HOST || HOST !== h0 || layer.firstChild) return;
    if (e.code === 401) return signIn(HOST);
    if (++missed > 2) dialog(`${HOST.name} isn’t answering`, h('p', {}, e.message), h('div', { class: 'choices' }, btn('Try Again', run(async () => { await refresh(); closeDialog(); draw(); }), 'go'), btn('Back', () => { closeDialog(); leave('hosts'); }, '', { 'data-esc': '1' })));
  }
}
(async () => {
  Sky.show(true); app.replaceChildren(h('div', { class: 'home' }, h('h1', { class: 'logo' }, 'World Builder')));
  try { [FIELDS] = await Promise.all([api('fields'), refresh()]); draw(); } catch (e) { app.replaceChildren(h('div', { class: 'home' }, h('p', { class: 'slot' }, e.message))); return; }
  setInterval(poll, 1500);
})();
