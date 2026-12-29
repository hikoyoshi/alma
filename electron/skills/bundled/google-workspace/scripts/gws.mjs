#!/usr/bin/env node
/**
 * Alma Google Workspace CLI helper (calls local alma-server /api/google-workspace/*).
 * Zero external dependencies — uses Node 22 built-in fetch.
 */
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

let resolvedBase = '';

function candidateRuntimeFiles() {
  const home = os.homedir();
  const dirs = [];
  if (process.env.ALMA_DATA_DIR) dirs.push(process.env.ALMA_DATA_DIR);
  if (process.platform === 'win32') {
    if (process.env.APPDATA) dirs.push(path.join(process.env.APPDATA, 'alma'));
    if (process.env.LOCALAPPDATA) dirs.push(path.join(process.env.LOCALAPPDATA, 'alma'));
  } else if (process.platform === 'darwin') {
    dirs.push(path.join(home, 'Library', 'Application Support', 'alma'));
  } else {
    if (process.env.XDG_CONFIG_HOME) dirs.push(path.join(process.env.XDG_CONFIG_HOME, 'alma'));
    if (process.env.XDG_DATA_HOME) dirs.push(path.join(process.env.XDG_DATA_HOME, 'alma'));
    dirs.push(path.join(home, '.config', 'alma'));
    dirs.push(path.join(home, '.local', 'share', 'alma'));
  }
  return [...new Set(dirs)].map((d) => path.join(d, 'server-runtime.json'));
}

async function probeAlmaBase(baseUrl) {
  const ctrl = new AbortController();
  const timer = setTimeout(() => ctrl.abort(), 500);
  try {
    const res = await fetch(`${baseUrl}/api/google-workspace/status`, { signal: ctrl.signal });
    if (res.ok) return baseUrl;
  } catch {
    // try next candidate
  } finally {
    clearTimeout(timer);
  }
  return '';
}

async function resolveBase() {
  if (resolvedBase) return resolvedBase;
  const tried = [];
  const envUrl = (process.env.ALMA_API_URL || '').trim().replace(/\/+$/, '');
  if (envUrl) {
    tried.push(envUrl);
    if (await probeAlmaBase(envUrl)) {
      resolvedBase = envUrl;
      return resolvedBase;
    }
  }
  const envPort = (process.env.ALMA_PORT || process.env.API_SERVER_PORT || process.env.PORT || '').trim();
  if (envPort) {
    const u = `http://127.0.0.1:${envPort}`;
    tried.push(u);
    if (await probeAlmaBase(u)) {
      resolvedBase = u;
      return resolvedBase;
    }
  }
  for (const f of candidateRuntimeFiles()) {
    try {
      const parsed = JSON.parse(fs.readFileSync(f, 'utf8'));
      const u = (parsed.baseUrl || (parsed.port ? `http://127.0.0.1:${parsed.port}` : '')).replace(/\/+$/, '');
      if (u && !tried.includes(u)) {
        tried.push(u);
        if (await probeAlmaBase(u)) {
          resolvedBase = u;
          return resolvedBase;
        }
      }
    } catch {
      // ignore missing/stale runtime file
    }
  }
  // Probe default loopback range 23001..23015 in parallel.
  const range = [];
  for (let p = 23001; p <= 23015; p++) {
    const u = `http://127.0.0.1:${p}`;
    if (!tried.includes(u)) range.push(u);
  }
  const results = await Promise.all(range.map((u) => probeAlmaBase(u)));
  const hit = results.find(Boolean);
  if (hit) {
    resolvedBase = hit;
    return resolvedBase;
  }
  throw new Error(
    `Could not reach Alma local API (tried ${tried.concat(range.slice(0, 3)).join(', ')}, ...). ` +
      'Make sure Alma is running (via `pnpm dev` / alma-server) or set ALMA_API_URL.'
  );
}

function parseArgs(argv) {
  const pos = [];
  const flags = {};
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    if (a.startsWith('--')) {
      const k = a.slice(2);
      const next = argv[i + 1];
      if (next !== undefined && !next.startsWith('--')) {
        flags[k] = next;
        i++;
      } else {
        flags[k] = 'true';
      }
    } else {
      pos.push(a);
    }
  }
  return { pos, flags };
}

