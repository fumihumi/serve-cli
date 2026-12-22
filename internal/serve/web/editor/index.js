import {EditorView, basicSetup} from 'codemirror';
import {Compartment, EditorState, Text, Transaction} from '@codemirror/state';
import {oneDark} from '@codemirror/theme-one-dark';
import {json} from '@codemirror/lang-json';
import {html} from '@codemirror/lang-html';
import {markdown} from '@codemirror/lang-markdown';

const $ = selector => document.querySelector(selector);
const params = new URLSearchParams(location.search);
const query = new URLSearchParams({page: params.get('page'), theme: params.get('theme') || 'dark'});
const light = params.get('theme') === 'light';
document.body.classList.toggle('light', light);

function status(message, error = false) {
  $('#status').textContent = message;
  $('#status').classList.toggle('error', error);
}

async function request(action, body, version) {
  const headers = {'X-Serve-Editor': '1'};
  if (version) headers['If-Match'] = version;
  const response = await fetch('/' + action + '?' + query, {method: 'POST', headers, body});
  if (!response.ok) throw Error(await response.text());
  return response;
}

async function start() {
  const file = await (await request('load')).json();
  const languages = {HTML: html, Markdown: markdown, JSON: json};
  const language = new Compartment();
  const fileName = $('#file-name');
  let name, kind, events, renaming = false;
  let sourceChanged = false, syncingSource = false, externalChange = false;
  function updateFileName() {
    name = file.path.split('/').pop();
    const ext = name.split('.').pop().toLowerCase();
    kind = {md: 'Markdown', markdown: 'Markdown', json: 'JSON', csv: 'CSV', txt: 'TXT', log: 'LOG'}[ext] || 'HTML';
    fileName.textContent = name;
    fileName.title = file.path;
  }
  function watchFile() {
    events?.close();
    const eventQuery = new URLSearchParams({page: new URL(file.url).pathname, source: file.source || ''});
    const stream = new EventSource('/events?' + eventQuery);
    events = stream;
    stream.addEventListener('source', event => {
      if (events !== stream || event.data === file.source) return;
      sourceChanged = true;
      syncSource();
    });
    stream.addEventListener('removed', () => {
      stream.close();
      if (events === stream && !renaming) status('公開が解除されました。未保存の内容はコピーして退避してください', true);
    });
  }
  updateFileName();
  window.addEventListener('pagehide', () => events.close());
  const frame = $('iframe');
  const layout = $('main');
  const splitter = $('#splitter');
  const stacked = matchMedia('(max-width: 760px)');
  let editorShare = 50;
  let drag;
  function resizeSplit(share) {
    editorShare = Math.max(20, Math.min(80, share));
    layout.style.setProperty('--editor-share', editorShare);
    splitter.setAttribute('aria-valuenow', Math.round(editorShare));
    view.requestMeasure();
  }
  function stopDragging() {
    if (!drag) return;
    const {id} = drag;
    drag = null;
    layout.classList.remove('resizing');
    if (splitter.hasPointerCapture(id)) splitter.releasePointerCapture(id);
  }
  function setSplitterOrientation() {
    stopDragging();
    splitter.setAttribute('aria-orientation', stacked.matches ? 'horizontal' : 'vertical');
  }
  stacked.addEventListener('change', setSplitterOrientation);
  setSplitterOrientation();
  splitter.addEventListener('pointerdown', event => {
    if (event.button !== 0 || drag) return;
    event.preventDefault();
    splitter.focus();
    splitter.setPointerCapture(event.pointerId);
    const axis = stacked.matches ? 'clientY' : 'clientX';
    const available = stacked.matches ? layout.clientHeight - splitter.offsetHeight : layout.clientWidth - splitter.offsetWidth;
    drag = {id: event.pointerId, axis, start: event[axis], share: editorShare, available};
    layout.classList.add('resizing');
  });
  splitter.addEventListener('pointermove', event => {
    if (drag?.id === event.pointerId && drag.available > 0) {
      resizeSplit(drag.share + (event[drag.axis] - drag.start) / drag.available * 100);
    }
  });
  for (const type of ['pointerup', 'pointercancel', 'lostpointercapture']) {
    splitter.addEventListener(type, event => {
      if (drag?.id === event.pointerId) stopDragging();
    });
  }
  splitter.addEventListener('keydown', event => {
    const decrease = stacked.matches ? 'ArrowUp' : 'ArrowLeft';
    const increase = stacked.matches ? 'ArrowDown' : 'ArrowRight';
    const sizes = {[decrease]: editorShare - 5, [increase]: editorShare + 5, Home: 20, End: 80};
    if (!Object.hasOwn(sizes, event.key)) return;
    event.preventDefault();
    resizeSplit(sizes[event.key]);
  });
  const base = document.createElement('base');
  base.href = file.url;
  let mode, timer, generation = 0, saved, saving = false;
  let updatingCheck = false, autoDoc, toastTimer;
  function notify(message) {
    const toast = $('#updated');
    toast.textContent = message;
    toast.hidden = false;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => { toast.hidden = true; }, 1700);
  }
  function bindChecks(doc, ranges, ticket) {
    doc.addEventListener('change', event => {
      const box = event.target;
      if (!event.isTrusted || !box.matches('input[type=checkbox][data-serve-check]')) return;
      const range = ranges[box.dataset.serveCheck];
      if (renaming || !range || generation !== ticket) {
        box.checked = !box.checked;
        return;
      }
      const auto = !dirty() || autoDoc === view.state.doc;
      const insert = box.checked ? ' checked' : '';
      const delta = insert.length - (range.To - range.From);
      updatingCheck = true;
      try {
        view.dispatch({changes: {from: range.From, to: range.To, insert}, userEvent: 'input.checkbox'});
      } finally { updatingCheck = false; }
      // Keep the iframe and its scroll position while adjusting subsequent offsets.
      for (const next of ranges) {
        if (next.From > range.From) { next.From += delta; next.To += delta; }
      }
      range.To = range.From + insert.length;
      if (auto) {
        autoDoc = view.state.doc;
        save();
      } else {
        notify('ソースに反映しました。⌘S で保存');
      }
    });
  }
  function preview(delay) {
    clearTimeout(timer);
    const ticket = ++generation;
    if (mode === 'edit') return;
    timer = setTimeout(async () => {
      try {
        let source = view.state.doc.toString();
        let ranges;
        if (kind !== 'HTML') source = await (await request('preview', source)).text();
        else if (/checkbox/i.test(source)) {
          const result = await (await request('preview', source)).json();
          source = result.html;
          ranges = result.ranges;
        }
        if (ticket !== generation) return;
        frame.onload = () => {
          const doc = frame.contentDocument;
          if (!doc || ticket !== generation) return;
          doc.addEventListener('keydown', handleEscape, true);
          doc.addEventListener('pointerdown', () => { escapeUntil = 0; });
          if (ranges) bindChecks(doc, ranges, ticket);
        };
        frame.srcdoc = '<!doctype html>' + base.outerHTML + source;
      } catch (e) {
        if (ticket === generation) status(e.message, true);
      }
    }, delay);
  }

  const lineEnding = new Compartment();
  const separator = text => EditorState.lineSeparator.of(text.includes('\r\n') ? '\r\n' : '\n');
  const view = new EditorView({
    parent: $('#source'),
    doc: file.text,
    extensions: [
      basicSetup, language.of(languages[kind]?.() || []), light ? [] : oneDark,
      lineEnding.of(separator(file.text)),
      EditorView.updateListener.of(update => {
        if (update.docChanged) {
          refresh();
          if (!updatingCheck) preview(320);
          if (externalChange && !dirty()) {
            sourceChanged = true;
            queueMicrotask(syncSource);
          }
        }
        if (update.docChanged || update.selectionSet) position();
      })
    ]
  });
  saved = view.state.doc;
  function dirty() { return !saved.eq(view.state.doc); }
  function refresh() {
    const changed = dirty();
    document.title = (changed ? '● ' : '') + name + ' · serve';
    $('#save').disabled = saving || renaming || !changed;
    if (externalChange && !saving && !renaming) {
      status('外部で変更されました。未保存の内容は保持されています', true);
    } else {
      status((renaming ? '名前を変更中…' : saving ? '保存中…' : changed ? '● 未保存' : '保存済み') +
        (kind === 'HTML' ? '　·　プレビューでは JS 無効' : ''));
    }
  }
  async function syncSource() {
    if (!sourceChanged || syncingSource || saving || renaming) return;
    const url = file.url;
    const version = file.version;
    sourceChanged = false;
    syncingSource = true;
    try {
      const latest = await (await request('load')).json();
      if (file.url !== url) return;
      if (saving || renaming || file.version !== version) {
        sourceChanged = true;
        return;
      }
      file.source = latest.source;
      if (latest.version === version) {
        if (externalChange) {
          externalChange = false;
          refresh();
        }
        return;
      }
      if (dirty()) {
        externalChange = true;
        refresh();
        return;
      }
      const doc = Text.of(latest.text.split(/\r\n?|\n/));
      const cursor = Math.min(view.state.selection.main.head, doc.length);
      file.version = latest.version;
      saved = doc;
      externalChange = false;
      view.dispatch({
        changes: {from: 0, to: view.state.doc.length, insert: doc},
        selection: {anchor: cursor},
        effects: lineEnding.reconfigure(separator(latest.text)),
        annotations: Transaction.addToHistory.of(false)
      });
      refresh();
      notify('✓ 外部の変更を反映しました');
    } catch (error) {
      if (file.url === url && !saving && !renaming) status(error.message, true);
    } finally {
      syncingSource = false;
      syncSource();
    }
  }
  function position() {
    const cursor = view.state.selection.main.head;
    const line = view.state.doc.lineAt(cursor);
    $('#position').textContent = kind + '　Ln ' + line.number + ', Col ' + (cursor - line.from + 1);
  }
  function switchMode(next) {
    mode = next;
    stopDragging();
    layout.classList.toggle('split', mode === 'split');
    splitter.hidden = mode !== 'split';
    for (const button of document.querySelectorAll('[data-mode]')) {
      button.setAttribute('aria-pressed', button.dataset.mode === mode);
    }
    $('#source').hidden = mode === 'preview';
    frame.hidden = mode === 'edit';
    preview(0);
    if (mode !== 'preview') { view.requestMeasure(); view.focus(); }
  }
  for (const button of document.querySelectorAll('[data-mode]')) {
    button.onclick = () => switchMode(button.dataset.mode);
  }
  async function save() {
    if (saving || renaming || !dirty()) return;
    const state = view.state;
    saving = true;
    refresh();
    try {
      const result = await (await request('save', state.sliceDoc(), file.version)).json();
      file.version = result.version;
      file.source = result.source;
      externalChange = false;
      saved = state.doc;
      notify('✓ Updated');
      saving = false;
      refresh();
      if (dirty() && autoDoc === view.state.doc) save();
    } catch (e) {
      autoDoc = null;
      saving = false;
      refresh();
      status(e.message, true);
    } finally {
      syncSource();
    }
  }
  $('#save').onclick = save;
  const fileMenu = $('#file-menu');
  const renameButton = $('#rename');
  const renameInput = $('#file-rename');
  $('header').addEventListener('contextmenu', event => {
    if (event.target === renameInput || !fileMenu.showPopover) return;
    event.preventDefault();
    if (renaming || !renameInput.hidden) return;
    renameButton.disabled = saving;
    if (!fileMenu.matches(':popover-open')) fileMenu.showPopover();
    fileMenu.style.left = Math.max(0, Math.min(event.clientX, innerWidth - fileMenu.offsetWidth)) + 'px';
    fileMenu.style.top = Math.max(0, Math.min(event.clientY, innerHeight - fileMenu.offsetHeight)) + 'px';
    renameButton.focus();
  });
  renameButton.onclick = () => {
    fileMenu.hidePopover();
    if (saving) return;
    fileName.hidden = true;
    renameInput.hidden = false;
    renameInput.value = name;
    renameInput.focus();
    const extension = name.lastIndexOf('.');
    renameInput.setSelectionRange(0, extension > 0 ? extension : name.length);
  };
  function closeRename(focus) {
    renameInput.hidden = true;
    fileName.hidden = false;
    if (focus) fileName.focus();
  }
  renameInput.addEventListener('blur', () => {
    if (!renaming) closeRename(false);
  });
  renameInput.addEventListener('keydown', async event => {
    if (event.isComposing || (event.key !== 'Enter' && event.key !== 'Escape')) return;
    event.preventDefault();
    event.stopPropagation();
    if (renaming || saving) return;
    const nextName = renameInput.value;
    if (event.key === 'Escape' || nextName === name) {
      closeRename(true);
      return;
    }
    renaming = true;
    renameInput.readOnly = true;
    refresh();
    try {
      const result = await (await request('rename', nextName, file.version)).json();
      const oldKind = kind;
      file.path = file.path.slice(0, -name.length) + nextName;
      file.url = new URL(result.URL, file.url).href;
      file.version = result.Version;
      query.set('page', decodeURIComponent(result.URL));
      history.replaceState(history.state, '', '?' + query);
      base.href = file.url;
      updateFileName();
      if (kind !== oldKind) view.dispatch({effects: language.reconfigure(languages[kind]?.() || [])});
      position();
      watchFile();
      preview(0);
      closeRename(document.activeElement === renameInput || document.activeElement === document.body);
      renaming = false;
      refresh();
      notify('✓ 名前を変更しました');
    } catch (error) {
      renaming = false;
      refresh();
      renameInput.focus();
      status(error.message, true);
    } finally {
      renameInput.readOnly = false;
      syncSource();
    }
  });
  $('#vscode').onclick = async () => {
    if (renaming) return;
    try { await request('vscode', null, file.version); }
    catch (e) { status(e.message, true); }
  };
  let leaving = false;
  function returnToViewer() {
    if (saving || renaming || leaving) return;
    if (dirty() && !window.confirm('未保存の変更を破棄して通常表示に戻りますか？')) return;
    leaving = true;
    location.assign(file.url);
  }
  $('#back').onclick = returnToViewer;
  window.addEventListener('pageshow', event => {
    leaving = false;
    if (event.persisted) watchFile();
  });

  // Let CodeMirror handle Escape in search, completion and multiple selections first.
  let escapeUntil = 0;
  window.addEventListener('blur', () => { escapeUntil = 0; });
  window.addEventListener('pointerdown', () => { escapeUntil = 0; });
  window.addEventListener('keydown', handleEscape, true);
  function handleEscape(event) {
    if (event.repeat || event.target === renameInput || fileMenu.matches(':popover-open')) return;
    const deadline = escapeUntil;
    escapeUntil = 0;
    if (event.key !== 'Escape' || event.defaultPrevented || event.isComposing ||
        event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    const selection = view.state.selection;
    if (event.currentTarget === window && ($('#source .cm-search, #source .cm-tooltip-autocomplete') ||
        selection.ranges.length > 1 || !selection.main.empty)) return;
    const now = performance.now();
    if (now < deadline) {
      event.preventDefault();
      returnToViewer();
    } else {
      escapeUntil = now + 600;
    }
  }
  window.addEventListener('beforeunload', event => {
    if (leaving) return;
    if (dirty() || saving || renaming) { event.preventDefault(); event.returnValue = true; }
  });
  window.addEventListener('keydown', event => {
    if (!(event.metaKey || event.ctrlKey) || event.shiftKey || event.altKey) return;
    const key = event.key.toLowerCase();
    if (key !== 's' && key !== 'e') return;
    event.preventDefault();
    if (key === 's') save();
    else switchMode(mode === 'preview' ? 'split' : 'preview');
  }, true);
  refresh();
  position();
  switchMode(innerWidth > 760 ? 'split' : 'edit');
  watchFile();
}
start().catch(e => status(e.message, true));
