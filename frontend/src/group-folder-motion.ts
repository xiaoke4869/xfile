import { pathKey } from './format'

type Source={path:string;rect:DOMRect;content:HTMLElement}
type Snapshot={scroll:HTMLElement;bounds:DOMRect;scrollTop:number;scrollLeft:number;sources:Source[];rows:Map<string,DOMRect>}

// A visual receipt for completed moves; this never owns or delays filesystem work.
export function createGroupFolderMotion(){
 let snapshot:Snapshot|undefined,layer:HTMLDivElement|undefined,animations:Animation[]=[]
 const reduced=window.matchMedia('(prefers-reduced-motion: reduce)')
 const duration=760
 function cancel(){
  snapshot=undefined
  for(const animation of animations)animation.cancel()
  animations=[];layer?.remove();layer=undefined
  window.removeEventListener('pointerdown',cancel,true)
  window.removeEventListener('keydown',cancel,true)
  window.removeEventListener('scroll',cancel,true)
  window.removeEventListener('resize',cancel)
  reduced.removeEventListener('change',cancel)
 }
 function bounds(scroll:HTMLElement){
  const rect=scroll.getBoundingClientRect(),head=scroll.querySelector('thead')?.getBoundingClientRect()
  const left=Math.max(0,rect.left),top=Math.max(0,rect.top,head?.bottom||0)
  return new DOMRect(left,top,Math.max(0,Math.min(innerWidth,rect.right)-left),Math.max(0,Math.min(innerHeight,rect.bottom)-top))
 }
 function visible(rect:DOMRect,clip:DOMRect){return rect.left>=clip.left&&rect.right<=clip.right&&rect.top>=clip.top&&rect.bottom<=clip.bottom}
 function capture(scroll:HTMLElement|undefined,paths:string[]){
  cancel()
  if(!scroll||reduced.matches||typeof Element.prototype.animate!=='function')return
  const clip=bounds(scroll),keys=new Set(paths.map(pathKey)),sources:Source[]=[],rows=new Map<string,DOMRect>()
  for(const row of scroll.querySelectorAll<HTMLElement>('tbody tr')){
   const label=row.querySelector<HTMLElement>('.file-label'),content=row.querySelector<HTMLElement>('.file-entry-target')
   if(!label||!content)continue
   const rect=row.getBoundingClientRect()
   if(!visible(rect,clip))continue
   rows.set(pathKey(label.title),rect)
   if(keys.has(pathKey(label.title)))sources.push({path:label.title,rect:content.getBoundingClientRect(),content:content.cloneNode(true) as HTMLElement})
  }
  if(!sources.length)return
  snapshot={scroll,bounds:clip,scrollTop:scroll.scrollTop,scrollLeft:scroll.scrollLeft,sources,rows}
  window.addEventListener('pointerdown',cancel,true)
  window.addEventListener('keydown',cancel,true)
  window.addEventListener('scroll',cancel,true)
  window.addEventListener('resize',cancel)
  reduced.addEventListener('change',cancel)
 }
 function animate(element:Element,frames:Keyframe[],start:number,length:number,easing='cubic-bezier(.22,.75,.22,1)',fill:FillMode='both'){
  const animation=element.animate(frames,{duration:length,delay:start,easing,fill})
  animations.push(animation)
  return animation
 }
 const transform=(x:number,y:number,scale=1,rotation=0)=>`translate(${x}px,${y}px) scale(${scale}) rotate(${rotation}deg)`
 function play(folder:string,successful:string[]){
  const state=snapshot;snapshot=undefined
  if(!state||reduced.matches||!state.scroll.isConnected){cancel();return}
  const clip=bounds(state.scroll)
  if(Math.abs(state.scroll.scrollTop-state.scrollTop)>.5||Math.abs(state.scroll.scrollLeft-state.scrollLeft)>.5||([clip.x-state.bounds.x,clip.y-state.bounds.y,clip.width-state.bounds.width,clip.height-state.bounds.height]).some(delta=>Math.abs(delta)>1)){cancel();return}
  const label=[...state.scroll.querySelectorAll<HTMLElement>('.file-label')].find(el=>pathKey(el.title)===pathKey(folder))
  const icon=label?.closest('tr')?.querySelector<HTMLImageElement>('.file-icon')
  const moved=new Set(successful.map(pathKey)),sources=state.sources.filter(source=>moved.has(pathKey(source.path))).slice(0,8)
  if(!label||!icon||!sources.length||!visible(icon.getBoundingClientRect(),clip)){cancel();return}
  layer=document.createElement('div');layer.className='group-folder-motion';layer.setAttribute('aria-hidden','true')
  Object.assign(layer.style,{left:`${clip.left}px`,top:`${clip.top}px`,width:`${clip.width}px`,height:`${clip.height}px`})
  // Retain pane-specific theme variables when the floating layer is mounted outside the list.
  const theme=getComputedStyle(state.scroll)
  for(const name of ['--panel','--text','--text-secondary','--line','--border-control','--surface-subtle'])layer.style.setProperty(name,theme.getPropertyValue(name))
  document.body.append(layer)
  const iconRect=icon.getBoundingClientRect(),end={x:iconRect.left+iconRect.width/2-clip.left,y:iconRect.top+iconRect.height/2-clip.top}
  const target={x:Math.max(36,Math.min(clip.width-36,end.x+16)),y:Math.max(32,Math.min(clip.height-32,end.y+10))}
  const folderIcon=document.createElement('div');folderIcon.className='group-folder-arrival'
  folderIcon.innerHTML='<div class="group-folder-back"></div><div class="group-folder-paper"></div><div class="group-folder-front"></div>'
  Object.assign(folderIcon.style,{left:`${target.x-32}px`,top:`${target.y-26.5}px`});layer.append(folderIcon)
  animate(folderIcon,[{opacity:0},{opacity:1}],25,100)
  animate(folderIcon,[{transform:transform(0,0,.7)},{transform:transform(0,0,1)}],25,160)
  animate(folderIcon.querySelector('.group-folder-front')!,[{transform:'rotateX(0deg)'},{transform:'rotateX(-38deg)'},{transform:'rotateX(0deg)'}],130,400)
  sources.forEach((source,index)=>{
   const ghost=document.createElement('div');ghost.className='group-folder-source';ghost.dataset.source=source.path
   const width=Math.min(230,source.rect.width),height=Math.max(28,source.rect.height)
   Object.assign(ghost.style,{left:`${source.rect.left-clip.left}px`,top:`${source.rect.top-clip.top-(height-source.rect.height)/2}px`,width:`${width}px`,height:`${height}px`})
   ghost.append(source.content);layer!.append(ghost)
   const sx=source.rect.left-clip.left+width/2,sy=source.rect.top-clip.top+source.rect.height/2,dx=target.x-sx,dy=target.y-sy,delay=index*24
   // Sample a cubic curve, keeping the file icon readable until the final tuck.
   const frames:Keyframe[]=Array.from({length:25},(_,step)=>{
    const t=step/24,u=1-t
    const x=3*u*u*t*18+3*u*t*t*(dx+65)+t*t*t*dx
    const y=3*u*u*t*(-12)+3*u*t*t*(dy-34)+t*t*t*(dy+2)
    const scale=t<.7?1-t*.8:.44-(t-.7)*1.33
    return {transform:transform(x,y,Math.max(.04,scale),Math.sin(t*Math.PI)*(index%2? -5:5)),opacity:t<.76?1:(1-t)/.24,offset:t}
   })
   animate(ghost,frames,delay,470,'cubic-bezier(.35,0,.3,1)')
   const text=ghost.querySelector('.file-label'),image=ghost.querySelector('.file-icon')
   if(text)animate(text,[{opacity:1},{opacity:0}],delay+45,110)
   if(image)animate(image,[{transform:'translateX(0) scale(1)'},{transform:`translateX(${width/2-iconRect.width/2}px) scale(2.4)`}],delay+65,180)
  })
  for(const row of state.scroll.querySelectorAll<HTMLElement>('tbody tr')){
   const key=pathKey(row.querySelector<HTMLElement>('.file-label')?.title||''),old=state.rows.get(key),rect=row.getBoundingClientRect()
   if(!old||moved.has(key)||!visible(rect,clip)||Math.abs(old.top-rect.top)<1)continue
   animate(row,[{transform:transform(old.left-rect.left,old.top-rect.top)},{transform:transform(0,0)}],0,240)
  }
  animate(icon,[{opacity:0,offset:0},{opacity:0,offset:650/duration},{opacity:1,offset:1}],0,duration,'linear')
  animate(label,[{opacity:0,offset:0},{opacity:0,offset:570/duration},{opacity:1,offset:1}],0,duration,'linear')
  animate(folderIcon,[{transform:transform(0,0,1)},{transform:transform(end.x-target.x,end.y-target.y,iconRect.width/64)}],565,105,undefined,'forwards')
  const last=animate(folderIcon,[{opacity:1},{opacity:0}],650,110,'linear','forwards')
  void last.finished.then(cancel,()=>{})
 }
 return {capture,play,cancel,cancelPlayback:()=>{if(layer)cancel()}}
}
