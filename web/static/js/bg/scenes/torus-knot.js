const VS=`#version 300 es
in vec3 p,n;in float f;out vec3 vN;out float vF;uniform mat4 uM;uniform float uP;
void main(){vN=n;vF=fract(f+uP*.05);gl_Position=uM*vec4(p,1.);gl_PointSize=2.4;}`;
const FS=`#version 300 es
precision mediump float;in vec3 vN;in float vF;uniform vec3 uC[4];uniform float uA;uniform int uW;out vec4 o;
void main(){float k=vF;vec3 c=k<.33?mix(uC[0],uC[1],k*3.):k<.66?mix(uC[1],uC[2],(k-.33)*3.):mix(uC[2],uC[3],(k-.66)*3.);
o=vec4(c*(uW==1?1.15:.45+.55*abs(vN.z)),uA);}`;

function knot(t,p,q){
  const R=.76,r=.32,ct=Math.cos(q*t),st=Math.sin(q*t),cp=Math.cos(p*t),sp=Math.sin(p*t);
  return [(R+r*ct)*cp,(R+r*ct)*sp,r*st];
}
function norm3(a){const l=Math.hypot(a[0],a[1],a[2])||1;return [a[0]/l,a[1]/l,a[2]/l];}
function cross(a,b){return [a[1]*b[2]-a[2]*b[1],a[2]*b[0]-a[0]*b[2],a[0]*b[1]-a[1]*b[0]];}

