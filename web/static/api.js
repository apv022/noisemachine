// api.js: the browser's only route to the project. Every musical action goes
// through act(uiId, command, args), which posts to the same versioned command
// layer the CLI uses (POST /api/v1/exec). Read-only lookups use query().
// tests/uicoverage checks every act() call against the command manifest.

const TOKEN = document.querySelector('meta[name="nm-token"]').content;
const CLIENT_ID = sessionStorage.getItem('nm-client') || ('ui' + Math.random().toString(36).slice(2, 10));
sessionStorage.setItem('nm-client', CLIENT_ID);

export const api = {
  token: TOKEN,
  client: CLIENT_ID,
  revision: 0,
  manifest: null,
  onJob: () => {},
  onBusy: () => {},
};

// Every UI action is logged here (control id, command, ok) so browser tests can
// report which controls they really exercised. It never leaves the page.
const actLog = [];
globalThis.__nmActs = actLog;
function logAct(ui, command, ok) { if (ui) actLog.push([ui, command, ok]); }

let busy = 0;
function setBusy(d) { busy += d; api.onBusy(busy); }

export class CommandError extends Error {
  constructor(resp) {
    const e = (resp && resp.error) || { code: 'network', message: 'no response' };
    super(e.message + (e.hint ? ` (${e.hint})` : ''));
    this.code = e.code; this.hint = e.hint; this.param = e.param; this.resp = resp;
  }
}

async function post(path, body, contentType = 'application/json') {
  const r = await fetch(path, {
    method: 'POST',
    headers: { 'Content-Type': contentType, 'X-NM-Token': TOKEN },
    body: contentType === 'application/json' ? JSON.stringify(body) : body,
    credentials: 'same-origin',
  });
  let j = null;
  try { j = await r.json(); } catch (_) { /* non-JSON */ }
  return j || { ok: false, error: { code: 'http_' + r.status, message: r.statusText || 'request failed' } };
}

export async function getJSON(path) {
  const r = await fetch(path, { headers: { 'X-NM-Token': TOKEN }, credentials: 'same-origin' });
  if (!r.ok) throw new Error(`${path}: ${r.status}`);
  return r.json();
}

export function fileURL(rel, download) {
  return `/api/v1/file?path=${encodeURIComponent(rel)}&token=${encodeURIComponent(TOKEN)}${download ? '&download=1' : ''}`;
}

function cmdInfo(name) {
  return api.manifest && api.manifest.commands.find(c => c.name === name);
}

async function exec(command, args, opts = {}) {
  const info = cmdInfo(command);
  const req = { command, args: args || {}, client: CLIENT_ID };
  if (opts.dryRun) req.dryRun = true;
  if (info && info.mutates && opts.checkRevision !== false && api.revision) req.expectRevision = api.revision;
  const long = info && info.long;
  if (long && !opts.dryRun) req.async = true;
  setBusy(1);
  try {
    let resp = opts.socket && command === 'live.control' ? await opts.socket.request(req) : await post('/api/v1/exec', req);
    if (resp.ok && resp.job && long) resp = await waitJob(resp.job.id, opts.signal);
    logAct(opts.ui, command, !!resp.ok);
    if (!resp.ok) throw new CommandError(resp);
    if (typeof resp.revision === 'number' && resp.revision > api.revision) api.revision = resp.revision;
    return resp;
  } finally { setBusy(-1); }
}

const jobWaiters = new Map();
export function jobEvent(info) {
  api.onJob(info);
  const w = jobWaiters.get(info.id);
  if (w && info.status !== 'running') w();
}

async function waitJob(id, signal) {
  for (;;) {
    if (signal && signal.aborted) {
      await post('/api/v1/exec', { command: 'job.cancel', args: { id }, client: CLIENT_ID });
    }
    const r = await post('/api/v1/exec', { command: 'job.status', args: { id }, client: CLIENT_ID });
    if (!r.ok) return r;
    const info = r.result;
    api.onJob(info);
    if (info.status !== 'running') {
      return info.response || { ok: false, error: { code: info.status, message: info.message || info.status } };
    }
    await new Promise(res => {
      const t = setTimeout(res, 250);
      jobWaiters.set(id, () => { clearTimeout(t); res(); });
    });
    jobWaiters.delete(id);
  }
}

