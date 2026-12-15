(() => {
  'use strict';

  function getStr(key, fallback) {
    try {
      const el = document.getElementById('i18n-data');
      if (el) {
        const dict = JSON.parse(el.textContent || '{}');
        if (dict[key]) return dict[key];
      }
    } catch (_) {}
    return fallback || key;
  }

  function wireCommentControls(root) {
    const scope = root || document;
    scope.querySelectorAll('[data-reply-to]').forEach((btn) => {
      if (btn.dataset.bound === '1') return;
      btn.dataset.bound = '1';
      btn.addEventListener('click', () => {
        const sec = btn.closest('.comments-section');
        if (!sec) return;
        const parentInput = sec.querySelector('[data-parent-input]');
        const banner = sec.querySelector('[data-reply-banner]');
        const label = sec.querySelector('[data-reply-label]');
        if (parentInput && banner && label) {
          parentInput.value = btn.dataset.replyTo || '';
          label.textContent = (getStr('comments.replying_to', '@') + ' ' + (btn.dataset.replyAuthor || '')).trim();
          banner.classList.remove('hidden');
          const ta = sec.querySelector('textarea[name="body_md"]');
          if (ta) ta.focus();
        }
      });
    });

    scope.querySelectorAll('[data-reply-cancel]').forEach((btn) => {
      if (btn.dataset.bound === '1') return;
      btn.dataset.bound = '1';
      btn.addEventListener('click', () => {
        const sec = btn.closest('.comments-section');
        if (!sec) return;
        const parentInput = sec.querySelector('[data-parent-input]');
        const banner = sec.querySelector('[data-reply-banner]');
        if (parentInput) parentInput.value = '';
        if (banner) banner.classList.add('hidden');
      });
    });

    scope.querySelectorAll('[data-edit-comment]').forEach((btn) => {
      if (btn.dataset.bound === '1') return;
      btn.dataset.bound = '1';
      btn.addEventListener('click', () => {
        const id = btn.dataset.editComment;
        const form = id ? document.getElementById('edit-form-' + id) : null;
        if (form) form.classList.toggle('hidden');
      });
    });
  }

  let notifSource = null;
  function wireNotificationSSE() {
    const badgeLink = document.querySelector('[data-notif-sse]');
    if (!badgeLink || notifSource || typeof EventSource === 'undefined') return;
    const url = badgeLink.dataset.notifSse;
    if (!url) return;
    try {
      notifSource = new EventSource(url);
      notifSource.addEventListener('notification', (ev) => {
        try {
          const data = JSON.parse(ev.data || '{}');
          const countEl = badgeLink.querySelector('[data-notif-count]');
          if (countEl && typeof data.unread_count === 'number') {
            countEl.textContent = String(data.unread_count);
            badgeLink.classList.toggle('has-unread', data.unread_count > 0);
          }
          window.dispatchEvent(new CustomEvent('simplecms:bg-fx', { detail: { kind: 'notification', target: badgeLink } }));
        } catch (_) {}
      });
    } catch (_) {}
  }

  let commentsSource = null;
  function wireCommentsSSE() {
    const sec = document.querySelector('[data-comments-sse]');
    if (commentsSource) {
      commentsSource.close();
      commentsSource = null;
    }
    if (!sec || typeof EventSource === 'undefined') return;
    const url = sec.dataset.commentsSse;
    const reloadUrl = sec.dataset.commentsReload;
    if (!url || !reloadUrl) return;
    try {
      commentsSource = new EventSource(url);
      commentsSource.addEventListener('comment', () => {
        if (window.htmx && document.getElementById(sec.id)) {
          window.htmx.ajax('GET', reloadUrl, { target: '#' + sec.id, swap: 'outerHTML' });
        }
      });
    } catch (_) {}
  }

  function init() {
    wireCommentControls(document);
    wireNotificationSSE();
    wireCommentsSSE();
  }

  document.addEventListener('DOMContentLoaded', init);
  document.addEventListener('htmx:afterSwap', (ev) => {
    wireCommentControls(ev.detail && ev.detail.target ? ev.detail.target : document);
    wireCommentsSSE();
  });
})();
