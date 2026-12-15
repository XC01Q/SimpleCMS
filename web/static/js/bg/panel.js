let panelEl = null;
let manifestCache = null;

function tr(key, fb) {
  return (window.SimpleCMSI18n && window.SimpleCMSI18n[key]) || fb || key;
}

async function loadManifest() {
  if (manifestCache) return manifestCache;
  const r = await fetch("/static/js/bg/scenes.json");
  manifestCache = await r.json();
  return manifestCache;
}

function el(tag, cls, text) {
  const n = document.createElement(tag);
  if (cls) n.className = cls;
  if (text != null) n.textContent = text;
  return n;
}

export async function togglePanel(anchorBtn, bgAPI) {
  if (panelEl) {
    panelEl.remove();
    panelEl = null;
    anchorBtn?.setAttribute("aria-expanded", "false");
    return;
  }
  anchorBtn?.setAttribute("aria-expanded", "true");
  const man = await loadManifest();
  const curMode = bgAPI.getRequestedMode();
  const eng = (curMode === "scene" || curMode === "rotate") ? await bgAPI.ensureEngine() : null;
  const st = eng ? eng.state : { scene: document.querySelector('meta[name="default-bg-scene"]')?.content || "calabi-yau", renderMode: "surface+wireframe", blendMode: "screen", bloom: true, bloomStrength: 0.55, speed: 1, morph: 0.35, autoRotate: true, opacity: 0.72, accelerometer: false, preset: "" };

  const box = el("section", "bg-panel subpanel mono");
  box.setAttribute("role", "dialog");
  box.setAttribute("aria-label", tr("bg.panel_title", "Background"));

  const hdr = el("div", "subpanel-header kv-row");
  hdr.appendChild(el("span", "", tr("bg.panel_title", "Background Engine")));
  const closeBtn = el("button", "btn btn-xs", "×");
  closeBtn.type = "button";
  closeBtn.addEventListener("click", () => togglePanel(anchorBtn, bgAPI));
  hdr.appendChild(closeBtn);
  box.appendChild(hdr);

  const body = el("div", "subpanel-body form-stack");

  // Mode selector
  const modeSel = el("select", "theme-select");
  for (const m of ["scene", "rotate", "static", "off"]) {
    const o = el("option", "", tr(`bg.mode.${m}`, m));
    o.value = m;
    if (curMode === m) o.selected = true;
    modeSel.appendChild(o);
  }
  modeSel.addEventListener("change", () => bgAPI.setMode(modeSel.value, true));
  const mRow = el("label", "kv-row", tr("bg.label.mode", "Mode"));
  mRow.appendChild(modeSel);
  body.appendChild(mRow);

  // Scene selector & Quick Presets
  const scSel = el("select", "theme-select");
  const presetsRow = el("div", "bg-presets-row");
  function renderPresets(sceneObj) {
    presetsRow.innerHTML = "";
    for (const p of sceneObj?.presets || []) {
      const pb = el("button", `btn btn-xs${st.preset === p.id ? " btn-primary" : ""}`, tr(p.labelKey, p.id));
      pb.type = "button";
      pb.addEventListener("click", async () => {
        const e = await bgAPI.ensureEngine();
        bgAPI.setMode("scene", true);
        await e.setScene(sceneObj.id, p.id);
        renderPresets(sceneObj);
      });
      presetsRow.appendChild(pb);
    }
  }
  for (const s of man.scenes || []) {
    const o = el("option", "", tr(s.nameKey, s.id));
    o.value = s.id;
    if (st.scene === s.id) o.selected = true;
    scSel.appendChild(o);
  }
  scSel.addEventListener("change", async () => {
    await bgAPI.setScene(scSel.value);
    renderPresets((man.scenes || []).find((x) => x.id === scSel.value));
  });
  const sRow = el("label", "kv-row", tr("bg.label.scene", "Scene"));
  sRow.appendChild(scSel);
  body.appendChild(sRow);
  body.appendChild(presetsRow);
  renderPresets((man.scenes || []).find((x) => x.id === st.scene));

  // Render & Blend selects
  const mkSel = (lblKey, opts, cur, onChg) => {
    const sel = el("select", "theme-select");
    for (const v of opts) {
      const o = el("option", "", v); o.value = v; if (v === cur) o.selected = true; sel.appendChild(o);
    }
    sel.addEventListener("change", async () => { const e = await bgAPI.ensureEngine(); onChg(e, sel.value); });
    const row = el("label", "kv-row", tr(lblKey, lblKey));
    row.appendChild(sel);
    body.appendChild(row);
  };
  mkSel("bg.label.render_mode", ["surface+wireframe", "surface", "wireframe", "points"], st.renderMode, (e, v) => e.updateState({ renderMode: v }));
  mkSel("bg.label.blend_mode", ["normal", "screen", "add", "overlay", "difference"], st.blendMode, (e, v) => e.updateState({ blendMode: v }));

  // Sliders
  const mkRange = (lblKey, min, max, step, val, onChg) => {
    const inp = el("input", "");
    inp.type = "range"; inp.min = min; inp.max = max; inp.step = step; inp.value = String(val);
    inp.addEventListener("input", async () => { const e = await bgAPI.ensureEngine(); onChg(e, parseFloat(inp.value)); });
    const row = el("label", "kv-row", tr(lblKey, lblKey));
    row.appendChild(inp);
    body.appendChild(row);
  };
  mkRange("bg.label.speed", 0, 3, 0.1, st.speed, (e, v) => e.updateState({ speed: v }));
  mkRange("bg.label.morph", 0, 1, 0.05, st.morph, (e, v) => e.updateState({ morph: v }));
  mkRange("bg.label.opacity", 0.1, 1, 0.05, st.opacity, (e, v) => e.updateState({ opacity: v }));

  // Checkboxes: bloom + autoRotate + accelerometer
  const mkChk = (lblKey, checked, onChg) => {
    const inp = el("input", ""); inp.type = "checkbox"; inp.checked = !!checked;
    inp.addEventListener("change", async () => { const e = await bgAPI.ensureEngine(); onChg(e, inp.checked); });
    const row = el("label", "check-row");
    row.appendChild(inp); row.appendChild(document.createTextNode(" " + tr(lblKey, lblKey)));
    body.appendChild(row);
  };
  mkChk("bg.label.bloom", st.bloom, (e, v) => e.updateState({ bloom: v }));
  mkChk("bg.label.autorotate", st.autoRotate, (e, v) => e.updateState({ autoRotate: v }));
  if (typeof bgAPI.getEffectsEnabled === "function") {
    const fxInp = el("input", ""); fxInp.type = "checkbox"; fxInp.checked = !!bgAPI.getEffectsEnabled();
    fxInp.addEventListener("change", () => bgAPI.setEventEffects?.(fxInp.checked));
    const fxRow = el("label", "check-row");
    fxRow.appendChild(fxInp); fxRow.appendChild(document.createTextNode(" " + tr("bg.label.event_effects", "Event effects")));
    body.appendChild(fxRow);
  }
  if ("ontouchstart" in window || navigator.maxTouchPoints > 0) {
    mkChk("bg.label.accel", st.accelerometer, (e, v) => e.setAccelerometer(v));
  }

  // Action bar: Random, Share link, PNG 1080p/1440p/4K
  const actions = el("div", "bg-presets-row");
  const rndBtn = el("button", "btn btn-xs", tr("bg.btn.random", "Random"));
  rndBtn.type = "button";
  rndBtn.addEventListener("click", async () => {
    bgAPI.setMode("scene", true);
    const e = await bgAPI.ensureEngine();
    await e.randomize();
    scSel.value = e.state.scene;
    renderPresets((man.scenes || []).find((x) => x.id === e.state.scene));
  });
  const shareBtn = el("button", "btn btn-xs", tr("bg.btn.share", "Share"));
  shareBtn.type = "button";
  shareBtn.addEventListener("click", async () => {
    const e = await bgAPI.ensureEngine();
    const h = e.getShareHash();
    history.replaceState(null, "", h);
    try { await navigator.clipboard?.writeText(location.href); } catch {}
    shareBtn.textContent = tr("bg.btn.copied", "Copied");
  });
  actions.append(rndBtn, shareBtn);

  for (const res of ["1080p", "1440p", "4k"]) {
    const exBtn = el("button", "btn btn-xs", res.toUpperCase());
    exBtn.type = "button";
    exBtn.addEventListener("click", async () => {
      bgAPI.setMode("scene", true);
      const e = await bgAPI.ensureEngine();
      await e.exportPNG(res);
    });
    actions.appendChild(exBtn);
  }
  body.appendChild(actions);

  box.appendChild(body);
  document.body.appendChild(box);
  panelEl = box;
}