async function api(method, endpoint, body) {
  const base = await resolveBase();
  const opts = { method, headers: {} };
  if (body !== undefined) {
    opts.headers['Content-Type'] = 'application/json';
    opts.body = JSON.stringify(body);
  }
  const res = await fetch(`${base}${endpoint}`, opts);
  const text = await res.text();
  if (!res.ok) {
    throw new Error(`HTTP ${res.status}: ${text}`);
  }
  try {
    return JSON.parse(text);
  } catch {
    return text;
  }
}

function unescapeNewlines(s) {
  return typeof s === 'string' ? s.replace(/\\n/g, '\n') : s;
}

async function main() {
  const { pos, flags } = parseArgs(process.argv.slice(2));
  const [group, cmd, arg1] = pos;

  if (!group || group === 'help') {
    console.log('Usage: node gws.mjs <status|mode|services|import-json|config|auth-start|gmail|drive|docs|sheets|calendar> <command> [args] [--flags]');
    return;
  }

  if (group === 'status') {
    console.log(JSON.stringify(await api('GET', '/api/google-workspace/status'), null, 2));
    return;
  }

  if (group === 'mode') {
    // e.g. node gws.mjs mode browser --signed-in true   OR   node gws.mjs mode oauth
    const body = {};
    if (cmd) body.authMode = cmd;
    if (flags['signed-in'] !== undefined) {
      body.browserSignedIn = flags['signed-in'] === 'true' || flags['signed-in'] === '1';
    }
    console.log(JSON.stringify(await api('POST', '/api/google-workspace/mode', body), null, 2));
    return;
  }

  if (group === 'services') {
    // e.g. node gws.mjs services gmail,calendar   OR   node gws.mjs services --set gmail,drive
    const raw = flags.set ?? cmd ?? '';
    const list = String(raw)
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);
    console.log(JSON.stringify(await api('POST', '/api/google-workspace/services', { services: list }), null, 2));
    return;
  }

  if (group === 'import-json') {
    const filePath = cmd || flags.file;
    if (!filePath) throw new Error('Path to client_secret_*.json is required');
    const rawJson = fs.readFileSync(filePath, 'utf8');
    const body = { rawJson };
    if (flags.redirect) body.redirectUri = flags.redirect;
    if (flags.services) {
      body.services = flags.services.split(',').map((s) => s.trim()).filter(Boolean);
    }
    console.log(JSON.stringify(await api('POST', '/api/google-workspace/import-json', body), null, 2));
    return;
  }

  if (group === 'config') {
    const body = {};
    if (flags['client-id']) body.clientId = flags['client-id'];
    if (flags['client-secret']) body.clientSecret = flags['client-secret'];
    if (flags.redirect) body.redirectUri = flags.redirect;
    if (flags.services) {
      body.services = flags.services.split(',').map((s) => s.trim()).filter(Boolean);
      body.servicesConfigured = true;
    }
    console.log(JSON.stringify(await api('POST', '/api/google-workspace/config', body), null, 2));
    return;
  }

  if (group === 'auth-start') {
    const body = {};
    if (flags.redirect) body.redirectUri = flags.redirect;
    if (flags.services) {
      body.services = flags.services.split(',').map((s) => s.trim()).filter(Boolean);
    }
    console.log(JSON.stringify(await api('POST', '/api/google-workspace/auth/start', body), null, 2));
    return;
  }

  if (group === 'gmail') {
    if (cmd === 'list') {
      const qs = new URLSearchParams();
      if (flags.q) qs.set('q', flags.q);
      if (flags.max) qs.set('maxResults', flags.max);
      if (flags.labels) qs.set('labelIds', flags.labels);
      console.log(JSON.stringify(await api('GET', `/api/google-workspace/gmail/messages?${qs}`), null, 2));
      return;
    }
    if (cmd === 'get') {
      if (!arg1) throw new Error('messageId is required');
      console.log(JSON.stringify(await api('GET', `/api/google-workspace/gmail/messages/${encodeURIComponent(arg1)}`), null, 2));
      return;
    }
    if (cmd === 'draft' || cmd === 'send') {
      const payload = {
        to: flags.to || '',
        cc: flags.cc || '',
        bcc: flags.bcc || '',
        subject: flags.subject || '',
        body: flags['body-file'] ? fs.readFileSync(flags['body-file'], 'utf8') : unescapeNewlines(flags.body || ''),
        threadId: flags.thread || '',
      };
      const ep = cmd === 'draft' ? '/api/google-workspace/gmail/drafts' : '/api/google-workspace/gmail/send';
      console.log(JSON.stringify(await api('POST', ep, payload), null, 2));
      return;
    }
    if (cmd === 'labels') {
      if (!arg1) throw new Error('messageId is required');
      const addLabelIds = flags.add ? flags.add.split(',').map((s) => s.trim()).filter(Boolean) : [];
      const removeLabelIds = flags.remove ? flags.remove.split(',').map((s) => s.trim()).filter(Boolean) : [];
      console.log(
        JSON.stringify(
          await api('POST', `/api/google-workspace/gmail/messages/${encodeURIComponent(arg1)}/labels`, {
            addLabelIds,
            removeLabelIds,
          }),
          null,
          2,
        ),
      );
      return;
    }
  }

  if (group === 'drive') {
    if (cmd === 'list') {
      const qs = new URLSearchParams();
      if (flags.q) qs.set('q', flags.q);
      if (flags.folder) qs.set('folderId', flags.folder);
      if (flags.max) qs.set('pageSize', flags.max);
      if (flags.page) qs.set('pageToken', flags.page);
      console.log(JSON.stringify(await api('GET', `/api/google-workspace/drive/files?${qs}`), null, 2));
      return;
    }
    if (cmd === 'get') {
      if (!arg1) throw new Error('fileId is required');
      console.log(JSON.stringify(await api('GET', `/api/google-workspace/drive/files/${encodeURIComponent(arg1)}`), null, 2));
      return;
    }
    if (cmd === 'export' || cmd === 'download') {
      if (!arg1) throw new Error('fileId is required');
      const qs = new URLSearchParams();
      if (flags.mime) qs.set('exportMime', flags.mime);
      const base = await resolveBase();
      const res = await fetch(`${base}/api/google-workspace/drive/files/${encodeURIComponent(arg1)}/content?${qs}`);
      if (!res.ok) throw new Error(`HTTP ${res.status}: ${await res.text()}`);
      const buf = Buffer.from(await res.arrayBuffer());
      if (flags.out) {
        fs.mkdirSync(path.dirname(path.resolve(flags.out)), { recursive: true });
        fs.writeFileSync(flags.out, buf);
        console.log(JSON.stringify({ ok: true, out: path.resolve(flags.out), bytes: buf.length, contentType: res.headers.get('content-type') }));
      } else {
        process.stdout.write(buf);
      }
      return;
    }
    if (cmd === 'mkdir') {
      if (!arg1) throw new Error('folder name is required');
      console.log(JSON.stringify(await api('POST', '/api/google-workspace/drive/folders', { name: arg1, parentId: flags.parent || '' }), null, 2));
      return;
    }
    if (cmd === 'upload') {
      if (!arg1) throw new Error('local file path is required');
      const raw = fs.readFileSync(arg1);
      const name = flags.name || path.basename(arg1);
      console.log(
        JSON.stringify(
          await api('POST', '/api/google-workspace/drive/upload', {
            name,
            mimeType: flags.mime || '',
            parentId: flags.parent || '',
            contentBase64: raw.toString('base64'),
          }),
          null,
          2,
        ),
      );
      return;
    }
  }

  if (group === 'docs') {
    if (cmd === 'get') {
      if (!arg1) throw new Error('documentId is required');
      console.log(JSON.stringify(await api('GET', `/api/google-workspace/docs/${encodeURIComponent(arg1)}`), null, 2));
      return;
    }
    if (cmd === 'create') {
      if (!arg1) throw new Error('title is required');
      const content = flags['content-file']
        ? fs.readFileSync(flags['content-file'], 'utf8')
        : unescapeNewlines(flags.content || '');
      console.log(JSON.stringify(await api('POST', '/api/google-workspace/docs', { title: arg1, content }), null, 2));
      return;
    }
    if (cmd === 'append') {
      if (!arg1) throw new Error('documentId is required');
      const text = flags['text-file']
        ? fs.readFileSync(flags['text-file'], 'utf8')
        : unescapeNewlines(flags.text || '');
      console.log(JSON.stringify(await api('POST', `/api/google-workspace/docs/${encodeURIComponent(arg1)}/append`, { text }), null, 2));
      return;
    }
  }

  if (group === 'sheets') {
    if (cmd === 'get') {
      if (!arg1) throw new Error('spreadsheetId is required');
      const qs = new URLSearchParams();
      if (flags.range) qs.set('range', flags.range);
      console.log(JSON.stringify(await api('GET', `/api/google-workspace/sheets/${encodeURIComponent(arg1)}?${qs}`), null, 2));
      return;
    }
    if (cmd === 'create') {
      if (!arg1) throw new Error('title is required');
      const sheets = flags.sheets ? flags.sheets.split(',').map((s) => s.trim()).filter(Boolean) : [];
      const values = flags.values ? JSON.parse(flags.values) : undefined;
      console.log(JSON.stringify(await api('POST', '/api/google-workspace/sheets', { title: arg1, sheets, values }), null, 2));
      return;
    }
    if (cmd === 'update' || cmd === 'append') {
      if (!arg1) throw new Error('spreadsheetId is required');
      const values = JSON.parse(flags.values || '[]');
      const payload = { range: flags.range || 'A1', values, valueInputOption: flags.option || 'USER_ENTERED' };
      const ep =
        cmd === 'update'
          ? `/api/google-workspace/sheets/${encodeURIComponent(arg1)}/values`
          : `/api/google-workspace/sheets/${encodeURIComponent(arg1)}/append`;
      console.log(JSON.stringify(await api(cmd === 'update' ? 'PUT' : 'POST', ep, payload), null, 2));
      return;
    }
  }

  if (group === 'calendar') {
    if (cmd === 'list') {
      const qs = new URLSearchParams();
      if (flags.calendar) qs.set('calendarId', flags.calendar);
      if (flags.min) qs.set('timeMin', flags.min);
      if (flags.max) qs.set('timeMax', flags.max);
      if (flags.q) qs.set('q', flags.q);
      if (flags.limit) qs.set('maxResults', flags.limit);
      console.log(JSON.stringify(await api('GET', `/api/google-workspace/calendar/events?${qs}`), null, 2));
      return;
    }
    if (cmd === 'create') {
      const ev = {
        calendarId: flags.calendar || 'primary',
        summary: flags.summary || '',
        description: unescapeNewlines(flags.description || ''),
        location: flags.location || '',
        start: flags.date ? { date: flags.date } : { dateTime: flags.start },
        end: flags['end-date'] ? { date: flags['end-date'] } : { dateTime: flags.end },
      };
      if (flags.attendees) {
        ev.attendees = flags.attendees.split(',').map((e) => ({ email: e.trim() })).filter((x) => x.email);
      }
      console.log(JSON.stringify(await api('POST', '/api/google-workspace/calendar/events', ev), null, 2));
      return;
    }
    if (cmd === 'delete') {
      if (!arg1) throw new Error('eventId is required');
      const qs = flags.calendar ? `?calendarId=${encodeURIComponent(flags.calendar)}` : '';
      console.log(JSON.stringify(await api('DELETE', `/api/google-workspace/calendar/events/${encodeURIComponent(arg1)}${qs}`), null, 2));
      return;
    }
  }

  throw new Error(`Unknown command: ${pos.join(' ')}`);
}

main().catch((err) => {
  console.error(err.message || String(err));
  process.exit(1);
});
