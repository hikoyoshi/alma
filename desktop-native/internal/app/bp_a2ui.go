package app

// A2UI (Agent-to-UI) live interactive surface renderer for both Desktop MyGo
// and Browser Web WASM. Works for:
//   1. Native LLM tool calls (`a2uiSurface` via bpGenUI)
//   2. Fenced ```a2ui / ```a2ui-jsonl blocks inside assistant text messages
//      (so `pi` Agent bots and MCP tools can stream live interactive cards too).
//
// Interactive buttons resolve bound dataModel values and post an `a2ui-action`
// event back through bpgPrelude -> drain() -> thread send, closing the two-way loop.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

const a2uiClientCSS = `
.a2-col { display: flex; flex-direction: column; gap: 10px; }
.a2-row { display: flex; flex-direction: row; flex-wrap: wrap; gap: 8px; align-items: center; }
.a2-card { padding: 14px 16px; border-radius: var(--radius, 10px); border: 1px solid var(--border); background: var(--card); color: var(--card-foreground); display: flex; flex-direction: column; gap: 10px; }
.a2-text { margin: 0; line-height: 1.5; color: var(--foreground); }
.a2-text-h1 { font-size: 18px; font-weight: 700; }
.a2-text-h2 { font-size: 16px; font-weight: 600; }
.a2-text-h3 { font-size: 14px; font-weight: 600; }
.a2-text-h4 { font-size: 13px; font-weight: 600; }
.a2-text-caption { font-size: 12px; color: var(--muted-foreground); }
.a2-badge { display: inline-flex; align-items: center; padding: 2px 8px; border-radius: 999px; font-size: 11px; font-weight: 500; background: var(--muted); color: var(--foreground); }
.a2-tone-primary { background: var(--primary); color: var(--primary-foreground); }
.a2-tone-success { background: rgba(16,185,129,0.16); color: #10b981; }
.a2-tone-warning { background: rgba(245,158,11,0.16); color: #d97706; }
.a2-tone-destructive, .a2-tone-danger { background: rgba(239,68,68,0.16); color: var(--destructive); }
.a2-metric { padding: 10px 12px; border-radius: var(--radius, 8px); border: 1px solid var(--border); background: var(--background); min-width: 110px; }
.a2-metric-label { font-size: 11px; color: var(--muted-foreground); }
.a2-metric-value { font-size: 20px; font-weight: 700; margin-top: 2px; color: var(--foreground); }
.a2-metric-delta { font-size: 11px; color: var(--muted-foreground); margin-top: 2px; }
.a2-kv { display: flex; flex-direction: column; gap: 6px; }
.a2-kv-row { display: flex; justify-content: space-between; gap: 12px; font-size: 13px; border-bottom: 1px solid var(--border); padding-bottom: 5px; }
.a2-kv-row:last-child { border-bottom: none; padding-bottom: 0; }
.a2-kv-key { color: var(--muted-foreground); }
.a2-kv-val { color: var(--foreground); font-weight: 500; text-align: right; }
.a2-progress-wrap { display: flex; flex-direction: column; gap: 4px; }
.a2-progress-track { height: 7px; border-radius: 999px; background: var(--muted); overflow: hidden; }
.a2-progress-fill { height: 100%; background: var(--primary); border-radius: 999px; transition: width 0.2s ease; }
.a2-table { width: 100%; border-collapse: collapse; font-size: 13px; }
.a2-table th, .a2-table td { text-align: left; padding: 6px 8px; border-bottom: 1px solid var(--border); }
.a2-table th { font-weight: 600; color: var(--muted-foreground); font-size: 12px; }
.a2-field { display: flex; flex-direction: column; gap: 4px; width: 100%; }
.a2-field-label { font-size: 12px; font-weight: 500; color: var(--muted-foreground); }
.a2-field input, .a2-field textarea, .a2-field select { width: 100%; box-sizing: border-box; padding: 7px 9px; border-radius: 7px; border: 1px solid var(--border); background: var(--background); color: var(--foreground); font: inherit; font-size: 13px; }
.a2-check { display: inline-flex; align-items: center; gap: 7px; font-size: 13px; cursor: pointer; }
.a2-btn { display: inline-flex; align-items: center; justify-content: center; gap: 6px; padding: 7px 14px; border-radius: 7px; font-size: 13px; font-weight: 500; cursor: pointer; border: 1px solid var(--border); background: var(--background); color: var(--foreground); transition: opacity 0.15s ease; }
.a2-btn:hover { opacity: 0.9; }
.a2-btn-primary { background: var(--primary); color: var(--primary-foreground); border-color: var(--primary); }
.a2-btn-destructive { background: var(--destructive); color: #fff; border-color: var(--destructive); }
.a2-btn-secondary { background: var(--secondary); color: var(--secondary-foreground); border-color: transparent; }
.a2-tabs { display: flex; flex-direction: column; gap: 8px; }
.a2-tab-bar { display: flex; gap: 4px; padding: 3px; border-radius: 8px; background: var(--muted); }
.a2-tab-btn { flex: 1; padding: 5px 10px; border: none; border-radius: 6px; background: transparent; color: var(--muted-foreground); font-size: 12px; font-weight: 500; cursor: pointer; }
.a2-tab-btn.active { background: var(--background); color: var(--foreground); }
.a2-divider { border: none; border-top: 1px solid var(--border); margin: 2px 0; }
.a2-img { max-width: 100%; border-radius: var(--radius, 8px); }
.a2-unknown { font-size: 12px; color: var(--muted-foreground); }
`

