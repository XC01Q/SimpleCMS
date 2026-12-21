const QVS=`#version 300 es
in vec2 p;out vec2 uv;void main(){uv=p*.5+.5;gl_Position=vec4(p,0.,1.);}`;
// 5-tap separable Gaussian blur using linear texture filtering offsets
const BFS=`#version 300 es
precision mediump float;in vec2 uv;uniform sampler2D t;uniform vec2 d;uniform float th;out vec4 o;
void main(){
  vec2 o1=d*1.3846154,o2=d*3.2307692;
  vec4 c=texture(t,uv)*.227027+(texture(t,uv+o1)+texture(t,uv-o1))*.316216+(texture(t,uv+o2)+texture(t,uv-o2))*.070270;
  if(th>0.)c.rgb*=smoothstep(th,th+.3,dot(c.rgb,vec3(.299,.587,.114)));
  o=c;
}`;
const CFS=`#version 300 es
precision mediump float;in vec2 uv;uniform sampler2D s,b;uniform float st;uniform int m;uniform vec3 bg;out vec4 o;
void main(){
  vec4 sc=texture(s,uv);vec3 bl=texture(b,uv).rgb*st,c=sc.rgb+bl;
  float blLen=length(bl);
  if(m==1)c=1.-(1.-bg)*(1.-c);else if(m==2)c=bg+c;else if(m==3)c=mix(2.*bg*c,1.-2.*(1.-bg)*(1.-c),step(.5,bg));else if(m==4)c=abs(bg-c);else c=mix(bg,c,clamp(sc.a+blLen,0.,1.));
  o=vec4(c,clamp(sc.a+blLen*.7,0.,1.));
}`;

