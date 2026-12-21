const VS=`#version 300 es
in vec2 p;out vec2 vU;void main(){vU=p;gl_Position=vec4(p,0.,1.);}`;
const FS=`#version 300 es
precision highp float;in vec2 vU;
uniform vec2 uR,uPtr;uniform float uT,uFreq,uA,uMp;uniform int uW;uniform vec3 uSrc[10],uC[4];out vec4 o;
void main(){
  float asp=uR.x/max(uR.y,1.);vec2 pt=vU*vec2(asp,1.);
  float sum=0.,amp=0.;
  for(int i=0;i<10;i++){
    if(uSrc[i].z<-90.)continue;
    float age=max(0.,uT-uSrc[i].z);
    float dist=length(pt-uSrc[i].xy);
    float fade=i<4?.7:exp(-age*.22)*smoothstep(0.,.08,age);
    float ring=sin(dist*uFreq-uT*4.2+float(i)*.7)/(1.+dist*2.4);
    sum+=ring*fade;amp+=abs(ring)*fade;
  }
  float dPtr=length(pt-uPtr*vec2(asp,1.));
  sum+=sin(dPtr*uFreq*1.1-uT*5.)*.35/(1.+dPtr*4.);
  float crest=uW==2?smoothstep(.22,0.,abs(sum)):uW==3?smoothstep(.45,.9,abs(sum)):.5+.5*clamp(sum,-1.,1.);
  float k=clamp(abs(sum)*.65+uMp*.15,0.,1.);
  vec3 col=k<.33?mix(uC[0],uC[1],k*3.):k<.66?mix(uC[1],uC[2],(k-.33)*3.):mix(uC[2],uC[3],(k-.66)*3.);
  float val=clamp(crest*(.45+.55*min(amp,1.2)),0.,1.)*(1.-dot(vU,vU)*.25);
  o=vec4(col*val,clamp(uA*val,0.,1.));
}`;

export default{
  id:"wave-interference",name:"bg.scene.wave-interference",params:{freq:14,emitters:3},_r:null,
  init(gl,ctx,st){
    this.dispose(gl,ctx);
    const n=Math.max(2,Math.min(4,(st.params.emitters||3)|0));
    const srcBuf=new Float32Array(30);
    for(let i=0;i<10;i++){const k=i*3;if(i<n){srcBuf[k]=(ctx.rand()-.5)*1.6;srcBuf[k+1]=(ctx.rand()-.5)*1.1;srcBuf[k+2]=0;}else srcBuf[k+2]=-999;}
    if(!gl){this._r={srcBuf,n,next:4,t:0,asp:16/9,pLatch:false};return;}
    const prog=ctx.prog(VS,FS),vao=ctx.vao();gl.bindVertexArray(vao);
    const qb=ctx.buf(new Float32Array([-1,-1,1,-1,-1,1,1,1])),lp=gl.getAttribLocation(prog,"p");
    if(lp>=0){gl.enableVertexAttribArray(lp);gl.vertexAttribPointer(lp,2,gl.FLOAT,false,0,0);}
    gl.bindVertexArray(null);
    this._r={prog,vao,qb,u:ctx.ul(gl,prog,["uR","uPtr","uT","uFreq","uA","uMp","uW","uSrc","uC"]),w:1280,h:720,asp:16/9,t:0,px:0,py:0,srcBuf,n,next:4,pLatch:false};
  },
  resize(w,h){if(this._r){this._r.w=Math.max(1,w);this._r.h=Math.max(1,h);this._r.asp=this._r.w/this._r.h;}},
  update(t,_d,i){
    const r=this._r;if(!r)return;r.t=t;r.px=i.active?i.px:0;r.py=i.active?i.py:0;
    const sb=r.srcBuf;
    for(let k=0;k<r.n;k++){const o=k*3;if(sb[o+2]>-90){sb[o]=Math.cos(t*.25+k*2.1)*r.asp*.3;sb[o+1]=Math.sin(t*.31+k*1.7)*.45;}}
    if(i.pulse>.9&&!r.pLatch){
      r.pLatch=true;const o=r.next*3;sb[o]=i.pulseX*r.asp;sb[o+1]=i.pulseY;sb[o+2]=t;
      r.next=4+((r.next-3)%6);
    }else if(i.pulse<.35)r.pLatch=false;
  },
  render(gl,st,ctx){
    const r=this._r;if(!gl||!r)return;
    const u=r.u,rm=st.renderMode;
    gl.disable(gl.DEPTH_TEST);gl.useProgram(r.prog);gl.bindVertexArray(r.vao);
    gl.uniform2f(u.uR,r.w,r.h);gl.uniform2f(u.uPtr,r.px,r.py);gl.uniform1f(u.uT,r.t);
    gl.uniform1f(u.uFreq,(st.params.freq||14)+st.morph*6);gl.uniform1f(u.uA,st.opacity*.78);gl.uniform1f(u.uMp,st.morph);
    gl.uniform1i(u.uW,rm==="surface"?1:rm==="wireframe"?2:rm==="points"?3:0);
    gl.uniform3fv(u.uSrc,r.srcBuf);gl.uniform3fv(u.uC,ctx.palBuf);
    gl.drawArrays(gl.TRIANGLE_STRIP,0,4);gl.bindVertexArray(null);
  },
  render2D(c,w,h,t,_i,_st,ctx){
    const r=this._r;if(!r)return;const s=ctx.palette.stops[0],sb=r.srcBuf;
    c.strokeStyle=`rgba(${(s[0]*255)|0},${(s[1]*255)|0},${(s[2]*255)|0},.35)`;c.lineWidth=1.1;
    for(let i=0;i<10;i++){const o=i*3;if(sb[o+2]<-90)continue;for(let k=1;k<=3;k++){c.beginPath();c.arc((sb[o]/r.asp*.5+.5)*w,(0.5-sb[o+1]*.5)*h,((t*40+k*35)%180),0,6.283);c.stroke();}}
  },
  dispose(_gl,ctx){if(!this._r)return;for(const k of["prog","vao","qb"])ctx?.del?.(this._r[k]);this._r=null;},
};