const a2uiClientJS = `
(function() {
  var state = { surfaceId: 'main', root: '', components: {}, order: [], dataModel: {}, deleted: false };
  function getPtr(obj, path) {
    if (!path || path === '/') return obj;
    var segs = String(path).replace(/^\/+/, '').split('/');
    var cur = obj;
    for (var i = 0; i < segs.length; i++) {
      if (cur == null || typeof cur !== 'object') return undefined;
      cur = cur[segs[i]];
    }
    return cur;
  }
  function setPtr(obj, path, val) {
    var clean = String(path || '').replace(/^\/+|\/+$/g, '');
    if (!clean) {
      if (val && typeof val === 'object' && !Array.isArray(val)) {
        Object.keys(val).forEach(function(k) { obj[k] = val[k]; });
      }
      return;
    }
    var segs = clean.split('/');
    var cur = obj;
    for (var i = 0; i < segs.length - 1; i++) {
      if (!cur[segs[i]] || typeof cur[segs[i]] !== 'object') cur[segs[i]] = {};
      cur = cur[segs[i]];
    }
    cur[segs[segs.length - 1]] = val;
  }
  function decodeEntries(arr) {
    var out = {};
    if (!Array.isArray(arr)) return out;
    arr.forEach(function(it) {
      if (!it || !it.key) return;
      if (it.valueString !== undefined) out[it.key] = it.valueString;
      else if (it.valueNumber !== undefined) out[it.key] = it.valueNumber;
      else if (it.valueBoolean !== undefined) out[it.key] = it.valueBoolean;
      else if (Array.isArray(it.valueMap)) out[it.key] = decodeEntries(it.valueMap);
      else if (it.valueMap !== undefined) out[it.key] = it.valueMap;
      else if (it.valueArray !== undefined) out[it.key] = it.valueArray;
      else if (it.value !== undefined) out[it.key] = it.value;
    });
    return out;
  }
  function resolveVal(v, fallback) {
    if (v === undefined || v === null) return fallback;
    if (typeof v === 'object' && !Array.isArray(v)) {
      if (v.literalString !== undefined) return v.literalString;
      if (v.literalNumber !== undefined) return v.literalNumber;
      if (v.literalBoolean !== undefined) return v.literalBoolean;
      if (v.literalArray !== undefined) return v.literalArray;
      if (v.path !== undefined) {
        var found = getPtr(state.dataModel, v.path);
        return found !== undefined ? found : fallback;
      }
    }
    return v;
  }
  function resolveBoundPath(v) {
    return (v && typeof v === 'object' && typeof v.path === 'string') ? v.path : '';
  }
  function mergeComponents(list) {
    if (!Array.isArray(list)) return;
    list.forEach(function(item) {
      if (!item || !item.id) return;
      var comp = { id: item.id, type: '', props: {}, weight: item.weight || 0 };
      if (item.component && typeof item.component === 'object') {
        var keys = Object.keys(item.component);
        if (keys.length > 0) { comp.type = keys[0]; comp.props = item.component[keys[0]] || {}; }
      } else if (item.type) {
        comp.type = item.type;
        if (item.props && typeof item.props === 'object') comp.props = item.props;
        else {
          var p = {};
          Object.keys(item).forEach(function(k) { if (k !== 'id' && k !== 'type' && k !== 'weight') p[k] = item[k]; });
          comp.props = p;
        }
      }
      if (!comp.type) return;
      if (!state.components[comp.id]) state.order.push(comp.id);
      state.components[comp.id] = comp;
    });
  }
  function applyMsg(m) {
    if (!m || typeof m !== 'object') return;
    if (m.surfaceId) state.surfaceId = m.surfaceId;
    if (Array.isArray(m.messages)) m.messages.forEach(applyMsg);
    if (m.surfaceUpdate) {
      if (m.surfaceUpdate.surfaceId) state.surfaceId = m.surfaceUpdate.surfaceId;
      mergeComponents(m.surfaceUpdate.components);
    }
    if (m.dataModelUpdate) {
      if (m.dataModelUpdate.surfaceId) state.surfaceId = m.dataModelUpdate.surfaceId;
      var p = m.dataModelUpdate.path || '';
      if (Array.isArray(m.dataModelUpdate.contents)) setPtr(state.dataModel, p, decodeEntries(m.dataModelUpdate.contents));
      else if (m.dataModelUpdate.data !== undefined) setPtr(state.dataModel, p, m.dataModelUpdate.data);
      else if (m.dataModelUpdate.value !== undefined) setPtr(state.dataModel, p, m.dataModelUpdate.value);
    }
    if (m.beginRendering) {
      if (m.beginRendering.surfaceId) state.surfaceId = m.beginRendering.surfaceId;
      if (m.beginRendering.root) state.root = m.beginRendering.root;
    }
    if (m.deleteSurface) state.deleted = true;
    if (m.root) state.root = m.root;
    if (Array.isArray(m.components)) mergeComponents(m.components);
    if (m.dataModel && typeof m.dataModel === 'object') {
      Object.keys(m.dataModel).forEach(function(k) { if (state.dataModel[k] === undefined) state.dataModel[k] = m.dataModel[k]; });
    }
    if (m.data && typeof m.data === 'object') {
      Object.keys(m.data).forEach(function(k) { if (state.dataModel[k] === undefined) state.dataModel[k] = m.data[k]; });
    }
  }
  function childIDs(props) {
    if (!props) return [];
    if (Array.isArray(props.children)) return props.children;
    if (props.children && Array.isArray(props.children.explicitList)) return props.children.explicitList;
    if (typeof props.child === 'string') return [props.child];
    return [];
  }
  function dispatchAction(compId, action, btnEl) {
    if (!action) return;
    var name = typeof action === 'string' ? action : (action.name || 'submit');
    var ctx = {};
    if (action && Array.isArray(action.context)) {
      action.context.forEach(function(it) { if (it && it.key) ctx[it.key] = resolveVal(it.value, ''); });
    } else if (action && action.context && typeof action.context === 'object') {
      Object.keys(action.context).forEach(function(k) { ctx[k] = resolveVal(action.context[k], ''); });
    } else {
      ctx = JSON.parse(JSON.stringify(state.dataModel || {}));
    }
    var payload = { name: name, surfaceId: state.surfaceId || 'main', sourceComponentId: compId, timestamp: new Date().toISOString(), context: ctx };
    if (btnEl) {
      var orig = btnEl.textContent;
      btnEl.textContent = orig + ' ✓';
      setTimeout(function() { if (btnEl) btnEl.textContent = orig; }, 1600);
    }
    window.parent.postMessage({ type: 'a2ui-action', userAction: payload }, '*');
  }
  function renderNode(id, depth) {
    if (!id || depth > 24) return null;
    var comp = state.components[id];
    if (!comp) return null;
    var t = String(comp.type || '').toLowerCase();
    var p = comp.props || {};
    var el;
    if (t === 'column' || t === 'list') {
      el = document.createElement('div'); el.className = 'a2-col';
      if (p.gap) el.style.gap = (typeof p.gap === 'number' ? p.gap + 'px' : p.gap);
      childIDs(p).forEach(function(cid) { var ch = renderNode(cid, depth + 1); if (ch) el.appendChild(ch); });
      return el;
    }
    if (t === 'row') {
      el = document.createElement('div'); el.className = 'a2-row';
      if (p.distribution === 'spaceBetween' || p.justify === 'between') el.style.justifyContent = 'space-between';
      if (p.alignment === 'center' || p.align === 'center') el.style.alignItems = 'center';
      childIDs(p).forEach(function(cid) {
        var ch = renderNode(cid, depth + 1);
        if (ch) { var cc = state.components[cid]; if (cc && cc.weight > 0) ch.style.flex = String(cc.weight); el.appendChild(ch); }
      });
      return el;
    }
    if (t === 'card') {
      el = document.createElement('div'); el.className = 'card a2-card';
      childIDs(p).forEach(function(cid) { var ch = renderNode(cid, depth + 1); if (ch) el.appendChild(ch); });
      return el;
    }
    if (t === 'tabs') {
      el = document.createElement('div'); el.className = 'a2-tabs';
      var items = Array.isArray(p.tabItems) ? p.tabItems : (Array.isArray(p.tabs) ? p.tabs : []);
      var bar = document.createElement('div'); bar.className = 'a2-tab-bar';
      var body = document.createElement('div'); body.className = 'a2-tab-body';
      var activeIdx = 0;
      function drawTabs() {
        bar.innerHTML = ''; body.innerHTML = '';
        items.forEach(function(ti, idx) {
          var b = document.createElement('button'); b.type = 'button';
          b.className = 'a2-tab-btn' + (idx === activeIdx ? ' active' : '');
          b.textContent = String(resolveVal(ti.title || ti.label, 'Tab ' + (idx + 1)));
          b.onclick = function() { activeIdx = idx; drawTabs(); if (window.reportSize) reportSize(); };
          bar.appendChild(b);
        });
        if (items[activeIdx]) {
          var ti = items[activeIdx];
          var kids = childIDs(ti);
          if (kids.length === 0 && typeof ti.content === 'string') kids = [ti.content];
          kids.forEach(function(cid) { var ch = renderNode(cid, depth + 1); if (ch) body.appendChild(ch); });
        }
      }
      drawTabs(); el.appendChild(bar); el.appendChild(body); return el;
    }
    if (t === 'divider') { el = document.createElement('hr'); el.className = 'a2-divider'; return el; }
    if (t === 'text') {
      var hint = String(p.usageHint || p.variant || 'body').toLowerCase();
      var tag = hint === 'h1' ? 'h1' : hint === 'h2' ? 'h2' : hint === 'h3' ? 'h3' : hint === 'h4' ? 'h4' : 'p';
      el = document.createElement(tag); el.className = 'a2-text a2-text-' + hint;
      el.textContent = String(resolveVal(p.text !== undefined ? p.text : p.value, '')); return el;
    }
    if (t === 'badge' || t === 'tag') {
      el = document.createElement('span');
      var tone = String(p.tone || p.variant || '').toLowerCase();
      el.className = 'badge a2-badge' + (tone ? ' a2-tone-' + tone : '');
      el.textContent = String(resolveVal(p.label !== undefined ? p.label : p.text, '')); return el;
    }
    if (t === 'metric' || t === 'stat') {
      el = document.createElement('div'); el.className = 'a2-metric';
      var lbl = document.createElement('div'); lbl.className = 'a2-metric-label'; lbl.textContent = String(resolveVal(p.label, ''));
      var val = document.createElement('div'); val.className = 'a2-metric-value'; val.textContent = String(resolveVal(p.value, ''));
      el.appendChild(lbl); el.appendChild(val);
      if (p.delta !== undefined) { var d = document.createElement('div'); d.className = 'a2-metric-delta'; d.textContent = String(resolveVal(p.delta, '')); el.appendChild(d); }
      return el;
    }
    if (t === 'keyvalue') {
      el = document.createElement('div'); el.className = 'a2-kv';
      (Array.isArray(p.items) ? p.items : []).forEach(function(it) {
        var row = document.createElement('div'); row.className = 'a2-kv-row';
        var k = document.createElement('span'); k.className = 'a2-kv-key'; k.textContent = String(resolveVal(it.key || it.label, ''));
        var v = document.createElement('span'); v.className = 'a2-kv-val'; v.textContent = String(resolveVal(it.value, ''));
        row.appendChild(k); row.appendChild(v); el.appendChild(row);
      });
      return el;
    }
    if (t === 'progress' || t === 'progressbar') {
      el = document.createElement('div'); el.className = 'a2-progress-wrap';
      var pct = Math.max(0, Math.min(100, Number(resolveVal(p.value, 0)) || 0));
      if (p.label) { var pl = document.createElement('div'); pl.className = 'a2-field-label'; pl.textContent = String(resolveVal(p.label, '')) + ' (' + Math.round(pct) + '%)'; el.appendChild(pl); }
      var tr = document.createElement('div'); tr.className = 'a2-progress-track';
      var fl = document.createElement('div'); fl.className = 'a2-progress-fill'; fl.style.width = pct + '%';
      tr.appendChild(fl); el.appendChild(tr); return el;
    }
    if (t === 'table') {
      el = document.createElement('table'); el.className = 'a2-table';
      var cols = Array.isArray(p.columns) ? p.columns : [];
      var rows = resolveVal(p.rows !== undefined ? p.rows : p.data, []);
      if (cols.length > 0) {
        var thd = document.createElement('thead'); var tr = document.createElement('tr');
        cols.forEach(function(col) { var th = document.createElement('th'); th.textContent = typeof col === 'string' ? col : String(col.label || col.title || col.key || ''); tr.appendChild(th); });
        thd.appendChild(tr); el.appendChild(thd);
      }
      if (Array.isArray(rows)) {
        var tbd = document.createElement('tbody');
        rows.forEach(function(r) {
          var tr = document.createElement('tr');
          if (Array.isArray(r)) r.forEach(function(cell) { var td = document.createElement('td'); td.textContent = String(cell == null ? '' : cell); tr.appendChild(td); });
          else if (r && typeof r === 'object') cols.forEach(function(col) { var key = typeof col === 'string' ? col : (col.key || col.field || col.label || col.title); var td = document.createElement('td'); td.textContent = String(r[key] == null ? '' : r[key]); tr.appendChild(td); });
          tbd.appendChild(tr);
        });
        el.appendChild(tbd);
      }
      return el;
    }
    if (t === 'image') { el = document.createElement('img'); el.className = 'a2-img'; el.src = String(resolveVal(p.url || p.src, '')); el.alt = String(resolveVal(p.alt || p.label, '')); return el; }
    if (t === 'textfield' || t === 'textarea') {
      el = document.createElement('label'); el.className = 'a2-field';
      if (p.label) { var lb = document.createElement('span'); lb.className = 'a2-field-label'; lb.textContent = String(resolveVal(p.label, '')); el.appendChild(lb); }
      var multi = t === 'textarea' || p.textFieldType === 'longText' || p.multiline === true;
      var inp = document.createElement(multi ? 'textarea' : 'input');
      if (!multi) inp.type = p.textFieldType === 'number' ? 'number' : (p.textFieldType === 'obscured' ? 'password' : 'text');
      else inp.rows = p.rows || 4;
      var bound = resolveBoundPath(p.text) || resolveBoundPath(p.value) || ('/' + id);
      inp.value = String(resolveVal(p.text !== undefined ? p.text : p.value, ''));
      if (p.placeholder) inp.placeholder = String(resolveVal(p.placeholder, ''));
      inp.oninput = function() { setPtr(state.dataModel, bound, inp.value); };
      el.appendChild(inp); return el;
    }
    if (t === 'checkbox' || t === 'switch') {
      el = document.createElement('label'); el.className = 'a2-check';
      var cb = document.createElement('input'); cb.type = 'checkbox';
      var valProp = p.value !== undefined ? p.value : p.checked;
      var bound = resolveBoundPath(valProp) || ('/' + id);
      cb.checked = Boolean(resolveVal(valProp, false));
      cb.onchange = function() { setPtr(state.dataModel, bound, cb.checked); };
      var sp = document.createElement('span'); sp.textContent = String(resolveVal(p.label !== undefined ? p.label : p.text, ''));
      el.appendChild(cb); el.appendChild(sp); return el;
    }
    if (t === 'choicepicker' || t === 'select' || t === 'multiplechoice') {
      el = document.createElement('label'); el.className = 'a2-field';
      if (p.label) { var lb = document.createElement('span'); lb.className = 'a2-field-label'; lb.textContent = String(resolveVal(p.label, '')); el.appendChild(lb); }
      var sel = document.createElement('select');
      var opts = Array.isArray(p.options) ? p.options : (Array.isArray(p.items) ? p.items : (Array.isArray(p.choices) ? p.choices : []));
      var bound = resolveBoundPath(p.selections) || resolveBoundPath(p.value) || ('/' + id);
      var cur = resolveVal(p.value !== undefined ? p.value : p.selections, '');
      if (Array.isArray(cur)) cur = cur[0] || '';
      opts.forEach(function(o) {
        var op = document.createElement('option');
        op.value = typeof o === 'string' ? o : String(o.value != null ? o.value : o.label);
        op.textContent = typeof o === 'string' ? o : String(resolveVal(o.label, op.value));
        if (String(cur) === op.value) op.selected = true;
        sel.appendChild(op);
      });
      sel.onchange = function() { setPtr(state.dataModel, bound, sel.value); };
      el.appendChild(sel); return el;
    }
    if (t === 'datetimeinput') {
      el = document.createElement('label'); el.className = 'a2-field';
      if (p.label) { var lb = document.createElement('span'); lb.className = 'a2-field-label'; lb.textContent = String(resolveVal(p.label, '')); el.appendChild(lb); }
      var dt = document.createElement('input');
      dt.type = p.enableTime === false ? 'date' : (p.enableDate === false ? 'time' : 'datetime-local');
      var bound = resolveBoundPath(p.value) || ('/' + id);
      dt.value = String(resolveVal(p.value, ''));
      dt.onchange = function() { setPtr(state.dataModel, bound, dt.value); };
      el.appendChild(dt); return el;
    }
    if (t === 'slider') {
      el = document.createElement('label'); el.className = 'a2-field';
      var bound = resolveBoundPath(p.value) || ('/' + id);
      var cur = Number(resolveVal(p.value, p.min || 0));
      var hdr = document.createElement('div'); hdr.className = 'a2-row'; hdr.style.justifyContent = 'space-between';
      var lb = document.createElement('span'); lb.className = 'a2-field-label'; lb.textContent = String(resolveVal(p.label, ''));
      var ro = document.createElement('span'); ro.className = 'a2-field-label'; ro.textContent = String(cur);
      hdr.appendChild(lb); hdr.appendChild(ro);
      var sl = document.createElement('input'); sl.type = 'range';
      if (p.min !== undefined) sl.min = String(p.min);
      if (p.max !== undefined) sl.max = String(p.max);
      if (p.step !== undefined) sl.step = String(p.step);
      sl.value = String(cur);
      sl.oninput = function() { var v = Number(sl.value); ro.textContent = String(v); setPtr(state.dataModel, bound, v); };
      el.appendChild(hdr); el.appendChild(sl); return el;
    }
    if (t === 'button') {
      el = document.createElement('button'); el.type = 'button';
      var variant = String(p.variant || (p.primary ? 'primary' : 'outline')).toLowerCase();
      el.className = 'a2-btn a2-btn-' + variant;
      if (p.child && state.components[p.child]) { var ch = renderNode(p.child, depth + 1); if (ch) el.appendChild(ch); }
      else el.textContent = String(resolveVal(p.label !== undefined ? p.label : p.text, 'Action'));
      el.onclick = function() { dispatchAction(id, p.action, el); };
      return el;
    }
    el = document.createElement('div'); el.className = 'a2-unknown';
    el.textContent = comp.type + (p.text ? ': ' + resolveVal(p.text, '') : '');
    return el;
  }
  function render() {
    var rootEl = document.getElementById('a2ui-root');
    if (!rootEl) return;
    if (state.deleted) { rootEl.innerHTML = ''; if (window.reportSize) reportSize(); return; }
    var rootId = state.root || (state.components['root'] ? 'root' : state.order[0]);
    if (!rootId || !state.components[rootId]) return;
    rootEl.innerHTML = '';
    var node = renderNode(rootId, 0);
    if (node) rootEl.appendChild(node);
    if (window.reportSize) reportSize();
  }
  window._a2uiApply = function(payload) {
    try {
      var parsed = typeof payload === 'string' ? JSON.parse(payload) : payload;
      if (Array.isArray(parsed)) parsed.forEach(applyMsg);
      else applyMsg(parsed);
      render();
    } catch (e) {}
  };
  if (window.__A2UI_INITIAL__) window._a2uiApply(window.__A2UI_INITIAL__);
})();
`

