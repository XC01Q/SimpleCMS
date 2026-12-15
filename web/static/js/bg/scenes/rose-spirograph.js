const VS=`#version 300 es
in vec3 p;in float f;out float vF;uniform mat4 uM;uniform float uPh,uMp;
void main(){vec3 q=p+vec3(0.,0.,sin(f*18.84+uPh)*.08*uMp);vF=fract(f-uPh*.1);gl_Position=uM*vec4(q,1.);gl_PointSize=2.4;}`;
const FS=`#version 300 es
precision mediump float;in float vF;uniform vec3 uC[4];uniform float uA;out vec4 o;
void main(){float k=vF,tr=.18+.82*smoothstep(.15,1.,k);
vec3 c=k<.33?mix(uC[0],uC[1],k*3.):k<.66?mix(uC[1],uC[2],(k-.33)*3.):mix(uC[2],uC[3],(k-.66)*3.);
o=vec4(c,uA*tr);}`;

function pt(th,R,r,d,kind){
  if(kind===2)return [Math.sin(th*R)*.85,Math.sin(th*r+d)*.85,Math.cos(th*(R+r))*.25];
  if(kind===1){const rr=R+r,x=rr*Math.cos(th)-d*Math.cos(rr/r*th),y=rr*Math.sin(th)-d*Math.sin(rr/r*th);return [x*.45,y*.45,Math.sin(th*R)*.2];}
  const rad=Math.cos(R*th)+.35*d,k=th*r;
  return [rad*Math.cos(k)*.72,rad*Math.sin(k)*.72,Math.sin(R*th)*.22];
}

export default{
  id:"rose-spirograph",name:"bg.scene.rose-spirograph",params:{R:5,r:3,d:.5,kind:0},_r:null,
  init(gl,ctx,st){
    this.dispose(gl,ctx);if(!gl)return;
    const prog=ctx.prog(VS,FS),{R,r,d,kind}={R:5,r:3,d:.5,kind:0,...st.params};
    const steps=ctx.quality>=3?2200:ctx.quality===2?1400:800,pts=new Float32Array(steps*3),fr=new Float32Array(steps);
    for(let i=0;i<steps;i++){const f=i/steps,p=pt(f*Math.PI*8,R,r,d,kind|0);pts[i*3]=p[0];pts[i*3+1]=p[1];pts[i*3+2]=p[2];fr[i]=f;}
    const vao=ctx.vao();gl.bindVertexArray(vao);
    const pb=ctx.buf(pts),lp=gl.getAttribLocation(prog,"p");if(lp>=0){gl.enableVertexAttribArray(lp);gl.vertexAttribPointer(lp,3,gl.FLOAT,false,0,0);}
    const fb=ctx.buf(fr),lf=gl.getAttribLocation(prog,"f");if(lf>=0){gl.enableVertexAttribArray(lf);gl.vertexAttribPointer(lf,1,gl.FLOAT,false,0,0);}
    gl.bindVertexArray(null);
    this._r={prog,vao,pb,fb,steps,asp:16/9,rx:.15,ry:0,z:2.7,ph:0};
  },
  resize(w,h){if(this._r)this._r.asp=Math.max(.2,w/Math.max(1,h));},
  update(t,_d,i,st){
    const r=this._r;if(!r)return;
    r.ph=t*(.55+st.morph*.3)+i.pulse*.7;
    r.ry=(st.autoRotate?t*.18:0)+(i.active?i.px*.3:0)+i.ax*.25;
    r.rx=.15+(st.autoRotate?Math.sin(t*.15)*.18:0)+(i.active?i.py*.25:0)+i.scrollY*.0004+i.ay*.2;
    r.z=2.7-i.pulse*.24-i.keyPulse*.08;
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
    const prim=st.renderMode==="points"?gl.POINTS:st.renderMode==="surface"?gl.TRIANGLE_FAN:gl.LINE_STRIP;
    gl.drawArrays(prim===gl.TRIANGLE_FAN?gl.LINE_LOOP:prim,0,r.steps);
    gl.bindVertexArray(null);
  },
  render2D(c,w,h,t,_i,st,ctx){
    const col=ctx.palette.stops[0].map(v=>Math.round(v*255)),{R,r,d,kind}={R:5,r:3,d:.5,kind:0,...st.params};
    c.strokeStyle=`rgba(${col[0]},${col[1]},${col[2]},.55)`;c.lineWidth=1.2;c.beginPath();
    const sc=Math.min(w,h)*.32,cx=w*.5,cy=h*.5;
    for(let j=0;j<=360;j++){const q=pt(j/360*Math.PI*8+t*.1,R,r,d,kind|0),x=cx+q[0]*sc,y=cy+q[1]*sc;j?c.lineTo(x,y):c.moveTo(x,y);}
    c.stroke();
  },
  dispose(_gl,ctx){if(!this._r)return;for(const k of["prog","vao","pb","fb"])ctx?.del?.(this._r[k]);this._r=null;},
};