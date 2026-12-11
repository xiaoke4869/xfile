<script setup lang="ts">
import { computed,nextTick,onMounted,onUnmounted,ref,watch } from 'vue'
import { Box,Close,Files } from '@element-plus/icons-vue'
import { vScrollbars } from '../scrollbars'
import { useMarqueeSelection } from '../marquee-selection'
import type { DragPreview } from '../file-drag'
import type { Entry } from '../types'
import FileIcon from './FileIcon.vue'

const props=defineProps<{entries:Entry[];running:boolean;dragPreview?:DragPreview}>()
const emit=defineEmits<{
 open:[];clear:[];copy:[entries:Entry[]];copyPath:[path:string];move:[entries:Entry[]];remove:[entries:Entry[]];delete:[entries:Entry[]];info:[entries:Entry[]];
 dragStart:[event:PointerEvent,entries:Entry[],element:HTMLElement];cancelDrag:[];
}>()
const opened=ref(false),selected=ref<Entry[]>([]),panel=ref<HTMLElement>(),trigger=ref<HTMLButtonElement>(),menu=ref<HTMLElement>()
const menuPosition=ref<{left:string;top:string}>(),card=ref<HTMLElement>()
const cardPosition=ref<{left:number;top:number}>(),movingCard=ref(false),viewport=ref({width:document.documentElement.clientWidth,height:innerHeight})
const morphing=ref(false),openProgress=ref(0)
type Bounds={left:number;top:number;width:number;height:number}
const morphOrigin=ref<Bounds>({left:0,top:0,width:150,height:64}),morphTarget=ref<Bounds>({left:0,top:0,width:440,height:460})
let openFrame=0
let cardMove:{id:number;x:number;y:number;left:number;top:number;element:HTMLElement}|undefined,suppressCardClick=false
const selectedPaths=computed(()=>new Set(selected.value.map(entry=>entry.path)))
const {scroll,box,start:startSelection,update,registerRow,cancelDrag:cancelSelection}=useMarqueeSelection(selected,computed(()=>props.running||!opened.value||morphing.value))
const collecting=computed(()=>!!props.dragPreview&&!props.dragPreview.fromStation)
const collectMotion={duration:1000,startPower:3.8,endPower:3.4}
const collectProgress=ref(0),reducedMotion=window.matchMedia('(prefers-reduced-motion: reduce)')
let collectFrame=0
const collectWidth=computed(()=>Math.min(150+50*collectProgress.value,viewport.value.width-32))
const collectHeight=computed(()=>64+36*collectProgress.value)
const glowPath=computed(()=>{
 const width=collectWidth.value-1,height=collectHeight.value-1,r=9,x=.5,y=.5
 return `M ${x+width/2} ${y} H ${x+width-r} A ${r} ${r} 0 0 1 ${x+width} ${y+r} V ${y+height-r} A ${r} ${r} 0 0 1 ${x+width-r} ${y+height} H ${x+r} A ${r} ${r} 0 0 1 ${x} ${y+height-r} V ${y+r} A ${r} ${r} 0 0 1 ${x+r} ${y} H ${x+width/2}`
})
function stopCollectMotion(){cancelAnimationFrame(collectFrame);collectFrame=0}
function startCollectMotion(){
 stopCollectMotion();collectProgress.value=reducedMotion.matches?1:0
 if(!collecting.value||opened.value||reducedMotion.matches)return
 const started=performance.now()
 function advance(now:number){
  if(reducedMotion.matches){collectProgress.value=1;collectFrame=0;return}
  const time=Math.max(0,Math.min(1,(now-started)/collectMotion.duration))
  const start=time**collectMotion.startPower,end=(1-time)**collectMotion.endPower
  collectProgress.value=start/(start+end)
  collectFrame=time<1?requestAnimationFrame(advance):0
 }
 collectFrame=requestAnimationFrame(advance)
}
function motionPreferenceChanged(){if(reducedMotion.matches){stopCollectMotion();collectProgress.value=1;finishOpenMotion()}}
const segment=(value:number,start:number,end:number)=>Math.max(0,Math.min(1,(value-start)/(end-start)))
const smooth=(value:number)=>value*value*(3-2*value)
const easeOut=(value:number)=>1-(1-value)**3
const morphBounds=computed(()=>{
 const amount=easeOut(segment(openProgress.value,0,.92))
 const interpolate=(start:number,end:number)=>start+(end-start)*amount
 const width=interpolate(morphOrigin.value.width,morphTarget.value.width),height=interpolate(morphOrigin.value.height,morphTarget.value.height)
 // Interpolate the lower-right corner so a moved card returns to its own position.
 const right=interpolate(morphOrigin.value.left+morphOrigin.value.width,morphTarget.value.left+morphTarget.value.width)
 const bottom=interpolate(morphOrigin.value.top+morphOrigin.value.height,morphTarget.value.top+morphTarget.value.height)-2*Math.sin(openProgress.value*Math.PI)
 return {left:right-width,top:bottom-height,width,height}
})
const morphSurfaceStyle=computed(()=>{
 const bounds=morphBounds.value
 return {left:bounds.left+'px',top:bounds.top+'px',width:bounds.width+'px',height:bounds.height+'px','--station-card-opacity':1-smooth(segment(openProgress.value,0,.23))}
})
const panelMotionStyle=computed(()=>{
 if(!morphing.value)return undefined
 const bounds=morphBounds.value
 return {
  transform:`translate(${bounds.left-morphTarget.value.left}px,${bounds.top-morphTarget.value.top}px)`,
  clipPath:`inset(0 ${morphTarget.value.width-bounds.width}px ${morphTarget.value.height-bounds.height}px 0 round 10px)`,
  opacity:smooth(segment(openProgress.value,.18,.60)),
 }
})
const headingMotionStyle=computed(()=>morphing.value?{
 opacity:smooth(segment(openProgress.value,.24,.65)),
 transform:`translateY(${10*(1-easeOut(segment(openProgress.value,.25,.84)))}px)`,
}:undefined)
function entryMotionStyle(index:number){
 if(!morphing.value)return undefined
 const amount=easeOut(segment(openProgress.value,.28+Math.min(index,10)*.019,.80+Math.min(index,10)*.019))
 return {opacity:smooth(segment(amount,0,.38)),transform:`translateY(${(1-amount)*13}px) scale(${.97+.03*amount})`}
}
function finishOpenMotion(){
 cancelAnimationFrame(openFrame);openFrame=0;openProgress.value=opened.value?1:0;morphing.value=false
}
function animateOpen(to:boolean){
 if(!morphing.value){
  const width=Math.min(440,viewport.value.width-32),height=Math.min(460,viewport.value.height-64)
  morphTarget.value={left:viewport.value.width-width-16,top:viewport.value.height-height-48,width,height}
  const position=cardPosition.value&&fitCardPosition(cardPosition.value.left,cardPosition.value.top,false),cardWidth=Math.min(150,viewport.value.width-32)
  morphOrigin.value=card.value?.getBoundingClientRect()||{left:position?.left??viewport.value.width-cardWidth-16,top:position?.top??viewport.value.height-112,width:cardWidth,height:64}
  openProgress.value=opened.value?1:0
 }
 cancelAnimationFrame(openFrame)
 morphing.value=!reducedMotion.matches;opened.value=to
 if(!morphing.value){finishOpenMotion();return}
 let last=performance.now()
 function advance(now:number){
  const delta=(now-last)/(opened.value?400:300);last=now
  openProgress.value=Math.max(0,Math.min(1,openProgress.value+(opened.value?delta:-delta)))
  if(openProgress.value===(opened.value?1:0))finishOpenMotion()
  else openFrame=requestAnimationFrame(advance)
 }
 openFrame=requestAnimationFrame(advance)
}
function fitCardPosition(left:number,top:number,expanded=collecting.value){
 const width=Math.min(expanded?200:150,viewport.value.width-32),height=expanded?100:64
 return {left:Math.max(16,Math.min(left,viewport.value.width-width-16)),top:Math.max(16,Math.min(top,viewport.value.height-height-48))}
}
const cardStyle=computed(()=>{
 const position=cardPosition.value&&fitCardPosition(cardPosition.value.left,cardPosition.value.top)
 return {
  ...(position?{left:position.left+'px',top:position.top+'px',right:'auto',bottom:'auto'}:{}),
  ...(collecting.value?{width:collectWidth.value+'px',height:collectHeight.value+'px'}:{})
 }
})
function startCardMove(event:PointerEvent){
 if(event.button!==0||collecting.value||morphing.value)return
 const bounds=card.value?.getBoundingClientRect()
 if(!bounds)return
 suppressCardClick=false
 const element=event.currentTarget as HTMLElement
 cardMove={id:event.pointerId,x:event.clientX,y:event.clientY,left:bounds.left,top:bounds.top,element}
 element.setPointerCapture(event.pointerId)
}
function moveCard(event:PointerEvent){
 if(cardMove?.id!==event.pointerId)return
 const dx=event.clientX-cardMove.x,dy=event.clientY-cardMove.y
 if(!movingCard.value&&Math.hypot(dx,dy)<4)return
 event.preventDefault();movingCard.value=true;suppressCardClick=true
 cardPosition.value=fitCardPosition(cardMove.left+dx,cardMove.top+dy)
}
function finishCardMove(){
 const previous=cardMove;cardMove=undefined;movingCard.value=false
 if(previous?.element.hasPointerCapture(previous.id))previous.element.releasePointerCapture(previous.id)
}
function openCard(event:MouseEvent){
 if(suppressCardClick&&event.detail){suppressCardClick=false;event.preventDefault();return}
 suppressCardClick=false;void toggle()
}
function resize(){
 finishOpenMotion();finishCardMove();viewport.value={width:document.documentElement.clientWidth,height:innerHeight}
 if(cardPosition.value)cardPosition.value=fitCardPosition(cardPosition.value.left,cardPosition.value.top)
 dismissMenu()
}
function insideContent(x:number,y:number){
 const element=document.elementFromPoint(x,y)
 return opened.value&&!morphing.value&&!!element&&!!scroll.value?.contains(element)&&!element.closest('.os-scrollbar')
}
const receivingPanel=computed(()=>collecting.value&&props.dragPreview?.area==='station'&&insideContent(props.dragPreview.x,props.dragPreview.y))
function hit(x:number,y:number){
 if(!collecting.value||props.running||morphing.value)return false
 if(opened.value)return insideContent(x,y)
 const rect=card.value?.getBoundingClientRect()
 if(!rect||x<rect.left||x>rect.right||y<rect.top||y>rect.bottom)return false
 const nearestX=Math.max(rect.left+10,Math.min(x,rect.right-10)),nearestY=Math.max(rect.top+10,Math.min(y,rect.bottom-10))
 return Math.hypot(x-nearestX,y-nearestY)<=10
}
async function toggle(){
 if(opened.value){close();return}
 emit('open');animateOpen(true)
 await nextTick();panel.value?.focus({preventScroll:true})
}
function close(){
 cancelSelection();emit('cancelDrag');menuPosition.value=undefined
 if(opened.value)animateOpen(false)
 trigger.value?.focus({preventScroll:true})
}
function select(entry:Entry,event:MouseEvent|KeyboardEvent){
 if(props.running)return
 const additive=event.ctrlKey||event.metaKey||event.shiftKey||event instanceof KeyboardEvent&&event.key===' '
 if(additive){selected.value=selectedPaths.value.has(entry.path)?selected.value.filter(item=>item.path!==entry.path):[...selected.value,entry]}
 else selected.value=[entry]
}
function startEntry(event:PointerEvent,entry:Entry){
 if(props.running||event.button!==0||event.ctrlKey||event.metaKey||event.shiftKey||!scroll.value)return
 menuPosition.value=undefined;panel.value?.focus({preventScroll:true})
 if(!selectedPaths.value.has(entry.path))selected.value=[entry]
 emit('dragStart',event,[...selected.value],scroll.value)
}
async function context(event:MouseEvent,entry?:Entry){
 menuPosition.value=undefined
 if(props.running||!entry)return
 if(!selectedPaths.value.has(entry.path))selected.value=[entry]
 emit('open');menuPosition.value={left:`${event.clientX}px`,top:`${event.clientY}px`}
 await nextTick()
 const rect=menu.value?.getBoundingClientRect()
 if(rect)menuPosition.value={left:`${Math.max(8,Math.min(event.clientX,innerWidth-rect.width-8))}px`,top:`${Math.max(8,Math.min(event.clientY,innerHeight-rect.height-8))}px`}
 menu.value?.querySelector<HTMLButtonElement>('button')?.focus({preventScroll:true})
}
function action(kind:'copy'|'copyPath'|'move'|'remove'|'delete'|'info'){
 const entries=[...selected.value];menuPosition.value=undefined
 if(!entries.length||props.running)return
 panel.value?.focus({preventScroll:true})
 if(kind==='copy')emit('copy',entries)
 else if(kind==='copyPath')emit('copyPath',entries.map(entry=>entry.path).join('\n'))
 else if(kind==='move')emit('move',entries)
 else if(kind==='remove')emit('remove',entries)
 else if(kind==='delete')emit('delete',entries)
 else emit('info',entries)
}
function keys(event:KeyboardEvent){
 if(morphing.value&&event.key!=='Escape')return
 if((event.ctrlKey||event.metaKey)&&event.key.toLowerCase()==='a'){
  event.preventDefault();if(!props.running)selected.value=[...props.entries];return
 }
 if(event.key==='Escape'){
  event.preventDefault();if(menuPosition.value){menuPosition.value=undefined;panel.value?.focus()}else close();return
 }
 if(event.key==='ContextMenu'||event.shiftKey&&event.key==='F10'){
  event.preventDefault();const entry=props.entries.find(entry=>(event.target as HTMLElement).dataset.path===entry.path)||selected.value[0]
  const rect=(event.target as HTMLElement).getBoundingClientRect()
  void context(new MouseEvent('contextmenu',{clientX:rect.left+20,clientY:rect.top+20}),entry)
 }
}
function menuKeys(event:KeyboardEvent){
 if(event.key==='Escape'||event.key==='Tab'){menuPosition.value=undefined;if(event.key==='Escape'){event.preventDefault();panel.value?.focus()}return}
 const buttons=[...menu.value?.querySelectorAll<HTMLButtonElement>('button')||[]],index=buttons.indexOf(document.activeElement as HTMLButtonElement)
 const next=event.key==='ArrowDown'?(index+1)%buttons.length:event.key==='ArrowUp'?(index+buttons.length-1)%buttons.length:event.key==='Home'?0:event.key==='End'?buttons.length-1:-1
 if(next>=0){event.preventDefault();buttons[next]?.focus()}
}
function outside(event:PointerEvent){if(!menu.value?.contains(event.target as Node))menuPosition.value=undefined}
function dismissMenu(){menuPosition.value=undefined}
watch(()=>props.entries,entries=>{selected.value=selected.value.filter(entry=>entries.some(item=>item.path===entry.path))})
watch(()=>props.running,value=>{if(value)menuPosition.value=undefined})
watch(collecting,value=>{if(value)finishOpenMotion()},{flush:'sync'})
watch([opened,collecting],finishCardMove)
watch([collecting,opened],()=>{if(collecting.value&&!opened.value)startCollectMotion();else stopCollectMotion()},{immediate:true,flush:'sync'})
onMounted(()=>{reducedMotion.addEventListener('change',motionPreferenceChanged);window.addEventListener('pointerdown',outside);window.addEventListener('resize',resize);window.addEventListener('blur',finishCardMove);window.addEventListener('scroll',dismissMenu,true)})
onUnmounted(()=>{finishOpenMotion();stopCollectMotion();reducedMotion.removeEventListener('change',motionPreferenceChanged);finishCardMove();window.removeEventListener('pointerdown',outside);window.removeEventListener('resize',resize);window.removeEventListener('blur',finishCardMove);window.removeEventListener('scroll',dismissMenu,true)})
defineExpose({hit,close:()=>{close();finishOpenMotion()}})
</script>

