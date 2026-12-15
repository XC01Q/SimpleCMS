const VS=`#version 300 es
in vec3 p,off;in float f;out float vF;uniform mat4 uM;uniform float uPh,uMp;
void main(){vec3 pos=p+off*vec3(sin(f*9.+uPh),cos(f*7.+uPh*.8),sin(f*5.-uPh))*(.05+uMp*.06);
vF=fract(f-uPh*.06);gl_Position=uM*vec4(pos,1.);gl_PointSize=2.3;}`;
const FS=`#version 300 es
precision mediump float;in float vF;uniform vec3 uC[4];uniform float uA;uniform int uW;out vec4 o;
void main(){float k=vF;vec3 c=k<.33?mix(uC[0],uC[1],k*3.):k<.66?mix(uC[1],uC[2],(k-.33)*3.):mix(uC[2],uC[3],(k-.66)*3.);
o=vec4(c*(uW==1?1.1:.65+.35*sin(k*6.283)),uA);}`;

export default{
  id:"lissajous-ribbons",name:"bg.scene.lissajous-ribbons",params:{fx:3,fy:2,fz:5,ribbons:3},_r:null,
  init(gl,ctx,st){
    this.dispose(gl,ctx);if(!gl)return;
    const prog=ctx.prog(VS,FS),{fx,fy,fz,ribbons}={fx:3,fy:2,fz:5,ribbons:3,...st.params};
    const steps=ctx.quality>=3?320:ctx.quality===2?220:140,ribs=Math.max(1,Math.min(5,ribbons|0));
    const V=[],O=[],F=[],I=[],W=[];let base=0;
    for(let rb=0;rb<ribs;rb++){
      const d=rb*(Math.PI/Math.max(2,ribs));
      for(let i=0;i<=steps;i++){
        const u=i/steps,a=u*Math.PI*2;
        const x=Math.sin(fx*a+d)*.92,y=Math.sin(fy*a+d*.7)*.78,z=Math.cos(fz*a-d)*.55;
        const tx=fx*Math.cos(fx*a+d),ty=fy*Math.cos(fy*a+d*.7),tl=Math.hypot(tx,ty)||1;
        const bx=-ty/tl*.055,by=tx/tl*.055;
        for(const s of [-1,1]){V.push(x+bx*s,y+by*s,z);O.push(-bx*s,by*s,.12*s);F.push(u);}
      }
      for(let i=0;i<steps;i++){const a=base+i*2,b=a+1,c=a+2,e=a+3;I.push(a,b,c,b,e,c);W.push(a,c,b,e,a,b);}
      base+=(steps+1)*2;
    }
    const vao=ctx.vao();gl.bindVertexArray(vao);
    const vb=ctx.buf(new Float32Array(V)),lp=gl.getAttribLocation(prog,"p");if(lp>=0){gl.enableVertexAttribArray(lp);gl.vertexAttribPointer(lp,3,gl.FLOAT,false,0,0);}
    const ob=ctx.buf(new Float32Array(O)),lo=gl.getAttribLocation(prog,"off");if(lo>=0){gl.enableVertexAttribArray(lo);gl.vertexAttribPointer(lo,3,gl.FLOAT,false,0,0);}
    const fb=ctx.buf(new Float32Array(F)),lf=gl.getAttribLocation(prog,"f");if(lf>=0){gl.enableVertexAttribArray(lf);gl.vertexAttribPointer(lf,1,gl.FLOAT,false,0,0);}
    const ib=ctx.buf(new Uint16Array(I),gl.STATIC_DRAW,gl.ELEMENT_ARRAY_BUFFER),wb=ctx.buf(new Uint16Array(W),gl.STATIC_DRAW,gl.ELEMENT_ARRAY_BUFFER);
    gl.bindVertexArray(null);
    this._r={prog,vao,vb,ob,fb,ib,wb,ic:I.length,wc:W.length,vc:V.length/3,asp:16/9,rx:.15,ry:0,z:2.9,ph:0};
  },
  resize(w,h){if(this._r)this._r.asp=Math.max(.2,w/Math.max(1,h));},
  update(t,_d,i,st){
    const r=this._r;if(!r)return;
    r.ph=t*(.55+st.morph*.35)+i.pulse*.8;
    r.ry=(st.autoRotate?t*.2:0)+(i.active?i.px*.35:0)+i.ax*.25;
    r.rx=.15+(st.autoRotate?Math.sin(t*.16)*.2:0)+(i.active?i.py*.25:0)+i.scrollY*.0004+i.ay*.2;
    r.z=2.9-i.pulse*.22-i.keyPulse*.08;
  },
  render(gl,st,ctx){
    const r=this._r;if(!gl||!r)return;
    const mvp=ctx.mat4.mul(ctx.mat4.persp(.9,r.asp,.1,20),ctx.mat4.rotXY(r.rx,r.ry,r.z));
    gl.enable(gl.DEPTH_TEST);gl.useProgram(r.prog);gl.bindVertexArray(r.vao);
    gl.uniformMatrix4fv(gl.getUniformLocation(r.prog,"uM"),false,mvp);
    gl.uniform1f(gl.getUniformLocation(r.prog,"uPh"),r.ph);
    gl.uniform1f(gl.getUniformLocation(r.prog,"uMp"),st.morph);
    gl.uniform3fv(gl.getUniformLocation(r.prog,"uC"),new Float32Array(ctx.palette.stops.flat()));
    const rm=st.renderMode,uA=gl.getUniformLocation(r.prog,"uA"),uW=gl.getUniformLocation(r.prog,"uW");
    if(rm==="surface"||rm==="surface+wireframe"){gl.uniform1f(uA,st.opacity*.48);gl.uniform1i(uW,0);gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER,r.ib);gl.drawElements(gl.TRIANGLES,r.ic,gl.UNSIGNED_SHORT,0);}
    if(rm==="wireframe"||rm==="surface+wireframe"){gl.uniform1f(uA,st.opacity*.88);gl.uniform1i(uW,1);gl.lineWidth(1);gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER,r.wb);gl.drawElements(gl.LINES,r.wc,gl.UNSIGNED_SHORT,0);}
    if(rm==="points"){gl.uniform1f(uA,st.opacity);gl.uniform1i(uW,1);gl.drawArrays(gl.POINTS,0,r.vc);}
    gl.bindVertexArray(null);
  },
  render2D(c,w,h,t,i,st,ctx){
    const col=ctx.palette.stops[2].map(v=>Math.round(v*255)),{fx,fy}={fx:3,fy:2,...st.params};
    c.strokeStyle=`rgba(${col[0]},${col[1]},${col[2]},.55)`;c.lineWidth=1.3;c.beginPath();
    for(let j=0;j<=240;j++){const a=j/240*Math.PI*2;const x=w*.5+Math.sin(fx*a+t*.3)*(w*.26),y=h*.5+Math.sin(fy*a+t*.18)*(h*.24);j?c.lineTo(x,y):c.moveTo(x,y);}
    c.stroke();
  },
  dispose(_gl,ctx){if(!this._r)return;for(const k of["prog","vao","vb","ob","fb","ib","wb"])ctx?.del?.(this._r[k]);this._r=null;},
};