export function createPost(gl, tr, del, mkP) {
  let qV = null, qB = null, bp = null, cp = null, bU = null, cU = null, pF = null, bA = null, bB = null;
  let curW = 0, curH = 0, curOn = false;
  function mkF(w, h, withDepth) {
    const tx = tr("tex", gl.createTexture()), fb = tr("fbo", gl.createFramebuffer());
    let rb = null;
    gl.bindTexture(gl.TEXTURE_2D, tx);
    gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA8, w, h, 0, gl.RGBA, gl.UNSIGNED_BYTE, null);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
    gl.bindFramebuffer(gl.FRAMEBUFFER, fb);
    gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, tx, 0);
    if (withDepth) {
      rb = tr("rb", gl.createRenderbuffer());
      gl.bindRenderbuffer(gl.RENDERBUFFER, rb);
      gl.renderbufferStorage(gl.RENDERBUFFER, gl.DEPTH_COMPONENT16, w, h);
      gl.framebufferRenderbuffer(gl.FRAMEBUFFER, gl.DEPTH_ATTACHMENT, gl.RENDERBUFFER, rb);
      gl.bindRenderbuffer(gl.RENDERBUFFER, null);
    }
    const ok = gl.checkFramebufferStatus(gl.FRAMEBUFFER) === gl.FRAMEBUFFER_COMPLETE;
    gl.bindFramebuffer(gl.FRAMEBUFFER, null);
    if (!ok) { del(tx); if (rb) del(rb); del(fb); return null; }
    return { fbo: fb, tex: tx, rb, w, h };
  }
  function freeFBOs() {
    for (const f of [pF, bA, bB]) if (f) { del(f.tex); if (f.rb) del(f.rb); del(f.fbo); }
    pF = bA = bB = null;
    curW = 0; curH = 0; curOn = false;
  }
  function free() {
    freeFBOs();
    for (const o of [bp, cp, qV, qB]) if (o) del(o);
    bp = cp = qV = qB = null; bU = cU = null;
  }
  return {
    setup(cw, ch, on) {
      on = !!on;
      if (!gl || !on) { freeFBOs(); return; }
      if (curOn === on && curW === cw && curH === ch && pF && bA && bB) return;
      freeFBOs();
      if (!bp) {
        bp = mkP(QVS, BFS);
        bU = { t: gl.getUniformLocation(bp, "t"), d: gl.getUniformLocation(bp, "d"), th: gl.getUniformLocation(bp, "th") };
        gl.useProgram(bp); gl.uniform1i(bU.t, 0);
      }
      if (!cp) {
        cp = mkP(QVS, CFS);
        cU = { s: gl.getUniformLocation(cp, "s"), b: gl.getUniformLocation(cp, "b"), st: gl.getUniformLocation(cp, "st"), m: gl.getUniformLocation(cp, "m"), bg: gl.getUniformLocation(cp, "bg") };
        gl.useProgram(cp); gl.uniform1i(cU.s, 0); gl.uniform1i(cU.b, 1);
      }
      if (!qV) {
        qV = tr("vao", gl.createVertexArray()); qB = tr("buf", gl.createBuffer());
        gl.bindVertexArray(qV); gl.bindBuffer(gl.ARRAY_BUFFER, qB);
        gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 1, -1, -1, 1, 1, 1]), gl.STATIC_DRAW);
        gl.enableVertexAttribArray(0); gl.vertexAttribPointer(0, 2, gl.FLOAT, false, 0, 0);
        gl.bindVertexArray(null);
      }
      const bw = Math.max(16, (cw / 2) | 0), bh = Math.max(16, (ch / 2) | 0);
      pF = mkF(cw, ch, true); bA = mkF(bw, bh, false); bB = mkF(bw, bh, false);
      if (!pF || !bA || !bB) { freeFBOs(); return; }
      curW = cw; curH = ch; curOn = true;
    },
    ready() { return !!(pF && bA && bB); },
    begin() { gl.bindFramebuffer(gl.FRAMEBUFFER, pF.fbo); },
    end(cw, ch, st, bm, bg) {
      gl.disable(gl.DEPTH_TEST); gl.bindVertexArray(qV); gl.useProgram(bp); gl.activeTexture(gl.TEXTURE0);
      gl.bindFramebuffer(gl.FRAMEBUFFER, bA.fbo); gl.viewport(0, 0, bA.w, bA.h); gl.bindTexture(gl.TEXTURE_2D, pF.tex);
      gl.uniform2f(bU.d, st.bloomRadius / bA.w, 0); gl.uniform1f(bU.th, st.bloomThreshold); gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
      gl.bindFramebuffer(gl.FRAMEBUFFER, bB.fbo); gl.bindTexture(gl.TEXTURE_2D, bA.tex);
      gl.uniform2f(bU.d, 0, st.bloomRadius / bB.h); gl.uniform1f(bU.th, 0); gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
      gl.bindFramebuffer(gl.FRAMEBUFFER, null); gl.viewport(0, 0, cw, ch); gl.useProgram(cp); gl.blendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA);
      gl.activeTexture(gl.TEXTURE0); gl.bindTexture(gl.TEXTURE_2D, pF.tex); gl.activeTexture(gl.TEXTURE1); gl.bindTexture(gl.TEXTURE_2D, bB.tex);
      gl.uniform1f(cU.st, st.bloomStrength); gl.uniform1i(cU.m, bm); gl.uniform3fv(cU.bg, bg);
      gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4); gl.bindVertexArray(null);
    },
    free,
  };
}

export function exportCanvasPNG(cv, sceneName, res, redrawFn, opts = {}) {
  if (!cv) return Promise.resolve(null);
  const d = ({ "1080p": [1920, 1080], "1440p": [2560, 1440], "4k": [3840, 2160] })[res] || [1920, 1080];
  const ow = cv.width, oh = cv.height;
  const restore = () => {
    try { cv.width = ow; cv.height = oh; redrawFn(ow, oh, false); } catch {}
    opts.onResume?.();
  };
  opts.onPause?.();
  try {
    cv.width = d[0]; cv.height = d[1];
    redrawFn(d[0], d[1], true);
  } catch {
    restore();
    return Promise.resolve(null);
  }
  return new Promise((done) => {
    try {
      cv.toBlob((b) => {
        restore();
        if (b && typeof URL !== "undefined") {
          const a = document.createElement("a"); a.href = URL.createObjectURL(b);
          a.download = `simplecms-${sceneName}-${res}.png`; a.click();
          setTimeout(() => URL.revokeObjectURL(a.href), 1000);
        }
        done(b || null);
      }, "image/png");
    } catch {
      restore();
      done(null);
    }
  });
}
