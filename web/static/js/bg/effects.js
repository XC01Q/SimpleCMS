let es=null,fxOn=true,ac=null,bg=null;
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
function flash(el,cls,ms=560){if(!el?.classList)return;el.classList.remove(cls);void el.offsetWidth;el.classList.add(cls);setTimeout(()=>el.classList.remove(cls),ms);}
const MAP={
  comment:["comments",".comment-item:last-child,.comments-section","bg-fx-flash",.55],
  reaction:["reactions",".reaction-btn.active,.reactions-bar","bg-fx-burst",.7],
  notification:["notifications",".notif-bell","bg-fx-corner",.65],
  moderation:["moderation","main","bg-fx-ok",.75],
};
export function triggerCue(kind,el=null){
  if(!fxOn||rmOn())return false;
  const kMul=document?.body?.dataset?.admin==="true"?.35:1;
  if(kind==="error"){flash(el||document.querySelector(".alert-error")||document.querySelector("form"),"bg-fx-shake",260);bg?.pulse?.("error",{intensity:.35*kMul,shake:.55*kMul});return true;}
  const sp=MAP[kind];if(!sp||!parseEnabledFX().has(sp[0]))return false;
  const t=el||document.querySelector(sp[1]);flash(t,sp[2],640);
  bg?.pulse?.(kind,{...(kind==="notification"?{x:.88,y:.88}:kind==="moderation"?{x:0,y:.6}:normXY(t)),intensity:sp[3]*kMul});
  return true;
}
function connectSSE(){
  if(es){es.close();es=null;}
  if(!fxOn||typeof EventSource==="undefined"||!parseEnabledFX().size)return;
  try{es=new EventSource("/api/sse/bg-events");for(const k of Object.keys(MAP))es.addEventListener(k,()=>triggerCue(k));}catch{}
}
export function setEffectsEnabled(on,persist=true){
  fxOn=!!on;if(persist)try{localStorage.setItem("simplecms_bg_fx",fxOn?"on":"off");}catch{}
  if(fxOn&&isEffectsActive())connectSSE();else if(es){es.close();es=null;}
  return fxOn;
}
export function initEffects(api){
  bg=api||bg;fxOn=isEffectsActive();
  if(!fxOn||typeof document==="undefined")return {setEnabled:setEffectsEnabled,trigger:triggerCue,destroy:()=>{}};
  ac?.abort();ac=typeof AbortController!=="undefined"?new AbortController():null;const sg=ac?.signal;
  connectSSE();
  const on=(t,e,fn,c)=>t.addEventListener(e,fn,sg?{capture:!!c,passive:true,signal:sg}:{capture:!!c,passive:true});
  on(document,"invalid",e=>triggerCue("error",e.target?.closest?.("form")||e.target),true);
  on(document,"htmx:responseError",e=>triggerCue("error",e.detail?.elt?.closest?.("form")||e.detail?.elt));
  on(document,"htmx:afterSwap",e=>{
    const t=e.detail?.target;if(!t)return;
    if(t.matches?.(".comments-section")||t.querySelector?.(".comment-item"))triggerCue("comment",t);
    else if(t.matches?.(".reactions-bar")||t.querySelector?.(".reaction-btn"))triggerCue("reaction",t);
    else if(t.querySelector?.(".alert-error"))triggerCue("error",t.querySelector(".alert-error"));
  });
  on(window,"simplecms:bg-fx",e=>{if(e.detail?.kind)triggerCue(e.detail.kind,e.detail.target||null);});
  return {setEnabled:setEffectsEnabled,trigger:triggerCue,destroy(){ac?.abort();if(es){es.close();es=null;}}};
}