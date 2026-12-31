<script setup lang="ts">
import { onBeforeUnmount,onMounted,ref } from 'vue'
import { Close } from '@element-plus/icons-vue'
import { recordSystemLog } from '../system-log'

const props=defineProps<{
 title:string
 load:()=>Promise<(host:HTMLElement)=>()=>void>
}>()
defineEmits<{close:[]}>()
const dialog=ref<HTMLDialogElement>(),host=ref<HTMLDivElement>(),loading=ref(true),failed=ref(false)
let dispose:(()=>void)|undefined

async function loadView(){
 loading.value=true
 failed.value=false
 try{
  const mount=await props.load()
  if(dialog.value?.open&&host.value)dispose=mount(host.value)
 }catch(error){
  failed.value=true
  recordSystemLog('error','load '+props.title,error)
 }finally{loading.value=false}
}
onMounted(()=>{
 dialog.value?.showModal()
 void loadView()
})
onBeforeUnmount(()=>{
 dispose?.()
 dialog.value?.close()
})
</script>
<template>
 <dialog ref="dialog" class="lazy-dialog" :aria-label="title" @cancel.prevent="$emit('close')">
  <header>
   <h2>{{title}}</h2>
   <button class="icon-button" :title="'关闭'+title" :aria-label="'关闭'+title" @click="$emit('close')"><Close/></button>
  </header>
  <div v-if="loading" class="load-state" role="status">加载中…</div>
  <div v-else-if="failed" class="load-state" role="alert">加载失败 <button class="text-button" @click="loadView">重试</button></div>
  <div ref="host" class="view-host"></div>
  <slot/>
 </dialog>
</template>
<style scoped>
.lazy-dialog{padding:0;max-width:calc(100vw - 24px);max-height:calc(100dvh - 24px);border:1px solid var(--line);border-radius:9px;color:var(--text);background:var(--panel);overflow:hidden;--wails-draggable:no-drag}
.lazy-dialog[open],.view-host{display:flex;flex-direction:column;min-height:0}
.lazy-dialog::backdrop{background:var(--backdrop)}
header{display:flex;align-items:center;justify-content:space-between;flex:none;height:44px;padding:0 12px 0 16px;border-bottom:1px solid var(--line-subtle)}
h2{font-size:14px;font-weight:600}
.load-state{padding:20px;text-align:center;color:var(--text-secondary)}
</style>
