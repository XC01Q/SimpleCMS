let es=null,fxOn=true,ac=null,bg=null,enSet=null;
const timers=new WeakMap();
const meta=(n,d="")=>document?.querySelector?.(`meta[name="${n}"]`)?.content??d;
const rmOn=()=>!!(typeof window!=="undefined"&&window.matchMedia?.("(prefers-reduced-motion: reduce)")?.matches);
export function parseEnabledFX(){return new Set(meta("bg-enabled-fx").split(",").map(s=>s.trim()).filter(Boolean));}
export function isEffectsActive(){
  if(rmOn())return false;
  let ls="";try{ls=localStorage.getItem("simplecms_bg_fx")||"";}catch{}
  return ls==="off"?false:ls==="on"?true:meta("bg-event-effects","on")!=="off";
}
function normXY(el){
  if(!el?.getBoundingClientRect)return {x:0,y:0};
  const b=el.getBoundingClientRect(),w=window.innerWidth||1280,h=window.innerHeight||720;
  return {x:((b.left+b.width*.5)/Math.max(1,w))*2-1,y:1-((b.top+b.height*.5)/Math.max(1,h))*2};
}
function flash(el,cls,ms=560){
  if(!el?.classList)return;
  const prev=timers.get(el);if(prev)clearTimeout(prev);
  el.classList.remove(cls);
  requestAnimationFrame(()=>requestAnimationFrame(()=>{
    el.classList.add(cls);
    timers.set(el,setTimeout(()=>el.classList.remove(cls),ms));
  }));
}
const MAP={
  comment:["comments",".comment-card:last-child,.comments-section","bg-fx-flash",.55],
  reaction:["reactions",".reaction-pill.active,.reaction-bar","bg-fx-burst",.7],
  notification:["notifications",".notif-bell","bg-fx-corner",.65],
  moderation:["moderation","main","bg-fx-ok",.75],
};
export function triggerCue(kind,el=null){
  if(!fxOn||rmOn())return false;
  const kMul=document?.body?.dataset?.admin==="true"?.35:1;
  if(kind==="error"){flash(el||document.querySelector(".alert,.flash-err")||document.querySelector("form"),"bg-fx-shake",260);bg?.pulse?.("error",{intensity:.35*kMul,shake:.55*kMul});return true;}
  if(!enSet)enSet=parseEnabledFX();
  const sp=MAP[kind];if(!sp||!enSet.has(sp[0]))return false;
  const t=el||document.querySelector(sp[1]);
  const pt=kind==="notification"?{x:.88,y:.88}:kind==="moderation"?{x:0,y:.6}:normXY(t);
  flash(t,sp[2],640);
  bg?.pulse?.(kind,{...pt,intensity:sp[3]*kMul});
  return true;
}
function connectSSE(){
  if(es){es.close();es=null;}
  if(!enSet)enSet=parseEnabledFX();
  if(!fxOn||typeof EventSource==="undefined"||!enSet.size)return;
  try{es=new EventSource("/api/sse/bg-events");for(const k of Object.keys(MAP))es.addEventListener(k,()=>triggerCue(k));}catch{}
}
function unbind(){ac?.abort();ac=null;if(es){es.close();es=null;}}
function bind(){
  if(ac||typeof document==="undefined")return;
  ac=typeof AbortController!=="undefined"?new AbortController():null;const sg=ac?.signal;
  connectSSE();
  const on=(t,e,fn,c)=>t.addEventListener(e,fn,sg?{capture:!!c,passive:true,signal:sg}:{capture:!!c,passive:true});
  on(document,"invalid",e=>triggerCue("error",e.target?.closest?.("form")||e.target),true);
  on(document,"htmx:responseError",e=>triggerCue("error",e.detail?.elt?.closest?.("form")||e.detail?.elt));
  on(document,"htmx:afterSwap",e=>{
    const t=e.detail?.target;if(!t)return;
    if(t.matches?.(".comments-section")||t.querySelector?.(".comment-card"))triggerCue("comment",t);
    else if(t.matches?.(".reaction-bar")||t.querySelector?.(".reaction-pill"))triggerCue("reaction",t);
    else if(t.querySelector?.(".alert,.flash-err"))triggerCue("error",t.querySelector(".alert,.flash-err"));
  });
  on(window,"simplecms:bg-fx",e=>{if(e.detail?.kind)triggerCue(e.detail.kind,e.detail.target||null);});
}
export function setEffectsEnabled(on,persist=true){
  fxOn=!!on;if(persist)try{localStorage.setItem("simplecms_bg_fx",fxOn?"on":"off");}catch{}
  if(fxOn&&isEffectsActive()){if(ac)connectSSE();else bind();}else unbind();
  return fxOn;
}
export function initEffects(api){
  bg=api||bg;enSet=parseEnabledFX();fxOn=isEffectsActive();
  unbind();
  if(fxOn&&typeof document!=="undefined")bind();
  return {setEnabled:setEffectsEnabled,trigger:triggerCue,destroy:unbind};
}