// a2uiNormalizePayload turns raw JSON or JSONL A2UI content into a valid JSON
// string (either a single object or an array of objects) suitable for injection
// into the client-side A2UI runtime. Returns ok=false while partial streaming JSON
// has no complete object yet.
func a2uiNormalizePayload(raw []byte) (normalizedJSON string, title, desc string, ok bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", "", "", false
	}
	var obj map[string]any
	if json.Unmarshal(trimmed, &obj) == nil {
		title, _ = obj["title"].(string)
		desc, _ = obj["description"].(string)
		b, err := json.Marshal(obj)
		if err == nil {
			return string(b), title, desc, true
		}
	}
	var arr []any
	if json.Unmarshal(trimmed, &arr) == nil && len(arr) > 0 {
		b, err := json.Marshal(arr)
		if err == nil {
			return string(b), "", "", true
		}
	}
	// JSONL streaming fallback: parse all complete lines so far.
	var msgs []any
	for _, line := range strings.Split(string(trimmed), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(line), &m) == nil {
			if title == "" {
				title, _ = m["title"].(string)
			}
			if desc == "" {
				desc, _ = m["description"].(string)
			}
			msgs = append(msgs, m)
		}
	}
	if len(msgs) == 0 {
		return "", "", "", false
	}
	b, err := json.Marshal(msgs)
	if err != nil {
		return "", "", "", false
	}
	return string(b), title, desc, true
}

