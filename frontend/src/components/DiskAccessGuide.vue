<script setup lang="ts">
import { nextTick,ref } from 'vue'
import { api } from '../api'
import { vScrollbars } from '../scrollbars'
import appIcon from '../../../build/appicon.png'

const emit=defineEmits<{error:[message:string]}>()
const dialog=ref<HTMLDialogElement>(),skip=ref<HTMLButtonElement>(),settings=ref<HTMLButtonElement>()
const pending=ref<'settings'|'skip'|null>(null),failed=ref(false)

function open(){
 const element=dialog.value
 if(!element||element.open)return
 failed.value=false
 const opener=document.activeElement
 element.showModal()
 return new Promise<void>(resolve=>element.addEventListener('close',()=>{
  if(opener instanceof HTMLElement)opener.focus({preventScroll:true})
  resolve()
 },{once:true}))
}
function cycleFocus(){
 // WebKit can skip buttons entirely when macOS keyboard navigation is off.
 const next=document.activeElement===skip.value?settings.value:skip.value
 next?.focus()
}
async function finish(openSettings:boolean){
 if(pending.value)return
 pending.value=openSettings?'settings':'skip'
 failed.value=false
 try{
  await api('FinishDiskAccessGuide',openSettings)
 }catch{
  if(openSettings){
   failed.value=true
   void nextTick(()=>settings.value?.focus())
   return
  }
  emit('error','未能保存引导偏好，下次启动时可能再次提示')
 }finally{pending.value=null}
 dialog.value?.close()
}
defineExpose({open})
</script>

<template>
 <dialog ref="dialog" class="confirm-dialog disk-access-guide" aria-labelledby="disk-access-title" aria-describedby="disk-access-description" @keydown.tab.prevent="cycleFocus" @cancel.prevent="finish(false)">
  <header>
   <img :src="appIcon" alt="" width="36" height="36"/>
   <h2 id="disk-access-title">完全磁盘访问权限</h2>
  </header>
  <div v-scrollbars="'y'" class="guide-body">
   <p id="disk-access-description">开启后，XFile 可以浏览和搜索受保护的文件，包括其他应用的数据。跳过后仍能管理可访问的文件。</p>
   <p>在“系统设置 → 隐私与安全性 → 完全磁盘访问权限”中开启 XFile。若列表中没有 XFile，点“＋”添加。</p>
  </div>
  <p v-if="failed" class="error-text" role="alert">无法打开系统设置，请手动前往或重试。</p>
  <div class="dialog-actions" :aria-busy="!!pending">
   <button ref="skip" type="button" class="button" autofocus :disabled="!!pending" @click="finish(false)">暂不开启</button>
   <button ref="settings" type="button" class="button primary" :disabled="!!pending" @click="finish(true)">{{pending==='settings'?'正在打开…':'前往系统设置'}}</button>
  </div>
 </dialog>
</template>

<style scoped>
.disk-access-guide{width:402px;max-width:calc(100vw - 24px);max-height:calc(100dvh - 24px);padding:20px;overflow:hidden;color:var(--text);--wails-draggable:no-drag}
.disk-access-guide[open]{display:flex;flex-direction:column;gap:14px}
header{display:flex;align-items:center;gap:10px}
.disk-access-guide h2{margin:0;font-size:16px;font-weight:600}
.guide-body{min-height:0;overflow:auto}
.guide-body p{font-size:13px;line-height:1.6}
.guide-body p+p{margin-top:10px}
.disk-access-guide .error-text{color:var(--danger);line-height:1.5}
.dialog-actions{margin-top:4px;flex-wrap:wrap}
.button{min-height:32px;padding:5px 12px;font-size:13px}
.button:not(.primary):hover{background:var(--hover)}
.button:focus-visible{outline:1px solid var(--focus-ring);outline-offset:2px}
@media(max-height:360px){.disk-access-guide{padding:14px}.disk-access-guide[open]{gap:10px}}
</style>
