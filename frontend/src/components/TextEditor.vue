<script setup lang="ts">
import { friendlyError } from '../errors'
import { computed,nextTick,onMounted,onUnmounted,ref } from 'vue'
import { Close } from '@element-plus/icons-vue'
import { api } from '../api'
import { base } from '../format'
import FileIcon from './FileIcon.vue'
import type { TextFile } from '../types'

const props=defineProps<{running:boolean}>()
const saveShortcut=/Mac|iPhone|iPad/.test(navigator.platform)?'⌘S':'Ctrl+S'
const emit=defineEmits<{busy:[value:boolean];saved:[source:string,target:string]}>()
const dialog=ref<HTMLDialogElement>(),nameInput=ref<HTMLInputElement>(),textarea=ref<HTMLTextAreaElement>(),continueButton=ref<HTMLButtonElement>()
const directory=ref(''),path=ref(''),name=ref('新建文本.txt'),nameDraft=ref(''),content=ref(''),original=ref(''),version=ref('')
const loading=ref(false),ready=ref(false),saving=ref(false),error=ref(''),discarding=ref(false),saved=ref(false),renaming=ref(false)
const position=ref<{left:number;top:number}>()
const positionStyle=computed(()=>position.value?{left:`${position.value.left}px`,top:`${position.value.top}px`,right:'auto',bottom:'auto',margin:'0','--editor-left':`${position.value.left}px`,'--editor-top':`${position.value.top}px`}:undefined)
const currentName=computed(()=>renaming.value?nameDraft.value:name.value)
const dirty=computed(()=>ready.value&&(!path.value||content.value!==original.value||currentName.value!==base(path.value)))
const canSave=computed(()=>ready.value&&!loading.value&&!saving.value&&!props.running&&!!currentName.value.trim()&&dirty.value)
let revision=0
async function open(targetDirectory:string,targetPath='',loaded?:TextFile){
 const id=++revision
 directory.value=targetDirectory;path.value=targetPath;name.value=targetPath?base(targetPath):'新建文本.txt'
 content.value='';original.value='';version.value='';error.value='';discarding.value=false;saved.value=false;renaming.value=false
 loading.value=!!targetPath;ready.value=!targetPath
 position.value=undefined
 await nextTick();dialog.value?.showModal()
 const bounds=dialog.value?.getBoundingClientRect()
 if(bounds)position.value={left:bounds.left,top:bounds.top}
 if(targetPath){
  try{
   const file=loaded??await api<TextFile>('ReadTextFile',targetPath)
   if(id!==revision)return
   path.value=file.path;content.value=file.content;original.value=file.content;version.value=file.version;ready.value=true
  }catch(e){if(id===revision)error.value=friendlyError(e)}finally{if(id===revision)loading.value=false}
 }
 if(id===revision){await nextTick();textarea.value?.focus()}
}
async function editName(){
 if(!ready.value||loading.value||saving.value)return
 nameDraft.value=name.value;renaming.value=true
 await nextTick();nameInput.value?.focus()
 const dot=name.value.lastIndexOf('.');nameInput.value?.setSelectionRange(0,dot>0?dot:name.value.length)
}
function finishName(commit=true,focus=false){
 if(!renaming.value)return
 if(commit&&name.value!==nameDraft.value){name.value=nameDraft.value;saved.value=false}
 renaming.value=false
 if(focus)nextTick(()=>textarea.value?.focus())
}
function close(){
 if(saving.value)return
 finishName()
 if(dirty.value){discarding.value=true;nextTick(()=>continueButton.value?.focus());return}
 dialog.value?.close()
}
function discard(){if(!saving.value)dialog.value?.close()}
async function save(){
 finishName()
 if(!canSave.value)return
 saving.value=true;error.value='';discarding.value=false;emit('busy',true)
 const input=content.value,source=path.value
 try{
  const file=source?await api<TextFile>('SaveTextFileNamed',source,name.value,input,version.value):await api<TextFile>('CreateTextFile',directory.value,name.value,input)
  path.value=file.path;name.value=base(file.path);version.value=file.version;content.value=file.content;original.value=file.content;saved.value=true
  emit('saved',source,file.path)
 }catch(e){error.value=friendlyError(e)}finally{saving.value=false;emit('busy',false)}
}
function shortcut(event:KeyboardEvent){if((event.ctrlKey||event.metaKey)&&event.key.toLowerCase()==='s'){event.preventDefault();save()}}
let moving:{id:number;x:number;y:number;left:number;top:number;element:HTMLElement}|undefined
function clampPosition(left:number,top:number,width:number,height:number){
 const gap=innerWidth<=560?10:20
 position.value={left:Math.max(gap,Math.min(left,innerWidth-width-gap)),top:Math.max(gap,Math.min(top,innerHeight-height-gap))}
}
function startMove(event:PointerEvent){
 if(event.button!==0||(event.target as HTMLElement).closest('button,input'))return
 const bounds=dialog.value?.getBoundingClientRect()
 if(!bounds)return
 event.preventDefault()
 const element=event.currentTarget as HTMLElement
 element.setPointerCapture(event.pointerId)
 moving={id:event.pointerId,x:event.clientX,y:event.clientY,left:bounds.left,top:bounds.top,element}
}
function move(event:PointerEvent){
 if(moving?.id!==event.pointerId)return
 const bounds=dialog.value!.getBoundingClientRect()
 clampPosition(moving.left+event.clientX-moving.x,moving.top+event.clientY-moving.y,bounds.width,bounds.height)
}
function finishMove(){const previous=moving;moving=undefined;if(previous?.element.hasPointerCapture(previous.id))previous.element.releasePointerCapture(previous.id)}
function windowResized(){
 finishMove()
 const element=dialog.value
 if(!element?.open||!position.value)return
 const gap=innerWidth<=560?10:20
 clampPosition(position.value.left,position.value.top,Math.min(parseFloat(element.style.width)||400,innerWidth-gap*2),Math.min(parseFloat(element.style.height)||310,innerHeight-gap*2))
}
onMounted(()=>{window.addEventListener('resize',windowResized);window.addEventListener('blur',finishMove)})
onUnmounted(()=>{finishMove();window.removeEventListener('resize',windowResized);window.removeEventListener('blur',finishMove)})
defineExpose({open})
</script>