func a2uiHTMLFragment(normalizedJSON string) string {
	safe := strings.ReplaceAll(normalizedJSON, "</", `<\/`)
	return "<style>" + a2uiClientCSS + "</style>\n" +
		"<div id=\"a2ui-root\"></div>\n" +
		"<script>window.__A2UI_INITIAL__=" + safe + ";" + a2uiClientJS + "</script>"
}

// bpA2UI renders an a2uiSurface tool part using the themed interactive widget WebView.
func (a *App) bpA2UI(c *ui.Context, p *theme.Palette, key string, in *bpgInput, streaming bool) {
	norm, title, desc, ok := a2uiNormalizePayload(in.raw)
	if !ok {
		if streaming {
			bpgLoadingBox(c, p, time.Now())
		}
		return
	}
	if in.title != "" {
		title = in.title
	}
	if in.desc != "" {
		desc = in.desc
	}
	wIn := &bpgInput{
		title: title,
		desc:  desc,
		html:  a2uiHTMLFragment(norm),
	}
	a.bpWidget(c, p, "a2ui/"+key, wIn, streaming)
}

// a2uiFormatAction turns a userAction JSON object from the WebView bridge into
// a structured chat message routed back to the active Bot / thread.
func a2uiFormatAction(raw json.RawMessage) string {
	var parsed struct {
		Name string `json:"name"`
	}
	_ = json.Unmarshal(raw, &parsed)
	name := strings.TrimSpace(parsed.Name)
	if name == "" {
		name = "action"
	}
	env := map[string]any{"userAction": raw}
	b, _ := json.Marshal(env)
	return fmt.Sprintf("[A2UI Action: %s]\n```json\n%s\n```", name, string(b))
}

