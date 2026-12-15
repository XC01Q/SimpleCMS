const VS=`#version 300 es
in vec3 p,n;out vec3 vN,vP;uniform mat4 uM;void main(){vN=n;vP=p;gl_Position=uM*vec4(p,1.);gl_PointSize=2.6;}`;
const FS=`#version 300 es
precision mediump float;in vec3 vN,vP;uniform vec3 uC[4];uniform float uA;uniform int uW;out vec4 o;
void main(){float k=clamp(.5+.5*vP.y,0.,1.);vec3 c=k<.33?mix(uC[0],uC[1],k*3.):k<.66?mix(uC[1],uC[2],(k-.33)*3.):mix(uC[2],uC[3],(k-.66)*3.);o=vec4(c*(uW==1?1.15:.45+.55*abs(vN.z)),uA);}`;

function pt(u,v,n,a,k1,k2){
  const th=u,s=v,a1=(6.28318*k1+Math.atan2(Math.sin(th),Math.cosh(s)*Math.cos(s)+Math.cos(th)))/n;
  const a2=(6.28318*k2+Math.atan2(-Math.sin(s),Math.cos(th)))/n;
  const r1=Math.pow(Math.hypot(Math.cos(th),Math.sinh(s)),1/n),r2=Math.pow(Math.hypot(Math.sin(th),Math.cosh(s)),1/n);
  return [(r1*Math.cos(a1)+r2*Math.cos(a2))*.46,(r1*Math.sin(a1)+r2*Math.sin(a2))*.46,(r1*Math.sin(a1)*Math.cos(a)-r2*Math.sin(a2)*Math.sin(a))*.46];
}

export default{
  id:"calabi-yau",name:"bg.scene.calabi-yau",params:{n:5,alpha:.42},_r:null,
  init(gl,ctx,st){
    this.dispose(gl,ctx);if(!gl)return;
    const prog=ctx.prog(VS,FS),n=Math.max(2,Math.min(7,(st.params.n||5)|0)),al=st.params.alpha||.42;
    const su=ctx.quality>=3?18:12,sv=ctx.quality>=3?12:8,V=[],N=[],I=[],W=[];let base=0;
    for(let k1=0;k1<n;k1++)for(let k2=0;k2<n;k2++){
      for(let i=0;i<=su;i++){const u=(i/su)*1.5708;for(let j=0;j<=sv;j++){
        const v=(j/sv-.5)*1.3,p=pt(u,v,n,al,k1,k2),pu=pt(u+.02,v,n,al,k1,k2),pv=pt(u,v+.02,n,al,k1,k2);
        const ax=pu[0]-p[0],ay=pu[1]-p[1],az=pu[2]-p[2],bx=pv[0]-p[0],by=pv[1]-p[1],bz=pv[2]-p[2];
        const nx=ay*bz-az*by,ny=az*bx-ax*bz,nz=ax*by-ay*bx,nl=Math.hypot(nx,ny,nz)||1;
        V.push(p[0],p[1],p[2]);N.push(nx/nl,ny/nl,nz/nl);
      }}
      const S=sv+1;
      for(let i=0;i<su;i++)for(let j=0;j<sv;j++){const a=base+i*S+j,b=a+S,c=b+1,d=a+1;I.push(a,b,c,a,c,d);W.push(a,b,a,d);}
      base+=(su+1)*S;
    }
    const vao=ctx.vao();gl.bindVertexArray(vao);
    const vb=ctx.buf(new Float32Array(V)),lp=gl.getAttribLocation(prog,"p");if(lp>=0){gl.enableVertexAttribArray(lp);gl.vertexAttribPointer(lp,3,gl.FLOAT,false,0,0);}
    const nb=ctx.buf(new Float32Array(N)),ln=gl.getAttribLocation(prog,"n");if(ln>=0){gl.enableVertexAttribArray(ln);gl.vertexAttribPointer(ln,3,gl.FLOAT,false,0,0);}
    const ib=ctx.buf(new Uint16Array(I),gl.STATIC_DRAW,gl.ELEMENT_ARRAY_BUFFER),wb=ctx.buf(new Uint16Array(W),gl.STATIC_DRAW,gl.ELEMENT_ARRAY_BUFFER);
    gl.bindVertexArray(null);
    this._r={prog,vao,vb,nb,ib,wb,ic:I.length,wc:W.length,vc:V.length/3,asp:16/9,rx:0,ry:0,z:3.1};
  },
  resize(w,h){if(this._r)this._r.asp=Math.max(.2,w/Math.max(1,h));},
  update(t,_d,i,st){
    const r=this._r;if(!r)return;
    r.ry=(st.autoRotate?t*.24:0)+(i.active?i.px*.35:0)+i.ax*.3;
    r.rx=(st.autoRotate?Math.sin(t*.17)*.28:.2)+(i.active?i.py*.25:0)+i.scrollY*.0005+i.ay*.2;
    r.z=3.1-i.pulse*.25-i.keyPulse*.08+st.morph*Math.sin(t*.5)*.18;
  },
  render(gl,st,ctx){
    const r=this._r;if(!gl||!r)return;
    const mvp=ctx.mat4.mul(ctx.mat4.persp(.9,r.asp,.1,20),ctx.mat4.rotXY(r.rx,r.ry,r.z));
    gl.enable(gl.DEPTH_TEST);gl.useProgram(r.prog);gl.bindVertexArray(r.vao);
    gl.uniformMatrix4fv(gl.getUniformLocation(r.prog,"uM"),false,mvp);
    gl.uniform3fv(gl.getUniformLocation(r.prog,"uC"),new Float32Array(ctx.palette.stops.flat()));
    const rm=st.renderMode,uA=gl.getUniformLocation(r.prog,"uA"),uW=gl.getUniformLocation(r.prog,"uW");
    if(rm==="surface"||rm==="surface+wireframe"){gl.uniform1f(uA,st.opacity*.42);gl.uniform1i(uW,0);gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER,r.ib);gl.drawElements(gl.TRIANGLES,r.ic,gl.UNSIGNED_SHORT,0);}
    if(rm==="wireframe"||rm==="surface+wireframe"){gl.uniform1f(uA,st.opacity*.85);gl.uniform1i(uW,1);gl.lineWidth(1);gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER,r.wb);gl.drawElements(gl.LINES,r.wc,gl.UNSIGNED_SHORT,0);}
    if(rm==="points"){gl.uniform1f(uA,st.opacity);gl.uniform1i(uW,1);gl.drawArrays(gl.POINTS,0,r.vc);}
    gl.bindVertexArray(null);
  },
  render2D(c,w,h,t,i,st,ctx){
    const col=ctx.palette.stops[0].map(v=>Math.round(v*255)),n=st.params.n||5;
    c.strokeStyle=`rgba(${col[0]},${col[1]},${col[2]},.45)`;c.lineWidth=1.2;
    const cx=w*.5,cy=h*.5,rad=Math.min(w,h)*.28;
    for(let k=0;k<n;k++){c.beginPath();for(let j=0;j<=72;j++){const a=j/72*6.283+t*.2+k*6.283/n,rr=rad*(.65+.35*Math.cos(n*a*.5+st.morph*Math.sin(t)));const x=cx+rr*Math.cos(a+(i.active?i.px*.2:0)),y=cy+rr*Math.sin(a*.9);j?c.lineTo(x,y):c.moveTo(x,y);}c.stroke();}
  },
  dispose(_gl,ctx){if(!this._r)return;for(const k of["prog","vao","vb","nb","ib","wb"])ctx?.del?.(this._r[k]);this._r=null;},
};
