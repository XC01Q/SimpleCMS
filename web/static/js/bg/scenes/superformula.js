const VS=`#version 300 es
in vec3 p,q;out vec3 vP;uniform mat4 uM;uniform float uK;
void main(){vec3 pos=mix(p,q,uK);vP=pos;gl_Position=uM*vec4(pos,1.);gl_PointSize=2.4;}`;
const FS=`#version 300 es
precision mediump float;in vec3 vP;uniform vec3 uC[4];uniform float uA;uniform int uW;out vec4 o;
void main(){float r=clamp(length(vP)*.75,0.,1.);vec3 c=r<.33?mix(uC[0],uC[1],r*3.):r<.66?mix(uC[1],uC[2],(r-.33)*3.):mix(uC[2],uC[3],(r-.66)*3.);
o=vec4(c*(uW==1?1.15:.6+.4*abs(vP.z)),uA);}`;

function gielis(ang,m,n1,n2,n3,a,b){
  const t1=Math.pow(Math.abs(Math.cos(m*ang*.25)/a),n2);
  const t2=Math.pow(Math.abs(Math.sin(m*ang*.25)/b),n3);
  const d=Math.pow(t1+t2,1/Math.max(.08,n1));
  return d===0?0:1/d;
}
function buildShape(m1,m2,n1,n2,n3,su,sv){
  const out=[];
  for(let i=0;i<=su;i++){
    const th=(i/su-.5)*Math.PI,r2=gielis(th,m2,n1,n2,n3,1,1),ct=Math.cos(th),st=Math.sin(th);
    for(let j=0;j<=sv;j++){
      const ph=(j/sv)*Math.PI*2-Math.PI,r1=gielis(ph,m1,n1,n2,n3,1,1);
      out.push(r1*Math.cos(ph)*r2*ct*.72,r1*Math.sin(ph)*r2*ct*.72,r2*st*.72);
    }
  }
  return new Float32Array(out);
}

export default{
  id:"superformula",name:"bg.scene.superformula",params:{m1:6,n1:.5,n2:.5,n3:1.5,m2:3},_r:null,
  init(gl,ctx,st){
    this.dispose(gl,ctx);if(!gl)return;
    const prog=ctx.prog(VS,FS),{m1,n1,n2,n3,m2}={m1:6,n1:.5,n2:.5,n3:1.5,m2:3,...st.params};
    const su=ctx.quality>=3?36:24,sv=ctx.quality>=3?48:32;
    const A=buildShape(m1,m1,n1,n2,n3,su,sv),B=buildShape(m2,m2+1,Math.max(.2,n1*1.4),n2*.8+1,n3*.8+.5,su,sv);
    const I=[],W=[],S=sv+1;
    for(let i=0;i<su;i++)for(let j=0;j<sv;j++){const a=i*S+j,b=a+S,c=b+1,d=a+1;I.push(a,b,c,a,c,d);W.push(a,b,a,d);}
    const vao=ctx.vao();gl.bindVertexArray(vao);
    const pb=ctx.buf(A),lp=gl.getAttribLocation(prog,"p");if(lp>=0){gl.enableVertexAttribArray(lp);gl.vertexAttribPointer(lp,3,gl.FLOAT,false,0,0);}
    const qb=ctx.buf(B),lq=gl.getAttribLocation(prog,"q");if(lq>=0){gl.enableVertexAttribArray(lq);gl.vertexAttribPointer(lq,3,gl.FLOAT,false,0,0);}
    const ib=ctx.buf(new Uint16Array(I),gl.STATIC_DRAW,gl.ELEMENT_ARRAY_BUFFER),wb=ctx.buf(new Uint16Array(W),gl.STATIC_DRAW,gl.ELEMENT_ARRAY_BUFFER);
    gl.bindVertexArray(null);
    this._r={prog,vao,pb,qb,ib,wb,ic:I.length,wc:W.length,vc:A.length/3,asp:16/9,rx:.2,ry:0,z:3.1,k:0};
  },
  resize(w,h){if(this._r)this._r.asp=Math.max(.2,w/Math.max(1,h));},
  update(t,_d,i,st){
    const r=this._r;if(!r)return;
    r.k=Math.max(0,Math.min(1,.5+.5*Math.sin(t*.45+st.morph*3.14)+i.pulse*.25));
    r.ry=(st.autoRotate?t*.25:0)+(i.active?i.px*.35:0)+i.ax*.3;
    r.rx=.2+(st.autoRotate?Math.sin(t*.19)*.22:0)+(i.active?i.py*.25:0)+i.scrollY*.0004+i.ay*.2;
    r.z=3.1-i.pulse*.24-i.keyPulse*.08;
  },
  render(gl,st,ctx){
    const r=this._r;if(!gl||!r)return;
    const mvp=ctx.mat4.mul(ctx.mat4.persp(.88,r.asp,.1,20),ctx.mat4.rotXY(r.rx,r.ry,r.z));
    gl.enable(gl.DEPTH_TEST);gl.useProgram(r.prog);gl.bindVertexArray(r.vao);
    gl.uniformMatrix4fv(gl.getUniformLocation(r.prog,"uM"),false,mvp);
    gl.uniform1f(gl.getUniformLocation(r.prog,"uK"),r.k);
    gl.uniform3fv(gl.getUniformLocation(r.prog,"uC"),new Float32Array(ctx.palette.stops.flat()));
    const rm=st.renderMode,uA=gl.getUniformLocation(r.prog,"uA"),uW=gl.getUniformLocation(r.prog,"uW");
    if(rm==="surface"||rm==="surface+wireframe"){gl.uniform1f(uA,st.opacity*.46);gl.uniform1i(uW,0);gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER,r.ib);gl.drawElements(gl.TRIANGLES,r.ic,gl.UNSIGNED_SHORT,0);}
    if(rm==="wireframe"||rm==="surface+wireframe"){gl.uniform1f(uA,st.opacity*.88);gl.uniform1i(uW,1);gl.lineWidth(1);gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER,r.wb);gl.drawElements(gl.LINES,r.wc,gl.UNSIGNED_SHORT,0);}
    if(rm==="points"){gl.uniform1f(uA,st.opacity);gl.uniform1i(uW,1);gl.drawArrays(gl.POINTS,0,r.vc);}
    gl.bindVertexArray(null);
  },
  render2D(c,w,h,t,i,st,ctx){
    const col=ctx.palette.stops[1].map(v=>Math.round(v*255)),{m1,n1,n2,n3,m2}={m1:6,n1:.5,n2:.5,n3:1.5,m2:3,...st.params};
    const mk=.5+.5*Math.sin(t*.45+st.morph*3.14),m=m1+(m2-m1)*mk,sc=Math.min(w,h)*.24,cx=w*.5,cy=h*.5;
    c.strokeStyle=`rgba(${col[0]},${col[1]},${col[2]},.55)`;c.lineWidth=1.3;c.beginPath();
    for(let j=0;j<=180;j++){const a=j/180*Math.PI*2,rad=gielis(a,m,n1,n2,n3,1,1)*sc;const x=cx+rad*Math.cos(a+t*.12),y=cy+rad*Math.sin(a+t*.12);j?c.lineTo(x,y):c.moveTo(x,y);}
    c.closePath();c.stroke();
  },
  dispose(_gl,ctx){if(!this._r)return;for(const k of["prog","vao","pb","qb","ib","wb"])ctx?.del?.(this._r[k]);this._r=null;},
};