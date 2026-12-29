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
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

const a2uiClientCSS = `
html, body { margin: 0; padding: 0; }
#a2ui-root { padding: 2px 1px; }
.a2-col { display: flex; flex-direction: column; gap: 10px; }
.a2-row { display: flex; flex-direction: row; flex-wrap: wrap; gap: 8px; align-items: center; }
.a2-card { padding: 14px 16px; border-radius: var(--radius, 10px); border: 1px solid var(--border); background: var(--card); color: var(--card-foreground); display: flex; flex-direction: column; gap: 10px; }
.a2-text { margin: 0; line-height: 1.5; color: var(--foreground); white-space: pre-wrap; }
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
.a2-progress-wrap { display: flex; flex-direction: column; gap: 4px; min-width: 80px; }
.a2-progress-track { height: 7px; border-radius: 999px; background: var(--muted); overflow: hidden; }
.a2-progress-fill { height: 100%; background: var(--primary); border-radius: 999px; transition: width 0.2s ease; }
.a2-table-wrap { width: 100%; overflow-x: auto; }
.a2-table { width: 100%; border-collapse: collapse; font-size: 13px; }
.a2-table th, .a2-table td { text-align: left; padding: 7px 8px; border-bottom: 1px solid var(--border); vertical-align: middle; }
.a2-table th { font-weight: 600; color: var(--muted-foreground); font-size: 12px; white-space: nowrap; }
.a2-table td .a2-field { width: auto; min-width: 96px; }
.a2-table td .a2-field select, .a2-table td .a2-field input { padding: 4px 7px; font-size: 12px; }
.a2-field { display: flex; flex-direction: column; gap: 4px; width: 100%; }
.a2-field-label { font-size: 12px; font-weight: 500; color: var(--muted-foreground); }
.a2-field input, .a2-field textarea, .a2-field select { width: 100%; box-sizing: border-box; padding: 7px 9px; border-radius: 7px; border: 1px solid var(--border); background: var(--background); color: var(--foreground); font: inherit; font-size: 13px; }
.a2-check { display: inline-flex; align-items: center; gap: 7px; font-size: 13px; cursor: pointer; }
.a2-check input[type="checkbox"] { width: 15px; height: 15px; accent-color: var(--primary); cursor: pointer; margin: 0; }
.a2-btn { display: inline-flex; align-items: center; justify-content: center; gap: 6px; padding: 7px 14px; border-radius: 7px; font-size: 13px; font-weight: 500; cursor: pointer; border: 1px solid var(--border); background: var(--background); color: var(--foreground); transition: opacity 0.15s ease; }
.a2-btn:hover { opacity: 0.9; }
.a2-btn-primary { background: var(--primary); color: var(--primary-foreground); border-color: var(--primary); }
.a2-btn-destructive { background: var(--destructive); color: #fff; border-color: var(--destructive); }
.a2-btn-secondary { background: var(--secondary); color: var(--secondary-foreground); border-color: transparent; }
.a2-tabs { display: flex; flex-direction: column; gap: 10px; }
.a2-tab-bar { display: flex; gap: 4px; padding: 3px; border-radius: 8px; background: var(--muted); }
.a2-tab-btn { flex: 1; padding: 6px 10px; border: none; border-radius: 6px; background: transparent; color: var(--muted-foreground); font-size: 12px; font-weight: 500; cursor: pointer; }
.a2-tab-btn.active { background: var(--background); color: var(--foreground); box-shadow: 0 1px 2px rgba(0,0,0,0.06); }
.a2-divider { border: none; border-top: 1px solid var(--border); margin: 2px 0; }
.a2-img { max-width: 100%; border-radius: var(--radius, 8px); }
.a2-unknown { font-size: 12px; color: var(--muted-foreground); }
`

