<script setup lang="ts">
import {nextTick,onUnmounted,ref,watch} from 'vue'
import {Refresh,Loading} from '@element-plus/icons-vue'
import {vScrollbars} from '../scrollbars'
import {diskCapacity,diskSize,type DiskLocation,type DiskState} from '../local-disks'
const props=withDefaults(defineProps<{disks:DiskLocation[];details:Record<string,DiskState>;loading:boolean;error:string;running:boolean;ejecting?:string;emptyLabel?:string;allowEject?:boolean;allowDetails?:boolean}>(),{allowEject:true,allowDetails:true})
const emit=defineEmits<{navigate:[path:string];refresh:[];eject:[disk:DiskLocation];details:[disk:DiskLocation]}>()
const selected=ref('')
const menu=ref<HTMLDivElement>(),menuDisk=ref<DiskLocation>(),position=ref({left:'0px',top:'0px'})
let origin:HTMLElement|undefined
function close(restore=false){menuDisk.value=undefined;if(restore)origin?.focus({preventScroll:true})}
function outside(event:PointerEvent){if(!menu.value?.contains(event.target as Node))close()}
function dismiss(){close()}
function cleanup(){window.removeEventListener('pointerdown',outside);window.removeEventListener('resize',dismiss);window.removeEventListener('scroll',dismiss,true)}
watch(menuDisk,disk=>{
 cleanup()
 if(disk){window.addEventListener('pointerdown',outside);window.addEventListener('resize',dismiss);window.addEventListener('scroll',dismiss,true)}
})
onUnmounted(cleanup)
watch(()=>props.running,busy=>{if(busy)close()})
watch(()=>props.disks,disks=>{if(!disks.some(d=>d.path===selected.value))selected.value='';if(menuDisk.value&&!disks.some(d=>d.path===menuDisk.value?.path))close()})
async function context(event:MouseEvent|KeyboardEvent,disk:DiskLocation){
 close()
 if(props.running)return
 selected.value=disk.path
 if(!props.allowDetails&&!(disk.diskImage&&props.allowEject))return
 origin=event.currentTarget as HTMLElement
 const box=origin.getBoundingClientRect(),x=event instanceof MouseEvent?event.clientX:box.left+24,y=event instanceof MouseEvent?event.clientY:box.top+24
 menuDisk.value=disk
 await nextTick()
 if(!menu.value||!menuDisk.value)return
 const rect=menu.value.getBoundingClientRect()
 position.value={left:`${Math.max(8,Math.min(x,innerWidth-rect.width-8))}px`,top:`${Math.max(8,Math.min(y,innerHeight-rect.height-8))}px`}
 menu.value.querySelector('button')?.focus({preventScroll:true})
}
function menuKey(event:KeyboardEvent){
 if(event.key==='Escape'||event.key==='Tab'){if(event.key==='Escape')event.preventDefault();close(true)}
 else if(['ArrowUp','ArrowDown','Home','End'].includes(event.key)){event.preventDefault();const buttons=Array.from(menu.value?.querySelectorAll('button')||[]);const index=buttons.indexOf(document.activeElement as HTMLButtonElement);buttons[event.key==='Home'?0:event.key==='End'?buttons.length-1:(index+(event.key==='ArrowUp'?-1:1)+buttons.length)%buttons.length]?.focus()}
}
function details(){const disk=menuDisk.value;close(true);if(disk&&!props.running)emit('details',disk)}
function eject(){const disk=menuDisk.value;close(true);if(disk&&!props.running)emit('eject',disk)}
function known(path:string){return diskCapacity(props.details[path]?.data)}
function free(path:string){const data=props.details[path]?.data;return data?data.freeBytes/data.totalBytes:1}
function caption(path:string){
 if(props.ejecting===path)return '正在推出…'
 const state=props.details[path]
 if(!state||state.status==='loading')return '正在读取容量…'
 if(!known(path))return '容量不可用'
 return `${diskSize(state.data!.freeBytes)} 可用，共 ${diskSize(state.data!.totalBytes)}`
}
function name(disk:DiskLocation){return props.details[disk.path]?.data?.name||disk.name}
function open(path:string){if(!props.running)emit('navigate',path)}
</script>

<template>
 <div v-scrollbars class="disk-overview" aria-label="此电脑" :aria-busy="loading||!!ejecting" @contextmenu.prevent.stop>
  <div class="disk-overview-heading"><h2>设备和驱动器</h2><button type="button" class="text-button disk-refresh" :disabled="loading||!!ejecting" @click="emit('refresh')"><Refresh :class="{spin:loading}"/>刷新</button></div>
  <div v-if="error" class="disk-overview-state error-text" role="status">{{error}}</div>
  <div v-else-if="loading&&!disks.length" class="disk-overview-state" role="status"><Loading class="spin"/></div>
  <div v-else-if="!disks.length" class="disk-overview-state" role="status">{{emptyLabel||'未发现可用盘符'}}</div>
  <div v-else class="disk-grid">
   <div v-for="disk in disks" :key="disk.path" class="drive-card" :class="{selected:selected===disk.path,low:known(disk.path)&&free(disk.path)<=.1}" role="button" :tabindex="running?-1:0" :aria-disabled="running" :aria-pressed="selected===disk.path" :aria-label="name(disk)+(disk.diskImage?'，磁盘映像':'')+'，'+caption(disk.path)" :title="disk.path" :data-disk-path="disk.path" :aria-haspopup="allowDetails||(disk.diskImage&&allowEject)?'menu':undefined" @contextmenu.prevent.stop="context($event,disk)" @keydown.shift.f10.prevent.stop="context($event,disk)" @keydown.context-menu.prevent.stop="context($event,disk)" @click="!running&&(selected=disk.path)" @dblclick="open(disk.path)" @keydown.enter.prevent.stop="open(disk.path)" @keydown.space.prevent.stop="!running&&(selected=disk.path)">
    <svg v-if="disk.diskImage" class="drive-icon disk-image-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.25" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M6 2h8l4 4v16H6Z"/><path d="M14 2v5h4"/><circle cx="12" cy="14" r="4"/><circle cx="12" cy="14" r="1"/></svg>
    <svg v-else class="drive-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.25" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m5 5-3 9v4a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-4l-3-9Z"/><path d="M2 14h20M6 17h.01M9 17h.01"/></svg>
    <span class="drive-body"><span class="drive-name">{{name(disk)}}</span><span class="drive-meter" :class="{unknown:!known(disk.path)}" :role="known(disk.path)?'meter':undefined" :aria-label="name(disk)+' 已用容量'" :aria-valuemin="known(disk.path)?0:undefined" :aria-valuemax="known(disk.path)?100:undefined" :aria-valuenow="known(disk.path)?Math.round((1-free(disk.path))*100):undefined" :aria-valuetext="caption(disk.path)"><span v-if="known(disk.path)" :style="{width:(1-free(disk.path))*100+'%'}"></span></span><span class="drive-capacity">{{caption(disk.path)}}</span></span>
   </div>
  </div>
 </div>
 <Teleport to="body">
  <div v-if="menuDisk" ref="menu" class="file-context-menu" :style="position" role="menu" aria-label="磁盘操作" @keydown.stop="menuKey" @contextmenu.prevent>
   <button v-if="allowDetails" type="button" role="menuitem" @click="details">详细信息</button>
   <button v-if="menuDisk.diskImage&&allowEject" type="button" role="menuitem" @click="eject">推出</button>
  </div>
 </Teleport>
</template>