// act runs a user action. uiId names the control ("pianoroll:octave"); it is
// recorded so the UI<->CLI coverage matrix can be checked statically.
export function act(uiId, command, args, opts) {
  return exec(command, args, { ...opts, ui: uiId });
}

// query runs a read-only command (state, lists, job status). uiId names the
// control that asked, or '' for internal refreshes.
export function query(uiId, command, args) {
  const info = cmdInfo(command);
  if (info && info.mutates) throw new Error(`query() used for mutating command ${command}`);
  return exec(command, args, { checkRevision: false, ui: uiId });
}

// upload sends a WAV or MIDI file; the server imports it with asset.import or
// midi.import through the same command layer.
export async function upload(uiId, kind, file, name, origin) {
  const q = new URLSearchParams({ kind, name: name || '', client: CLIENT_ID });
  if (origin) q.set('origin', origin);
  if (api.revision) q.set('expectRevision', String(api.revision));
  setBusy(1);
  try {
    const resp = await post('/api/v1/upload?' + q.toString(), file, 'application/octet-stream');
    logAct(uiId, kind === 'midi' ? 'midi.import' : kind === 'nam' ? 'file.import' : kind === 'bank' ? 'sampler.import' : kind === 'fm' ? 'fm.import' : kind === 'cover' ? 'tags.cover' : 'asset.import', !!resp.ok);
    if (!resp.ok) throw new CommandError(resp);
    if (resp.revision > api.revision) api.revision = resp.revision;
    return resp;
  } finally { setBusy(-1); }
}

export function reportClient(st) {
  return post('/api/v1/client', { id: CLIENT_ID, label: 'browser', ...st }).catch(() => {});
}

export function connectEvents(handlers) {
  let es;
  let retry = 500;
  const open = () => {
    es = new EventSource(`/api/v1/events?token=${encodeURIComponent(TOKEN)}&client=${encodeURIComponent(CLIENT_ID)}`);
    es.addEventListener('hello', e => { retry = 500; handlers.hello && handlers.hello(JSON.parse(e.data)); });
    es.addEventListener('state', e => handlers.state && handlers.state(JSON.parse(e.data)));
    es.addEventListener('job', e => jobEvent(JSON.parse(e.data).data));
    es.addEventListener('playback', e => handlers.playback && handlers.playback(JSON.parse(e.data)));
    es.onerror = () => {
      handlers.down && handlers.down();
      es.close();
      setTimeout(open, retry);
      retry = Math.min(retry * 2, 8000);
    };
  };
  open();
  return () => es && es.close();
}

export async function loadManifest() {
  api.manifest = await getJSON('/api/v1/capabilities');
  return api.manifest;
}

export function enumOf(command, param) {
  const c = cmdInfo(command);
  const p = c && (c.params || []).find(x => x.name === param);
  return (p && p.enum) || [];
}

// Project discovery runs before there is an editor or a project revision.
export async function projectRequest(action, folder, name) {
  const result = await post('/api/v1/projects', {action, folder, name});
  if (result.error) throw Error(result.error.message || result.error);
  return result;
}

// The live socket carries meters and the native transport position.
export function liveUpdates() {
  const url = new URL('/api/v1/live', location.href);
  url.protocol = location.protocol === 'https:' ? 'wss:' : 'ws:';
  url.searchParams.set('token', TOKEN);
  const ws = new WebSocket(url);
  const pending = [];
  ws.request = req => new Promise((resolve, reject) => {
    ws.send(JSON.stringify(req));
    pending.push({ resolve, reject });
  });
  ws.addEventListener('message', event => {
    const data = JSON.parse(event.data);
    if (data.command) pending.shift()?.resolve(data);
  });
  ws.addEventListener('close', () => {
    for (const p of pending.splice(0)) p.reject(new Error('Live connection lost'));
  });
  return ws;
}