<template>
 <button ref="trigger" class="station-trigger icon-button" :class="{active:opened}" aria-label="文件中转站" :title="`文件中转站 · ${entries.length} 个暂存项目`" aria-haspopup="dialog" :aria-expanded="opened" @click="toggle"><Files/><span v-if="entries.length" class="station-count">{{entries.length}}</span></button>
 <Teleport to="body">
  <Transition name="station-zone" :css="!morphing">
   <div v-if="!opened&&(collecting||entries.length)" ref="card" class="station-drop-zone" :class="{'station-drop-active':collecting&&dragPreview?.area==='station'&&!receivingPanel,'station-drop-collecting':collecting,'station-drop-idle':!collecting,'station-card-moving':movingCard,'station-origin-hidden':morphing}" :style="cardStyle" :aria-hidden="collecting||morphing?true:undefined" :inert="morphing">
    <svg v-if="collecting" class="station-glow" :viewBox="`0 0 ${collectWidth} ${collectHeight}`" aria-hidden="true">
     <path v-if="collectProgress>0" class="station-glow-fill" :d="glowPath" pathLength="1" stroke-dasharray="1" :stroke-dashoffset="1-collectProgress"/>
     <template v-if="collectProgress>0&&collectProgress<1">
      <path class="station-glow-trail" :d="glowPath" pathLength="1" :stroke-dasharray="`${Math.min(collectProgress,.05)} 1`" :stroke-dashoffset="-Math.max(0,collectProgress-.05)"/>
      <path class="station-glow-head" :d="glowPath" pathLength="1" :stroke-dasharray="`${Math.min(collectProgress,.006)} 1`" :stroke-dashoffset="-Math.max(0,collectProgress-.006)"/>
     </template>
    </svg>
    <div v-if="collecting" class="station-drop-label"><Box/><span>{{dragPreview?.area==='station'&&!receivingPanel?`松手暂存 ${dragPreview.count} 个项目`:'拖入中转站'}}</span></div>
    <button v-else class="station-retained-label" :aria-label="`打开文件中转站，${entries.length} 个项目`" title="拖动调整位置，单击展开" aria-haspopup="dialog" :aria-expanded="opened" @pointerdown="startCardMove" @pointermove="moveCard" @pointerup="finishCardMove" @pointercancel="finishCardMove" @lostpointercapture="finishCardMove" @click="openCard">
     <span class="station-card-icon" aria-hidden="true"><Box/></span>
     <span class="station-card-copy"><span class="station-card-title">文件中转站</span><span class="station-card-count">{{entries.length}} 个项目</span></span>
    </button>
   </div>
  </Transition>
  <div v-if="morphing" class="station-morph-surface" :style="morphSurfaceStyle" aria-hidden="true">
   <div v-if="entries.length" class="station-morph-card"><span class="station-card-icon"><Box/></span><span class="station-card-copy"><span class="station-card-title">文件中转站</span><span class="station-card-count">{{entries.length}} 个项目</span></span></div>
  </div>
   <section v-if="opened||morphing" ref="panel" class="station-panel tool-panel anchored-tool-panel" :class="{'station-panel-morphing':morphing}" :style="panelMotionStyle" role="dialog" aria-label="文件中转站" :aria-modal="false" :aria-hidden="!opened||undefined" :inert="!opened" tabindex="0" @keydown.stop="keys" @contextmenu.prevent>
    <header class="station-heading tool-panel-header" :style="headingMotionStyle">
     <div class="tool-panel-title"><Files/><h2>文件中转站</h2><span class="tool-panel-meta">{{entries.length}}</span></div>
     <div class="tool-panel-actions"><button class="text-button" :disabled="running||!entries.length||morphing" @click="selected=[...entries]">全选</button><button class="text-button" :disabled="running||!entries.length||morphing" title="仅清除暂存记录，不删除原文件" @click="emit('clear')">清空</button><button class="icon-button tool-panel-close" aria-label="收起文件中转站" @click="close()"><Close/></button></div>
    </header>
    <div v-scrollbars ref="scroll" class="station-grid" :class="{'marquee-selecting':box,'station-receiving':receivingPanel}" :inert="morphing" role="listbox" tabindex="0" aria-label="暂存文件" aria-multiselectable="true" @pointerdown="startSelection" @scroll="update" @lostpointercapture="cancelSelection();emit('cancelDrag')" @dragstart.prevent @contextmenu.prevent="context($event)" @click.self="selected=[]">
     <div v-for="(entry,index) in entries" :key="entry.path" :ref="el=>registerRow(entry,el as HTMLElement|null)" class="station-entry file-entry-target" :style="entryMotionStyle(index)" :class="{selected:selectedPaths.has(entry.path),'station-drag-source':dragPreview?.fromStation&&dragPreview.sources.some(source=>source.path===entry.path)}" :data-path="entry.path" role="option" :aria-selected="selectedPaths.has(entry.path)" tabindex="0" :title="entry.path" @pointerdown="startEntry($event,entry)" @click="select(entry,$event)" @contextmenu.prevent.stop="context($event,entry)" @keydown.space.prevent="select(entry,$event)" @keydown.enter.prevent="select(entry,$event)"><FileIcon :name="entry.name" :dir="entry.dir"/><span>{{entry.name}}</span></div>
     <p v-if="!entries.length" class="station-empty">拖动文件到这里</p>
     <div v-if="box" class="selection-marquee" :style="{left:box.left+'px',top:box.top+'px',width:box.width+'px',height:box.height+'px'}" aria-hidden="true"></div>
    </div>
   </section>
  <Transition name="station-menu">
   <div v-if="menuPosition" ref="menu" class="file-context-menu station-context-menu" :style="menuPosition" role="menu" aria-label="中转站文件操作" @keydown.stop="menuKeys" @contextmenu.prevent>
    <button role="menuitem" @click="action('info')">查看简介</button>
    <button role="menuitem" @click="action('copyPath')">复制路径</button>
    <div class="context-separator" role="separator"></div>
    <button role="menuitem" @click="action('copy')">复制</button>
    <button role="menuitem" @click="action('move')">移动<span class="context-hint">选择目标目录…</span></button>
    <button role="menuitem" class="danger-action" @click="action('delete')">删除<span class="context-hint">移入回收站</span></button>
    <div class="context-separator" role="separator"></div>
    <button role="menuitem" @click="action('remove')"><Close/>移除<span class="context-hint">移出中转站</span></button>
   </div>
  </Transition>
 </Teleport>
