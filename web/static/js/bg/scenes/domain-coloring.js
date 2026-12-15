const VS=`#version 300 es
in vec2 p;out vec2 vU;void main(){vU=p;gl_Position=vec4(p,0.,1.);}`;
const FS=`#version 300 es
precision highp float;in vec2 vU;
uniform vec2 uR,uPtr;uniform float uT,uMp,uA,uPs;uniform int uK,uW;uniform vec3 uC[4];out vec4 o;
vec2 cm(vec2 a,vec2 b){return vec2(a.x*b.x-a.y*b.y,a.x*b.y+a.y*b.x);}
vec2 cd(vec2 a,vec2 b){return vec2(a.x*b.x+a.y*b.y,a.y*b.x-a.x*b.y)/max(dot(b,b),1e-5);}
vec2 cpow(vec2 z,int n){vec2 r=vec2(1.,0.);for(int i=0;i<6;i++){if(i>=n)break;r=cm(r,z);}return r;}
void main(){
  vec2 z=vU*vec2(uR.x/max(uR.y,1.),1.)*(1.45-uMp*.35);
  vec2 d=vec2(.42*cos(uT*.45),.42*sin(uT*.37))+uPtr*.28;
  vec2 w;
  if(uK==1){
    vec2 num=cm(z-d,cm(z,z)+vec2(.55,0.));
    vec2 den=cm(z+d,z-vec2(0.,.55));
    w=cd(num,den);
  }else if(uK==2){
    vec2 s=vec2(sin(z.x*2.2+uT*.4)*cosh(clamp(z.y*1.2,-2.,2.)),cos(z.x*2.2+uT*.4)*sinh(clamp(z.y*1.2,-2.,2.)));
    w=cpow(z,3)-.85*z+s*(.35+uMp*.25);
  }else{
    w=cpow(z,5)-vec2(1.,0.)+cm(d,cm(z,z)-z);
  }
  float ang=fract(atan(w.y,w.x)/6.2831853+uT*.04);
  float lm=log2(max(length(w),1e-4));
  float ring=abs(fract(lm)-.5)*2.;
  vec3 c=ang<.25?mix(uC[0],uC[1],ang*4.):ang<.5?mix(uC[1],uC[2],(ang-.25)*4.):ang<.75?mix(uC[2],uC[3],(ang-.5)*4.):mix(uC[3],uC[0],(ang-.75)*4.);
  float line=smoothstep(.16,0.,ring)*(uW==2||uW==0?1.:.28);
  float fill=(uW==2?.08:(.28+.42*(1.-ring))*(1.-smoothstep(0.,4.5,abs(lm))*.55));
  if(uW==3){float g=length(fract(vec2(ang*12.,lm*2.))-.5);line=smoothstep(.28,.08,g)*1.1;fill=.05;}
  float vig=1.-dot(vU,vU)*.26;
  o=vec4(c*(fill+line*.72)*(1.+uPs*.25)*vig,clamp(uA*(fill+line*.65),0.,1.));
}`;

export default{
  id:"domain-coloring",name:"bg.scene.domain-coloring",params:{kind:0,scale:1.45},_r:null,
  init(gl,ctx){
    this.dispose(gl,ctx);if(!gl)return;
    const prog=ctx.prog(VS,FS),vao=ctx.vao();gl.bindVertexArray(vao);
    const qb=ctx.buf(new Float32Array([-1,-1,1,-1,-1,1,1,1])),lp=gl.getAttribLocation(prog,"p");
    if(lp>=0){gl.enableVertexAttribArray(lp);gl.vertexAttribPointer(lp,2,gl.FLOAT,false,0,0);}
    gl.bindVertexArray(null);
    this._r={prog,vao,qb,w:1280,h:720,t:0,px:0,py:0,ps:0};
  },
  resize(w,h){if(this._r){this._r.w=Math.max(1,w);this._r.h=Math.max(1,h);}},
  update(t,_d,i){const r=this._r;if(!r)return;r.t=t;r.px=i.active?i.px:0;r.py=i.active?i.py:0;r.ps=i.pulse+i.keyPulse*.5;},
  render(gl,st,ctx){
    const r=this._r;if(!gl||!r)return;
    gl.disable(gl.DEPTH_TEST);gl.useProgram(r.prog);gl.bindVertexArray(r.vao);
    gl.uniform2f(gl.getUniformLocation(r.prog,"uR"),r.w,r.h);
    gl.uniform2f(gl.getUniformLocation(r.prog,"uPtr"),r.px,r.py);
    gl.uniform1f(gl.getUniformLocation(r.prog,"uT"),r.t);
    gl.uniform1f(gl.getUniformLocation(r.prog,"uMp"),st.morph);
    gl.uniform1f(gl.getUniformLocation(r.prog,"uA"),st.opacity*.75);
    gl.uniform1f(gl.getUniformLocation(r.prog,"uPs"),r.ps);
    gl.uniform1i(gl.getUniformLocation(r.prog,"uK"),st.params.kind|0);
    const rm=st.renderMode;gl.uniform1i(gl.getUniformLocation(r.prog,"uW"),rm==="surface"?1:rm==="wireframe"?2:rm==="points"?3:0);
    gl.uniform3fv(gl.getUniformLocation(r.prog,"uC"),new Float32Array(ctx.palette.stops.flat()));
    gl.drawArrays(gl.TRIANGLE_STRIP,0,4);gl.bindVertexArray(null);
  },
  render2D(c,w,h,t,_i,_st,ctx){
    const col=ctx.palette.stops[0].map(v=>Math.round(v*255));
    c.strokeStyle=`rgba(${col[0]},${col[1]},${col[2]},.4)`;c.lineWidth=1.2;
    const cx=w*.5,cy=h*.5,rad=Math.min(w,h)*.18;
    for(let k=0;k<5;k++){const a=k*6.283/5+t*.25;c.beginPath();c.arc(cx+Math.cos(a)*rad,cy+Math.sin(a)*rad,rad*.55,0,6.283);c.stroke();}
  },
  dispose(_gl,ctx){if(!this._r)return;for(const k of["prog","vao","qb"])ctx?.del?.(this._r[k]);this._r=null;},
};