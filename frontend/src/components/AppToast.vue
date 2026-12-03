<script setup lang="ts">
import { friendlyError } from '../errors'
import { vScrollbars } from '../scrollbars'
import { nextTick,onMounted,onUnmounted,ref,watch } from 'vue'
import { SuccessFilled,WarningFilled } from '@element-plus/icons-vue'

type ToastType='success'|'error'
const messages=ref<{id:number;message:string;type:ToastType}[]>([])
const timers=new Map<number,ReturnType<typeof setTimeout>>()
const host=ref<HTMLElement>(),layer=ref<HTMLElement>()
let modals:HTMLDialogElement[]=[],observer:MutationObserver|undefined
let nextId=0
function syncLayer(records:MutationRecord[]=[]){
 modals=modals.filter(dialog=>dialog.isConnected&&dialog.matches(':modal'))
 for(const record of records)if(record.target instanceof HTMLDialogElement&&record.target.matches(':modal')){
  modals=modals.filter(dialog=>dialog!==record.target);modals.push(record.target)
 }
 for(const dialog of document.querySelectorAll<HTMLDialogElement>('dialog:modal'))if(!modals.includes(dialog))modals.push(dialog)
 host.value=modals.at(-1)||document.body
}
function hideEmptyLayer(){
 if(!messages.value.length&&!layer.value?.querySelector('.app-toast'))layer.value?.hidePopover?.()
}
watch([()=>messages.value.length,host],async()=>{
 await nextTick()
 if(!messages.value.length&&!layer.value?.querySelector('.app-toast')){hideEmptyLayer();return}
 // Reinsert into the top layer after a newly opened modal; no focus is requested.
 layer.value?.hidePopover?.();layer.value?.showPopover?.()
})
function dismiss(id:number){
 clearTimeout(timers.get(id));timers.delete(id)
 messages.value=messages.value.filter(message=>message.id!==id)
}
function show(message:string,type:ToastType='success'){
 if(!message.trim())return
 if(type==='error')message=friendlyError(message)
 syncLayer()
 const id=++nextId
 messages.value.push({id,message,type})
 timers.set(id,setTimeout(()=>dismiss(id),3000))
}
onMounted(()=>{observer=new MutationObserver(records=>syncLayer(records));observer.observe(document.body,{attributes:true,attributeFilter:['open'],subtree:true})})
onUnmounted(()=>{observer?.disconnect();timers.forEach(timer=>clearTimeout(timer));timers.clear()})
defineExpose({show})
</script>

<template>
 <Teleport :to="host||'body'">
  <div ref="layer" class="toast-layer" popover="manual">
  <TransitionGroup v-scrollbars name="toast" tag="div" class="toast-container" aria-label="系统提示" @after-leave="hideEmptyLayer">
   <div v-for="item in messages" :key="item.id" :class="['app-toast',`toast-${item.type}`]" :role="item.type==='error'?'alert':'status'" aria-atomic="true">
    <WarningFilled v-if="item.type==='error'" aria-hidden="true"/><SuccessFilled v-else aria-hidden="true"/>
    <span class="toast-message">{{item.message}}</span>
   </div>
  </TransitionGroup>
  </div>
 </Teleport>
</template>

<style scoped>
.toast-layer{position:fixed;inset:0;margin:0;padding:0;border:0;width:100%;height:100%;max-width:none;max-height:none;background:transparent;overflow:visible;pointer-events:none;z-index:100;color:inherit}
.toast-layer::backdrop{background:transparent;pointer-events:none}
.toast-container{position:fixed;z-index:100;top:0;left:50%;transform:translateX(-50%);display:flex;flex-direction:column;align-items:center;gap:10px;width:max-content;max-width:100vw;max-height:100dvh;overflow:auto;pointer-events:none;padding:20px 16px 32px}
.app-toast{display:flex;align-items:flex-start;gap:8px;max-width:min(320px,100%);padding:10px 18px;border:1px solid var(--line);border-radius:24px;background:var(--panel);color:var(--text);box-shadow:0 5px 18px #29354b18,0 1px 2px #29354b06;font-size:13px;line-height:20px;pointer-events:auto;transform-origin:50% 70%}
.app-toast>svg{width:18px;height:18px;margin-top:1px;flex-shrink:0}
.toast-success>svg{color:var(--success)}
.toast-error>svg{color:var(--danger)}
.toast-message{min-width:0;white-space:pre-line;overflow-wrap:anywhere}
.toast-enter-active{animation:toast-slide-in .42s cubic-bezier(.16,1,.3,1)}
.toast-leave-active{transition:opacity .18s ease-in,transform .18s ease-in;pointer-events:none}
.toast-leave-to{opacity:0;transform:translateY(-5px)}
.toast-move{transition:transform .18s}
@keyframes toast-slide-in{from{opacity:0;transform:translateY(5px)}to{opacity:1;transform:translateY(0)}}
@media(prefers-reduced-motion:reduce){.toast-enter-active{animation:none}.toast-leave-active,.toast-move{transition:none}.toast-leave-to{transform:none}}
</style>