type a2uiTextSeg struct {
	isA2UI  bool
	text    string
	partial bool
}

// splitA2UIFences splits assistant markdown text into normal markdown segments
// and ```a2ui / ```a2ui-jsonl fenced blocks.
func splitA2UIFences(src string) ([]a2uiTextSeg, bool) {
	lower := strings.ToLower(src)
	if !strings.Contains(lower, "```a2ui") && !strings.Contains(lower, "``` a2ui") {
		return nil, false
	}
	var out []a2uiTextSeg
	lines := strings.Split(src, "\n")
	var prose []string
	var block []string
	inFence := false
	found := false

	flushProse := func() {
		if len(prose) > 0 {
			s := strings.TrimSpace(strings.Join(prose, "\n"))
			if s != "" {
				out = append(out, a2uiTextSeg{text: s})
			}
			prose = nil
		}
	}

	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if !inFence {
			if strings.HasPrefix(trim, "```") {
				lang := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(trim, "```")))
				if lang == "a2ui" || lang == "a2ui-jsonl" || strings.HasPrefix(lang, "a2ui ") {
					flushProse()
					inFence = true
					found = true
					block = nil
					continue
				}
			}
			prose = append(prose, line)
		} else {
			if trim == "```" {
				out = append(out, a2uiTextSeg{isA2UI: true, text: strings.Join(block, "\n")})
				inFence = false
				block = nil
				continue
			}
			block = append(block, line)
		}
	}
	if inFence {
		out = append(out, a2uiTextSeg{isA2UI: true, text: strings.Join(block, "\n"), partial: true})
	} else {
		flushProse()
	}
	return out, found
}

