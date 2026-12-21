const VS=`#version 300 es
in vec2 p;out vec2 vU;void main(){vU=p;gl_Position=vec4(p,0.,1.);}`;
const FS=`#version 300 es
precision highp float;in vec2 vU;
uniform vec2 uR,uC0,uPtr;uniform float uT,uMp,uA,uPs,uZm;uniform int uW,uMax;uniform vec3 uC[4];out vec4 o;
void main(){
  vec2 uv=vU*vec2(uR.x/max(uR.y,1.),1.)*uZm;
  vec2 c=uC0+vec2(.14*cos(uT*.28),.14*sin(uT*.23))+uPtr*.18;
  vec2 z=uv;float iter=0.,mF=float(uMax);
  for(int i=0;i<48;i++){
    if(i>=uMax||dot(z,z)>64.)break;
    z=vec2(z.x*z.x-z.y*z.y,2.*z.x*z.y)+c;
    iter+=1.;
  }
  float sm=iter<mF?(iter-log2(max(log2(dot(z,z))*.5,1e-4)))/mF:1.;
  float f=fract(sm*(2.2+uMp*1.4)+uT*.03);
  vec3 col=f<.33?mix(uC[0],uC[1],f*3.):f<.66?mix(uC[1],uC[2],(f-.33)*3.):mix(uC[2],uC[3],(f-.66)*3.);
  float edge=smoothstep(.12,0.,abs(fract(sm*8.)-.5)*2.);
  float body=iter>=mF?.08:(uW==2?.1+edge*.9:uW==3?smoothstep(.25,.05,length(fract(uv*6.)-.5))*sm:sm*.75+edge*(uW==0?.45:.1));
  float vig=1.-dot(vU,vU)*.28;
  o=vec4(col*body*(1.+uPs*.3)*vig,clamp(uA*body,0.,1.));
}`;

export default{
  id:"mandelbrot-julia",name:"bg.scene.mandelbrot-julia",params:{cx:-.745,cy:.186,zoom:1.35},_r:null,
  init(gl,ctx){
    this.dispose(gl,ctx);if(!gl)return;
    const prog=ctx.prog(VS,FS),vao=ctx.vao();gl.bindVertexArray(vao);
    const qb=ctx.buf(new Float32Array([-1,-1,1,-1,-1,1,1,1])),lp=gl.getAttribLocation(prog,"p");
    if(lp>=0){gl.enableVertexAttribArray(lp);gl.vertexAttribPointer(lp,2,gl.FLOAT,false,0,0);}
    gl.bindVertexArray(null);
    this._r={prog,vao,qb,u:ctx.ul(gl,prog,["uR","uC0","uPtr","uT","uMp","uA","uPs","uZm","uW","uMax","uC"]),w:1280,h:720,t:0,px:0,py:0,ps:0};
  },
  resize(w,h){if(this._r){this._r.w=Math.max(1,w);this._r.h=Math.max(1,h);}},
  update(t,_d,i){const r=this._r;if(!r)return;r.t=t;r.px=i.active?i.px:0;r.py=i.active?i.py:0;r.ps=i.pulse+i.keyPulse*.4;},
  render(gl,st,ctx){
    const r=this._r;if(!gl||!r)return;
    const u=r.u,rm=st.renderMode,maxIt=ctx.quality>=3?48:ctx.quality===2?36:24;
    gl.disable(gl.DEPTH_TEST);gl.useProgram(r.prog);gl.bindVertexArray(r.vao);
    gl.uniform2f(u.uR,r.w,r.h);gl.uniform2f(u.uC0,st.params.cx??-.745,st.params.cy??.186);gl.uniform2f(u.uPtr,r.px,r.py);
    gl.uniform1f(u.uT,r.t);gl.uniform1f(u.uMp,st.morph);gl.uniform1f(u.uA,st.opacity*.78);gl.uniform1f(u.uPs,r.ps);
    gl.uniform1f(u.uZm,st.params.zoom||1.35);gl.uniform1i(u.uMax,maxIt);
    gl.uniform1i(u.uW,rm==="surface"?1:rm==="wireframe"?2:rm==="points"?3:0);
    gl.uniform3fv(u.uC,ctx.palBuf);
    gl.drawArrays(gl.TRIANGLE_STRIP,0,4);gl.bindVertexArray(null);
  },
  render2D(c,w,h,t,_i,_st,ctx){
    const s=ctx.palette.stops[1];
    c.strokeStyle=`rgba(${(s[0]*255)|0},${(s[1]*255)|0},${(s[2]*255)|0},.45)`;c.lineWidth=1.2;
    const cx=w*.5,cy=h*.5,rad=Math.min(w,h)*.24;
    for(let k=1;k<=4;k++){c.beginPath();c.arc(cx+Math.cos(t*.3+k)*18,cy+Math.sin(t*.2+k)*14,rad*(k/4),0,6.283);c.stroke();}
  },
  dispose(_gl,ctx){if(!this._r)return;for(const k of["prog","vao","qb"])ctx?.del?.(this._r[k]);this._r=null;},
};
