import { resolveBackgroundMode } from "/static/js/background.js";
import { bindInputHub } from "/static/js/bg/input.js";
import { seededRandom, parseBgHash, formatBgHash, readPal, fillPalBuf, ulCache, createGLHelpers, createRingSampler, mat4, initEngineState } from "/static/js/bg/math.js";
export { resolveBackgroundMode, seededRandom, parseBgHash, formatBgHash };

const MODES=["scene","rotate","static","off"],RM=["surface+wireframe","surface","wireframe","points"],BM=["normal","screen","add","overlay","difference"];

export function createEngine(opts={}){
  const doc=typeof document!=="undefined"?document:null,win=typeof window!=="undefined"?window:null,nav=typeof navigator!=="undefined"?navigator:null;
  const cv=opts.canvas||doc?.getElementById("bg-canvas")||null;
  let gl=null,c2d=null,post=null,postP=null,disp=false,raf=0,last=0,sim=0,w=1280,h=720,dp=1,lost=false,man=opts.manifest||null,act=null,q=3,rs=1,slow=0,rotT=0,sGen=0,rzP=false,exp=false;
  const objs=new Map(),mods=new Map(),sampler=createRingSampler(20),{tr,del,mkP}=createGLHelpers(()=>gl,objs);
  let pal=readPal(),pPal=pal,bl=1;
  const palBuf=new Float32Array(12),palStops=[[0,0,0],[0,0,0],[0,0,0],[0,0,0]];
  const mob=!!nav&&(/Mobi|Android|iPhone|iPad/i.test(nav.userAgent||"")||!win?.matchMedia?.("(pointer: fine) and (min-width: 900px)").matches);
  const st=initEngineState(opts,doc,cv);
  const inp={px:0,py:0,active:false,scrollY:0,scrollDelta:0,pulse:0,pulseX:0,pulseY:0,keyPulse:0,shake:0,ax:0,ay:0,mood:1,hiddenView:false};
  const syncPal=()=>{fillPalBuf(palBuf,pPal.stops,st.paletteMode==="custom"?st.customStops||pal.stops:pal.stops,bl,palStops);ctx.palette.bg=pal.bg;};
  const ctx={prog:mkP,ul:ulCache,del,mat4,palBuf,quality:q,buf(d,u=gl.STATIC_DRAW,t=gl.ARRAY_BUFFER){const b=tr("buf",gl.createBuffer());gl.bindBuffer(t,b);gl.bufferData(t,d,u);return b;},vao:()=>tr("vao",gl.createVertexArray()),rand:seededRandom(st.seed),palette:{bg:pal.bg,stops:palStops}};
  syncPal();
  async function loadMan(){if(!man)man=await(await fetch("/static/js/bg/scenes.json")).json();return man;}
  async function ensurePost(){if(post||!gl||!st.bloom||q<3)return;if(!postP)postP=import("/static/js/bg/post.js").then(({createPost})=>{if(disp||lost||!gl||!st.bloom||q<3)return;post=createPost(gl,tr,del,mkP);post.setup(cv.width,cv.height,true);}).finally(()=>{postP=null;});return postP;}
  async function setScene(id,pr="",sd=""){
    const g=++sGen,m=await loadMan();if(disp||g!==sGen)return null;
    const en=(m.scenes||[]).find(s=>s.id===id)||m.scenes?.[0];if(!en)return null;
    let mod=mods.get(en.id);if(!mod){mod=(await import(`/static/js/bg/scenes/${en.file}`)).default;mods.set(en.id,mod);}
    if(disp||g!==sGen)return null;
    if(sd)st.seed=sd;st.scene=en.id;
    const ch=pr?(en.presets||[]).find(p=>p.id===pr):(en.presets||[])[0];
    st.preset=ch?ch.id:"";st.params={...(mod.params||{}),...(ch?.params||{})};
    if(ch?.params?.renderMode)st.renderMode=ch.params.renderMode;if(ch?.params?.morph!=null)st.morph=ch.params.morph;
    ctx.rand=seededRandom(st.seed);ctx.quality=q;act?.dispose?.(gl,ctx);act=mod;
    if(gl||c2d){mod.init?.(gl,ctx,st);mod.resize?.(w,h,ctx);}
    return en;
  }
  function resize(){
    rzP=false;if(!cv)return;w=win?.innerWidth||1280;h=win?.innerHeight||720;
    const md=(nav?.hardwareConcurrency<=4)||mob?1:1.5;dp=Math.max(.5,Math.min(win?.devicePixelRatio||1,md)*rs);
    cv.width=Math.max(1,Math.floor(w*dp));cv.height=Math.max(1,Math.floor(h*dp));
    if(gl){gl.viewport(0,0,cv.width,cv.height);post?.setup(cv.width,cv.height,q>=3&&st.bloom);}
    if(c2d)c2d.setTransform(dp,0,0,dp,0,0);act?.resize?.(w,h,ctx);
  }
  const reqResize=()=>{if(!rzP&&win){rzP=true;win.requestAnimationFrame(resize);}};
  const eff=()=>resolveBackgroundMode({requested:st.mode,reducedMotion:!!win?.matchMedia?.("(prefers-reduced-motion: reduce)").matches,saveData:!!(nav?.connection?.saveData),hardwareConcurrency:nav?.hardwareConcurrency,webglSupported:!!gl,canvas2dSupported:!!c2d});
  function drawGL(cw=cv.width,ch=cv.height){
    const on=!!(st.bloom&&post?.ready()&&q>=3),bm=Math.max(0,BM.indexOf(st.blendMode));
    if(on)post.begin();else gl.bindFramebuffer(gl.FRAMEBUFFER,null);
    gl.viewport(0,0,cw,ch);gl.clearColor(0,0,0,0);gl.clear(gl.COLOR_BUFFER_BIT|gl.DEPTH_BUFFER_BIT);gl.enable(gl.BLEND);
    gl.blendFunc(!on&&bm===1?gl.ONE:gl.SRC_ALPHA,!on&&bm===1?gl.ONE_MINUS_SRC_COLOR:!on&&bm===2?gl.ONE:gl.ONE_MINUS_SRC_ALPHA);
    act.render?.(gl,st,ctx);if(on)post.end(cw,ch,st,bm,pal.bg);
  }
  function adapt(ms){
    const avg=sampler.push(ms);if(avg<0)return false;
    if(avg>(mob?40:28)){
      sampler.reset();
      if(q>2&&st.bloom){q=2;st.quality=q;ctx.quality=q;post?.setup(cv.width,cv.height,false);}
      else if(rs>.5){rs=Math.max(.5,rs-.25);resize();}
      else if(++slow>=2){setMode("static",false);return true;}
    }else slow=0;
    return false;
  }
  function frame(ts){
    raf=0;if(disp||lost||exp||inp.hiddenView)return;const em=eff();
    if((em!=="scene"&&em!=="rotate")||doc?.hidden||(doc?.hasFocus&&!doc.hasFocus()))return;
    if(mob&&last&&ts-last<30){raf=requestAnimationFrame(frame);return;}
    const rawDt=last?ts-last:16.7,dt=last?Math.min(.1,rawDt/1000):.016;last=ts;sim+=dt*st.speed*(st.quiet?.38:inp.mood);
    inp.pulse=Math.max(0,inp.pulse-dt*1.4);inp.keyPulse=Math.max(0,inp.keyPulse-dt*2.5);inp.shake=Math.max(0,(inp.shake||0)-dt*3.5);inp.scrollDelta*=.85;
    if(bl<1){bl=Math.min(1,bl+dt*2.4);syncPal();}
    if(em==="rotate"&&man?.scenes?.length>1&&(rotT+=dt)>=st.rotateSec){rotT=0;const pl=man.scenes.filter(s=>st.allowedScenes.includes(s.id));const nx=pl[(pl.findIndex(s=>s.id===st.scene)+1)%Math.max(1,pl.length)];if(nx)setScene(nx.id);}
    if(act){act.update?.(sim,dt,inp,st,ctx);if(gl)drawGL();else if(c2d){c2d.clearRect(0,0,w,h);c2d.globalAlpha=st.quiet?st.opacity*.45:st.opacity;act.render2D?.(c2d,w,h,sim,inp,st,ctx);}}
    if(rawDt>0&&rawDt<250&&adapt(rawDt))return;
    raf=requestAnimationFrame(frame);
  }
  function applyEff(){const em=eff();doc?.documentElement.setAttribute("data-bg-effective",em);if((em!=="scene"&&em!=="rotate")||doc?.hidden||inp.hiddenView){if(raf){cancelAnimationFrame(raf);raf=0;}if(gl){gl.clearColor(0,0,0,0);gl.clear(gl.COLOR_BUFFER_BIT);}if(c2d)c2d.clearRect(0,0,w,h);}else if(!raf&&!disp&&!exp){last=0;raf=requestAnimationFrame(frame);}return em;}
  function setMode(m,p=true){const v=String(m||"static").toLowerCase().replace("generative","scene");st.mode=MODES.includes(v)?v:"static";doc?.documentElement.setAttribute("data-bg",st.mode);if(p)try{localStorage.setItem("simplecms_bg",st.mode);}catch{}return applyEff();}
  async function initGL(){if(!cv||opts.noWebGL)return;try{gl=cv.getContext("webgl2",{alpha:true,antialias:true,preserveDrawingBuffer:false,powerPreference:"low-power"});}catch{gl=null;}if(gl){st.backend="webgl2";resize();await ensurePost();return;}try{c2d=cv.getContext("2d",{alpha:true});}catch{c2d=null;}if(c2d){st.backend="canvas2d";resize();}}
  const hub=bindInputHub(cv,st,inp,ev=>{if(ev==="resize")reqResize();else if(ev==="lost"){lost=true;if(raf){cancelAnimationFrame(raf);raf=0;}}else if(ev==="restored"){lost=false;post=null;objs.clear();for(const m of mods.values()){if(m._r)m._r=null;if(m._res)m._res=null;}initGL().then(()=>{if(!disp)return setScene(st.scene,st.preset);}).then(()=>{if(!disp)applyEff();});}else applyEff();},()=>{pPal=pal;pal=readPal();bl=0;syncPal();});
  return{
    state:st,input:inp,RENDER_MODES:RM,BLEND_MODES:BM,
    async start(){await initGL();await setScene(st.scene,st.preset);return applyEff();},
    setMode,setScene,
    updateState(p){Object.assign(st,p);if("paletteMode"in p||"customStops"in p)syncPal();if("bloom"in p&&gl){if(st.bloom&&!post)ensurePost();else post?.setup(cv.width,cv.height,q>=3&&st.bloom);}applyEff();},
    randomize(){const r=seededRandom(Date.now()+":"+Math.random());return setScene(st.allowedScenes[(r()*st.allowedScenes.length)|0]||st.scene,"",Math.floor(r()*999999).toString(36));},
    pulse(k,m){inp.pulse=1;if(m?.x!=null)inp.pulseX=m.x;if(m?.y!=null)inp.pulseY=m.y;if(m?.intensity)inp.keyPulse=Math.min(1,m.intensity);if(m?.shake)inp.shake=Math.min(1,m.shake);return k;},
    setAccelerometer:hub.setAccelerometer,
    async exportPNG(res="1080p"){const m=await import("/static/js/bg/post.js");return m.exportCanvasPNG(cv,st.scene,res,(rw,rh,e)=>{post?.setup(rw,rh,q>=3&&st.bloom);const tw=e?rw:w,th=e?rh:h;act?.resize?.(tw,th,ctx);if(gl)drawGL(rw,rh);else if(c2d&&act){c2d.setTransform(e?1:dp,0,0,e?1:dp,0,0);c2d.clearRect(0,0,tw,th);act.render2D?.(c2d,tw,th,sim,inp,st,ctx);}},{onPause:()=>{exp=true;if(raf){cancelAnimationFrame(raf);raf=0;}},onResume:()=>{exp=false;applyEff();}});},
    getShareHash:()=>formatBgHash(st.scene,st.seed,st.preset),
    getStats:()=>({mode:eff(),requested:st.mode,backend:st.backend,scene:st.scene,quality:q,resScale:rs,avgFrameMs:+sampler.avg.toFixed(2),glObjects:objs.size,disposed:disp}),
    dispose(){disp=true;if(raf){cancelAnimationFrame(raf);raf=0;}hub.destroy();act?.dispose?.(gl,ctx);post?.free();for(const o of[...objs.keys()])del(o);objs.clear();act=null;},
  };
}