</template>

<style scoped>
.station-trigger{gap:5px;min-width:24px;min-height:24px;transition:background .3s ease,color .3s ease}.station-trigger>svg{width:16px;height:16px}.station-trigger.active{background:var(--accent-soft);color:var(--accent)}.station-count{font-size:10px;font-variant-numeric:tabular-nums}
.station-drop-zone{position:fixed;z-index:145;right:16px;bottom:48px;width:200px;height:100px;max-width:calc(100vw - 32px);border:1px solid var(--line);border-radius:10px;background:var(--surface-subtle);box-shadow:0 6px 20px #0000001f,0 2px 6px #0000000f;pointer-events:none;color:var(--text-secondary);transition:width .3s ease,height .3s ease,background .3s ease,border-color .3s ease,box-shadow .3s ease,opacity .3s ease,transform .3s ease;--wails-draggable:no-drag}
.station-drop-collecting{transition-property:background,border-color,box-shadow,opacity,transform}
.station-glow{position:absolute;inset:-1px;width:calc(100% + 2px);height:calc(100% + 2px);overflow:visible;pointer-events:none;color:var(--accent)}
.station-glow path{fill:none;stroke:currentColor;stroke-linecap:round}
.station-glow-fill{stroke-width:1.9;filter:drop-shadow(0 0 3px currentColor) drop-shadow(0 0 6px currentColor)}
.station-glow-trail{stroke-width:3;opacity:.45;filter:drop-shadow(0 0 5px currentColor)}
.station-glow-head{stroke-width:3.5;filter:drop-shadow(0 0 6px currentColor)}
.station-zone-leave-active .station-glow{display:none}
.station-drop-idle{z-index:74;width:150px;height:64px;pointer-events:auto}.station-drop-idle:hover{border-color:var(--border-hover);box-shadow:0 9px 28px #00000029,0 3px 8px #00000014}
.station-drop-active{background:var(--accent-subtle);border-color:var(--accent);color:var(--accent);box-shadow:0 0 0 1px var(--accent),0 6px 20px #0000001f,0 2px 6px #0000000f}.station-drop-label{width:100%;height:100%;display:flex;flex-direction:column;justify-content:center;align-items:center;gap:10px;font-size:12px;white-space:nowrap}.station-drop-label>svg{width:28px;height:28px}
.station-retained-label,.station-morph-card{display:flex;align-items:center;gap:10px;width:100%;height:100%;border:0;padding:12px;border-radius:9px;background:transparent;color:inherit;font-family:inherit;text-align:left;cursor:grab;touch-action:none;user-select:none}.station-retained-label:focus-visible{outline-offset:-3px}
.station-drop-idle.station-card-moving{z-index:146;box-shadow:0 14px 36px #00000033,0 4px 12px #0000001a}.station-card-moving,.station-card-moving *{cursor:grabbing!important}
.station-card-icon{display:grid;place-items:center;width:34px;height:34px;border:1px solid var(--line);border-radius:7px;background:var(--surface-muted);color:var(--text-secondary);flex-shrink:0}.station-card-icon>svg{width:22px;height:22px}.station-card-copy{display:flex;flex-direction:column;gap:4px;min-width:0;white-space:nowrap}.station-card-title{font-size:11px;color:var(--text-secondary);line-height:15px}.station-card-count{font-size:12px;font-weight:500;font-variant-numeric:tabular-nums;color:var(--text);line-height:17px}
.station-panel{outline:none}
.station-origin-hidden{visibility:hidden;transition:none!important}
.station-morph-surface{position:fixed;z-index:75;overflow:hidden;pointer-events:none;border:1px solid var(--line);border-radius:10px;background:var(--panel);box-shadow:0 12px 36px #00000024,0 2px 8px #0000000a;will-change:width,height,left,top;--wails-draggable:no-drag}
.station-morph-card{position:absolute;right:0;bottom:0;width:148px;height:62px;opacity:var(--station-card-opacity);cursor:default}
.station-panel.tool-panel.station-panel-morphing{background:transparent;border-color:transparent;box-shadow:none;will-change:transform,clip-path,opacity}
.station-panel-morphing .station-grid{background:transparent}
.station-panel-morphing .station-entry{transition:none}
.station-heading{cursor:default}
.station-grid{position:relative;overflow:auto;flex:1;min-height:0;display:grid;grid-template-columns:repeat(auto-fill,minmax(86px,1fr));grid-auto-rows:96px;align-content:start;gap:8px;padding:14px;overscroll-behavior:contain;background:var(--panel);outline:none;border-radius:0 0 9px 9px;transition:background .3s ease,box-shadow .3s ease}
.station-grid.station-receiving{background:var(--accent-subtle);box-shadow:inset 0 0 0 2px var(--accent)}
.station-entry{display:flex;flex-direction:column;align-items:center;justify-content:flex-start;gap:8px;min-width:0;padding:10px 5px 5px;border:1px solid transparent;border-radius:6px;user-select:none;cursor:default;transition:background .3s ease,border-color .3s ease,opacity .3s ease}.station-entry:hover{background:var(--accent-subtle)}.station-entry.selected{background:var(--accent-soft);border-color:var(--line)}.station-entry .file-icon{width:34px;height:34px}.station-entry>span{font-size:11px;line-height:16px;text-align:center;overflow-wrap:anywhere;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden;max-width:100%}.station-drag-source{opacity:.45}
.station-empty{grid-column:1/-1;align-self:center;text-align:center;font-size:11px;color:var(--muted);pointer-events:none;margin-top:44px}
.station-panel button,.station-context-menu button{transition:background .3s ease,color .3s ease}.station-entry:focus-visible,.station-panel button:focus-visible,.station-trigger:focus-visible{outline-offset:-2px}
.station-zone-enter-from,.station-zone-leave-to{opacity:0;transform:translateY(6px)}.station-zone-leave-active{pointer-events:none}.station-menu-enter-active,.station-menu-leave-active{transition:opacity .3s ease,transform .3s ease}.station-menu-enter-from,.station-menu-leave-to{opacity:0;transform:translateY(8px)}
</style>
