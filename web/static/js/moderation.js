(function () {
  "use strict";

  var selectAll = document.getElementById("mod-select-all");
  if (selectAll) {
    selectAll.addEventListener("change", function () {
      var boxes = document.querySelectorAll(".mod-bulk-cb");
      for (var i = 0; i < boxes.length; i++) {
        boxes[i].checked = selectAll.checked;
      }
    });
  }

  var toggleHelp = document.getElementById("mod-shortcut-toggle");
  var helpBox = document.getElementById("mod-shortcut-help");
  if (toggleHelp && helpBox) {
    toggleHelp.addEventListener("click", function () {
      helpBox.style.display = helpBox.style.display === "none" ? "block" : "none";
    });
  }

  function isEditableTarget(el) {
    if (!el) return false;
    var tag = (el.tagName || "").toUpperCase();
    return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || el.isContentEditable;
  }

  document.addEventListener("keydown", function (ev) {
    if (isEditableTarget(ev.target) || ev.ctrlKey || ev.metaKey || ev.altKey) {
      return;
    }
    if (ev.key === "?") {
      if (helpBox) {
        helpBox.style.display = helpBox.style.display === "none" ? "block" : "none";
      }
      return;
    }
    var rows = Array.prototype.slice.call(document.querySelectorAll(".mod-queue-row"));
    if (rows.length > 0 && (ev.key === "j" || ev.key === "k")) {
      var idx = rows.findIndex(function (r) { return r.classList.contains("active"); });
      var nextIdx = ev.key === "j" ? Math.min(rows.length - 1, idx + 1) : Math.max(0, idx - 1);
      var href = rows[nextIdx] && rows[nextIdx].getAttribute("data-href");
      if (href) {
        ev.preventDefault();
        window.location.assign(href);
      }
      return;
    }
    if (ev.key === "a") {
      var approveBtn = document.getElementById("mod-btn-approve");
      if (approveBtn) {
        ev.preventDefault();
        approveBtn.focus();
      }
    } else if (ev.key === "c") {
      var changesIn = document.getElementById("mod-changes-input");
      if (changesIn) {
        ev.preventDefault();
        changesIn.focus();
      }
    } else if (ev.key === "r") {
      var rejectIn = document.getElementById("mod-reject-input");
      if (rejectIn) {
        ev.preventDefault();
        rejectIn.focus();
      }
    }
  });
})();
