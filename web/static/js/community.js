(() => {
  'use strict';

  function getStr(key, fallback) {
    if (window.SimpleCMSI18n && window.SimpleCMSI18n[key]) return window.SimpleCMSI18n[key];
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
  let currentCommentsUrl = '';
  let currentCommentsReload = '';
  let currentCommentsId = '';
  function wireCommentsSSE() {
    const sec = document.querySelector('[data-comments-sse]');
    const url = sec ? (sec.dataset.commentsSse || '') : '';
    const reloadUrl = sec ? (sec.dataset.commentsReload || '') : '';
    if (!sec || !url || !reloadUrl || typeof EventSource === 'undefined') {
      if (commentsSource) {
        commentsSource.close();
        commentsSource = null;
        currentCommentsUrl = '';
      }
      return;
    }
    currentCommentsReload = reloadUrl;
    currentCommentsId = sec.id;
    if (commentsSource && currentCommentsUrl === url) {
      return;
    }
    if (commentsSource) {
      commentsSource.close();
      commentsSource = null;
    }
    try {
      currentCommentsUrl = url;
      commentsSource = new EventSource(url);
      commentsSource.addEventListener('comment', () => {
        if (window.htmx && currentCommentsId && document.getElementById(currentCommentsId)) {
          window.htmx.ajax('GET', currentCommentsReload, { target: '#' + currentCommentsId, swap: 'outerHTML' });
        }
      });
    } catch (_) {}
  }

  function closeAllSSE() {
    if (notifSource) { notifSource.close(); notifSource = null; }
    if (commentsSource) { commentsSource.close(); commentsSource = null; currentCommentsUrl = ''; }
  }

  function init() {
    wireCommentControls(document);
    wireNotificationSSE();
    wireCommentsSSE();
  }

  document.addEventListener('DOMContentLoaded', init);
  window.addEventListener('pagehide', closeAllSSE);
  document.addEventListener('htmx:afterSwap', (ev) => {
    wireCommentControls(ev.detail && ev.detail.target ? ev.detail.target : document);
    wireCommentsSSE();
  });
})();
