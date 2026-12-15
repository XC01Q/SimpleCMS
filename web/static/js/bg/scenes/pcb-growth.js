const VS=`#version 300 es
in vec2 p;in float f;out float vF;uniform float uPh;uniform vec2 uS;
void main(){vF=f;gl_Position=vec4(p*uS,0.,1.);gl_PointSize=3.6;}`;
const FS=`#version 300 es
precision mediump float;in float vF;uniform float uPh,uA,uPs;uniform int uM;uniform vec3 uC[4];out vec4 o;
void main(){
  if(uM==1){float p=pow(max(0.,1.-abs(fract(vF-uPh*.28)-.5)*14.),2.);o=vec4(mix(uC[1],uC[2],fract(vF+uPh*.1)),clamp(uA*(.3+p*(.9+uPs)),0.,1.));return;}
  float g=smoothstep(0.,.18,fract(vF*1.2-uPh*.15))*smoothstep(1.,.65,fract(vF*1.2-uPh*.15));
  float sig=pow(max(0.,sin(vF*18.-uPh*3.2)),6.)*(.35+uPs*.65);
  vec3 c=mix(uC[0],uC[1],clamp(g*.6+sig,0.,1.));
  o=vec4(c,uA*(.28+.48*g+sig*.5));
}`;

export default{
  id:"pcb-growth",name:"bg.scene.pcb-growth",params:{traces:42,density:1},_r:null,
  init(gl,ctx,st){
    this.dispose(gl,ctx);
    const nTraces=Math.max(16,Math.min(72,Math.round((st.params.traces||42)*(ctx.quality>=3?1:ctx.quality===2?.7:.45))));
    const L=[],LF=[],P=[],PF=[];
    for(let i=0;i<nTraces;i++){
      let x=(Math.floor(ctx.rand()*18)-9)*.11,y=(Math.floor(ctx.rand()*14)-7)*.13,dir=Math.floor(ctx.rand()*8);
      const segs=3+Math.floor(ctx.rand()*5);P.push(x,y);PF.push(i/nTraces);
      for(let s=0;s<segs;s++){
        const len=(1+Math.floor(ctx.rand()*3))*.095,ang=dir*Math.PI*.25;
        const nx=Math.max(-.98,Math.min(.98,x+Math.cos(ang)*len)),ny=Math.max(-.96,Math.min(.96,y+Math.sin(ang)*len));
        const f0=(i/nTraces+s*.08)%1,f1=(f0+.12)%1;
        L.push(x,y,nx,ny);LF.push(f0,f1);x=nx;y=ny;dir=(dir+(ctx.rand()>.5?1:7))%8;
      }
      P.push(x,y);PF.push((i/nTraces+.5)%1);
    }
    if(!gl){this._r={L,P};return;}
    const prog=ctx.prog(VS,FS),vaoL=ctx.vao(),vaoP=ctx.vao();
    gl.bindVertexArray(vaoL);
    const lb=ctx.buf(new Float32Array(L)),lp=gl.getAttribLocation(prog,"p");if(lp>=0){gl.enableVertexAttribArray(lp);gl.vertexAttribPointer(lp,2,gl.FLOAT,false,0,0);}
    const lfb=ctx.buf(new Float32Array(LF)),lf=gl.getAttribLocation(prog,"f");if(lf>=0){gl.enableVertexAttribArray(lf);gl.vertexAttribPointer(lf,1,gl.FLOAT,false,0,0);}
    gl.bindVertexArray(vaoP);
    const pb=ctx.buf(new Float32Array(P));if(lp>=0){gl.enableVertexAttribArray(lp);gl.vertexAttribPointer(lp,2,gl.FLOAT,false,0,0);}
    const pfb=ctx.buf(new Float32Array(PF));if(lf>=0){gl.enableVertexAttribArray(lf);gl.vertexAttribPointer(lf,1,gl.FLOAT,false,0,0);}
    gl.bindVertexArray(null);
    this._r={prog,vaoL,vaoP,lb,lfb,pb,pfb,lc:L.length/2,pc:P.length/2,ph:0,ps:0,sx:1,sy:1,L,P};
  },
  resize(){},
  update(t,_d,i,st){const r=this._r;if(!r)return;r.ph=t*(.55+st.morph*.35);r.ps=i.pulse+i.keyPulse*.6;r.sx=1+(i.active?i.px*.02:0);r.sy=1+(i.active?i.py*.02:0);},
  render(gl,st,ctx){
    const r=this._r;if(!gl||!r)return;
    gl.disable(gl.DEPTH_TEST);gl.useProgram(r.prog);
    gl.uniform1f(gl.getUniformLocation(r.prog,"uPh"),r.ph);
    gl.uniform1f(gl.getUniformLocation(r.prog,"uPs"),r.ps);
    gl.uniform2f(gl.getUniformLocation(r.prog,"uS"),r.sx,r.sy);
    gl.uniform3fv(gl.getUniformLocation(r.prog,"uC"),new Float32Array(ctx.palette.stops.flat()));
    gl.uniform1f(gl.getUniformLocation(r.prog,"uA"),st.opacity*.85);
    const uM=gl.getUniformLocation(r.prog,"uM"),rm=st.renderMode;
    if(rm!=="points"){gl.uniform1i(uM,0);gl.bindVertexArray(r.vaoL);gl.lineWidth(1);gl.drawArrays(gl.LINES,0,r.lc);}
    if(rm!=="wireframe"){gl.uniform1i(uM,1);gl.bindVertexArray(r.vaoP);gl.drawArrays(gl.POINTS,0,r.pc);}
    gl.bindVertexArray(null);
  },
  render2D(c,w,h,t,_i,_st,ctx){
    const r=this._r;if(!r)return;const col=ctx.palette.stops[0].map(v=>Math.round(v*255));
    c.strokeStyle=`rgba(${col[0]},${col[1]},${col[2]},.38)`;c.lineWidth=1.1;c.beginPath();
    for(let i=0;i<r.L.length;i+=4){c.moveTo((r.L[i]*.5+.5)*w,(0.5-r.L[i+1]*.5)*h);c.lineTo((r.L[i+2]*.5+.5)*w,(0.5-r.L[i+3]*.5)*h);}
    c.stroke();
    c.fillStyle=`rgba(${col[0]},${col[1]},${col[2]},${.45+.3*Math.sin(t*2)})`;
    for(let i=0;i<r.P.length;i+=2)c.fillRect((r.P[i]*.5+.5)*w-2,(0.5-r.P[i+1]*.5)*h-2,4,4);
  },
  dispose(_gl,ctx){if(!this._r)return;for(const k of["prog","vaoL","vaoP","lb","lfb","pb","pfb"])ctx?.del?.(this._r[k]);this._r=null;},
};