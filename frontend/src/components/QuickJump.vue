<script setup lang="ts">
import { nextTick,onBeforeUnmount,onMounted,ref } from 'vue'
import { friendlyError } from '../errors'
import type { SidebarFavorite } from '../types'
import LazyDialog from './LazyDialog.vue'

const props=defineProps<{
 mac:boolean
 disabled:boolean
 favorites:SidebarFavorite[]
 recent:()=>string[]
 navigate:(path:string,signal:AbortSignal)=>Promise<void>
}>()
const trigger=ref<HTMLButtonElement>(),opened=ref(false),busy=ref(false),error=ref('')
let opener:HTMLElement|undefined,request:AbortController|undefined
function open(from:HTMLElement|undefined){
 if(props.disabled||opened.value||document.querySelector('dialog[open]'))return
 opener=from||trigger.value
 error.value=''
 opened.value=true
}
function close(){
 request?.abort()
 busy.value=false
 opened.value=false
 nextTick(()=>{(opener?.isConnected?opener:trigger.value)?.focus({preventScroll:true})})
}
function shortcut(event:KeyboardEvent){
 if(event.defaultPrevented||event.isComposing||event.altKey||event.shiftKey||event.repeat||event.key.toLowerCase()!=='k')return
 if(event.metaKey!==props.mac||event.ctrlKey===props.mac)return
 if(props.disabled||opened.value||document.querySelector('dialog[open],[role="dialog"],[role="menu"],[role="listbox"]'))return
 const active=document.activeElement
 if(active instanceof HTMLElement&&(active.isContentEditable||active.closest('input,textarea,select,[role="textbox"]')))return
 event.preventDefault()
 open(active instanceof HTMLElement&&active!==document.body?active:trigger.value)
}
async function select(path:string){
 if(busy.value||props.disabled||!opened.value)return
 const controller=new AbortController()
 request=controller
 busy.value=true
 error.value=''
 try{
  await props.navigate(path,controller.signal)
  if(!controller.signal.aborted)close()
 }catch(reason){
  if(!controller.signal.aborted)error.value=friendlyError(reason,'folder')
 }finally{
  if(!controller.signal.aborted)busy.value=false
 }
}
async function loadJump(){
 const {mountJump}=await import('../react/quick-jump')
 return (host:HTMLElement)=>mountJump(host,props.favorites,props.recent(),select,()=>{error.value=''})
}
onMounted(()=>window.addEventListener('keydown',shortcut))
onBeforeUnmount(()=>{request?.abort();window.removeEventListener('keydown',shortcut)})
</script>
<template>
 <button ref="trigger" class="icon-button quick-jump-trigger" aria-label="快捷跳转" :title="mac?'快捷跳转（⌘K）':'快捷跳转（Ctrl+K）'" :aria-keyshortcuts="mac?'Meta+K':'Control+K'" aria-haspopup="dialog" :aria-expanded="opened" :disabled="disabled" @click="open(trigger)">
  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 19V6a2 2 0 0 1 2-2h5l2 3h7a2 2 0 0 1 2 2v2M3 19a1 1 0 0 0 1 1h6M11 16h10m-4-4 4 4-4 4"/></svg>
 </button>
 <Teleport to="body">
  <LazyDialog v-if="opened" class="quick-jump" title="快捷跳转" :load="loadJump" :aria-busy="busy" @close="close">
   <p v-if="busy" role="status">正在打开目录…</p>
   <p v-else-if="error" class="error-text" role="alert">{{error}}</p>
  </LazyDialog>
 </Teleport>
</template>
<style scoped>
.quick-jump-trigger{width:30px;height:30px}
.quick-jump-trigger svg{width:16px;height:16px}
.quick-jump{width:480px}
.quick-jump p{padding:10px 16px;border-top:1px solid var(--line-subtle);font-size:12px;overflow-wrap:anywhere}
</style>