<template>
 <dialog ref="dialog" class="confirm-dialog text-editor tool-panel" :style="positionStyle" aria-label="文本编辑器" @cancel.prevent="close" @close="finishMove();revision++;ready=false;discarding=false;renaming=false" @keydown="shortcut">
  <header class="text-editor-toolbar tool-panel-header" @pointerdown="startMove" @pointermove="move" @pointerup="finishMove" @pointercancel="finishMove" @lostpointercapture="finishMove">
   <div class="text-editor-title tool-panel-title"><FileIcon :name="currentName"/>
    <input v-if="renaming" ref="nameInput" v-model="nameDraft" aria-label="文本文件名" class="text-editor-name" :style="{width:`${Math.max(10,Math.min(50,nameDraft.length+2))}ch`}" autocomplete="off" :disabled="saving" @blur="finishName()" @keydown.enter.prevent.stop="finishName(true,true)" @keydown.esc.prevent.stop="finishName(false,true)" />
    <button v-else class="text-editor-filename" aria-label="修改文件名" :title="path||directory" :disabled="!ready||loading||saving" @click="editName">{{name}}</button>
   </div>
   <div class="tool-panel-actions">
    <span class="text-editor-status tool-panel-meta" role="status" aria-live="polite">{{loading?'正在读取…':saving?'正在保存…':dirty?'未保存':saved?'已保存':''}}</span>
    <button class="text-editor-save button primary" :title="`保存 (${saveShortcut})`" :disabled="!canSave" @click="save">保存</button>
    <button class="icon-button tool-panel-close" aria-label="关闭文本编辑器" :disabled="saving" @click="close"><Close/></button>
   </div>
  </header>
  <div class="text-editor-body">
   <textarea ref="textarea" v-model="content" aria-label="文本内容" spellcheck="false" :disabled="!ready||loading||saving" @input="saved=false" />
   <p v-if="error&&!discarding" class="text-editor-error" role="alert">{{error}}</p>
   <div v-if="discarding" class="text-editor-discard" role="alert"><span>有未保存的内容，确定放弃修改？</span><div class="dialog-actions"><button ref="continueButton" class="button small" @click="discarding=false;textarea?.focus()">继续编辑</button><button class="button small danger-button" @click="discard">放弃修改</button></div></div>
  </div>
 </dialog>
</template>

<style scoped>
.text-editor{--editor-margin:40px;--editor-max-width:min(calc(100vw - var(--editor-margin)),calc(100vw - var(--editor-left,0px) - var(--editor-margin)/2));--editor-max-height:min(calc(100dvh - var(--editor-margin)),calc(100dvh - var(--editor-top,0px) - var(--editor-margin)/2));width:400px;min-width:min(400px,var(--editor-max-width));max-width:var(--editor-max-width);height:310px;min-height:min(310px,var(--editor-max-height));max-height:var(--editor-max-height);resize:both;padding:0;overflow:hidden;background:var(--panel);border-radius:10px}
.text-editor[open]{display:flex;flex-direction:column;text-align:left}
.text-editor-toolbar{cursor:move;touch-action:none}
.text-editor-title>.file-icon{width:17px;height:17px;flex-shrink:0}
.text-editor-filename{border:0;border-radius:4px;padding:4px;background:transparent;font-size:13px;font-weight:600;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;text-align:left;min-width:0}.text-editor-filename:hover:not(:disabled){background:var(--subtle-overlay)}.text-editor-filename:disabled{opacity:1}
.text-editor .text-editor-name{font:inherit;font-size:12px;max-width:100%;min-width:0;min-height:26px;padding:3px 5px;border:1px solid var(--border-hover);background:var(--panel);border-radius:4px;outline:none;box-shadow:none}
.text-editor-status{white-space:nowrap}
.text-editor-body{position:relative;display:flex;flex:1;min-height:0}
.text-editor textarea{display:block;width:100%;height:100%;flex:1;min-height:0;resize:none;margin:0;padding:10px 12px;border:0;border-radius:0;outline:none;box-shadow:none;font:13px/1.7 ui-monospace,SFMono-Regular,Consolas,monospace;color:inherit;background:var(--panel);tab-size:4;white-space:pre-wrap;overflow-wrap:break-word}
.text-editor-error,.text-editor-discard{position:absolute;bottom:12px;left:12px;right:12px;margin:0;padding:12px 14px;border:1px solid var(--danger-border);border-radius:6px;background:var(--warning-bg);color:var(--danger);font-size:12px;box-shadow:0 2px 10px var(--subtle-overlay);max-height:40%;overflow:auto}
.text-editor-error{white-space:pre-wrap;overflow-wrap:anywhere}.text-editor-discard{display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap}.text-editor .dialog-actions{margin:0;padding:0;flex-shrink:0}
@media(max-width:560px){.text-editor{--editor-margin:20px}.text-editor .tool-panel-header{gap:6px;padding-left:10px}.text-editor .tool-panel-actions{gap:6px}}
</style>