const a2uiClientJS = `
(function() {
  var state = { surfaceId: 'main', title: '', root: '', components: {}, order: [], dataModel: {}, tabState: {}, deleted: false };
  var inlineSeq = 0;

  function deepClone(v) {
    try { return JSON.parse(JSON.stringify(v)); } catch (e) { return v; }
  }
  function isIdx(s) { return /^\d+$/.test(String(s)); }
  function splitPath(path, dotMode) {
    var s = String(path || '').trim();
    if (!s || s === '/') return [];
    if (dotMode || s.charAt(0) !== '/') {
      return s.replace(/^\/+|\/+$/g, '').replace(/\[(\d+)\]/g, '.$1').split(/[.\/]/).filter(Boolean);
    }
    return s.replace(/^\/+|\/+$/g, '').split('/').filter(Boolean);
  }
  function walkPtr(obj, segs) {
    var cur = obj;
    for (var i = 0; i < segs.length; i++) {
      if (cur == null || typeof cur !== 'object') return undefined;
      cur = cur[segs[i]];
    }
    return cur;
  }
  function getPtr(obj, path) {
    if (!path || path === '/') return obj;
    var s = String(path).trim();
    var segs = splitPath(s, false);
    var v = walkPtr(obj, segs);
    if (v !== undefined) return v;
    if (s.indexOf('.') >= 0 || s.indexOf('[') >= 0) {
      v = walkPtr(obj, splitPath(s, true));
      if (v !== undefined) return v;
    }
    var flat = s.replace(/^\/+/, '');
    if (obj && typeof obj === 'object' && Object.prototype.hasOwnProperty.call(obj, flat)) {
      return obj[flat];
    }
    return undefined;
  }
  function setPtr(obj, path, val) {
    var segs = splitPath(path, String(path || '').charAt(0) !== '/');
    if (segs.length === 0) {
      if (val && typeof val === 'object' && !Array.isArray(val)) {
        Object.keys(val).forEach(function(k) { obj[k] = val[k]; });
      }
      return;
    }
    var cur = obj;
    for (var i = 0; i < segs.length - 1; i++) {
      var k = segs[i];
      var nextIsIdx = isIdx(segs[i + 1]);
      if (cur[k] == null || typeof cur[k] !== 'object') {
        cur[k] = nextIsIdx ? [] : {};
      }
      cur = cur[k];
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
  function isBindingObj(v) {
    if (!v || typeof v !== 'object' || Array.isArray(v)) return false;
    if (typeof v.type === 'string' || typeof v.kind === 'string' || v.component !== undefined) return false;
    return v.path !== undefined || v.bind !== undefined || v.binding !== undefined ||
      v.literalString !== undefined || v.literalNumber !== undefined ||
      v.literalBoolean !== undefined || v.literalArray !== undefined;
  }
  function resolveBoundPath(v) {
    if (!v) return '';
    if (typeof v === 'object' && !Array.isArray(v)) {
      if (typeof v.path === 'string' && v.path) return v.path;
      if (typeof v.bind === 'string' && v.bind) return v.bind;
      if (typeof v.binding === 'string' && v.binding) return v.binding;
    }
    return '';
  }
  function propBoundPath(p, id, keys) {
    for (var i = 0; i < keys.length; i++) {
      var bp = resolveBoundPath(p[keys[i]]);
      if (bp) return bp;
    }
    if (typeof p.path === 'string' && p.path) return p.path;
    if (typeof p.bind === 'string' && p.bind) return p.bind;
    if (typeof p.binding === 'string' && p.binding) return p.binding;
    if (typeof p.field === 'string' && p.field) return '/' + p.field.replace(/^\/+/, '');
    if (typeof p.name === 'string' && p.name) return '/' + p.name.replace(/^\/+/, '');
    return '/' + id;
  }
  function resolveVal(v, fallback) {
    if (v === undefined || v === null) return fallback;
    if (typeof v === 'object' && !Array.isArray(v)) {
      if (v.literalString !== undefined) return v.literalString;
      if (v.literalNumber !== undefined) return v.literalNumber;
      if (v.literalBoolean !== undefined) return v.literalBoolean;
      if (v.literalArray !== undefined) return v.literalArray;
      var bp = resolveBoundPath(v);
      if (bp) {
        var found = getPtr(state.dataModel, bp);
        return found !== undefined ? found : fallback;
      }
    }
    return v;
  }
  function resolveDeep(v) {
    if (v === undefined || v === null) return v;
    if (Array.isArray(v)) return v.map(resolveDeep);
    if (typeof v === 'object') {
      if (isBindingObj(v)) return resolveVal(v, undefined);
      var out = {};
      Object.keys(v).forEach(function(k) { out[k] = resolveDeep(v[k]); });
      return out;
    }
    return v;
  }
  function isCompObject(v) {
    if (!v || typeof v !== 'object' || Array.isArray(v) || isBindingObj(v)) return false;
    return typeof v.type === 'string' || typeof v.kind === 'string' ||
      (v.component !== undefined && (typeof v.component === 'string' || typeof v.component === 'object'));
  }
  function normalizeComp(item, fallbackId) {
    if (!item || typeof item !== 'object') return null;
    var id = item.id || fallbackId || ('__c_' + (++inlineSeq));
    var comp = { id: String(id), type: '', props: {}, weight: item.weight || 0 };
    if (item.component && typeof item.component === 'object' && !Array.isArray(item.component)) {
      var keys = Object.keys(item.component);
      if (keys.length > 0) {
        comp.type = keys[0];
        comp.props = item.component[keys[0]] || {};
      }
    } else if (typeof item.component === 'string' || typeof item.type === 'string' || typeof item.kind === 'string') {
      comp.type = String(item.type || item.component || item.kind);
      if (item.props && typeof item.props === 'object' && !Array.isArray(item.props)) {
        comp.props = Object.assign({}, item.props);
        Object.keys(item).forEach(function(k) {
          if (k !== 'id' && k !== 'type' && k !== 'component' && k !== 'kind' && k !== 'props' && k !== 'weight' && comp.props[k] === undefined) {
            comp.props[k] = item[k];
          }
        });
      } else {
        var p = {};
        Object.keys(item).forEach(function(k) {
          if (k !== 'id' && k !== 'type' && k !== 'component' && k !== 'kind' && k !== 'weight') p[k] = item[k];
        });
        comp.props = p;
      }
    }
    if (!comp.type) return null;
    return comp;
  }
  function registerComp(comp) {
    if (!comp || !comp.id || !comp.type) return '';
    if (!state.components[comp.id]) state.order.push(comp.id);
    state.components[comp.id] = comp;
    return comp.id;
  }
  function registerInline(item) {
    if (typeof item === 'string') return item;
    if (isCompObject(item)) {
      var comp = normalizeComp(item, '');
      if (comp) return registerComp(comp);
    }
    return '';
  }
  function mergeComponents(list) {
    if (!list) return;
    if (Array.isArray(list)) {
      list.forEach(function(item) {
        var comp = normalizeComp(item, '');
        if (comp) registerComp(comp);
      });
    } else if (typeof list === 'object') {
      Object.keys(list).forEach(function(k) {
        var item = list[k];
        var comp = normalizeComp(item, k);
        if (comp) registerComp(comp);
      });
    }
  }
  function seedDataModel(src) {
    if (!src || typeof src !== 'object' || Array.isArray(src)) return;
    Object.keys(src).forEach(function(k) {
      if (state.dataModel[k] === undefined) {
        state.dataModel[k] = deepClone(src[k]);
      }
    });
  }
  function applyMsg(m) {
    if (!m || typeof m !== 'object') return;
    if (m.surfaceId) state.surfaceId = m.surfaceId;
    if (typeof m.title === 'string' && m.title) state.title = m.title;
    if (Array.isArray(m.messages)) m.messages.forEach(applyMsg);
    if (m.surfaceUpdate) {
      if (m.surfaceUpdate.surfaceId) state.surfaceId = m.surfaceUpdate.surfaceId;
      mergeComponents(m.surfaceUpdate.components || m.surfaceUpdate.elements);
    }
    if (m.dataModelUpdate) {
      if (m.dataModelUpdate.surfaceId) state.surfaceId = m.dataModelUpdate.surfaceId;
      var p = m.dataModelUpdate.path || '';
      if (Array.isArray(m.dataModelUpdate.contents)) setPtr(state.dataModel, p, decodeEntries(m.dataModelUpdate.contents));
      else if (m.dataModelUpdate.data !== undefined) setPtr(state.dataModel, p, deepClone(m.dataModelUpdate.data));
      else if (m.dataModelUpdate.value !== undefined) setPtr(state.dataModel, p, deepClone(m.dataModelUpdate.value));
    }
    if (m.beginRendering) {
      if (m.beginRendering.surfaceId) state.surfaceId = m.beginRendering.surfaceId;
      if (m.beginRendering.root) state.root = m.beginRendering.root;
    }
    if (m.deleteSurface) state.deleted = true;
    if (m.root) state.root = m.root;
    else if (m.rootId) state.root = m.rootId;
    if (m.components) mergeComponents(m.components);
    else if (m.elements) mergeComponents(m.elements);
    else if (m.nodes) mergeComponents(m.nodes);
    else if (isCompObject(m)) {
      var single = normalizeComp(m, 'root');
      if (single) {
        registerComp(single);
        if (!state.root) state.root = single.id;
      }
    }
    if (Array.isArray(m.order)) state.order = m.order.slice();
    if (m.dataModel && typeof m.dataModel === 'object') seedDataModel(m.dataModel);
    if (m.data && typeof m.data === 'object') seedDataModel(m.data);
  }
  function childRefs(props) {
    if (!props) return [];
    var raw = null;
    if (Array.isArray(props.children)) raw = props.children;
    else if (props.children && Array.isArray(props.children.explicitList)) raw = props.children.explicitList;
    else if (props.child !== undefined && props.child !== null) raw = [props.child];
    else if (Array.isArray(props.items) && props.items.some(function(x) { return typeof x === 'string' && state.components[x] || isCompObject(x); })) raw = props.items;
    else if (Array.isArray(props.content)) raw = props.content;
    else if (typeof props.content === 'string' && state.components[props.content]) raw = [props.content];
    else if (isCompObject(props.content)) raw = [props.content];
    else if (typeof props.body === 'string' && state.components[props.body]) raw = [props.body];
    else if (isCompObject(props.body)) raw = [props.body];
    if (!raw) return [];
    var ids = [];
    raw.forEach(function(item) {
      var cid = registerInline(item);
      if (cid) ids.push(cid);
    });
    return ids;
  }
  function isEmptyValue(v) {
    if (v === undefined || v === null || v === '') return true;
    if (Array.isArray(v)) return v.length === 0;
    if (typeof v === 'object') return Object.keys(v).length === 0;
    return false;
  }
  function fuzzyFindInModel(key, pathStr) {
    var dm = state.dataModel || {};
    var cands = [];
    if (pathStr) {
      var segs = splitPath(pathStr, true);
      if (segs.length > 0) cands.push(segs[segs.length - 1], segs[0]);
    }
    if (key) cands.push(key);
    for (var i = 0; i < cands.length; i++) {
      var c = String(cands[i] || '').toLowerCase();
      if (!c) continue;
      var keys = Object.keys(dm);
      for (var j = 0; j < keys.length; j++) {
        var dk = keys[j];
        var dkl = dk.toLowerCase();
        if (dkl === c || dkl === c + 's' || dkl + 's' === c) {
          var v = dm[dk];
          if (!isEmptyValue(v)) return v;
        }
        if (dm[dk] && typeof dm[dk] === 'object' && !Array.isArray(dm[dk]) && dm[dk][c] !== undefined && !isEmptyValue(dm[dk][c])) {
          return dm[dk][c];
        }
      }
    }
    return undefined;
  }
  function scheduleResize() {
    if (!window.reportSize) return;
    window.reportSize();
    if (window.requestAnimationFrame) {
      window.requestAnimationFrame(function() { if (window.reportSize) window.reportSize(); });
    }
    setTimeout(function() { if (window.reportSize) window.reportSize(); }, 60);
  }
  function dispatchAction(compId, action, btnEl) {
    var name = 'submit';
    if (typeof action === 'string' && action) name = action;
    else if (action && typeof action === 'object' && action.name) name = action.name;
    else if (compId) name = compId;

    var ctx = {};
    var hadExplicitCtx = false;
    if (action && Array.isArray(action.context)) {
      hadExplicitCtx = true;
      action.context.forEach(function(it) {
        if (!it || !it.key) return;
        var v = resolveDeep(it.value);
        if (isEmptyValue(v) && resolveBoundPath(it.value)) {
          var fb = fuzzyFindInModel(it.key, resolveBoundPath(it.value));
          if (fb !== undefined) v = fb;
        }
        ctx[it.key] = v === undefined ? '' : v;
      });
    } else if (action && action.context && typeof action.context === 'object') {
      hadExplicitCtx = true;
      Object.keys(action.context).forEach(function(k) {
        var raw = action.context[k];
        var v = resolveDeep(raw);
        if (isEmptyValue(v) && resolveBoundPath(raw)) {
          var fb = fuzzyFindInModel(k, resolveBoundPath(raw));
          if (fb !== undefined) v = fb;
        }
        ctx[k] = v === undefined ? '' : v;
      });
    } else {
      ctx = deepClone(state.dataModel || {});
    }
    // Safety net: if explicit action.context resolved to all-empty values while
    // state.dataModel actually holds user data (e.g. mismatched JSON pointer),
    // merge non-empty dataModel fields so submissions are never silently empty.
    if (hadExplicitCtx) {
      var ctxKeys = Object.keys(ctx);
      var allEmpty = ctxKeys.length === 0 || ctxKeys.every(function(k) { return isEmptyValue(ctx[k]); });
      var dm = state.dataModel || {};
      var dmKeys = Object.keys(dm);
      if (allEmpty && dmKeys.length > 0) {
        dmKeys.forEach(function(k) {
          if (!isEmptyValue(dm[k])) ctx[k] = deepClone(dm[k]);
        });
      }
    }
    var btnLabel = '';
    if (btnEl) {
      btnLabel = String(btnEl.getAttribute('data-label') || btnEl.textContent || '').replace(/\s*✓$/, '').trim();
      var orig = btnLabel || btnEl.textContent;
      btnEl.textContent = orig + ' ✓';
      setTimeout(function() { if (btnEl) btnEl.textContent = orig; }, 1600);
    }
    var payload = {
      name: name,
      label: btnLabel || undefined,
      surfaceId: state.surfaceId || 'main',
      sourceComponentId: compId,
      timestamp: new Date().toISOString(),
      context: ctx
    };
    window.parent.postMessage({ type: 'a2ui-action', userAction: payload }, '*');
  }

  function renderTableCell(cell, depth, rowIdx, colKey, colDef, rowsPath) {
    var td = document.createElement('td');
    // 1. Direct component ID reference (e.g. "status1", "status2", "status3").
    if (typeof cell === 'string' && state.components[cell]) {
      var ch = renderNode(cell, depth + 1);
      if (ch) { td.appendChild(ch); return td; }
    }
    // 2. Inline component object inside cell.
    if (isCompObject(cell)) {
      var cid = registerInline(cell);
      var ch2 = cid ? renderNode(cid, depth + 1) : null;
      if (ch2) { td.appendChild(ch2); return td; }
    }
    // 3. Binding object inside cell.
    var cellBoundPath = '';
    var val = cell;
    if (isBindingObj(cell)) {
      cellBoundPath = resolveBoundPath(cell);
      val = resolveVal(cell, '');
      if (typeof val === 'string' && state.components[val]) {
        var ch3 = renderNode(val, depth + 1);
        if (ch3) { td.appendChild(ch3); return td; }
      }
    }
    if (!cellBoundPath && rowsPath) {
      cellBoundPath = rowsPath.replace(/\/+$/, '') + '/' + rowIdx + (colKey !== '' ? '/' + colKey : '');
    }
    var colType = colDef && typeof colDef === 'object' ? String(colDef.type || colDef.editor || '').toLowerCase() : '';
    // 4. Interactive boolean checkbox inside dataModel-bound table.
    if ((typeof val === 'boolean' || colType === 'checkbox' || colType === 'boolean') && cellBoundPath) {
      var lbl = document.createElement('label'); lbl.className = 'a2-check';
      var cb = document.createElement('input'); cb.type = 'checkbox';
      cb.checked = Boolean(val);
      cb.onchange = function() { setPtr(state.dataModel, cellBoundPath, cb.checked); };
      lbl.appendChild(cb);
      td.appendChild(lbl);
      return td;
    }
    // 5. Interactive select if column declares options.
    if (colDef && typeof colDef === 'object' && Array.isArray(colDef.options) && cellBoundPath) {
      var wrap = document.createElement('div'); wrap.className = 'a2-field';
      var sel = document.createElement('select');
      colDef.options.forEach(function(o) {
        var op = document.createElement('option');
        op.value = typeof o === 'string' ? o : String(o.value != null ? o.value : o.label);
        op.textContent = typeof o === 'string' ? o : String(resolveVal(o.label, op.value));
        if (String(val) === op.value) op.selected = true;
        sel.appendChild(op);
      });
      sel.onchange = function() { setPtr(state.dataModel, cellBoundPath, sel.value); };
      wrap.appendChild(sel);
      td.appendChild(wrap);
      return td;
    }
    // 6. Plain formatted value.
    if (typeof val === 'boolean') td.textContent = val ? '✓' : '—';
    else td.textContent = String(val == null ? '' : val);
    return td;
  }

  function renderNode(id, depth) {
    if (!id || depth > 24) return null;
    var comp = state.components[id];
    if (!comp) return null;
    var t = String(comp.type || '').toLowerCase();
    var p = comp.props || {};
    var el;
    if (t === 'column' || t === 'list' || t === 'vstack' || t === 'stack' || t === 'form' || t === 'section' || t === 'container' || t === 'box') {
      el = document.createElement('div'); el.className = 'a2-col';
      if (p.gap) el.style.gap = (typeof p.gap === 'number' ? p.gap + 'px' : p.gap);
      childRefs(p).forEach(function(cid) { var ch = renderNode(cid, depth + 1); if (ch) el.appendChild(ch); });
      return el;
    }
    if (t === 'row' || t === 'hstack') {
      el = document.createElement('div'); el.className = 'a2-row';
      if (p.distribution === 'spaceBetween' || p.justify === 'between') el.style.justifyContent = 'space-between';
      if (p.alignment === 'center' || p.align === 'center') el.style.alignItems = 'center';
      childRefs(p).forEach(function(cid) {
        var ch = renderNode(cid, depth + 1);
        if (ch) { var cc = state.components[cid]; if (cc && cc.weight > 0) ch.style.flex = String(cc.weight); el.appendChild(ch); }
      });
      return el;
    }
    if (t === 'card' || t === 'panel') {
      el = document.createElement('div'); el.className = 'card a2-card';
      if (p.title) {
        var h = document.createElement('h3'); h.className = 'a2-text a2-text-h3';
        h.textContent = String(resolveVal(p.title, ''));
        el.appendChild(h);
      }
      if (p.subtitle || p.description) {
        var sub = document.createElement('p'); sub.className = 'a2-text a2-text-caption';
        sub.textContent = String(resolveVal(p.subtitle || p.description, ''));
        el.appendChild(sub);
      }
      childRefs(p).forEach(function(cid) { var ch = renderNode(cid, depth + 1); if (ch) el.appendChild(ch); });
      return el;
    }
    if (t === 'tabs') {
      el = document.createElement('div'); el.className = 'a2-tabs';
      var items = Array.isArray(p.tabItems) ? p.tabItems : (Array.isArray(p.tabs) ? p.tabs : (Array.isArray(p.items) ? p.items : []));
      var bar = document.createElement('div'); bar.className = 'a2-tab-bar';
      var body = document.createElement('div'); body.className = 'a2-tab-body';
      var activeIdx = state.tabState[id] || 0;
      if (activeIdx >= items.length) activeIdx = 0;
      function drawTabs() {
        bar.innerHTML = ''; body.innerHTML = '';
        items.forEach(function(ti, idx) {
          var b = document.createElement('button'); b.type = 'button';
          b.className = 'a2-tab-btn' + (idx === activeIdx ? ' active' : '');
          b.textContent = String(resolveVal(ti.title || ti.label || ti.name, 'Tab ' + (idx + 1)));
          b.onclick = function() { activeIdx = idx; state.tabState[id] = idx; drawTabs(); scheduleResize(); };
          bar.appendChild(b);
        });
        if (items[activeIdx]) {
          var ti = items[activeIdx];
          var kids = childRefs(ti);
          kids.forEach(function(cid) { var ch = renderNode(cid, depth + 1); if (ch) body.appendChild(ch); });
        }
      }
      drawTabs(); el.appendChild(bar); el.appendChild(body); return el;
    }
    if (t === 'divider' || t === 'separator') { el = document.createElement('hr'); el.className = 'a2-divider'; return el; }
    if (t === 'text' || t === 'heading' || t === 'label' || t === 'markdown') {
      var hint = String(p.usageHint || p.variant || (t === 'heading' ? 'h3' : 'body')).toLowerCase();
      var tag = hint === 'h1' ? 'h1' : hint === 'h2' ? 'h2' : hint === 'h3' ? 'h3' : hint === 'h4' ? 'h4' : 'p';
      el = document.createElement(tag); el.className = 'a2-text a2-text-' + hint;
      el.textContent = String(resolveVal(p.text !== undefined ? p.text : (p.value !== undefined ? p.value : p.content), ''));
      return el;
    }
    if (t === 'badge' || t === 'tag' || t === 'chip') {
      el = document.createElement('span');
      var tone = String(p.tone || p.variant || p.color || '').toLowerCase();
      el.className = 'badge a2-badge' + (tone ? ' a2-tone-' + tone : '');
      el.textContent = String(resolveVal(p.label !== undefined ? p.label : (p.text !== undefined ? p.text : p.value), ''));
      return el;
    }
    if (t === 'metric' || t === 'stat') {
      el = document.createElement('div'); el.className = 'a2-metric';
      var lbl = document.createElement('div'); lbl.className = 'a2-metric-label'; lbl.textContent = String(resolveVal(p.label || p.title, ''));
      var val = document.createElement('div'); val.className = 'a2-metric-value'; val.textContent = String(resolveVal(p.value, ''));
      el.appendChild(lbl); el.appendChild(val);
      if (p.delta !== undefined) { var d = document.createElement('div'); d.className = 'a2-metric-delta'; d.textContent = String(resolveVal(p.delta, '')); el.appendChild(d); }
      return el;
    }
    if (t === 'keyvalue' || t === 'kv') {
      el = document.createElement('div'); el.className = 'a2-kv';
      var kvItems = Array.isArray(p.items) ? p.items : (Array.isArray(p.entries) ? p.entries : []);
      kvItems.forEach(function(it) {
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
      var wrap = document.createElement('div'); wrap.className = 'a2-table-wrap';
      el = document.createElement('table'); el.className = 'a2-table';
      var rowsSrc = p.rows !== undefined ? p.rows : p.data;
      var rowsPath = resolveBoundPath(rowsSrc);
      var rows = resolveVal(rowsSrc, []);
      var cols = Array.isArray(p.columns) ? p.columns : [];
      if (cols.length === 0 && Array.isArray(rows) && rows.length > 0 && rows[0] && typeof rows[0] === 'object' && !Array.isArray(rows[0])) {
        cols = Object.keys(rows[0]);
      }
      if (cols.length > 0) {
        var thd = document.createElement('thead'); var htr = document.createElement('tr');
        cols.forEach(function(col) {
          var th = document.createElement('th');
          th.textContent = typeof col === 'string' ? col : String(resolveVal(col.label || col.title || col.header || col.key, ''));
          htr.appendChild(th);
        });
        thd.appendChild(htr); el.appendChild(thd);
      }
      if (Array.isArray(rows)) {
        var tbd = document.createElement('tbody');
        rows.forEach(function(r, rowIdx) {
          var rtr = document.createElement('tr');
          if (Array.isArray(r)) {
            r.forEach(function(cell, colIdx) {
              var colDef = cols[colIdx];
              rtr.appendChild(renderTableCell(cell, depth, rowIdx, String(colIdx), colDef, rowsPath));
            });
          } else if (r && typeof r === 'object') {
            cols.forEach(function(col) {
              var key = typeof col === 'string' ? col : (col.key || col.field || col.accessor || col.label || col.title);
              rtr.appendChild(renderTableCell(r[key], depth, rowIdx, String(key || ''), col, rowsPath));
            });
          }
          tbd.appendChild(rtr);
        });
        el.appendChild(tbd);
      }
      wrap.appendChild(el);
      return wrap;
    }
    if (t === 'image' || t === 'img') { el = document.createElement('img'); el.className = 'a2-img'; el.src = String(resolveVal(p.url || p.src, '')); el.alt = String(resolveVal(p.alt || p.label, '')); return el; }
    if (t === 'textfield' || t === 'textarea' || t === 'input') {
      el = document.createElement('label'); el.className = 'a2-field';
      if (p.label) { var lb = document.createElement('span'); lb.className = 'a2-field-label'; lb.textContent = String(resolveVal(p.label, '')); el.appendChild(lb); }
      var multi = t === 'textarea' || p.textFieldType === 'longText' || p.multiline === true;
      var inp = document.createElement(multi ? 'textarea' : 'input');
      if (!multi) inp.type = p.textFieldType === 'number' ? 'number' : (p.textFieldType === 'obscured' ? 'password' : 'text');
      else inp.rows = p.rows || 4;
      var bound = propBoundPath(p, id, ['text', 'value']);
      var initVal = String(resolveVal(p.text !== undefined ? p.text : p.value, getPtr(state.dataModel, bound) !== undefined ? getPtr(state.dataModel, bound) : ''));
      inp.value = initVal;
      if (getPtr(state.dataModel, bound) === undefined) setPtr(state.dataModel, bound, initVal);
      if (p.placeholder) inp.placeholder = String(resolveVal(p.placeholder, ''));
      inp.oninput = function() { setPtr(state.dataModel, bound, inp.value); };
      el.appendChild(inp); return el;
    }
    if (t === 'checkbox' || t === 'switch' || t === 'toggle') {
      el = document.createElement('label'); el.className = 'a2-check';
      var cb = document.createElement('input'); cb.type = 'checkbox';
      var valProp = p.value !== undefined ? p.value : p.checked;
      var bound = propBoundPath(p, id, ['value', 'checked']);
      var initChecked = Boolean(resolveVal(valProp, getPtr(state.dataModel, bound) !== undefined ? getPtr(state.dataModel, bound) : false));
      cb.checked = initChecked;
      if (getPtr(state.dataModel, bound) === undefined) setPtr(state.dataModel, bound, initChecked);
      cb.onchange = function() { setPtr(state.dataModel, bound, cb.checked); };
      var sp = document.createElement('span'); sp.textContent = String(resolveVal(p.label !== undefined ? p.label : p.text, ''));
      el.appendChild(cb); el.appendChild(sp); return el;
    }
    if (t === 'choicepicker' || t === 'select' || t === 'multiplechoice' || t === 'dropdown') {
      el = document.createElement('label'); el.className = 'a2-field';
      if (p.label) { var lb = document.createElement('span'); lb.className = 'a2-field-label'; lb.textContent = String(resolveVal(p.label, '')); el.appendChild(lb); }
      var sel = document.createElement('select');
      var opts = Array.isArray(p.options) ? p.options : (Array.isArray(p.items) ? p.items : (Array.isArray(p.choices) ? p.choices : []));
      var bound = propBoundPath(p, id, ['selections', 'value', 'selected']);
      var cur = resolveVal(p.value !== undefined ? p.value : (p.selections !== undefined ? p.selections : p.selected), getPtr(state.dataModel, bound));
      if (Array.isArray(cur)) cur = cur[0] || '';
      if (cur === undefined || cur === null) cur = '';
      opts.forEach(function(o) {
        var op = document.createElement('option');
        op.value = typeof o === 'string' ? o : String(o.value != null ? o.value : (o.id != null ? o.id : (o.label || o.name || '')));
        op.textContent = typeof o === 'string' ? o : String(resolveVal(o.label || o.name, op.value));
        if (String(cur) === op.value) op.selected = true;
        sel.appendChild(op);
      });
      if (getPtr(state.dataModel, bound) === undefined && sel.options.length > 0) {
        setPtr(state.dataModel, bound, sel.value);
      }
      sel.onchange = function() { setPtr(state.dataModel, bound, sel.value); };
      el.appendChild(sel); return el;
    }
    if (t === 'datetimeinput' || t === 'dateinput' || t === 'datepicker') {
      el = document.createElement('label'); el.className = 'a2-field';
      if (p.label) { var lb = document.createElement('span'); lb.className = 'a2-field-label'; lb.textContent = String(resolveVal(p.label, '')); el.appendChild(lb); }
      var dt = document.createElement('input');
      dt.type = (t === 'dateinput' || t === 'datepicker' || p.enableTime === false) ? 'date' : (p.enableDate === false ? 'time' : 'datetime-local');
      var bound = propBoundPath(p, id, ['value']);
      var initDt = String(resolveVal(p.value, getPtr(state.dataModel, bound) !== undefined ? getPtr(state.dataModel, bound) : ''));
      dt.value = initDt;
      if (getPtr(state.dataModel, bound) === undefined) setPtr(state.dataModel, bound, initDt);
      dt.onchange = function() { setPtr(state.dataModel, bound, dt.value); };
      el.appendChild(dt); return el;
    }
    if (t === 'slider' || t === 'range') {
      el = document.createElement('label'); el.className = 'a2-field';
      var bound = propBoundPath(p, id, ['value']);
      var cur = Number(resolveVal(p.value, getPtr(state.dataModel, bound) !== undefined ? getPtr(state.dataModel, bound) : (p.min || 0)));
      if (isNaN(cur)) cur = 0;
      if (getPtr(state.dataModel, bound) === undefined) setPtr(state.dataModel, bound, cur);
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
      var btnText = String(resolveVal(p.label !== undefined ? p.label : p.text, ''));
      if (p.child && state.components[p.child]) {
        var ch = renderNode(p.child, depth + 1);
        if (ch) { el.appendChild(ch); btnText = ch.textContent || btnText; }
      } else {
        el.textContent = btnText || 'Action';
      }
      el.setAttribute('data-label', btnText || el.textContent || 'Action');
      var act = p.action !== undefined ? p.action : (p.onClick || p.event || p.actionName || id);
      el.onclick = function() { dispatchAction(id, act, el); };
      return el;
    }
    el = document.createElement('div'); el.className = 'a2-unknown';
    el.textContent = comp.type + (p.text ? ': ' + resolveVal(p.text, '') : '');
    return el;
  }

  function pickRootIds() {
    if (state.root && state.components[state.root]) return [state.root];
    if (state.components['root']) return ['root'];
    // Find unreferenced top-level components.
    var referenced = {};
    state.order.forEach(function(id) {
      var c = state.components[id];
      if (!c || !c.props) return;
      var p = c.props;
      var addRef = function(x) { if (typeof x === 'string') referenced[x] = true; };
      if (Array.isArray(p.children)) p.children.forEach(addRef);
      if (p.children && Array.isArray(p.children.explicitList)) p.children.explicitList.forEach(addRef);
      if (typeof p.child === 'string') addRef(p.child);
      var tabs = Array.isArray(p.tabItems) ? p.tabItems : (Array.isArray(p.tabs) ? p.tabs : []);
      tabs.forEach(function(ti) {
        if (!ti) return;
        if (typeof ti.child === 'string') addRef(ti.child);
        if (Array.isArray(ti.children)) ti.children.forEach(addRef);
        if (typeof ti.content === 'string') addRef(ti.content);
      });
      var rows = Array.isArray(p.rows) ? p.rows : (Array.isArray(p.data) ? p.data : []);
      rows.forEach(function(r) {
        if (Array.isArray(r)) r.forEach(addRef);
        else if (r && typeof r === 'object') Object.keys(r).forEach(function(k) { addRef(r[k]); });
      });
    });
    var roots = state.order.filter(function(id) { return !referenced[id] && state.components[id]; });
    if (roots.length > 0) return roots;
    if (state.order.length > 0) return [state.order[0]];
    return [];
  }

  function render() {
    var rootEl = document.getElementById('a2ui-root');
    if (!rootEl) return;
    if (state.deleted) { rootEl.innerHTML = ''; scheduleResize(); return; }
    var roots = pickRootIds();
    if (roots.length === 0) return;
    rootEl.innerHTML = '';
    if (roots.length === 1) {
      var node = renderNode(roots[0], 0);
      if (node) rootEl.appendChild(node);
    } else {
      var card = document.createElement('div'); card.className = 'card a2-card';
      roots.forEach(function(rid) {
        var n = renderNode(rid, 0);
        if (n) card.appendChild(n);
      });
      rootEl.appendChild(card);
    }
    scheduleResize();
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

// a2uiHasRenderableContent reports whether a decoded A2UI JSON object/array
// actually contains at least one renderable component (so partial or empty
// metadata-only objects like {"title":"..."} never render as blank white cards).
func a2uiHasRenderableContent(v any) bool {
	switch x := v.(type) {
	case []any:
		for _, item := range x {
			if a2uiHasRenderableContent(item) {
				return true
			}
		}
		return false
	case map[string]any:
		for _, key := range []string{"components", "elements", "nodes"} {
			switch c := x[key].(type) {
			case []any:
				if len(c) > 0 {
					return true
				}
			case map[string]any:
				if len(c) > 0 {
					return true
				}
			}
		}
		if su, ok := x["surfaceUpdate"].(map[string]any); ok {
			if a2uiHasRenderableContent(su) {
				return true
			}
		}
		if msgs, ok := x["messages"].([]any); ok {
			if a2uiHasRenderableContent(msgs) {
				return true
			}
		}
		if _, ok := x["type"].(string); ok {
			return true
		}
		if _, ok := x["component"]; ok {
			return true
		}
	}
	return false
}

// a2uiHasInternalHeading reports whether the A2UI payload already renders a
// heading (Text h1..h4 or Card with title), so bpWidget does not draw a
// duplicate title above the card.
func a2uiHasInternalHeading(v any) bool {
	switch x := v.(type) {
	case []any:
		for _, item := range x {
			if a2uiHasInternalHeading(item) {
				return true
			}
		}
	case map[string]any:
		// Check component node itself.
		if t, ok := x["type"].(string); ok {
			tl := strings.ToLower(t)
			if tl == "text" || tl == "heading" {
				hint := strings.ToLower(fmt.Sprint(x["usageHint"]))
				variant := strings.ToLower(fmt.Sprint(x["variant"]))
				if tl == "heading" || hint == "h1" || hint == "h2" || hint == "h3" || hint == "h4" ||
					variant == "h1" || variant == "h2" || variant == "h3" || variant == "h4" {
					return true
				}
				if props, ok := x["props"].(map[string]any); ok {
					ph := strings.ToLower(fmt.Sprint(props["usageHint"]))
					pv := strings.ToLower(fmt.Sprint(props["variant"]))
					if ph == "h1" || ph == "h2" || ph == "h3" || ph == "h4" ||
						pv == "h1" || pv == "h2" || pv == "h3" || pv == "h4" {
						return true
					}
				}
			}
			if (tl == "card" || tl == "panel") && x["title"] != nil && strings.TrimSpace(fmt.Sprint(x["title"])) != "" {
				return true
			}
		}
		// Standard wrapped A2UI form: { component: { Text: { usageHint: "h3" } } }
		if comp, ok := x["component"].(map[string]any); ok {
			for k, val := range comp {
				kl := strings.ToLower(k)
				if m, ok := val.(map[string]any); ok {
					if kl == "text" || kl == "heading" {
						hint := strings.ToLower(fmt.Sprint(m["usageHint"]))
						variant := strings.ToLower(fmt.Sprint(m["variant"]))
						if kl == "heading" || hint == "h1" || hint == "h2" || hint == "h3" || hint == "h4" ||
							variant == "h1" || variant == "h2" || variant == "h3" || variant == "h4" {
							return true
						}
					}
					if (kl == "card" || kl == "panel") && m["title"] != nil && strings.TrimSpace(fmt.Sprint(m["title"])) != "" {
						return true
					}
				}
			}
		}
		for _, key := range []string{"components", "elements", "nodes", "messages", "children"} {
			if sub, ok := x[key]; ok && a2uiHasInternalHeading(sub) {
				return true
			}
		}
		if su, ok := x["surfaceUpdate"]; ok && a2uiHasInternalHeading(su) {
			return true
		}
	}
	return false
}

// a2uiNormalizePayload turns raw JSON or JSONL A2UI content into a valid JSON
// string (either a single object or an array of objects) suitable for injection
// into the client-side A2UI runtime. Returns ok=false while partial streaming JSON
// has no complete renderable component yet.
func a2uiNormalizePayload(raw []byte) (normalizedJSON string, title, desc string, hasHeading bool, ok bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", "", "", false, false
	}
	var obj map[string]any
	if json.Unmarshal(trimmed, &obj) == nil {
		if !a2uiHasRenderableContent(obj) {
			return "", "", "", false, false
		}
		title, _ = obj["title"].(string)
		desc, _ = obj["description"].(string)
		hasHeading = a2uiHasInternalHeading(obj)
		b, err := json.Marshal(obj)
		if err == nil {
			return string(b), title, desc, hasHeading, true
		}
	}
	var arr []any
	if json.Unmarshal(trimmed, &arr) == nil && len(arr) > 0 {
		if !a2uiHasRenderableContent(arr) {
			return "", "", "", false, false
		}
		hasHeading = a2uiHasInternalHeading(arr)
		b, err := json.Marshal(arr)
		if err == nil {
			return string(b), "", "", hasHeading, true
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
	if len(msgs) == 0 || !a2uiHasRenderableContent(msgs) {
		return "", "", "", false, false
	}
	hasHeading = a2uiHasInternalHeading(msgs)
	b, err := json.Marshal(msgs)
	if err != nil {
		return "", "", "", false, false
	}
	return string(b), title, desc, hasHeading, true
}

func a2uiHTMLFragment(normalizedJSON string) string {
	safe := strings.ReplaceAll(normalizedJSON, "</", `<\/`)
	return "<style>" + a2uiClientCSS + "</style>\n" +
		"<div id=\"a2ui-root\"></div>\n" +
		"<script>window.__A2UI_INITIAL__=" + safe + ";" + a2uiClientJS + "</script>"
}

// bpA2UI renders an a2uiSurface tool part using the themed interactive widget WebView.
func (a *App) bpA2UI(c *ui.Context, p *theme.Palette, key string, in *bpgInput, streaming bool) {
	if streaming {
		// Wait until the full A2UI payload arrives before mounting WebView so
		// we always use zero-CDN bpgFullDoc (never half-loaded bpgShellDoc).
		bpgLoadingBox(c, p, time.Now())
		return
	}
	norm, title, desc, hasHeading, ok := a2uiNormalizePayload(in.raw)
	if !ok {
		return
	}
	if in.title != "" {
		title = in.title
	}
	if in.desc != "" {
		desc = in.desc
	}
	if hasHeading {
		title = ""
	}
	wIn := &bpgInput{
		title: title,
		desc:  desc,
		html:  a2uiHTMLFragment(norm),
	}
	a.bpWidget(c, p, "a2ui/"+key, wIn, false)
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

// a2uiActionView is the clean, human-readable display of a sent [A2UI Action]
// user bubble so users see a concise confirmation chip instead of raw JSON.
type a2uiActionView struct {
	Label  string
	Fields []a2uiActionField
}

type a2uiActionField struct {
	Key   string
	Value string
}

var a2uiFieldLabels = map[string]string{
	"to":        "收件人",
	"recipient": "收件人",
	"cc":        "副本",
	"subject":   "主旨",
	"title":     "標題",
	"body":      "內容",
	"content":   "內容",
	"message":   "訊息",
	"date":      "日期",
	"time":      "時間",
	"start":     "開始",
	"end":       "結束",
	"location":  "地點",
	"status":    "狀態",
	"priority":  "優先度",
	"items":     "項目",
	"tasks":     "待辦",
	"projects":  "專案",
	"notes":     "備註",
	"reason":    "事由",
}

func a2uiHumanKey(k string) string {
	if lbl, ok := a2uiFieldLabels[strings.ToLower(strings.TrimSpace(k))]; ok {
		return lbl
	}
	return k
}

func a2uiCompactValue(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		s := strings.Join(strings.Fields(strings.TrimSpace(x)), " ")
		if utf8.RuneCountInString(s) > 64 {
			rs := []rune(s)
			return string(rs[:64]) + "…"
		}
		return s
	case bool:
		if x {
			return "是"
		}
		return "否"
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case []any:
		if len(x) == 0 {
			return ""
		}
		return fmt.Sprintf("共 %d 項", len(x))
	case map[string]any:
		if len(x) == 0 {
			return ""
		}
		var parts []string
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if s := a2uiCompactValue(x[k]); s != "" {
				parts = append(parts, a2uiHumanKey(k)+"："+s)
				if len(parts) >= 2 {
					break
				}
			}
		}
		return strings.Join(parts, " · ")
	default:
		return strings.TrimSpace(fmt.Sprint(v))
	}
}

// parseA2UIActionDisplay parses a user message created by a2uiFormatAction into
// a compact human-readable view. Returns ok=false for ordinary user messages.
func parseA2UIActionDisplay(raw string) (*a2uiActionView, bool) {
	t := strings.TrimSpace(raw)
	if !strings.HasPrefix(t, "[A2UI Action:") {
		return nil, false
	}
	start := strings.IndexByte(t, '{')
	end := strings.LastIndexByte(t, '}')
	if start < 0 || end <= start {
		return nil, false
	}
	var env struct {
		UserAction struct {
			Name    string         `json:"name"`
			Label   string         `json:"label"`
			Context map[string]any `json:"context"`
		} `json:"userAction"`
	}
	if json.Unmarshal([]byte(t[start:end+1]), &env) != nil {
		return nil, false
	}
	ua := env.UserAction
	if ua.Name == "" && ua.Label == "" {
		return nil, false
	}
	label := strings.TrimSpace(ua.Label)
	if label == "" {
		label = strings.ReplaceAll(strings.TrimSpace(ua.Name), "_", " ")
	}
	keys := make([]string, 0, len(ua.Context))
	for k := range ua.Context {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	// Prioritize recipient/subject before body/items for cleaner previews.
	priority := func(k string) int {
		switch strings.ToLower(k) {
		case "recipient", "to":
			return 1
		case "subject", "title":
			return 2
		case "date", "time", "start":
			return 3
		case "status", "priority":
			return 4
		case "items", "tasks", "projects":
			return 5
		case "body", "content":
			return 8
		default:
			return 6
		}
	}
	sort.SliceStable(keys, func(i, j int) bool {
		pi, pj := priority(keys[i]), priority(keys[j])
		if pi != pj {
			return pi < pj
		}
		return keys[i] < keys[j]
	})
	var fields []a2uiActionField
	for _, k := range keys {
		val := a2uiCompactValue(ua.Context[k])
		if val == "" {
			continue
		}
		fields = append(fields, a2uiActionField{Key: a2uiHumanKey(k), Value: val})
		if len(fields) >= 4 {
			break
		}
	}
	return &a2uiActionView{Label: label, Fields: fields}, true
}

// renderA2UIActionBubble draws a compact, clean confirmation summary for a user
// bubble generated by clicking an A2UI button (instead of dumping raw JSON).
func (a *App) renderA2UIActionBubble(c *ui.Context, p *theme.Palette, av *a2uiActionView, fg ui.Color) {
	ui.Column(c.Key("a2-act")).Gap(4).Children(func() {
		ui.Row(c.Key("a2-act-hd")).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, cmpCheckCircle).Size(14, 14).TextColor(fg.Alpha(0.85)).Shrink(0)
			ui.Text(c, av.Label).FontSize(13.5).LineHeight(1.4).FontWeight(600).TextColor(fg)
		})
		if len(av.Fields) > 0 {
			ui.Column(c.Key("a2-act-fields")).Gap(2).Children(func() {
				for i, f := range av.Fields {
					ui.Text(c.Key("f-"+strconv.Itoa(i)), f.Key+"："+f.Value).
						FontSize(12.5).LineHeight(1.45).TextColor(fg.Alpha(0.78))
				}
			})
		}
	})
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
			if live && seg.partial {
				bpgLoadingBox(c, p, time.Now())
				continue
			}
			norm, title, desc, hasHeading, valid := a2uiNormalizePayload([]byte(seg.text))
			if !valid {
				if live || seg.partial {
					bpgLoadingBox(c, p, time.Now())
				} else {
					markdown.View(c, "```json\n"+seg.text+"\n```", &s.prose)
				}
				continue
			}
			if hasHeading {
				title = ""
			}
			wIn := &bpgInput{
				title: title,
				desc:  desc,
				html:  a2uiHTMLFragment(norm),
			}
			key := fmt.Sprintf("a2ui-fence/%s/%d/%d", m.ID, idx, si)
			a.bpWidget(c, p, key, wIn, false)
		}
	})
	return true
}

// msgA2UICodeBlock renders ```a2ui / ```a2ui-jsonl blocks inside any Markdown
// view (general chat, Bot IM bubbles, Team chats, etc.) as a live interactive
// A2UI widget instead of a raw source code block.
func (a *App) msgA2UICodeBlock(p *theme.Palette) func(c *ui.Context, b *markdown.CodeBlockView) {
	return func(c *ui.Context, b *markdown.CodeBlockView) {
		if b.Open {
			bpgLoadingBox(c, p, time.Now())
			return
		}
		code := b.Code()
		norm, title, desc, hasHeading, valid := a2uiNormalizePayload([]byte(code))
		if !valid {
			a.codeBlock(c, b)
			return
		}
		if hasHeading {
			title = ""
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
			a.bpWidget(c, p, key, wIn, false)
		})
	}
}
