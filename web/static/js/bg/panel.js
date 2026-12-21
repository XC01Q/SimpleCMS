let pEl=null,mCache=null,cleanup=null,opening=false;
const tr=(k,fb)=>(window.SimpleCMSI18n&&window.SimpleCMSI18n[k])||fb||k;
async function loadMan(){if(!mCache)mCache=await(await fetch("/static/js/bg/scenes.json")).json();return mCache;}
const el=(t,c,txt)=>{const n=document.createElement(t);if(c)n.className=c;if(txt!=null)n.textContent=txt;return n;};
function closeP(btn){if(cleanup){cleanup();cleanup=null;}if(pEl){pEl.remove();pEl=null;}btn?.setAttribute("aria-expanded","false");}

export async function togglePanel(anchorBtn,bgAPI){
  if(pEl){closeP(anchorBtn);anchorBtn?.focus?.();return;}
  if(opening)return;
  opening=true;
  anchorBtn?.setAttribute("aria-expanded","true");
  let man,curMode,eng;
  try{
    man=await loadMan();curMode=bgAPI.getRequestedMode();
    eng=(curMode==="scene"||curMode==="rotate")?await bgAPI.ensureEngine():null;
  }catch(err){opening=false;anchorBtn?.setAttribute("aria-expanded","false");throw err;}
  opening=false;
  let st=eng?eng.state:{scene:document.querySelector('meta[name="default-bg-scene"]')?.content||"calabi-yau",renderMode:"surface+wireframe",blendMode:"screen",bloom:true,bloomStrength:.55,speed:1,morph:.35,autoRotate:true,opacity:.72,accelerometer:false,preset:""};

  const box=el("section","bg-panel subpanel mono");
  box.setAttribute("role","dialog");box.setAttribute("aria-label",tr("bg.panel_title","Background"));
  const hdr=el("div","subpanel-header kv-row");
  hdr.appendChild(el("span","",tr("bg.panel_title","Background Engine")));
  const closeBtn=el("button","btn btn-xs","×");closeBtn.type="button";
  closeBtn.setAttribute("aria-label",tr("bg.btn.close","Close"));
  closeBtn.addEventListener("click",()=>togglePanel(anchorBtn,bgAPI));
  hdr.appendChild(closeBtn);box.appendChild(hdr);
  const body=el("div","subpanel-body form-stack");

  const modeSel=el("select","theme-select");
  for(const m of["scene","rotate","static","off"]){const o=el("option","",tr(`bg.mode.${m}`,m));o.value=m;if(curMode===m)o.selected=true;modeSel.appendChild(o);}
  modeSel.addEventListener("change",()=>bgAPI.setMode(modeSel.value,true));
  const mRow=el("label","kv-row",tr("bg.label.mode","Mode"));mRow.appendChild(modeSel);body.appendChild(mRow);

  const scSel=el("select","theme-select"),presetsRow=el("div","bg-presets-row");
  function renderPresets(sc){
    presetsRow.textContent="";
    for(const p of sc?.presets||[]){
      const pb=el("button",`btn btn-xs${st.preset===p.id?" btn-primary":""}`,tr(p.labelKey,p.id));pb.type="button";
      pb.addEventListener("click",async()=>{const e=await bgAPI.ensureEngine();bgAPI.setMode("scene",true);await e.setScene(sc.id,p.id);st=e.state;renderPresets(sc);});
      presetsRow.appendChild(pb);
    }
  }
  for(const s of man.scenes||[]){const o=el("option","",tr(s.nameKey,s.id));o.value=s.id;if(st.scene===s.id)o.selected=true;scSel.appendChild(o);}
  scSel.addEventListener("change",async()=>{await bgAPI.setScene(scSel.value);st=(await bgAPI.ensureEngine()).state;renderPresets((man.scenes||[]).find(x=>x.id===scSel.value));});
  const sRow=el("label","kv-row",tr("bg.label.scene","Scene"));sRow.appendChild(scSel);
  body.append(sRow,presetsRow);renderPresets((man.scenes||[]).find(x=>x.id===st.scene));

  const mkSel=(k,opts,cur,fn)=>{
    const sel=el("select","theme-select");
    for(const v of opts){const o=el("option","",v);o.value=v;if(v===cur)o.selected=true;sel.appendChild(o);}
    sel.addEventListener("change",async()=>fn(await bgAPI.ensureEngine(),sel.value));
    const r=el("label","kv-row",tr(k,k));r.appendChild(sel);body.appendChild(r);
  };
  mkSel("bg.label.render_mode",["surface+wireframe","surface","wireframe","points"],st.renderMode,(e,v)=>e.updateState({renderMode:v}));
  mkSel("bg.label.blend_mode",["normal","screen","add","overlay","difference"],st.blendMode,(e,v)=>e.updateState({blendMode:v}));

  const mkRng=(k,min,max,step,val,fn)=>{
    const inp=el("input",""),out=el("span","kv-key",String(val)),w=el("span","kv-row");
    inp.type="range";inp.min=min;inp.max=max;inp.step=step;inp.value=String(val);
    inp.addEventListener("input",async()=>{const n=parseFloat(inp.value);out.textContent=n.toFixed(step<.1?2:1);fn(await bgAPI.ensureEngine(),n);});
    w.append(inp,out);const r=el("label","kv-row",tr(k,k));r.appendChild(w);body.appendChild(r);
  };
  mkRng("bg.label.speed",0,3,.1,st.speed,(e,v)=>e.updateState({speed:v}));
  mkRng("bg.label.morph",0,1,.05,st.morph,(e,v)=>e.updateState({morph:v}));
  mkRng("bg.label.opacity",.1,1,.05,st.opacity,(e,v)=>e.updateState({opacity:v}));

  const mkChk=(k,chk,fn)=>{
    const inp=el("input",""),r=el("label","check-row");inp.type="checkbox";inp.checked=!!chk;
    inp.addEventListener("change",async()=>fn(await bgAPI.ensureEngine(),inp.checked));
    r.append(inp,document.createTextNode(" "+tr(k,k)));body.appendChild(r);
  };
  mkChk("bg.label.bloom",st.bloom,(e,v)=>e.updateState({bloom:v}));
  mkChk("bg.label.autorotate",st.autoRotate,(e,v)=>e.updateState({autoRotate:v}));
  if(typeof bgAPI.getEffectsEnabled==="function"){
    const fx=el("input",""),r=el("label","check-row");fx.type="checkbox";fx.checked=!!bgAPI.getEffectsEnabled();
    fx.addEventListener("change",()=>bgAPI.setEventEffects?.(fx.checked));
    r.append(fx,document.createTextNode(" "+tr("bg.label.event_effects","Event effects")));body.appendChild(r);
  }
  if("ontouchstart"in window||navigator.maxTouchPoints>0)mkChk("bg.label.accel",st.accelerometer,(e,v)=>e.setAccelerometer(v));

  const actions=el("div","bg-presets-row"),rnd=el("button","btn btn-xs",tr("bg.btn.random","Random")),shr=el("button","btn btn-xs",tr("bg.btn.share","Share"));
  rnd.type=shr.type="button";
  rnd.addEventListener("click",async()=>{bgAPI.setMode("scene",true);const e=await bgAPI.ensureEngine();await e.randomize();st=e.state;scSel.value=st.scene;renderPresets((man.scenes||[]).find(x=>x.id===st.scene));});
  let stmr=0;
  shr.addEventListener("click",async()=>{const e=await bgAPI.ensureEngine();history.replaceState(null,"",e.getShareHash());try{await navigator.clipboard?.writeText(location.href);}catch{}shr.textContent=tr("bg.btn.copied","Copied");if(stmr)clearTimeout(stmr);stmr=setTimeout(()=>{shr.textContent=tr("bg.btn.share","Share");},1500);});
  actions.append(rnd,shr);
  for(const res of["1080p","1440p","4k"]){
    const ex=el("button","btn btn-xs",res.toUpperCase());ex.type="button";
    ex.addEventListener("click",async()=>{bgAPI.setMode("scene",true);await(await bgAPI.ensureEngine()).exportPNG(res);});
    actions.appendChild(ex);
  }
  body.appendChild(actions);box.appendChild(body);document.body.appendChild(box);pEl=box;

  const onKey=ev=>{if(ev.key==="Escape"){closeP(anchorBtn);anchorBtn?.focus?.();}};
  const onDoc=ev=>{if(pEl&&!pEl.contains(ev.target)&&ev.target!==anchorBtn)closeP(anchorBtn);};
  document.addEventListener("keydown",onKey);const docT=setTimeout(()=>document.addEventListener("click",onDoc),0);
  cleanup=()=>{clearTimeout(docT);if(stmr)clearTimeout(stmr);document.removeEventListener("keydown",onKey);document.removeEventListener("click",onDoc);};
  closeBtn.focus();
}
