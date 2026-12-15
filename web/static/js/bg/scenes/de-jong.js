const VS=`#version 300 es
in vec3 p;in float v;out float vV;uniform mat4 uM;uniform float uPh,uMp,uPs;
void main(){vec3 q=p+vec3(sin(p.y*3.+uPh),cos(p.x*3.-uPh),0.)*(uMp*.06);
vV=v;gl_Position=uM*vec4(q,1.);gl_PointSize=clamp(1.6+v*1.4+uPs*1.2,1.3,3.8);}`;
const FS=`#version 300 es
precision mediump float;in float vV;uniform vec3 uC[4];uniform float uA;out vec4 o;
void main(){float k=clamp(vV,0.,1.);vec3 c=k<.33?mix(uC[0],uC[1],k*3.):k<.66?mix(uC[1],uC[2],(k-.33)*3.):mix(uC[2],uC[3],(k-.66)*3.);
o=vec4(c,uA*(.22+.65*k));}`;

export default{
  id:"de-jong",name:"bg.scene.de-jong",params:{a:-2.24,b:.43,c:-.65,d:-2.43},_r:null,
  init(gl,ctx,st){
    this.dispose(gl,ctx);if(!gl)return;
    const prog=ctx.prog(VS,FS),{a,b,c,d}={a:-2.24,b:.43,c:-.65,d:-2.43,...st.params};
    const n=ctx.quality>=3?18000:ctx.quality===2?11000:6000,pts=new Float32Array(n*3),vel=new Float32Array(n);
    let x=(ctx.rand()-.5)*.2,y=(ctx.rand()-.5)*.2;
    for(let i=0;i<n;i++){
      const nx=Math.sin(a*y)-Math.cos(b*x),ny=Math.sin(c*x)-Math.cos(d*y);
      pts[i*3]=nx*.52;pts[i*3+1]=ny*.52;pts[i*3+2]=Math.sin((nx-ny)*1.4)*.24;
      vel[i]=Math.min(1,Math.hypot(nx-x,ny-y)*.38);x=nx;y=ny;
    }
    const vao=ctx.vao();gl.bindVertexArray(vao);
    const pb=ctx.buf(pts),lp=gl.getAttribLocation(prog,"p");if(lp>=0){gl.enableVertexAttribArray(lp);gl.vertexAttribPointer(lp,3,gl.FLOAT,false,0,0);}
    const vb=ctx.buf(vel),lv=gl.getAttribLocation(prog,"v");if(lv>=0){gl.enableVertexAttribArray(lv);gl.vertexAttribPointer(lv,1,gl.FLOAT,false,0,0);}
    gl.bindVertexArray(null);
    this._r={prog,vao,pb,vb,n,asp:16/9,rx:.08,ry:0,z:2.55,ph:0,ps:0};
  },
  resize(w,h){if(this._r)this._r.asp=Math.max(.2,w/Math.max(1,h));},
  update(t,_d,i,st){
    const r=this._r;if(!r)return;
    r.ph=t*.45;r.ps=i.pulse+i.keyPulse*.4;
    r.ry=(st.autoRotate?t*.14:0)+(i.active?i.px*.32:0)+i.ax*.25;
    r.rx=.08+(st.autoRotate?Math.sin(t*.11)*.18:0)+(i.active?i.py*.24:0)+i.scrollY*.0003+i.ay*.2;
    r.z=2.55-i.pulse*.22;
  },
  render(gl,st,ctx){
    const r=this._r;if(!gl||!r)return;
    const mvp=ctx.mat4.mul(ctx.mat4.persp(.88,r.asp,.1,20),ctx.mat4.rotXY(r.rx,r.ry,r.z));
    gl.disable(gl.DEPTH_TEST);gl.useProgram(r.prog);gl.bindVertexArray(r.vao);
    gl.uniformMatrix4fv(gl.getUniformLocation(r.prog,"uM"),false,mvp);
    gl.uniform1f(gl.getUniformLocation(r.prog,"uPh"),r.ph);
    gl.uniform1f(gl.getUniformLocation(r.prog,"uMp"),st.morph);
    gl.uniform1f(gl.getUniformLocation(r.prog,"uPs"),r.ps);
    gl.uniform3fv(gl.getUniformLocation(r.prog,"uC"),new Float32Array(ctx.palette.stops.flat()));
    gl.uniform1f(gl.getUniformLocation(r.prog,"uA"),st.opacity*.95);
    gl.drawArrays(st.renderMode==="wireframe"?gl.LINES:gl.POINTS,0,r.n);
    gl.bindVertexArray(null);
  },
  render2D(cn,w,h,_t,_i,st,ctx){
    const col=ctx.palette.stops[2].map(v=>Math.round(v*255)),{a,b,c,d}={a:-2.24,b:.43,c:-.65,d:-2.43,...st.params};
    cn.fillStyle=`rgba(${col[0]},${col[1]},${col[2]},.35)`;let x=.1,y=.1;
    const sc=Math.min(w,h)*.2,cx=w*.5,cy=h*.5;
    for(let i=0;i<2200;i++){const nx=Math.sin(a*y)-Math.cos(b*x),ny=Math.sin(c*x)-Math.cos(d*y);x=nx;y=ny;cn.fillRect(cx+x*sc,cy+y*sc,1.3,1.3);}
  },
  dispose(_gl,ctx){if(!this._r)return;for(const k of["prog","vao","pb","vb"])ctx?.del?.(this._r[k]);this._r=null;},
};