export default{
  id:"torus-knot",name:"bg.scene.torus-knot",params:{p:2,q:3,radius:.11},_r:null,
  init(gl,ctx,st){
    this.dispose(gl,ctx);if(!gl)return;
    const prog=ctx.prog(VS,FS),pK=Math.max(1,st.params.p||2),qK=Math.max(2,st.params.q||3);
    const rad=st.params.radius||.11,seg=ctx.quality>=3?180:ctx.quality===2?120:72,ring=ctx.quality>=3?12:8;
    const V=[],N=[],F=[],I=[],W=[];
    for(let i=0;i<=seg;i++){
      const u=i/seg,t=u*Math.PI*2,pt=knot(t,pK,qK),p2=knot(t+.004,pK,qK);
      const T=norm3([p2[0]-pt[0],p2[1]-pt[1],p2[2]-pt[2]]),B=norm3(cross(T,norm3(pt))),Nn=norm3(cross(B,T));
      for(let j=0;j<=ring;j++){
        const v=(j/ring)*Math.PI*2,cv=Math.cos(v),sv=Math.sin(v);
        const nx=Nn[0]*cv+B[0]*sv,ny=Nn[1]*cv+B[1]*sv,nz=Nn[2]*cv+B[2]*sv;
        V.push(pt[0]+nx*rad,pt[1]+ny*rad,pt[2]+nz*rad);N.push(nx,ny,nz);F.push(u);
      }
    }
    const S=ring+1;
    for(let i=0;i<seg;i++)for(let j=0;j<ring;j++){const a=i*S+j,b=a+S,c=b+1,d=a+1;I.push(a,b,c,a,c,d);W.push(a,b,a,d);}
    const vao=ctx.vao();gl.bindVertexArray(vao);
    const vb=ctx.buf(new Float32Array(V)),lp=gl.getAttribLocation(prog,"p");if(lp>=0){gl.enableVertexAttribArray(lp);gl.vertexAttribPointer(lp,3,gl.FLOAT,false,0,0);}
    const nb=ctx.buf(new Float32Array(N)),ln=gl.getAttribLocation(prog,"n");if(ln>=0){gl.enableVertexAttribArray(ln);gl.vertexAttribPointer(ln,3,gl.FLOAT,false,0,0);}
    const fb=ctx.buf(new Float32Array(F)),lf=gl.getAttribLocation(prog,"f");if(lf>=0){gl.enableVertexAttribArray(lf);gl.vertexAttribPointer(lf,1,gl.FLOAT,false,0,0);}
    const ib=ctx.buf(new Uint16Array(I),gl.STATIC_DRAW,gl.ELEMENT_ARRAY_BUFFER),wb=ctx.buf(new Uint16Array(W),gl.STATIC_DRAW,gl.ELEMENT_ARRAY_BUFFER);
    gl.bindVertexArray(null);
    this._r={prog,vao,vb,nb,fb,ib,wb,ic:I.length,wc:W.length,vc:V.length/3,asp:16/9,rx:.3,ry:0,z:3.2,ph:0};
  },
  resize(w,h){if(this._r)this._r.asp=Math.max(.2,w/Math.max(1,h));},
  update(t,_d,i,st){
    const r=this._r;if(!r)return;
    r.ph=t*(.4+st.morph*.3);
    r.ry=(st.autoRotate?t*.28:0)+(i.active?i.px*.4:0)+i.ax*.3;
    r.rx=.3+(st.autoRotate?Math.sin(t*.2)*.24:0)+(i.active?i.py*.28:0)+i.scrollY*.0005+i.ay*.2;
    r.z=3.2-i.pulse*.28-i.keyPulse*.1;
  },
  render(gl,st,ctx){
    const r=this._r;if(!gl||!r)return;
    const mvp=ctx.mat4.mul(ctx.mat4.persp(.88,r.asp,.1,20),ctx.mat4.rotXY(r.rx,r.ry,r.z));
    gl.enable(gl.DEPTH_TEST);gl.useProgram(r.prog);gl.bindVertexArray(r.vao);
    gl.uniformMatrix4fv(gl.getUniformLocation(r.prog,"uM"),false,mvp);
    gl.uniform1f(gl.getUniformLocation(r.prog,"uP"),r.ph);
    gl.uniform3fv(gl.getUniformLocation(r.prog,"uC"),new Float32Array(ctx.palette.stops.flat()));
    const rm=st.renderMode,uA=gl.getUniformLocation(r.prog,"uA"),uW=gl.getUniformLocation(r.prog,"uW");
    if(rm==="surface"||rm==="surface+wireframe"){gl.uniform1f(uA,st.opacity*.55);gl.uniform1i(uW,0);gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER,r.ib);gl.drawElements(gl.TRIANGLES,r.ic,gl.UNSIGNED_SHORT,0);}
    if(rm==="wireframe"||rm==="surface+wireframe"){gl.uniform1f(uA,st.opacity*.9);gl.uniform1i(uW,1);gl.lineWidth(1);gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER,r.wb);gl.drawElements(gl.LINES,r.wc,gl.UNSIGNED_SHORT,0);}
    if(rm==="points"){gl.uniform1f(uA,st.opacity);gl.uniform1i(uW,1);gl.drawArrays(gl.POINTS,0,r.vc);}
    gl.bindVertexArray(null);
  },
  render2D(c,w,h,t,i,st,ctx){
    const col=ctx.palette.stops[0].map(v=>Math.round(v*255)),pK=st.params.p||2,qK=st.params.q||3;
    c.strokeStyle=`rgba(${col[0]},${col[1]},${col[2]},.55)`;c.lineWidth=1.4;
    const sc=Math.min(w,h)*.26,cx=w*.5,cy=h*.5;c.beginPath();
    for(let j=0;j<=240;j++){
      const u=j/240*Math.PI*2,k=knot(u+t*.15,pK,qK);
      const x=cx+k[0]*sc+(i.active?i.px*20:0),y=cy+k[1]*sc*.9+k[2]*sc*.35;
      j?c.lineTo(x,y):c.moveTo(x,y);
    }
    c.stroke();
  },
  dispose(_gl,ctx){if(!this._r)return;for(const k of["prog","vao","vb","nb","fb","ib","wb"])ctx?.del?.(this._r[k]);this._r=null;},
};