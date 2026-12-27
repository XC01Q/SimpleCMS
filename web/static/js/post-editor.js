(function () {
  'use strict';

  var ALLOWED_TYPES = {
    'image/png': true,
    'image/jpeg': true,
    'image/gif': true
  };

  function getCSRFToken(form) {
    var input = form.querySelector('input[name="_csrf"]');
    if (input && input.value) {
      return input.value;
    }
    var meta = document.querySelector('meta[name="csrf-token"]');
    return meta ? (meta.getAttribute('content') || '') : '';
  }

  function insertAtCursor(textarea, text) {
    if (!textarea || !text) {
      return;
    }
    var start = typeof textarea.selectionStart === 'number' ? textarea.selectionStart : textarea.value.length;
    var end = typeof textarea.selectionEnd === 'number' ? textarea.selectionEnd : textarea.value.length;
    var before = textarea.value.slice(0, start);
    var after = textarea.value.slice(end);
    var prefix = '';
    var suffix = '';
    if (before.length > 0 && !before.endsWith('\n\n')) {
      prefix = before.endsWith('\n') ? '\n' : '\n\n';
    }
    if (after.length > 0 && !after.startsWith('\n\n')) {
      suffix = after.startsWith('\n') ? '\n' : '\n\n';
    }
    var insertion = prefix + text + suffix;
    textarea.value = before + insertion + after;
    var nextPos = before.length + insertion.length;
    textarea.focus();
    if (typeof textarea.setSelectionRange === 'function') {
      textarea.setSelectionRange(nextPos, nextPos);
    }
    textarea.dispatchEvent(new Event('input', { bubbles: true }));
  }

  function initCoverPreview(form) {
    var input = form.querySelector('[data-cover-input]');
    var wrapper = form.querySelector('[data-cover-preview]');
    var img = form.querySelector('[data-cover-preview-img]');
    var removeBox = form.querySelector('[data-cover-remove]');
    if (!input || !wrapper || !img) {
      return;
    }

    var objectURL = null;
    var initialSrc = img.getAttribute('src') || '';

    function revoke() {
      if (objectURL) {
        URL.revokeObjectURL(objectURL);
        objectURL = null;
      }
    }

    function updateVisibility() {
      var hasRemove = removeBox && removeBox.checked;
      var src = img.getAttribute('src') || '';
      if (hasRemove || !src) {
        wrapper.hidden = true;
      } else {
        wrapper.hidden = false;
      }
    }

    input.addEventListener('change', function () {
      revoke();
      var file = input.files && input.files[0];
      if (!file) {
        img.setAttribute('src', initialSrc);
        updateVisibility();
        return;
      }
      if (!ALLOWED_TYPES[file.type]) {
        input.value = '';
        img.setAttribute('src', initialSrc);
        updateVisibility();
        var status = form.querySelector('[data-cover-status]');
        if (status) {
          status.textContent = form.dataset.format;
          status.classList.add('is-error');
        }
        return;
      }
      var statusClear = form.querySelector('[data-cover-status]');
      if (statusClear) {
        statusClear.textContent = '';
        statusClear.classList.remove('is-error');
      }
      objectURL = URL.createObjectURL(file);
      img.setAttribute('src', objectURL);
      if (removeBox) {
        removeBox.checked = false;
      }
      updateVisibility();
    });

    if (removeBox) {
      removeBox.addEventListener('change', function () {
        if (removeBox.checked) {
          revoke();
          input.value = '';
        } else if (!objectURL) {
          img.setAttribute('src', initialSrc);
        }
        updateVisibility();
      });
    }

    window.addEventListener('pagehide', revoke);
    updateVisibility();
  }

  function initInlineImageUpload(form) {
    var uploadURL = form.getAttribute('data-image-upload-url') || '';
    var textarea = form.querySelector('[data-editor-body]');
    var btn = form.querySelector('[data-inline-image-btn]');
    var fileInput = form.querySelector('[data-inline-image-input]');
    var status = form.querySelector('[data-inline-image-status]');
    var pending = 0;
    if (!uploadURL || !textarea) {
      return;
    }

    function setStatus(msg, isError) {
      if (!status) {
        return;
      }
      status.textContent = msg || '';
      if (isError) {
        status.classList.add('is-error');
      } else {
        status.classList.remove('is-error');
      }
    }

    form.addEventListener('submit', function (event) {
      if (pending) {
        event.preventDefault();
        setStatus(form.dataset.uploading, false);
      }
    });

    function uploadFile(file) {
      if (!file) {
        return;
      }
      if (!ALLOWED_TYPES[file.type]) {
        setStatus(form.dataset.format, true);
        return;
      }
      var csrfToken = getCSRFToken(form);
      var body = new FormData();
      body.append('image', file, file.name || 'image.png');

      pending++;
      setStatus(form.dataset.uploading, false);
      if (btn) {
        btn.disabled = true;
      }

      fetch(uploadURL, {
        method: 'POST',
        headers: {
          'X-CSRF-Token': csrfToken,
          'Accept': 'application/json'
        },
        body: body,
        credentials: 'same-origin'
      })
        .then(function (resp) {
          return resp.text().then(function (txt) {
            var data = {};
            try {
              data = txt ? JSON.parse(txt) : {};
            } catch (e) {
              data = {};
            }
            if (!resp.ok) {
              setStatus(resp.status === 413 ? form.dataset.oversized : resp.status === 415 ? form.dataset.format : form.dataset.failed, true);
              return null;
            }
            return data;
          });
        })
        .then(function (data) {
          if (!data) return;
          if (!data.markdown) {
            setStatus(form.dataset.failed, true);
            return;
          }
          insertAtCursor(textarea, data.markdown);
          setStatus(form.dataset.inserted, false);
        })
        .catch(function () {
          setStatus(form.dataset.failed, true);
        })
        .finally(function () {
          pending--;
          if (btn) {
            btn.disabled = pending > 0;
          }
          if (fileInput) {
            fileInput.value = '';
          }
        });
    }

    if (btn && fileInput) {
      btn.addEventListener('click', function () {
        fileInput.click();
      });
      fileInput.addEventListener('change', function () {
        var file = fileInput.files && fileInput.files[0];
        if (file) {
          uploadFile(file);
        }
      });
    }

    textarea.addEventListener('dragover', function (e) {
      if (e.dataTransfer && Array.prototype.indexOf.call(e.dataTransfer.types || [], 'Files') !== -1) {
        e.preventDefault();
        textarea.classList.add('is-dragover');
      }
    });

    textarea.addEventListener('dragleave', function () {
      textarea.classList.remove('is-dragover');
    });

    textarea.addEventListener('drop', function (e) {
      textarea.classList.remove('is-dragover');
      var files = e.dataTransfer && e.dataTransfer.files;
      if (!files || !files.length) {
        return;
      }
      var file = files[0];
      e.preventDefault();
      uploadFile(file);
    });

    textarea.addEventListener('paste', function (e) {
      var items = e.clipboardData && e.clipboardData.files;
      if (!items || !items.length) {
        return;
      }
      for (var i = 0; i < items.length; i++) {
        if (ALLOWED_TYPES[items[i].type]) {
          e.preventDefault();
          uploadFile(items[i]);
          return;
        }
      }
    });
  }

  function initAll() {
    var forms = document.querySelectorAll('form[data-post-editor]');
    for (var i = 0; i < forms.length; i++) {
      initCoverPreview(forms[i]);
      initInlineImageUpload(forms[i]);
    }
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', initAll);
  } else {
    initAll();
  }
})();
