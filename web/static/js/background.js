const M=["scene","rotate","static","off"];
export function resolveBackgroundMode(e={}){
  let r=String(e.requested||"static").toLowerCase();if(r==="generative")r="scene";if(r==="off")return"off";
  if(e.reducedMotion||e.saveData)return"static";
  if(typeof e.hardwareConcurrency==="number"&&e.hardwareConcurrency>0&&e.hardwareConcurrency<=2)return"static";
  if(e.webglSupported===false&&e.canvas2dSupported===false)return"static";
  return M.includes(r)?r:"static";
}
let eng=null,lp=null,fx=null,ps="",pp="";
const reqMode=()=>(typeof location!=="undefined"&&/^#bg=[a-z0-9-]+:[^:\s]+/i.test(location.hash))?"scene":((document.documentElement.getAttribute("data-bg")||"static").replace("generative","scene"));
const fxEnabled=()=>{let s="";try{s=localStorage.getItem("simplecms_bg_fx")||"";}catch{}if(s==="off")return false;if(s==="on")return true;return(document.querySelector('meta[name="bg-event-effects"]')?.content||"on")!=="off";};
const updBtn=eff=>{const b=document.getElementById("bg-toggle");if(!b)return;const k={off:"Off",static:"Static",rotate:"Rotate",scene:"Scene"}[eff]||"Static";b.textContent=b.dataset["label"+k]||`[BG: ${eff.toUpperCase()}]`;b.setAttribute("data-bg-mode",eff);};
const effOf=r=>{const c=navigator.connection||navigator.mozConnection||navigator.webkitConnection;return resolveBackgroundMode({requested:r,reducedMotion:!!window.matchMedia?.("(prefers-reduced-motion: reduce)").matches,saveData:!!c?.saveData,hardwareConcurrency:typeof navigator.hardwareConcurrency==="number"?navigator.hardwareConcurrency:4});};
async function ensureEngine(){if(eng)return eng;if(!lp)lp=import("/static/js/bg/core.js").then(async({createEngine})=>{eng=createEngine({mode:reqMode(),scene:ps,preset:pp});await eng.start();if(ps)await eng.setScene(ps,pp);return eng;}).catch(e=>{lp=null;throw e;});return lp;}
async function ensureFX(api){if(fx)return fx;fx=(await import("/static/js/bg/effects.js")).initEffects(api);return fx;}
function syncFX(api,e){if(e==="scene"||e==="rotate"){if(fxEnabled()&&!window.matchMedia?.("(prefers-reduced-motion: reduce)")?.matches){if(fx)fx.setEnabled(true,false);else ensureFX(api);}}else if(fx){fx.setEnabled(false,false);}}
function setMode(m,persist=true){let r=String(m||"static").toLowerCase();if(r==="generative")r="scene";if(!M.includes(r))r="static";document.documentElement.setAttribute("data-bg",r);if(persist)try{localStorage.setItem("simplecms_bg",r);}catch{}const e=effOf(r);document.documentElement.setAttribute("data-bg-effective",e);updBtn(e);if(e==="scene"||e==="rotate")ensureEngine().then(x=>x.setMode(r,false));else if(eng)eng.setMode(e,false);syncFX(window.SimpleCMSBg,e);return e;}
export function initBackground(){
  const btn=document.getElementById("bg-toggle"),ie=effOf(reqMode());
  document.documentElement.setAttribute("data-bg-effective",ie);updBtn(ie);
  if(ie==="scene"||ie==="rotate"){const f=()=>ensureEngine();typeof requestIdleCallback==="function"?requestIdleCallback(f,{timeout:1200}):setTimeout(f,0);}
  btn?.addEventListener("click",async()=>{(await import("/static/js/bg/panel.js")).togglePanel(btn,window.SimpleCMSBg);});
  const api=(window.SimpleCMSBg={resolveMode:resolveBackgroundMode,getMode:()=>eng?eng.getStats().mode:document.documentElement.getAttribute("data-bg-effective")||"static",getRequestedMode:reqMode,setMode,async setScene(id,pr="",sd=""){ps=id;pp=pr;setMode("scene",true);return(await ensureEngine()).setScene(id,pr,sd);},ensureEngine,pulse:(k,m)=>eng?.pulse(k,m),getEffectsEnabled:fxEnabled,async setEventEffects(v){const f=await ensureFX(api);return f.setEnabled(v,true);},getStats:()=>eng?eng.getStats():{mode:ie,backend:"lazy-unloaded",glObjects:0}});
  syncFX(api,ie);
  window.addEventListener("pagehide",()=>fx?.destroy?.());
  return api;
}
if(typeof document!=="undefined")(document.readyState==="loading"?document.addEventListener("DOMContentLoaded",initBackground):initBackground());
