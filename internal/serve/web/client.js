(() => {
  let renderedSource = document.currentScript?.dataset.serveSource;
  function start() {
    if (!document.querySelector('link[rel~="icon" i]')) {
      const icon = document.createElement('link');
      icon.rel = 'icon';
      icon.type = 'image/svg+xml';
      icon.href = new URL('/__serve/favicon.svg', location.origin).href;
      document.head.append(icon);
    }
    const isPortal = document.documentElement.hasAttribute('data-serve-portal');
    const isDataViewer = document.documentElement.hasAttribute('data-serve-viewer');
    const folderPrefix = document.documentElement.dataset.serveFolder || '';
    const currentRoute = isPortal ? '/' : decodeURIComponent(location.pathname);
    const previewPath = /\.(html?|md|markdown|(?:json|csv|txt|log)(?:\.gz)?|log\.\d+\.gz)$/i;
    const isFilePreview = !isPortal && !folderPrefix && previewPath.test(currentRoute);
    const host = document.createElement('div');
    host.id = '__serve-sidebar';
    host.style.cssText = 'all:initial!important;position:fixed!important;inset:0!important;z-index:2147483647!important;pointer-events:none!important;';
    const shadow = host.attachShadow({mode: 'open'});
    shadow.innerHTML = `
      <style>
        :host {
          --surface: #181c24; --text: #e5eaf2; --border: #343b48; --muted: #a5b1c2;
          --button: #242b37; --hover: #343e4f; --link-hover: #262e3b;
          --active: #263e66; --active-text: #b5d0ff;
        }
        :host([data-theme="light"]) {
          --surface: #f8fafc; --text: #182230; --border: #dce2eb; --muted: #64748b;
          --button: #fff; --hover: #e8edf5; --link-hover: #e9edf4;
          --active: #e0eaff; --active-text: #174baf;
        }
        * { box-sizing: border-box; }
        [hidden] { display: none !important; }
        aside {
          position: absolute; z-index: 3; inset: 0 auto 0 0; width: var(--serve-sidebar-width, 280px);
          container: serve-sidebar / inline-size;
          display: flex; flex-direction: column; pointer-events: auto;
          background: var(--surface); color: var(--text);
          border-right: 1px solid var(--border);
          font: 14px/1.5 system-ui, sans-serif; text-align: left;
        }
        header { display: flex; align-items: center; gap: 6px; padding: 18px 12px; }
        header strong { font-size: 16px; flex: 1 0 auto; white-space: nowrap; }
        #count { color: var(--muted); font-size: 12px; white-space: nowrap; min-width: 0; overflow: hidden; text-overflow: ellipsis; }
        @container serve-sidebar (max-width: 255px) {
          #tree-actions:not([hidden]) ~ #theme { display: none; }
        }
        @container serve-sidebar (max-width: 210px) {
          #count:has(+ #tree-actions:not([hidden])) { display: none; }
        }
        @container serve-sidebar (max-width: 220px) { #theme { display: none; } }
        @container serve-sidebar (max-width: 185px) {
          header { gap: 4px; padding-inline: 5px; }
          #count { display: none; }
        }
        button {
          flex-shrink: 0;
          cursor: pointer; border: 1px solid var(--border); border-radius: 7px;
          background: var(--button); color: var(--text); padding: 5px 10px;
          font: 14px/1.5 system-ui, sans-serif;
        }
        button:hover { background: var(--hover); }
        button:focus-visible, a:focus-visible { outline: 2px solid #568aee; outline-offset: 2px; }
        #open { position: absolute; z-index: 2; top: 8px; left: 12px; pointer-events: auto; box-shadow: 0 2px 8px #0002; }
        #file-bar {
          position: absolute; inset: 0 0 auto 0; height: 50px; display: flex; align-items: center;
          padding: 0 12px; gap: 6px; pointer-events: auto; background: var(--surface);
          border-bottom: 1px solid var(--border); color: var(--text); container-type: inline-size;
        }
        @media (min-width: 701px) { #open[hidden] + #file-bar { left: var(--serve-sidebar-width); } }
        #open:not([hidden]) + #file-bar { padding-left: 58px; }
        #file-bar button.copy {
          display: flex; align-items: center; gap: 7px; padding: 5px 8px; font-size: 13px;
          border: 0; background: transparent; color: var(--muted); white-space: nowrap;
        }
        #file-bar button.copy:hover { background: var(--hover); color: var(--text); }
        #file-bar #copy-name { flex: 0 1 auto; min-width: 0; color: var(--text); font-weight: 600; }
        #copy-name span { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
        #file-bar > .rename-input { max-width: 36ch; padding: 5px 8px; font: 600 13px/1.5 system-ui, sans-serif; }
        .copy svg { width: 15px; height: 15px; flex: none; fill: none; stroke: currentColor; stroke-width: 1.5; }
        #file-bar #content-width { position: static; margin-left: auto; box-shadow: none; flex: none; }
        @container (max-width: 400px) {
          #file-bar button.copy { padding-inline: 4px; gap: 4px; }
          #copy-name svg { display: none; }
          #copy-path span { font-size: 0; }
          #copy-path span::after { content: "パス"; font-size: 12px; }
          #content-width button { padding-inline: 5px; }
        }
        #content-width { position: absolute; z-index: 1; top: 6px; right: 12px; display: flex; gap: 2px; padding: 2px; pointer-events: auto; background: var(--surface); border: 1px solid var(--border); border-radius: 7px; box-shadow: 0 2px 8px #0002; }
        #content-width button { border: 0; border-radius: 4px; padding: 3px 9px; font-size: 12px; background: transparent; color: var(--muted); }
        #content-width button[aria-pressed="true"] { background: var(--active); color: var(--active-text); }
        #content-width button:hover { background: var(--hover); }
        #tree-actions { display: flex; gap: 4px; }
        #tree-actions button { display: grid; place-items: center; width: 28px; height: 30px; padding: 0; }
        .tree-icon { display: grid; gap: 0; transform: translateY(-2px); }
        .tree-icon::before, .tree-icon::after {
          content: ''; width: 6px; height: 6px; border: solid currentColor; border-width: 0 1.5px 1.5px 0; transform: rotate(45deg);
        }
        #collapse-folders .tree-icon { transform: rotate(180deg) translateY(-2px); }
        #move-root, #move-hint { display: none; }
        .moving :is(header, footer) { position: relative; }
        .moving header > :not(#move-root), .moving footer > :not(#move-hint) { visibility: hidden; }
        .moving :is(#move-root, #move-hint) {
          display: flex; align-items: center; position: absolute; inset: 8px 10px;
          padding: 6px 10px; font-size: 12px; color: var(--active-text); background: var(--active);
          border-radius: 6px; overflow-wrap: anywhere; overflow: auto;
        }
        .moving #move-root { gap: 4px; padding: 0; background: transparent; align-items: stretch; }
        #move-root > div { display: grid; place-items: center; flex: 1; padding: 2px; text-align: center; border: 1px dashed currentColor; border-radius: 6px; overflow: auto; }
        .moving #move-hint { display: block; top: auto; min-height: 60px; max-height: 25vh; white-space: pre-wrap; }
        .moving summary.drop-target > :is(a, button, .watch-label) { display: none; }
        .moving summary.drop-target::after {
          content: 'ここへ'; position: absolute; right: 8px; padding: 1px 5px;
          border-radius: 4px; background: var(--active-text); color: var(--active); font-size: 11px;
        }
        .moving #move-hint.warning { border-left: 3px solid #e3a433; font-weight: 600; }
        .moving .drag-source { opacity: .5; }
        .moving .drop-target { outline: 2px solid #528df4; outline-offset: -2px; background: var(--active); color: var(--active-text); }
        .moving .drop-denied { outline: 1px dashed #e56b70; outline-offset: -2px; }
        .moving summary > * { pointer-events: none; }
        nav { overflow: auto; flex: 1; padding: 0 10px 12px; }
        ul { margin: 0; padding: 0; list-style: none; }
        li + li { margin-top: 2px; }
        a { display: block; color: inherit; text-decoration: none; padding: 10px; border-radius: 8px; overflow-wrap: anywhere; }
        #home { display: inline; padding: 0; border-radius: 2px; }
        a:hover { background: var(--link-hover); }
        a[aria-current="page"] { background: var(--active); color: var(--active-text); }
        nav a { padding: 6px 8px; border-radius: 5px; font-size: 13px; }
        .file-name, .folder-name { display: block; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
        .rename-input {
          flex: 1; min-width: 0; padding: 0 3px; border: 1px solid #568aee; border-radius: 3px;
          background: var(--surface); color: var(--text); font: inherit;
        }
        .file-row:has(.rename-input) { padding: 5px 57px 5px 8px; }
        .file-row > .rename-input { width: 100%; font-size: 13px; }
        .watch-label { color: var(--muted); font-size: 11px; white-space: nowrap; }
        .root-watch { padding: 6px 8px; }
        summary { position: relative; display: flex; align-items: center; gap: 6px; padding: 6px 8px; padding-right: 58px; cursor: pointer; list-style: none; border-radius: 5px; font-size: 13px; }
        summary::-webkit-details-marker { display: none; }
        summary::before { content: '›'; flex: 0 0 10px; color: var(--muted); font-size: 16px; line-height: 1; transform-origin: 4px 50%; }
        details[open] > summary::before { transform: rotate(90deg); }
        summary:hover { background: var(--link-hover); }
        summary:focus-visible { outline: 2px solid #568aee; outline-offset: -2px; }
        details > ul, .linked-pages { margin: 2px 0 4px 12px; padding-left: 6px; border-left: 1px solid var(--border); }
        .file-row { position: relative; }
        .file-row a { padding-right: 57px; }
        nav a.folder-index, nav button.unpublish, nav button.trash {
          position: absolute; top: 50%; transform: translateY(-50%); right: 28px;
          display: grid; place-items: center; width: 25px; height: 25px;
          padding: 0; border: none; border-radius: 5px; background: transparent;
          color: var(--muted); font: 14px/1 system-ui; opacity: .55;
        }
        nav button.unpublish { right: 2px; font-size: 17px; }
        nav button.trash { right: 2px; font-size: 16px; }
        nav .file-row button.unpublish { right: 28px; }
        nav button.trash:hover, #item-trash:hover { background: #f8717126; color: #f87171; }
        .file-row:is(:hover, :focus-within) .trash { opacity: 1; }
        nav a.folder-index:hover { background: var(--hover); }
        summary:hover .folder-index, .folder-index:focus-visible,
        :is(summary, .file-row):is(:hover, :focus-within) .unpublish { opacity: 1; }
        nav button.unpublish:hover, #item-close:hover { background: #f8717126; color: #f87171; }
        #item-menu {
          position: fixed; inset: auto; margin: 0; width: 148px; padding: 5px;
          border: 1px solid var(--border); border-radius: 9px; background: var(--surface);
          pointer-events: auto; box-shadow: 0 6px 24px #0004;
        }
        #item-menu button { width: 100%; text-align: left; border: none; background: transparent; }
        #item-menu button:hover { background: var(--hover); }
        footer { padding: 12px 16px; border-top: 1px solid var(--border); font-size: 12px; color: var(--muted); }
        #resize {
          position: absolute; top: 0; bottom: 0; right: -4px; width: 9px;
          cursor: col-resize; touch-action: none; outline: none;
        }
        #resize:hover, #resize:focus-visible, :host([data-resizing]) #resize { background: #568aee80; }
        :host([data-resizing]) aside { user-select: none; }
        footer { display: grid; gap: 8px; }
        #filter {
          width: 100%; min-width: 0; padding: 5px 9px; border: 1px solid var(--border); border-radius: 7px;
          background: var(--button); color: var(--text); font: 14px/1.5 system-ui, sans-serif;
        }
        #filter::placeholder { color: var(--muted); }
        #filter:focus-visible { outline: 2px solid #568aee; outline-offset: 1px; }
        #empty { margin: 8px; color: var(--muted); font-size: 13px; }
        #hint { padding-inline: 11px; }
        #notices { position: fixed; bottom: 20px; right: 20px; z-index: 4; display: grid; justify-items: end;
          gap: 8px; max-width: calc(100vw - 40px); font: 13px/1.5 system-ui, sans-serif; }
        #undos { display: grid; gap: 8px; max-height: 55vh; overflow: auto; pointer-events: auto; }
        #undos:empty { display: none; }
        .undo { display: flex; align-items: center; gap: 10px; max-width: min(460px, calc(100vw - 40px));
          padding: 10px 12px; border: 1px solid var(--border); background: var(--surface); color: var(--text);
          border-radius: 10px; box-shadow: 0 4px 18px #0003; }
        .undo span { min-width: 0; overflow-wrap: anywhere; }
        .undo button { background: var(--active); color: var(--active-text); font-size: 13px; font-weight: 600; }
        .undo button:hover { border-color: currentColor; }
        #updated { padding: 10px 16px; border-radius: 9px;
          background: #203931; color: #adf3d0; box-shadow: 0 4px 18px #0003; font: 13px/1.5 system-ui; }
        #updated.error { background: #542d2d; color: #ffe0da; }
        dialog {
          pointer-events: auto; width: min(600px, calc(100vw - 32px)); max-height: 75vh;
          margin: min(15vh, 120px) auto; padding: 0; border: 1px solid var(--border);
          border-radius: 12px; background: var(--surface); color: var(--text);
          box-shadow: 0 24px 80px #0008; font: 14px/1.5 system-ui, sans-serif;
        }
        dialog[open] { display: flex; flex-direction: column; }
        dialog::backdrop { background: #0009; }
        #publish-link form { padding: 20px; }
        #publish-link p { margin: 0 0 16px; overflow-wrap: anywhere; }
        #publish-link .actions { display: flex; justify-content: flex-end; gap: 8px; }
        #publish-link button[value="publish"] { background: var(--active); color: var(--active-text); }
        #query { flex-shrink: 0; width: 100%; padding: 18px; border: 0; border-bottom: 1px solid var(--border); outline: none; background: var(--surface); color: var(--text); font: 16px/1.5 system-ui, sans-serif; }
        #query::placeholder { color: var(--muted); }
        #commands { overflow: auto; padding: 8px; min-height: 0; }
        #commands li { padding: 10px 12px; cursor: pointer; border-radius: 7px; overflow-wrap: anywhere; }
        #commands li[aria-selected="true"] { background: var(--active); color: var(--active-text); }
        #commands .name { display: block; font-weight: 600; }
        #commands .route { display: block; color: var(--muted); font-size: 11px; margin-top: 3px; }
        #palette-empty { padding: 24px; text-align: center; color: var(--muted); }
        .palette-hint { padding: 10px 18px; border-top: 1px solid var(--border); color: var(--muted); font-size: 12px; }
      </style>
      <button id="open" type="button" aria-label="サイドバーを開く" aria-controls="panel" aria-expanded="false" aria-keyshortcuts="Control+B" title="サイドバーを開く（Ctrl+B）" hidden>☰</button>
      <div id="file-bar" role="group" aria-label="表示中のファイル" hidden>
        <button id="copy-name" class="copy" type="button" aria-label="ファイル名をコピー"><span></span></button>
        <button id="copy-path" class="copy" type="button" title="フルパスをコピー" aria-label="フルパスをコピー"><span>フルパス</span></button>
      </div>
      <div id="content-width" role="group" aria-label="本文の横幅">
        <button id="width-normal" type="button" aria-pressed="true" title="本文を元の横幅で表示">通常</button>
        <button id="width-wide" type="button" aria-pressed="false" title="本文を画面の横幅に広げる">広め</button>
      </div>
      <aside id="panel" aria-label="serve のページ一覧">
        <header>
          <div id="move-root"></div>
          <strong><a id="home" aria-label="ポータルへ戻る" title="ポータルへ戻る" target="_self">serve</a></strong>
          <span id="count"></span>
          <div id="tree-actions" role="group" aria-label="フォルダの開閉" hidden>
            <button id="expand-folders" type="button" aria-label="すべて開く" title="すべて開く" aria-controls="page-tree"><span class="tree-icon" aria-hidden="true"></span></button>
            <button id="collapse-folders" type="button" aria-label="すべて折りたたむ" title="すべて折りたたむ" aria-controls="page-tree"><span class="tree-icon" aria-hidden="true"></span></button>
          </div>
          <button id="theme" type="button"></button>
          <button id="close" type="button" aria-label="サイドバーを閉じる" aria-controls="panel" aria-expanded="true" aria-keyshortcuts="Control+B" title="サイドバーを閉じる（Ctrl+B）">‹</button>
        </header>
        <nav aria-label="公開中のページと監視フォルダ">
          <ul id="page-tree"></ul>
          <p id="empty" role="status" hidden>一致するファイルがありません</p>
        </nav>
        <footer>
          <div id="move-hint" role="status"></div>
          <input id="filter" type="search" placeholder="検索…" aria-label="公開ファイルを絞り込む" aria-controls="page-tree" title="! 除外 · ^ 先頭一致 · カンマ AND · 空白 OR" autocomplete="off" spellcheck="false">
          <span id="hint">Ctrl+B で開閉</span>
        </footer>
        <div id="resize" role="separator" tabindex="0" aria-label="サイドバーの幅" aria-orientation="vertical" aria-controls="panel" title="ドラッグまたは左右キーで幅を調整"></div>
      </aside>
      <div id="notices">
        <div id="undos" aria-live="polite"></div>
        <div id="updated" role="status" hidden></div>
      </div>
      <div id="item-menu" popover="auto" role="group" aria-label="公開項目の操作">
        <button id="item-open" type="button">開く</button>
        <button id="item-rename" type="button" hidden>名前を変更</button>
        <button id="item-close" type="button">閉じる</button>
        <button id="item-trash" type="button" hidden>ゴミ箱</button>
      </div>
      <dialog id="palette" aria-label="ファイルを検索">
        <input id="query" type="text" role="combobox" aria-label="ファイル名またはパスを検索" aria-autocomplete="list" aria-controls="commands" aria-keyshortcuts="Meta+Enter Control+Enter" aria-expanded="false" placeholder="ファイル名またはパスを検索…" autocomplete="off" spellcheck="false">
        <ul id="commands" role="listbox" aria-label="検索結果"></ul>
        <p id="palette-empty" role="status" hidden>一致するファイルがありません</p>
        <div class="palette-hint">↑↓ 選択 · Enter 開く · ⌘/Ctrl+Enter サイドバーに反映 · Esc 閉じる</div>
      </dialog>
      <dialog id="publish-link" aria-label="リンク先の公開を確認" aria-describedby="publish-message">
        <form method="dialog">
          <p id="publish-message"></p>
          <div class="actions">
            <button type="submit" value="cancel">キャンセル</button>
            <button type="submit" value="publish" autofocus>Serve して開く</button>
          </div>
        </form>
      </dialog>`;
    document.body.append(host);
    shadow.querySelector('#home').href = new URL('/', location.origin).href;

    const toast = shadow.querySelector('#updated');
    let toastTimer;
    function notify(message, error = false) {
      clearTimeout(toastTimer);
      toast.textContent = message;
      toast.classList.toggle('error', error);
      toast.hidden = false;
      toastTimer = setTimeout(() => { toast.hidden = true; }, error ? 5000 : 1700);
    }
    const trashNoticeKey = '__serve:trash-notice';
    const trashNotice = '元ファイルをゴミ箱へ移動しました';
    let trashMovedUntil = 0;
    try {
      if (isPortal && sessionStorage.getItem(trashNoticeKey)) {
        sessionStorage.removeItem(trashNoticeKey);
        notify(trashNotice);
      }
    } catch (_) {}

    // Reserve space on wide screens; narrow screens use an overlay.
    const layout = document.createElement('style');
    layout.textContent = '@media (min-width: 701px) { html { margin-left: var(--__serve-sidebar-width, 280px) !important; } }';
    document.head.append(layout);
    if (isFilePreview) {
      const name = currentRoute.split('/').pop();
      const bar = shadow.querySelector('#file-bar');
      const copyName = shadow.querySelector('#copy-name');
      const nameLabel = copyName.querySelector('span');
      const copyPath = shadow.querySelector('#copy-path');
      bar.append(shadow.querySelector('#content-width'));
      bar.hidden = false;
      nameLabel.textContent = name;
      copyName.title = 'ファイル名をコピー（' + name + '）';
      copyName.addEventListener('contextmenu', event => {
        if (renaming) return;
        showItemMenu(event, {rename: () => startRename(location.pathname, copyName, nameLabel)});
      });
      for (const button of [copyName, copyPath]) {
        button.insertAdjacentHTML('beforeend', '<svg aria-hidden="true" viewBox="0 0 18 18"><rect x="6" y="6" width="10" height="10" rx="2"/><path d="M4 12H3a1 1 0 0 1-1-1V4a2 2 0 0 1 2-2h7a1 1 0 0 1 1 1v1"/></svg>');
        button.addEventListener('click', async () => {
          try {
            let text = name;
            if (button === copyPath) {
              const url = new URL('/__serve/path', location.origin);
              url.search = new URLSearchParams({page: currentRoute});
              const response = await fetch(url, {method: 'POST', headers: {'X-Serve-Copy': '1'}});
              if (!response.ok) throw Error();
              text = await response.text();
            }
            await navigator.clipboard.writeText(text);
            notify(button === copyPath ? '✓ フルパスをコピーしました' : '✓ ファイル名をコピーしました');
          } catch {
            notify('コピーできませんでした', true);
          }
        });
      }
      // Keep vertical spacing independent of the collapsible sidebar.
      const space = document.createElement('style');
      space.textContent = 'html { margin-top: 50px !important; scroll-padding-top: 58px !important; }';
      document.head.append(space);
    }
    const panel = shadow.querySelector('#panel');
    const open = shadow.querySelector('#open');
    const close = shadow.querySelector('#close');
    const themeButton = shadow.querySelector('#theme');
    const resize = shadow.querySelector('#resize');
    const widthKey = '__serve:sidebar-width';
    const themeKey = '__serve:sidebar-theme';
    const contentWidthKey = '__serve:content-width';
    function readSetting(key) {
      try { return localStorage.getItem(key); } catch (_) { return null; }
    }
    function saveSetting(key, value) {
      try { localStorage.setItem(key, String(value)); } catch (_) {}
    }
    const contentWidthStyle = document.createElement('style');
    contentWidthStyle.textContent = 'html[data-serve-content-width="wide"] [data-serve-width-container] { max-width: none !important; width: auto !important; min-width: 0 !important; }';
    document.head.append(contentWidthStyle);
    function setContentWidth(value) {
      const mode = value === 'wide' ? 'wide' : 'normal';
      if (mode === 'wide') {
        const containers = document.querySelectorAll('main, [role="main"], body > article, body > .container, body > .wrapper');
        document.body.setAttribute('data-serve-width-container', '');
        for (const container of containers) {
          for (let element = container; element && element !== document.documentElement; element = element.parentElement) {
            element.setAttribute('data-serve-width-container', '');
          }
        }
      }
      document.documentElement.dataset.serveContentWidth = mode;
      shadow.querySelector('#width-normal').setAttribute('aria-pressed', String(mode === 'normal'));
      shadow.querySelector('#width-wide').setAttribute('aria-pressed', String(mode === 'wide'));
    }
    setContentWidth(readSetting(contentWidthKey));
    for (const mode of ['normal', 'wide']) {
      shadow.querySelector('#width-' + mode).addEventListener('click', () => {
        setContentWidth(mode); saveSetting(contentWidthKey, mode);
      });
    }
    let theme;
    function setTheme(value) {
      theme = value === 'light' ? 'light' : 'dark';
      host.dataset.theme = theme;
      if (isPortal || isDataViewer || folderPrefix) document.documentElement.dataset.serveTheme = theme;
      // all:initial on the host otherwise overrides a shadow :host color-scheme rule.
      host.style.setProperty('color-scheme', theme, 'important');
      themeButton.textContent = theme === 'dark' ? '☀' : '☾';
      themeButton.title = theme === 'dark' ? 'ライトモードに切り替える' : 'ダークモードに切り替える';
      themeButton.setAttribute('aria-label', themeButton.title);
    }
    setTheme(readSetting(themeKey));
    themeButton.addEventListener('click', () => {
      setTheme(theme === 'dark' ? 'light' : 'dark');
      saveSetting(themeKey, theme);
    });

    function normalizedWidth(value) {
      const width = Number(value);
      return Number.isFinite(width) && width >= 160 && width <= 640 ? width : 280;
    }
    let preferredWidth = normalizedWidth(readSetting(widthKey));
    function widthBounds() {
      const max = Math.max(80, Math.min(640, innerWidth <= 700 ? innerWidth * .85 : innerWidth - 320));
      return {min: Math.min(160, max), max: Math.floor(max)};
    }
    function applyWidth() {
      const bounds = widthBounds();
      const width = Math.round(Math.max(bounds.min, Math.min(preferredWidth, bounds.max)));
      host.style.setProperty('--serve-sidebar-width', width + 'px');
      document.documentElement.style.setProperty('--__serve-sidebar-width', width + 'px', 'important');
      resize.setAttribute('aria-valuemin', String(Math.round(bounds.min)));
      resize.setAttribute('aria-valuemax', String(bounds.max));
      resize.setAttribute('aria-valuenow', String(width));
      resize.setAttribute('aria-valuetext', width + ' ピクセル');
      return width;
    }
    function setWidth(value) {
      const bounds = widthBounds();
      preferredWidth = Math.round(Math.max(bounds.min, Math.min(value, bounds.max)));
      applyWidth();
    }
    applyWidth();
    window.addEventListener('resize', applyWidth);
    let drag;
    resize.addEventListener('pointerdown', event => {
      if (event.button !== 0 || !event.isPrimary) return;
      event.preventDefault();
      resize.focus();
      drag = {id: event.pointerId, x: event.clientX, width: applyWidth()};
      resize.setPointerCapture(event.pointerId);
      host.dataset.resizing = '';
    });
    resize.addEventListener('pointermove', event => {
      if (drag && event.pointerId === drag.id) setWidth(drag.width + event.clientX - drag.x);
    });
    function finishResize(event) {
      if (!drag || event.pointerId !== drag.id) return;
      drag = null;
      delete host.dataset.resizing;
      saveSetting(widthKey, preferredWidth);
    }
    resize.addEventListener('pointerup', finishResize);
    resize.addEventListener('pointercancel', finishResize);
    resize.addEventListener('lostpointercapture', finishResize);
    resize.addEventListener('keydown', event => {
      const step = event.shiftKey ? 32 : 16;
      const bounds = widthBounds();
      const widths = {ArrowLeft: applyWidth() - step, ArrowRight: applyWidth() + step, Home: bounds.min, End: bounds.max};
      if (!(event.key in widths)) return;
      event.preventDefault();
      event.stopPropagation();
      setWidth(widths[event.key]);
      saveSetting(widthKey, preferredWidth);
    });
    window.addEventListener('storage', event => {
      if (event.storageArea !== localStorage) return;
      if (event.key === themeKey || event.key === null) setTheme(readSetting(themeKey));
      if (event.key === contentWidthKey || event.key === null) setContentWidth(readSetting(contentWidthKey));
      if (!drag && (event.key === widthKey || event.key === null)) {
        preferredWidth = normalizedWidth(readSetting(widthKey));
        applyWidth();
      }
    });
    const storageKey = '__serve:sidebar-closed';
    let collapsed = false;
    try { collapsed = !isPortal && sessionStorage.getItem(storageKey) === 'true'; } catch (_) {}
    function setCollapsed(value) {
      collapsed = value;
      const focused = shadow.activeElement;
      panel.hidden = value;
      open.hidden = !value;
      layout.disabled = value;
      open.setAttribute('aria-expanded', String(!value));
      close.setAttribute('aria-expanded', String(!value));
      if (focused) (value ? open : close).focus();
      try { sessionStorage.setItem(storageKey, String(value)); } catch (_) {}
    }
    setCollapsed(collapsed);
    open.addEventListener('click', () => setCollapsed(false));
    close.addEventListener('click', () => setCollapsed(true));
    const filter = shadow.querySelector('#filter');
    const filterKey = '__serve:sidebar-filter';
    const reloadViewKey = '__serve:reload-view';
    let reloadView;
    try {
      filter.value = sessionStorage.getItem(filterKey) || '';
      const saved = JSON.parse(sessionStorage.getItem(reloadViewKey) || 'null');
      if (saved?.url === location.href) {
        reloadView = saved;
        sessionStorage.removeItem(reloadViewKey);
      }
    } catch (_) {}
    const palette = shadow.querySelector('#palette');
    const query = shadow.querySelector('#query');
    const commands = shadow.querySelector('#commands');
    let availablePages = [];
    let availableWatches = [];
    let availableRoutes = new Set();
    const publishDialog = shadow.querySelector('#publish-link');
    const publishButton = publishDialog.querySelector('[value="publish"]');
    let checkingLink = false;

    async function openLinkedPage(event) {
      if (event.defaultPrevented || (event.button !== 0 && event.button !== 1)) return;
      const link = event.target.closest?.('a[href]');
      if (!link) return;
      let target, route, parent;
      try {
        target = new URL(link.getAttribute('href'), document.baseURI);
        if (target.origin !== location.origin || target.protocol !== location.protocol) return;
        route = decodeURIComponent(target.pathname);
        parent = decodeURIComponent(location.pathname);
      } catch {
        return;
      }
      if (route === parent || !previewPath.test(route) || availableRoutes.has(route)) return;

      event.preventDefault();
      if (checkingLink) return;
      checkingLink = true;
      const endpoint = new URL('/__serve/linked-page', location.origin);
      endpoint.search = new URLSearchParams({page: route, parent});
      try {
        const check = await fetch(endpoint, {cache: 'no-store'});
        if (!check.ok) throw Error(route + ' は Serve できません');
        if (!(await check.json()).Published) {
          shadow.querySelector('#publish-message').textContent = route + ' を Serve して開きますか？';
          publishDialog.returnValue = '';
          const decision = new Promise(resolve => {
            publishDialog.addEventListener('close', () => resolve(publishDialog.returnValue), {once: true});
          });
          publishDialog.showModal();
          publishButton.focus();
          if (await decision !== 'publish') return;
          const response = await fetch(endpoint, {method: 'POST', headers: {'X-Serve-Link': '1'}});
          if (!response.ok) throw Error(route + ' を Serve できませんでした');
        }
        location.assign(target.href);
      } catch (error) {
        notify(error.message, true);
      } finally {
        checkingLink = false;
      }
    }
    document.addEventListener('click', openLinkedPage);
    document.addEventListener('auxclick', openLinkedPage);
    let matches = [];
    let selectedIndex = 0;
    let previousFocus;
    const normalize = value => value.normalize('NFKC').toLocaleLowerCase();
    function selectMatch(index) {
      selectedIndex = matches.length ? (index + matches.length) % matches.length : 0;
      [...commands.children].forEach((option, i) => option.setAttribute('aria-selected', String(i === selectedIndex)));
      const active = commands.children[selectedIndex];
      if (active) {
        query.setAttribute('aria-activedescendant', active.id);
        active.scrollIntoView({block: 'nearest'});
      } else query.removeAttribute('aria-activedescendant');
    }
    function openMatch(index) {
      if (matches[index]) location.assign(new URL(matches[index].URL, location.origin).href);
    }
    function searchScore(page, terms) {
      const route = decodeURIComponent(page.URL);
      const folder = route.endsWith('/') ? route : route.slice(0, route.lastIndexOf('/') + 1);
      const fields = [normalize(page.Name), normalize(folder)].map((text, index) => ({text, used: new Uint8Array(text.length), base: index * 40}));
      let score = 0;
      for (const term of terms) {
        let best;
        for (const field of fields) {
          for (let index = field.text.indexOf(term); index >= 0; index = field.text.indexOf(term, index + 1)) {
            if (field.used.subarray(index, index + term.length).some(Boolean)) continue;
            const boundary = index === 0 || /[\s/_.-]/.test(field.text[index - 1]);
            const rank = field.base + (boundary ? 0 : 20) + index / 1000;
            if (!best || rank < best.rank) best = {field, index, rank};
          }
        }
        if (!best) return Infinity;
        best.field.used.fill(1, best.index, best.index + term.length);
        score += best.rank;
      }
      return score;
    }
    function renderMatches() {
      const terms = [...new Set(normalize(query.value).trim().split(/\s+/).filter(Boolean))].sort((a, b) => b.length - a.length);
      matches = terms.length ? availablePages.map(page => ({page, score: searchScore(page, terms)}))
        .filter(result => Number.isFinite(result.score)).sort((a, b) => a.score - b.score)
        .map(result => result.page) : availablePages;
      commands.replaceChildren(...matches.map((page, index) => {
        const option = document.createElement('li');
        option.id = '__serve-option-' + index;
        option.setAttribute('role', 'option');
        const name = document.createElement('span');
        name.className = 'name'; name.textContent = page.Name;
        const route = document.createElement('span');
        route.className = 'route'; route.textContent = decodeURIComponent(page.URL);
        option.append(name, route);
        option.addEventListener('pointermove', () => selectMatch(index));
        option.addEventListener('click', () => openMatch(index));
        return option;
      }));
      shadow.querySelector('#palette-empty').hidden = matches.length > 0;
      selectMatch(Math.min(selectedIndex, matches.length - 1));
    }
    function openPalette() {
      if (palette.open) return;
      previousFocus = shadow.activeElement || document.activeElement;
      query.value = ''; selectedIndex = 0;
      palette.showModal(); query.setAttribute('aria-expanded', 'true');
      renderMatches(); query.focus(); refreshPages();
    }
    palette.addEventListener('close', () => {
      query.setAttribute('aria-expanded', 'false');
      if (previousFocus && previousFocus.isConnected) previousFocus.focus();
    });
    palette.addEventListener('click', event => {
      const rect = palette.getBoundingClientRect();
      if (event.target === palette && (event.clientX < rect.left || event.clientX > rect.right || event.clientY < rect.top || event.clientY > rect.bottom)) palette.close();
    });
    query.addEventListener('input', () => { selectedIndex = 0; renderMatches(); });
    query.addEventListener('keydown', event => {
      if (event.isComposing) return;
      if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
        event.preventDefault(); selectMatch(selectedIndex + (event.key === 'ArrowDown' ? 1 : -1));
      } else if (event.key === 'Enter') {
        event.preventDefault();
        if (event.metaKey || event.ctrlKey) {
          previousFocus = null;
          palette.close();
          filter.value = query.value;
          updateFilter();
          focusSidebarFilter();
        } else {
          openMatch(selectedIndex);
        }
      }
    });
    function filterGroups(value) {
      return normalize(value).replace(/\s*,\s*/g, ',').trim().split(/\s+/).map(group =>
        group.split(',').map(term => {
          const exclude = term.startsWith('!');
          if (exclude) term = term.slice(1);
          const prefix = term.startsWith('^');
          return {exclude, prefix, text: prefix ? term.slice(1) : term};
        }).filter(term => term.text)
      ).filter(group => group.length);
    }
    function matchesFilter(page, groups) {
      const name = normalize(page.Name);
      const route = normalize(decodeURIComponent(page.URL));
      return groups.some(group => group.every(({exclude, prefix, text}) => {
        const match = prefix
          ? name.startsWith(text) || (text.startsWith('/') ? route : route.slice(1)).startsWith(text)
          : name.includes(text) || route.includes(text);
        return exclude ? !match : match;
      }));
    }
    function focusSidebarFilter() {
      if (collapsed) setCollapsed(false);
      filter.focus();
      filter.select();
    }
    function updateFilter() {
      try {
        if (filter.value) sessionStorage.setItem(filterKey, filter.value);
        else sessionStorage.removeItem(filterKey);
      } catch (_) {}
      renderNavigation(availablePages, availableWatches);
    }
    filter.addEventListener('input', updateFilter);
    filter.addEventListener('keydown', event => {
      if (event.key === 'Escape' && !event.isComposing && filter.value) {
        event.preventDefault();
        event.stopPropagation();
        filter.value = '';
        updateFilter();
      }
    });
    window.addEventListener('keydown', event => {
      if (event.isComposing || event.altKey || event.shiftKey || publishDialog.open) return;
      const key = event.key.toLowerCase();
      if ((event.metaKey || event.ctrlKey) && key === 'k') {
        event.preventDefault();
        event.stopPropagation();
        if (!event.repeat) {
          if (palette.open) palette.close();
          else openPalette();
        }
        return;
      }
      if (palette.open) return;
      if ((event.metaKey || event.ctrlKey) && key === 'e' && isFilePreview) {
        event.preventDefault();
        event.stopPropagation();
        if (/\.gz$/i.test(currentRoute)) {
          notify('gzip ファイルは読み取り専用です', true);
          return;
        }
        if (!event.repeat && !renaming) {
          const url = new URL('/__serve/edit', location.origin);
          url.search = new URLSearchParams({page: currentRoute, theme});
          location.assign(url);
        }
        return;
      }
      if (event.ctrlKey && !event.metaKey && key === 'b') {
        event.preventDefault();
        event.stopPropagation();
        if (event.repeat) return;
        if (collapsed) focusSidebarFilter();
        else setCollapsed(true);
      }
    }, true);

    const folderKey = '__serve:folder-states';
    let folderStates = new Map();
    try {
      const saved = JSON.parse(readSetting(folderKey) || '{}');
      folderStates = new Map(Object.entries(saved).filter(([, value]) => typeof value === 'boolean'));
    } catch (_) {}
    let revealCurrent = true;
    const pageTree = shadow.querySelector('#page-tree');
    const treeActions = shadow.querySelector('#tree-actions');
    function saveFolderStates() {
      saveSetting(folderKey, JSON.stringify(Object.fromEntries(folderStates)));
    }
    function setAllFoldersOpen(open) {
      for (const details of pageTree.querySelectorAll('details[data-folder]')) {
        folderStates.set(details.dataset.folder, open);
        details.open = open;
      }
      saveFolderStates();
    }
    shadow.querySelector('#expand-folders').addEventListener('click', () => setAllFoldersOpen(true));
    shadow.querySelector('#collapse-folders').addEventListener('click', () => setAllFoldersOpen(false));
    const menu = shadow.querySelector('#item-menu');
    const menuButtons = {
      open: shadow.querySelector('#item-open'),
      rename: shadow.querySelector('#item-rename'),
      close: shadow.querySelector('#item-close'),
      trash: shadow.querySelector('#item-trash')
    };
    const undoKey = '__serve:undo';
    const undos = shadow.querySelector('#undos');
    const pendingItemActions = new Set();
    let renaming, redrawAfterRename = false;
    let entries = [];
    function persistUndos() {
      try { sessionStorage.setItem(undoKey, JSON.stringify(entries)); } catch (_) {}
    }
    function showUndo(entry) {
      const row = document.createElement('div');
      row.className = 'undo';
      const label = document.createElement('span');
      label.textContent = entry.route + ' の公開を解除しました';
      const undo = document.createElement('button');
      undo.type = 'button';
      undo.textContent = '元に戻す';
      function dismiss() {
        row.remove();
        entries = entries.filter(item => item !== entry);
        persistUndos();
      }
      const timer = setTimeout(dismiss, entry.until - Date.now());
      undo.onclick = async () => {
        undo.disabled = true;
        try {
          const response = await fetch(new URL('/__serve/undo', location.origin), {
            method: 'POST', headers: {'X-Serve-Close': '1', 'X-Serve-Undo': entry.token}
          });
          if (!response.ok) {
            notify((await response.text()).trim() || '元に戻せませんでした', true);
            undo.disabled = false;
            return;
          }
          clearTimeout(timer);
          dismiss();
          notify('✓ ' + entry.route + ' を元に戻しました');
        } catch {
          undo.disabled = false;
          notify('元に戻せませんでした', true);
        }
      };
      row.append(label, undo);
      undos.prepend(row);
      undos.scrollTop = 0;
    }
    try {
      entries = JSON.parse(sessionStorage.getItem(undoKey) || '[]').filter(item => item.until > Date.now());
    } catch (_) {}
    entries.forEach(showUndo);
    persistUndos();

    function closeItem(path) {
      const pending = requestClose(path);
      pendingItemActions.add(pending);
      pending.finally(() => pendingItemActions.delete(pending));
    }
    async function requestClose(path) {
      const route = decodeURIComponent(path);
      if (path.endsWith('/')) {
        const selected = new Set(availablePages.filter(page => page.URL.startsWith(path)).map(page => page.URL));
        const children = new Map();
        for (const page of availablePages) {
          if (!page.ParentURL) continue;
          if (!children.has(page.ParentURL)) children.set(page.ParentURL, []);
          children.get(page.ParentURL).push(page.URL);
        }
        for (const page of selected) {
          for (const child of children.get(page) || []) selected.add(child);
        }
        const message = selected.size === 0
          ? route + ' の自動公開を停止しますか？'
          : route + ' 配下とリンク経由の子孫、計 ' + selected.size + ' ファイルの公開を解除しますか？\n元ファイルは削除されません。';
        if (!window.confirm(message)) return;
      }
      const url = new URL('/__serve/close', location.origin);
      url.search = new URLSearchParams({page: route});
      try {
        const response = await fetch(url, {method: 'POST', headers: {'X-Serve-Close': '1'}});
        if (response.status === 404) {
          notify('すでに公開が解除されています');
          refreshPages();
          return;
        }
        if (!response.ok) throw Error();
        const result = await response.json();
        const entry = {route, token: result.Undo, until: Date.now() + 15000};
        entries.push(entry);
        persistUndos();
        showUndo(entry);
      } catch {
        notify('公開を解除できませんでした', true);
      }
    }
    function requestTrash(route) {
      const url = new URL('/__serve/trash', location.origin);
      url.search = new URLSearchParams({page: route});
      const popup = window.open(url, '_blank', 'popup,width=480,height=320');
      if (!popup) {
        notify('確認ウィンドウを開けませんでした。ポップアップの設定を確認してください。', true);
        return Promise.resolve();
      }
      return new Promise(resolve => {
        const finish = () => {
          window.removeEventListener('message', receive);
          clearInterval(checkClosed);
          clearTimeout(timeout);
          resolve();
        };
        const receive = event => {
          if (event.source !== popup || !/^http:\/\/127\.0\.0\.1:\d+$/.test(event.origin) || event.data?.type !== 'serve-trash-result') return;
          popup.close();
          if (event.data.result === 'moved') {
            trashMovedUntil = Date.now() + 2000;
            notify(trashNotice);
            refreshPages();
          } else if (event.data.result === 'error') {
            notify(event.data.message || 'ゴミ箱への移動に失敗しました', true);
          }
          finish();
        };
        const checkClosed = setInterval(() => {
          if (popup.closed) finish();
        }, 300);
        const timeout = setTimeout(() => {
          popup.close();
          finish();
        }, 140000);
        window.addEventListener('message', receive);
      });
    }
    function startRename(path, replaced, label, focusTarget = replaced) {
      if (renaming) return;
      const folder = path.endsWith('/');
      const input = document.createElement('input');
      input.type = 'text';
      input.className = 'rename-input';
      input.value = label.textContent;
      input.spellcheck = false;
      input.setAttribute('aria-label', folder ? '新しいフォルダ名' : '新しいファイル名');
      renaming = input;
      replaced.hidden = true;
      replaced.before(input);
      input.focus();
      const extension = folder ? -1 : input.value.lastIndexOf('.');
      input.setSelectionRange(0, extension > 0 ? extension : input.value.length);

      function finish(focus) {
        if (renaming !== input) return;
        renaming = null;
        replaced.hidden = false;
        input.remove();
        if (redrawAfterRename) {
          redrawAfterRename = false;
          refreshPages();
        }
        if (focus) focusTarget.focus();
      }
      input.addEventListener('click', event => event.stopPropagation());
      input.addEventListener('contextmenu', event => event.stopPropagation());
      input.addEventListener('blur', () => {
        if (!input.readOnly) finish(false);
      });
      input.addEventListener('keydown', event => {
        if (event.isComposing || (event.key !== 'Enter' && event.key !== 'Escape')) return;
        event.preventDefault();
        event.stopPropagation();
        if (input.readOnly) return;
        const name = input.value;
        if (event.key === 'Escape' || name === label.textContent) {
          finish(true);
          return;
        }
        input.readOnly = true;
        const pending = (async () => {
          try {
            const url = new URL('/__serve/rename', location.origin);
            url.search = new URLSearchParams({page: decodeURIComponent(path), name});
            const response = await fetch(url, {method: 'POST', headers: {'X-Serve-Rename': '1'}});
            if (!response.ok) throw Error((await response.text()).trim());
            const {URL: next} = await response.json();
            if (folder) updateFolderPaths(path, next);
            redrawAfterRename = false;
            finish(false);
            if (location.pathname === path || (folder && location.pathname.startsWith(path))) {
              followRename(next + location.pathname.slice(path.length));
            } else {
              refreshPages();
              notify('✓ 名前を変更しました');
            }
          } catch (error) {
            input.readOnly = false;
            input.focus();
            notify(error.message || '名前を変更できませんでした', true);
          }
        })();
        pendingItemActions.add(pending);
        pending.finally(() => pendingItemActions.delete(pending));
      });
    }
    function followRename(path) {
      const next = new URL(path, location.origin);
      next.search = location.search;
      next.hash = location.hash;
      location.replace(next.href);
    }
    function showItemMenu(event, actions) {
      if (!menu.showPopover) return;
      event.preventDefault();
      for (const [name, button] of Object.entries(menuButtons)) {
        const action = actions[name];
        button.hidden = !action;
        button.onclick = action ? () => { menu.hidePopover(); action(); } : null;
      }
      menu.showPopover();
      menu.style.left = Math.max(0, Math.min(event.clientX, innerWidth - menu.offsetWidth)) + 'px';
      menu.style.top = Math.max(0, Math.min(event.clientY, innerHeight - menu.offsetHeight)) + 'px';
      menu.querySelector('button:not([hidden])').focus();
    }
    function addItemActions(row, link, label) {
      const path = new URL(link.href).pathname;
      const route = decodeURIComponent(path);
      const canTrash = !path.endsWith('/');
      const trash = () => {
        const pending = requestTrash(route);
        pendingItemActions.add(pending);
        pending.finally(() => pendingItemActions.delete(pending));
      };
      const button = document.createElement('button');
      button.type = 'button';
      button.className = 'unpublish';
      button.title = decodeURIComponent(path) + ' を閉じる（公開解除）';
      button.setAttribute('aria-label', button.title);
      button.textContent = '×';
      button.onclick = event => {
        event.preventDefault();
        event.stopPropagation();
        closeItem(path);
      };
      row.append(button);
      if (canTrash) {
        const trashButton = document.createElement('button');
        trashButton.type = 'button';
        trashButton.className = 'trash';
        trashButton.title = route + ' をゴミ箱へ移動';
        trashButton.setAttribute('aria-label', trashButton.title);
        trashButton.textContent = '🗑︎';
        trashButton.onclick = event => {
          event.preventDefault();
          event.stopPropagation();
          trash();
        };
        row.append(trashButton);
      }
      row.addEventListener('contextmenu', event => {
        const rename = canTrash
          ? () => startRename(path, link, label)
          : () => startRename(path, label, label, row);
        showItemMenu(event, {
          open: () => link.click(),
          rename: label && rename,
          close: () => closeItem(path),
          trash: canTrash && trash
        });
      });
    }
    const moveRoot = shadow.querySelector('#move-root');
    const moveHint = shadow.querySelector('#move-hint');
    let mounts = [];
    let movableRoots = {};
    let moving;
    let moveRedraw = false;
    function mountOf(path) {
      return mounts.find(prefix => path.startsWith(prefix));
    }
    function enableMove(row, path) {
      row.dataset.path = path;
      const root = mountOf(path);
      row.draggable = !!root && (root !== path || !!movableRoots[path]);
      row.querySelector('a').draggable = false;
    }
    function showDestination(row) {
      if (moving.target === row) return;
      clearTimeout(moving.timer);
      moving.preview?.abort();
      moveHint.classList.remove('warning');
      moving.target?.classList.remove('drop-target', 'drop-denied');
      moving.target = row;
      moving.dir = null;
      if (!row) {
        moveHint.textContent = moving.path.endsWith('/') ? 'フォルダの中身すべてを移動' : '移動先のフォルダにドロップ';
        return;
      }
      const dir = row.dataset.path;
      const next = dir + moving.name;
      let error;
      if (!mountOf(dir)) error = '公開先のフォルダを選んでください';
      else if (next === moving.path && moving.root === mountOf(dir)) error = '現在のフォルダです';
      else if (dir.startsWith(moving.path)) error = '自分自身や子フォルダには移動できません';
      else if (availableRoutes.has(decodeURIComponent(next))) error = '同名のファイルがあります';
      row.classList.add(error ? 'drop-denied' : 'drop-target');
      moveHint.textContent = error || '移動先 → ' + decodeURIComponent(next);
      moveHint.scrollTop = moveHint.scrollHeight;
      if (!error) {
        moving.dir = dir;
        moving.preview = new AbortController();
        previewMove(moving.path, dir, moving.preview.signal);
      }
      if (row.matches('summary') && !row.parentElement.open && !dir.startsWith(moving.path)) {
        moving.timer = setTimeout(() => { row.parentElement.open = true; }, 650);
      }
    }
    function endMove() {
      if (!moving) return;
      showDestination(null);
      moving.source.classList.remove('drag-source');
      moving = null;
      panel.classList.remove('moving');
      if (moveRedraw) {
        moveRedraw = false;
        renderNavigation(availablePages, availableWatches);
      }
    }
    pageTree.addEventListener('dragstart', event => {
      const source = event.target.closest('[data-path]');
      if (!source?.draggable || renaming || moving) { event.preventDefault(); return; }
      const path = source.dataset.path;
      const root = mountOf(path);
      const name = movableRoots[path] || path.match(/[^/]+\/?$/)[0];
      moving = {source, path, root, name};
      event.dataTransfer.effectAllowed = 'move';
      event.dataTransfer.setData('application/x-serve-item', path);
      const roots = new Set([root]);
      if (mounts.includes('/')) roots.add('/');
      if (path === root) roots.delete(root);
      moveRoot.replaceChildren(...Array.from(roots, dir => {
        const zone = document.createElement('div');
        zone.dataset.path = dir;
        zone.textContent = '↥ 直下 ' + decodeURIComponent(dir);
        return zone;
      }));
      if (!roots.size) moveRoot.textContent = '移動先のフォルダを選択';
      showDestination(null);
      panel.classList.add('moving');
      source.classList.add('drag-source');
    });
    panel.addEventListener('dragover', event => {
      if (!moving) return;
      event.preventDefault();
      showDestination(event.target.closest('summary, #move-root > div'));
      event.dataTransfer.dropEffect = moving.dir ? 'move' : 'none';
    });
    panel.addEventListener('dragleave', event => {
      if (moving && !panel.contains(event.relatedTarget)) showDestination(null);
    });
    pageTree.addEventListener('dragend', endMove);
    panel.addEventListener('drop', event => {
      if (!moving) return;
      event.preventDefault();
      const {path, dir, target} = moving;
      endMove();
      if (!dir || target !== event.target.closest('summary, #move-root > div')) return;
      if (movableRoots[path] && !window.confirm('公開フォルダ全体を移動します。非公開のファイルも含まれます。\n移動先: ' + decodeURIComponent(dir + movableRoots[path]))) return;
      const pending = moveItem(path, dir);
      pendingItemActions.add(pending);
      pending.finally(() => pendingItemActions.delete(pending));
    });
    async function requestMove(path, dir, preview, signal) {
      const url = new URL(preview ? '/__serve/move-preview' : '/__serve/move', location.origin);
      url.search = new URLSearchParams({page: decodeURIComponent(path), directory: decodeURIComponent(dir)});
      const response = await fetch(url, {method: 'POST', headers: {'X-Serve-Move': '1'}, signal});
      if (!response.ok) throw Error((await response.text()).trim());
      return response.json();
    }
    async function previewMove(path, dir, signal) {
      try {
        const {Unpublished: count} = await requestMove(path, dir, true, signal);
        if (signal.aborted || !count) return;
        moveHint.classList.add('warning');
        moveHint.textContent += '\n監視設定により ' + count + ' 件の公開を解除します';
        moveHint.scrollTop = moveHint.scrollHeight;
      } catch {
        if (!signal.aborted) moveHint.textContent += '\n公開条件を確認できませんでした';
      }
    }
    async function moveItem(path, dir) {
      try {
        const {URL: next, Unpublished: removed = []} = await requestMove(path, dir, false);
        folderStates.set(dir, true);
        updateFolderPaths(path, next);
        if (removed.includes(location.pathname)) {
          location.replace(new URL('/', location.origin).href);
        } else if (removed.length && folderPrefix.startsWith(path)) {
          // The server redirects open folder indexes to the portal if they became empty.
          return;
        } else if (location.pathname === path || (path.endsWith('/') && location.pathname.startsWith(path))) {
          followRename(next + location.pathname.slice(path.length));
        } else {
          refreshPages();
          notify('移動しました → ' + decodeURIComponent(next) + (removed.length ? '（' + removed.length + ' 件の公開を解除）' : ''));
        }
      } catch (error) {
        notify(error.message || '移動できませんでした', true);
      }
    }
    function updateFolderPaths(path, next) {
      if (path.endsWith('/')) {
        for (const [key, open] of [...folderStates]) {
          if (key.startsWith(path)) {
            folderStates.delete(key);
            folderStates.set(next + key.slice(path.length), open);
          }
        }
      }
      saveFolderStates();
    }
    function renderNavigation(pages, watches) {
      if (moving) {
        moveRedraw = true;
        return;
      }
      if (renaming) {
        redrawAfterRename = true;
        return;
      }
      if (!menuButtons.open.hidden) menu.hidePopover?.();
      const groups = filterGroups(filter.value);
      const filtering = groups.length > 0;
      const total = pages.length;
      if (filtering) pages = pages.filter(page => matchesFilter(page, groups));
      const byURL = new Map(pages.map(page => [page.URL, page]));
      shadow.querySelector('#count').textContent = filtering
        ? pages.length + ' / ' + total + ' ページ' : total + ' ページ';
      shadow.querySelector('#empty').hidden = !filtering || pages.length > 0;
      const watched = new Set(watches);
      const root = {folders: new Map(), pages: []};
      const linkedChildren = new Map();
      const currentAncestry = new Set();
      let current = pages.find(page => new URL(page.URL, location.origin).pathname === location.pathname);
      while (current && !currentAncestry.has(current.URL)) {
        currentAncestry.add(current.URL);
        current = byURL.get(current.ParentURL);
      }
      function folderNode(parts, reveal) {
        let parent = root;
        let key = '';
        for (const part of parts) {
          key += '/' + part;
          if (!parent.folders.has(part)) parent.folders.set(part, {key: key + '/', name: decodeURIComponent(part), folders: new Map(), pages: []});
          parent = parent.folders.get(part);
          if (reveal || folderPrefix.startsWith(parent.key)) parent.current = true;
        }
        return parent;
      }
      if (!filtering) {
        for (const path of watches) folderNode(path.split('/').filter(Boolean), false);
      }
      for (const page of pages) {
        if (byURL.has(page.ParentURL)) {
          if (!linkedChildren.has(page.ParentURL)) linkedChildren.set(page.ParentURL, []);
          linkedChildren.get(page.ParentURL).push(page);
          continue;
        }
        const pathname = new URL(page.URL, location.origin).pathname;
        const parts = pathname.split('/').filter(Boolean);
        const folders = pathname.endsWith('/') ? parts : parts.slice(0, -1);
        folderNode(folders, currentAncestry.has(page.URL)).pages.push(page);
      }
      function children(node) {
        const items = [];
        const folders = [...node.folders.values()].sort((a, b) => a.name.localeCompare(b.name, undefined, {numeric: true}));
        for (const folder of folders) {
          const item = document.createElement('li');
          const details = document.createElement('details');
          details.dataset.folder = folder.key;
          details.open = filtering || (revealCurrent && folder.current) || folderStates.get(folder.key) === true;
          if (!filtering && revealCurrent && folder.current) folderStates.set(folder.key, true);
          const summary = document.createElement('summary');
          summary.title = decodeURIComponent(folder.key);
          const name = document.createElement('span');
          name.className = 'folder-name'; name.textContent = folder.name;
          summary.append(name);
          if (watched.has(folder.key)) {
            const watch = document.createElement('span');
            watch.className = 'watch-label'; watch.textContent = '監視中';
            summary.append(watch);
          }
          const index = document.createElement('a');
          index.className = 'folder-index'; index.href = new URL(folder.key, location.origin).href;
          index.textContent = '↗'; index.title = folder.name + ' の目次を開く';
          index.setAttribute('aria-label', index.title);
          if (folder.key === folderPrefix) index.setAttribute('aria-current', 'page');
          index.addEventListener('click', event => event.stopPropagation());
          summary.append(index);
          enableMove(summary, folder.key);
          addItemActions(summary, index, name);
          const group = document.createElement('ul');
          group.append(...children(folder));
          details.append(summary, group);
          details.addEventListener('toggle', () => {
            if (filtering || !details.isConnected || folderStates.get(folder.key) === details.open) return;
            folderStates.set(folder.key, details.open);
            saveFolderStates();
          });
          item.append(details); items.push(item);
        }
        items.push(...renderPageItems(node.pages));
        return items;
      }
      function renderPageItems(pages) {
        return [...pages].sort((a, b) => a.Name.localeCompare(b.Name, undefined, {numeric: true})).map(page => {
          const item = document.createElement('li');
          const row = document.createElement('div');
          row.className = 'file-row';
          const link = document.createElement('a');
          link.href = new URL(page.URL, location.origin).href;
          link.target = '_self'; link.title = decodeURIComponent(page.URL);
          if (new URL(link.href).pathname === location.pathname) link.setAttribute('aria-current', 'page');
          const name = document.createElement('span');
          name.className = 'file-name'; name.textContent = page.Name;
          link.append(name);
          row.append(link);
          enableMove(row, new URL(link.href).pathname);
          addItemActions(row, link, name);
          item.append(row);
          const children = linkedChildren.get(page.URL);
          if (children) {
            const group = document.createElement('ul');
            group.className = 'linked-pages';
            group.append(...renderPageItems(children));
            item.append(group);
          }
          return item;
        });
      }
      pageTree.replaceChildren(...children(root));
      if (!filtering && watched.has('/')) {
        const watch = document.createElement('li');
        watch.className = 'watch-label root-watch';
        watch.textContent = 'ルートを監視中';
        pageTree.prepend(watch);
      }
      treeActions.hidden = filtering || root.folders.size === 0;
      if (!filtering) {
        if (revealCurrent && pageTree.querySelector('details[open]')) saveFolderStates();
        revealCurrent = false;
      }
    }

    function renderFolderIndex(pages) {
      if (!folderPrefix) return;
      const contents = pages.filter(page => new URL(page.URL, location.origin).pathname.startsWith(folderPrefix));
      document.querySelector('#folder-pages').replaceChildren(...contents.map(page => {
        const item = document.createElement('li');
        const link = document.createElement('a');
        link.href = new URL(page.URL, location.origin).href;
        link.textContent = decodeURIComponent(new URL(link.href).pathname.slice(folderPrefix.length)) || page.Name;
        item.append(link);
        addItemActions(item, link);
        return item;
      }));
      document.querySelector('#folder-count').textContent = contents.length + ' ファイル';
    }

    let refreshID = 0;
    async function refreshPages() {
      const id = ++refreshID;
      try {
        const response = await fetch(new URL('/__serve/navigation', location.origin), {cache: 'no-store'});
        if (!response.ok) throw new Error('一覧の取得に失敗しました');
        const {Pages: pages, Watches: watches, Mounts: roots, MovableRoots: rootNames} = await response.json();
        if (id !== refreshID) return;
        availablePages = pages;
        availableWatches = watches;
        movableRoots = rootNames || {};
        mounts = (roots || []).sort((a, b) => b.length - a.length);
        availableRoutes = new Set(pages.map(page => decodeURIComponent(page.URL)));
        renderFolderIndex(pages);
        if (palette.open) renderMatches();
        renderNavigation(pages, watches);
        if (reloadView) {
          pageTree.parentElement.scrollTop = reloadView.sidebarScroll;
          reloadView = null;
        }
        shadow.querySelector('#hint').textContent = 'Ctrl+B で開閉';
      } catch (_) {
        shadow.querySelector('#hint').textContent = '一覧を取得できません。再接続時に更新します。';
      }
    }

    let pendingCheck = Promise.resolve();
    const firstCheck = document.querySelector('input[data-serve-version]');
    if (firstCheck) {
      let version = firstCheck.dataset.serveVersion;
      const route = decodeURIComponent(location.pathname);
      document.addEventListener('change', event => {
        const box = event.target;
        if (!event.isTrusted || !box.matches('input[type=checkbox][data-serve-check]')) return;
        const checked = box.checked;
        const url = new URL('/__serve/check', location.origin);
        url.search = new URLSearchParams({page: route, index: box.dataset.serveCheck, checked});
        pendingCheck = pendingCheck.then(async () => {
          try {
            const response = await fetch(url, {method: 'POST', keepalive: true,
              headers: {'X-Serve-Check': '1', 'If-Match': version}});
            if (!response.ok) throw Error(response.status === 409 ?
              '外部で変更されました。再読み込みしてください' : 'チェックを保存できませんでした');
            const saved = await response.json();
            version = saved.version;
            renderedSource = saved.source;
            box.defaultChecked = checked;
            notify('✓ Updated', false);
          } catch (error) {
            if (box.checked === checked) box.checked = box.defaultChecked;
            notify(error.message, true);
          }
        });
      }, true);
    }

    let revision;
    const eventURL = new URL('/__serve/events', location.origin);
    eventURL.searchParams.set('page', isPortal ? '/' : location.pathname);
    if (renderedSource) eventURL.searchParams.set('source', renderedSource);
    const events = new EventSource(eventURL);
    events.addEventListener('revision', event => {
      if (revision !== undefined && revision !== event.data) location.reload();
      revision = event.data;
      refreshPages();
    });
    events.addEventListener('pages', refreshPages);
    let latestSource;
    events.addEventListener('source', async event => {
      const stamp = latestSource = event.data;
      await pendingCheck;
      if (stamp !== latestSource || stamp === renderedSource || events.readyState === EventSource.CLOSED) return;
      try {
        sessionStorage.setItem(reloadViewKey, JSON.stringify({
          url: location.href, sidebarScroll: pageTree.parentElement.scrollTop
        }));
      } catch (_) {}
      location.reload();
    });
    events.addEventListener('removed', async event => {
      events.close();
      // The event can arrive before the action response.
      await Promise.allSettled(pendingItemActions);
      const {Redirect: redirect} = JSON.parse(event.data);
      if (redirect) {
        followRename(redirect);
        return;
      }
      if (Date.now() < trashMovedUntil) {
        try { sessionStorage.setItem(trashNoticeKey, '1'); } catch (_) {}
      }
      location.replace(new URL('/', location.origin).href);
    });
    refreshPages();
    window.addEventListener('pagehide', () => events.close());
    window.addEventListener('pageshow', event => { if (event.persisted) location.reload(); });
  }
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', start, {once: true});
  else start();
})();