// msgTextWithA2UI renders assistant text parts that include ```a2ui fenced blocks
// (used by standard chat, Bot DMs, Bot Rooms, and pi Agent bots).
func (a *App) msgTextWithA2UI(c *ui.Context, p *theme.Palette, _ *threadState, m *api.Message, idx int, live bool) bool {
	if idx < 0 || idx >= len(m.Message.Parts) {
		return false
	}
	pt := &m.Message.Parts[idx]
	segs, ok := splitA2UIFences(pt.Text)
	if !ok {
		return false
	}
	s := a.msgMarkdown(p)
	ui.Column(c.Key("a2ui-txt-"+m.ID+"-"+strconv.Itoa(idx))).FillWidth().Gap(6).Children(func() {
		for si, seg := range segs {
			if !seg.isA2UI {
				prose := ui.Column(c.Key("a2-p-" + strconv.Itoa(si))).Padding(3.25, 0)
				a.w5ProseW(c, prose.LayoutBounds())
				prose.Children(func() {
					if live && si == len(segs)-1 {
						markdown.Stream(c, seg.text, &s.prose)
					} else {
						markdown.View(c, seg.text, &s.prose)
					}
				})
				continue
			}
			norm, title, desc, valid := a2uiNormalizePayload([]byte(seg.text))
			if !valid {
				if live || seg.partial {
					bpgLoadingBox(c, p, time.Now())
				} else {
					markdown.View(c, "```json\n"+seg.text+"\n```", &s.prose)
				}
				continue
			}
			wIn := &bpgInput{
				title: title,
				desc:  desc,
				html:  a2uiHTMLFragment(norm),
			}
			key := fmt.Sprintf("a2ui-fence/%s/%d/%d", m.ID, idx, si)
			a.bpWidget(c, p, key, wIn, live && seg.partial)
		}
	})
	return true
}

// msgA2UICodeBlock renders ```a2ui / ```a2ui-jsonl blocks inside any Markdown
// view (general chat, Bot IM bubbles, Team chats, etc.) as a live interactive
// A2UI widget instead of a raw source code block.
func (a *App) msgA2UICodeBlock(p *theme.Palette) func(c *ui.Context, b *markdown.CodeBlockView) {
	return func(c *ui.Context, b *markdown.CodeBlockView) {
		code := b.Code()
		norm, title, desc, valid := a2uiNormalizePayload([]byte(code))
		if !valid {
			if b.Open {
				bpgLoadingBox(c, p, time.Now())
			} else {
				a.codeBlock(c, b)
			}
			return
		}
		h := fnv.New64a()
		_, _ = h.Write([]byte(norm))
		key := fmt.Sprintf("a2ui-md/%s/%x", a.current, h.Sum64())
		wIn := &bpgInput{
			title: title,
			desc:  desc,
			html:  a2uiHTMLFragment(norm),
		}
		ui.Column(c.Key("a2ui-md-" + strconv.FormatUint(h.Sum64(), 16))).FillWidth().Children(func() {
			a.bpWidget(c, p, key, wIn, b.Open)
		})
	}
}
