const VS=`#version 300 es
in vec3 p;in float f;out float vF;uniform mat4 uM;uniform float uPh,uMp;
void main(){vec3 q=p+vec3(sin(f*14.+uPh),cos(f*11.+uPh),0.)*(uMp*.05);
vF=fract(f-uPh*.06);gl_Position=uM*vec4(q,1.);gl_PointSize=2.1;}`;
const FS=`#version 300 es
precision mediump float;in float vF;uniform vec3 uC[4];uniform float uA;out vec4 o;
void main(){float k=vF;vec3 c=k<.33?mix(uC[0],uC[1],k*3.):k<.66?mix(uC[1],uC[2],(k-.33)*3.):mix(uC[2],uC[3],(k-.66)*3.);
o=vec4(c,uA*(.25+.75*k));}`;

function stepAiz(x,y,z,a,b,c,d,e,f,dt){
  const dx=(z-b)*x-d*y,dy=d*x+(z-b)*y,dz=c+a*z-(z*z*z)/3-(x*x+y*y)*(1+e*z)+f*z*x*x*x;
  return [x+dx*dt,y+dy*dt,z+dz*dt];
}

export default{
  id:"aizawa",name:"bg.scene.aizawa",params:{a:.95,b:.7,c:.6,d:3.5,e:.25,f:.1},_r:null,
  init(gl,ctx,st){
    this.dispose(gl,ctx);if(!gl)return;
    const prog=ctx.prog(VS,FS),{a,b,c,d,e,f}={a:.95,b:.7,c:.6,d:3.5,e:.25,f:.1,...st.params};
    const steps=ctx.quality>=3?7200:ctx.quality===2?4500:2400,pts=new Float32Array(steps*3),fr=new Float32Array(steps);
    let x=.1+(ctx.rand()-.5)*.05,y=0,z=0;const dt=.009;
    for(let i=0;i<300;i++)[x,y,z]=stepAiz(x,y,z,a,b,c,d,e,f,dt);
    for(let i=0;i<steps;i++){
      const m=stepAiz(x,y,z,a,b,c,d,e,f,dt*.5);[x,y,z]=stepAiz(m[0],m[1],m[2],a,b,c,d,e,f,dt*.5);
      pts[i*3]=x*.58;pts[i*3+1]=(z-.7)*.58;pts[i*3+2]=y*.58;fr[i]=i/steps;
    }
    const vao=ctx.vao();gl.bindVertexArray(vao);
    const pb=ctx.buf(pts),lp=gl.getAttribLocation(prog,"p");if(lp>=0){gl.enableVertexAttribArray(lp);gl.vertexAttribPointer(lp,3,gl.FLOAT,false,0,0);}
    const fb=ctx.buf(fr),lf=gl.getAttribLocation(prog,"f");if(lf>=0){gl.enableVertexAttribArray(lf);gl.vertexAttribPointer(lf,1,gl.FLOAT,false,0,0);}
    gl.bindVertexArray(null);
    this._r={prog,vao,pb,fb,steps,asp:16/9,rx:.25,ry:0,z:2.9,ph:0};
  },
  resize(w,h){if(this._r)this._r.asp=Math.max(.2,w/Math.max(1,h));},
  update(t,_d,i,st){
    const r=this._r;if(!r)return;
    r.ph=t*(.5+st.morph*.3)+i.keyPulse*.5;
    r.ry=(st.autoRotate?t*.22:0)+(i.active?i.px*.38:0)+i.ax*.3;
    r.rx=.25+(st.autoRotate?Math.sin(t*.16)*.24:0)+(i.active?i.py*.28:0)+i.scrollY*.0004+i.ay*.2;
    r.z=2.9-i.pulse*.26;
  },
  render(gl,st,ctx){
    const r=this._r;if(!gl||!r)return;
    const mvp=ctx.mat4.mul(ctx.mat4.persp(.88,r.asp,.1,20),ctx.mat4.rotXY(r.rx,r.ry,r.z));
    gl.disable(gl.DEPTH_TEST);gl.useProgram(r.prog);gl.bindVertexArray(r.vao);
    gl.uniformMatrix4fv(gl.getUniformLocation(r.prog,"uM"),false,mvp);
    gl.uniform1f(gl.getUniformLocation(r.prog,"uPh"),r.ph);
    gl.uniform1f(gl.getUniformLocation(r.prog,"uMp"),st.morph);
    gl.uniform3fv(gl.getUniformLocation(r.prog,"uC"),new Float32Array(ctx.palette.stops.flat()));
    gl.uniform1f(gl.getUniformLocation(r.prog,"uA"),st.opacity*.9);
    gl.drawArrays(st.renderMode==="points"?gl.POINTS:gl.LINE_STRIP,0,r.steps);
    gl.bindVertexArray(null);
  },
  render2D(cn,w,h,t,_i,st,ctx){
    const col=ctx.palette.stops[3].map(v=>Math.round(v*255)),{a,b,c,d,e,f}={a:.95,b:.7,c:.6,d:3.5,e:.25,f:.1,...st.params};
    cn.strokeStyle=`rgba(${col[0]},${col[1]},${col[2]},.5)`;cn.lineWidth=1.1;cn.beginPath();
    let x=.1,y=0,z=0;const sc=Math.min(w,h)*.24,cx=w*.5,cy=h*.54;
    for(let i=0;i<1500;i++){[x,y,z]=stepAiz(x,y,z,a,b,c,d,e,f,.011);const px=cx+(x*Math.cos(t*.2)-y*Math.sin(t*.2))*sc,py=cy-(z-.7)*sc;i?cn.lineTo(px,py):cn.moveTo(px,py);}
    cn.stroke();
  },
  dispose(_gl,ctx){if(!this._r)return;for(const k of["prog","vao","pb","fb"])ctx?.del?.(this._r[k]);this._r=null;},
};