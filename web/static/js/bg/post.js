const QVS=`#version 300 es
in vec2 p;out vec2 uv;void main(){uv=p*.5+.5;gl_Position=vec4(p,0.,1.);}`;
const BFS=`#version 300 es
precision mediump float;in vec2 uv;uniform sampler2D t;uniform vec2 d;uniform float th;out vec4 o;
void main(){vec4 c=texture(t,uv)*.227+(texture(t,uv+d)+texture(t,uv-d))*.195+(texture(t,uv+d*2.)+texture(t,uv-d*2.))*.122+(texture(t,uv+d*3.)+texture(t,uv-d*3.))*.068;if(th>0.)c.rgb*=smoothstep(th,th+.3,dot(c.rgb,vec3(.299,.587,.114)));o=c;}`;
const CFS=`#version 300 es
precision mediump float;in vec2 uv;uniform sampler2D s,b;uniform float st;uniform int m;uniform vec3 bg;out vec4 o;
void main(){vec4 sc=texture(s,uv);vec3 bl=texture(b,uv).rgb*st,c=sc.rgb+bl;if(m==1)c=1.-(1.-bg)*(1.-c);else if(m==2)c=bg+c;else if(m==3)c=mix(2.*bg*c,1.-2.*(1.-bg)*(1.-c),step(.5,bg));else if(m==4)c=abs(bg-c);else c=mix(bg,c,clamp(sc.a+length(bl),0.,1.));o=vec4(c,clamp(sc.a+length(bl)*.7,0.,1.));}`;

export function createPost(gl, tr, del, mkP) {
  const ul = (p, n) => gl.getUniformLocation(p, n);
  let qV = null, qB = null, bp = null, cp = null, pF = null, bA = null, bB = null;
  function mkF(w, h) {
    const tx = tr("tex", gl.createTexture()), fb = tr("fbo", gl.createFramebuffer());
    gl.bindTexture(gl.TEXTURE_2D, tx);
    gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA8, w, h, 0, gl.RGBA, gl.UNSIGNED_BYTE, null);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
    gl.bindFramebuffer(gl.FRAMEBUFFER, fb);
    gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, tx, 0);
    const ok = gl.checkFramebufferStatus(gl.FRAMEBUFFER) === gl.FRAMEBUFFER_COMPLETE;
    gl.bindFramebuffer(gl.FRAMEBUFFER, null);
    if (!ok) { del(tx); del(fb); return null; }
    return { fbo: fb, tex: tx, w, h };
  }
  function free() {
    for (const f of [pF, bA, bB]) if (f) { del(f.tex); del(f.fbo); }
    pF = bA = bB = null;
  }
  return {
    setup(cw, ch, on) {
      free();
      if (!gl || !on) return;
      if (!bp) bp = mkP(QVS, BFS);
      if (!cp) cp = mkP(QVS, CFS);
      if (!qV) {
        qV = tr("vao", gl.createVertexArray()); qB = tr("buf", gl.createBuffer());
        gl.bindVertexArray(qV); gl.bindBuffer(gl.ARRAY_BUFFER, qB);
        gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 1, -1, -1, 1, 1, 1]), gl.STATIC_DRAW);
        gl.enableVertexAttribArray(0); gl.vertexAttribPointer(0, 2, gl.FLOAT, false, 0, 0);
        gl.bindVertexArray(null);
      }
      const bw = Math.max(16, (cw / 2) | 0), bh = Math.max(16, (ch / 2) | 0);
      pF = mkF(cw, ch); bA = mkF(bw, bh); bB = mkF(bw, bh);
      if (!pF || !bA || !bB) free();
    },
    ready() { return !!(pF && bA && bB); },
    begin() { gl.bindFramebuffer(gl.FRAMEBUFFER, pF.fbo); },
    end(cw, ch, st, bm, bg) {
      gl.disable(gl.DEPTH_TEST); gl.bindVertexArray(qV); gl.useProgram(bp); gl.activeTexture(gl.TEXTURE0);
      gl.bindFramebuffer(gl.FRAMEBUFFER, bA.fbo); gl.viewport(0, 0, bA.w, bA.h); gl.bindTexture(gl.TEXTURE_2D, pF.tex);
      gl.uniform1i(ul(bp, "t"), 0); gl.uniform2f(ul(bp, "d"), st.bloomRadius / bA.w, 0); gl.uniform1f(ul(bp, "th"), st.bloomThreshold); gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
      gl.bindFramebuffer(gl.FRAMEBUFFER, bB.fbo); gl.bindTexture(gl.TEXTURE_2D, bA.tex);
      gl.uniform2f(ul(bp, "d"), 0, st.bloomRadius / bB.h); gl.uniform1f(ul(bp, "th"), 0); gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
      gl.bindFramebuffer(gl.FRAMEBUFFER, null); gl.viewport(0, 0, cw, ch); gl.useProgram(cp); gl.blendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA);
      gl.activeTexture(gl.TEXTURE0); gl.bindTexture(gl.TEXTURE_2D, pF.tex); gl.activeTexture(gl.TEXTURE1); gl.bindTexture(gl.TEXTURE_2D, bB.tex);
      gl.uniform1i(ul(cp, "s"), 0); gl.uniform1i(ul(cp, "b"), 1); gl.uniform1f(ul(cp, "st"), st.bloomStrength); gl.uniform1i(ul(cp, "m"), bm); gl.uniform3fv(ul(cp, "bg"), bg);
      gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4); gl.bindVertexArray(null);
    },
    free,
  };
}

export function exportCanvasPNG(cv, sceneName, res, redrawFn) {
  if (!cv) return Promise.resolve(null);
  const d = ({ "1080p": [1920, 1080], "1440p": [2560, 1440], "4k": [3840, 2160] })[res] || [1920, 1080];
  const ow = cv.width, oh = cv.height;
  cv.width = d[0]; cv.height = d[1];
  redrawFn(d[0], d[1]);
  return new Promise((done) => cv.toBlob((b) => {
    cv.width = ow; cv.height = oh;
    redrawFn(ow, oh);
    if (b && typeof URL !== "undefined") {
      const a = document.createElement("a"); a.href = URL.createObjectURL(b);
      a.download = `simplecms-${sceneName}-${res}.png`; a.click();
      setTimeout(() => URL.revokeObjectURL(a.href), 1000);
    }
    done(b);
  }, "image/png"));
}
