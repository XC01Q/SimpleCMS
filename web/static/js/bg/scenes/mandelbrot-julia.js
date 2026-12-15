const VS=`#version 300 es
in vec2 p;out vec2 vU;void main(){vU=p;gl_Position=vec4(p,0.,1.);}`;
const FS=`#version 300 es
precision highp float;in vec2 vU;
uniform vec2 uR,uC0,uPtr;uniform float uT,uMp,uA,uPs,uZm;uniform int uW;uniform vec3 uC[4];out vec4 o;
void main(){
  vec2 uv=vU*vec2(uR.x/max(uR.y,1.),1.)*uZm;
  vec2 c=uC0+vec2(.14*cos(uT*.28),.14*sin(uT*.23))+uPtr*.18;
  vec2 z=uv;float iter=0.;const float MAX=48.;
  for(int i=0;i<48;i++){
    if(dot(z,z)>64.)break;
    z=vec2(z.x*z.x-z.y*z.y,2.*z.x*z.y)+c;
    iter+=1.;
  }
  float sm=iter<MAX?(iter-log2(max(log2(dot(z,z))*.5,1e-4)))/MAX:1.;
  float f=fract(sm*(2.2+uMp*1.4)+uT*.03);
  vec3 col=f<.33?mix(uC[0],uC[1],f*3.):f<.66?mix(uC[1],uC[2],(f-.33)*3.):mix(uC[2],uC[3],(f-.66)*3.);
  float edge=smoothstep(.12,0.,abs(fract(sm*8.)-.5)*2.);
  float body=iter>=MAX?.08:(uW==2?.1+edge*.9:uW==3?smoothstep(.25,.05,length(fract(uv*6.)-.5))*sm:sm*.75+edge*(uW==0?.45:.1));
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
    this._r={prog,vao,qb,w:1280,h:720,t:0,px:0,py:0,ps:0};
  },
  resize(w,h){if(this._r){this._r.w=Math.max(1,w);this._r.h=Math.max(1,h);}},
  update(t,_d,i){const r=this._r;if(!r)return;r.t=t;r.px=i.active?i.px:0;r.py=i.active?i.py:0;r.ps=i.pulse+i.keyPulse*.4;},
  render(gl,st,ctx){
    const r=this._r;if(!gl||!r)return;
    gl.disable(gl.DEPTH_TEST);gl.useProgram(r.prog);gl.bindVertexArray(r.vao);
    gl.uniform2f(gl.getUniformLocation(r.prog,"uR"),r.w,r.h);
    gl.uniform2f(gl.getUniformLocation(r.prog,"uC0"),st.params.cx??-.745,st.params.cy??.186);
    gl.uniform2f(gl.getUniformLocation(r.prog,"uPtr"),r.px,r.py);
    gl.uniform1f(gl.getUniformLocation(r.prog,"uT"),r.t);
    gl.uniform1f(gl.getUniformLocation(r.prog,"uMp"),st.morph);
    gl.uniform1f(gl.getUniformLocation(r.prog,"uA"),st.opacity*.78);
    gl.uniform1f(gl.getUniformLocation(r.prog,"uPs"),r.ps);
    gl.uniform1f(gl.getUniformLocation(r.prog,"uZm"),st.params.zoom||1.35);
    const rm=st.renderMode;gl.uniform1i(gl.getUniformLocation(r.prog,"uW"),rm==="surface"?1:rm==="wireframe"?2:rm==="points"?3:0);
    gl.uniform3fv(gl.getUniformLocation(r.prog,"uC"),new Float32Array(ctx.palette.stops.flat()));
    gl.drawArrays(gl.TRIANGLE_STRIP,0,4);gl.bindVertexArray(null);
  },
  render2D(c,w,h,t,_i,st,ctx){
    const col=ctx.palette.stops[1].map(v=>Math.round(v*255));
    c.strokeStyle=`rgba(${col[0]},${col[1]},${col[2]},.45)`;c.lineWidth=1.2;
    const cx=w*.5,cy=h*.5,rad=Math.min(w,h)*.24;
    for(let s=1;s<=4;s++){const r0=rad*(s/4);c.beginPath();c.arc(cx+Math.cos(t*.3+s)*18,cy+Math.sin(t*.2+s)*14,r0,0,6.283);c.stroke();}
  },
  dispose(_gl,ctx){if(!this._r)return;for(const k of["prog","vao","qb"])ctx?.del?.(this._r[k]);this._r=null;},
};