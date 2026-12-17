(() => {
  const {returnOrigin, token, error} = document.body.dataset;
  const cancel = document.querySelector('#cancel');
  const confirm = document.querySelector('#confirm');
  const status = document.querySelector('#status');

  function finish(result, message = '') {
    if (window.opener) {
      window.opener.postMessage({type: 'serve-trash-result', result, message}, returnOrigin);
      return;
    }
    if (result === 'cancelled') {
      window.close();
    } else if (status) {
      status.hidden = false;
      status.textContent = message;
      cancel.textContent = '閉じる';
      cancel.disabled = false;
    }
  }

  cancel.addEventListener('click', () => finish('cancelled'));
  document.addEventListener('keydown', event => {
    if (event.key === 'Escape' && !cancel.disabled) finish('cancelled');
  });
  if (error) {
    finish('error', error);
    return;
  }
  confirm.addEventListener('click', async () => {
    confirm.disabled = true;
    cancel.disabled = true;
    status.hidden = false;
    status.textContent = 'ゴミ箱へ移動しています…';
    try {
      const response = await fetch('/trash', {
        method: 'POST',
        headers: {'X-Serve-Trash': '1', 'X-Serve-Trash-Token': token},
      });
      if (!response.ok) {
        finish('error', (await response.text()).trim());
        return;
      }
      finish('moved', '元ファイルをゴミ箱へ移動しました');
    } catch {
      finish('error', 'ゴミ箱への移動結果を確認できませんでした');
    }
  });
})();
