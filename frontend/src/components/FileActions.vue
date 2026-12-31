<script setup lang="ts">
import { friendlyError } from '../errors'
import { vScrollbars } from '../scrollbars'
import { computed,nextTick,onUnmounted,ref,watch } from 'vue'
import { Delete,FolderOpened,EditPen,Plus,ArrowRight } from '@element-plus/icons-vue'
import { api } from '../api'
import { base,parent } from '../format'
import { dropSources } from '../file-drag'
import MoveDirectoryPicker from './MoveDirectoryPicker.vue'
import RenameDialog from './RenameDialog.vue'
import TextEditor from './TextEditor.vue'
import type { Entry,OperationResult,GroupEntriesResult,TextFile } from '../types'

const props=defineProps<{selected:Entry[];directory:string;running:boolean;active:boolean;loading?:boolean;paneId?:number;search?:boolean;large?:boolean;platform?:string;validate?:(paths:string[])=>Promise<void>}>()
const emit=defineEmits<{busy:[value:boolean];refresh:[];changed:[];grouping:[paths:string[]];grouped:[directory:string,folder:string,successful?:string[]];notice:[message:string];error:[message:string];newFolder:[];info:[];copyPath:[path:string];navigate:[path:string];removed:[paths:string[]];locate:[entry:Entry]}>()
const clipboard=ref<string[]>([]),menu=ref<HTMLDivElement>(),shown=ref(false),position=ref({left:'0px',top:'0px'})
const dialog=ref<HTMLDialogElement>(),pending=ref<{kind:'move'|'delete';paths:string[];target:string}|null>(null),working=ref(false)
const directoryPicker=ref<InstanceType<typeof MoveDirectoryPicker>>()
const renameDialog=ref<InstanceType<typeof RenameDialog>>()
const textEditor=ref<InstanceType<typeof TextEditor>>()
const singleFile=computed(()=>actionEntries.value.length===1&&!actionEntries.value[0]!.dir&&!actionEntries.value[0]!.link)
const openWithButton=ref<HTMLButtonElement>(),openWithMenu=ref<HTMLDivElement>(),openWithShown=ref(false),openWithPosition=ref({left:'0px',top:'0px'}),opening=ref(false)
const editorAvailable=ref(false)
let menuRevision=0,openWithProbe:Promise<void>|undefined
const background=ref(false)
const contextEntries=ref<Entry[]|null>(null)
const actionEntries=computed(()=>contextEntries.value??props.selected)
const isMac=computed(()=>props.platform?props.platform==='darwin':/Mac|iPhone|iPad/.test(navigator.platform))
const isWindows=computed(()=>props.platform?props.platform==='windows':/Win/i.test(navigator.platform))
let origin:HTMLElement|null=null
function close(restore=false){menuRevision++;shown.value=false;openWithShown.value=false;editorAvailable.value=false;openWithProbe=undefined;if(restore)origin?.focus({preventScroll:true})}
async function open(event:MouseEvent,emptyArea=false,target?:Entry[]){
 close()
 contextEntries.value=target??null
 if(!props.search)await refreshClipboard()
 background.value=emptyArea
 const point={x:event.clientX,y:event.clientY}
 origin=event.target instanceof HTMLElement?event.target.closest<HTMLElement>('button,input,[tabindex]')||document.querySelector('.file-panel'):document.querySelector('.file-panel')
 await nextTick()
 if(!props.active||props.running||background.value&&!props.directory||!background.value&&!actionEntries.value.length&&!clipboard.value.length)return
 shown.value=true
 await nextTick()
 if(!menu.value)return
 const box=menu.value.getBoundingClientRect()
 position.value={left:`${Math.max(8,Math.min(point.x,innerWidth-box.width-8))}px`,top:`${Math.max(8,Math.min(point.y,innerHeight-box.height-8))}px`}
 menu.value.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus({preventScroll:true})
}
function outside(event:PointerEvent){if(menu.value&&!menu.value.contains(event.target as Node)&&!openWithMenu.value?.contains(event.target as Node))close()}
function dismiss(){close()}
watch(shown,value=>{
 if(value){window.addEventListener('pointerdown',outside);window.addEventListener('resize',dismiss);window.addEventListener('scroll',dismiss,true)}
 else cleanup()
})
function cleanup(){window.removeEventListener('pointerdown',outside);window.removeEventListener('resize',dismiss);window.removeEventListener('scroll',dismiss,true)}
watch(()=>[props.active,props.paneId],()=>{close();dialog.value?.close();directoryPicker.value?.cancel();renameDialog.value?.cancel()})
watch(()=>props.selected.map(entry=>entry.path).join('\0'),()=>{contextEntries.value=null;close()})
watch(()=>props.running,running=>{if(running)close()})
onUnmounted(cleanup)
defineExpose({open,close,openEntry,dropEntries,copyEntries,moveEntries:(entries:Entry[])=>prepare('move',entries),deleteEntries:(entries:Entry[])=>prepare('delete',entries)})
function keydown(event:KeyboardEvent){
 const submenu=!!(event.target as HTMLElement).closest('.file-open-with-menu')
 if(submenu&&(event.key==='ArrowLeft'||event.key==='Escape')){event.preventDefault();openWithShown.value=false;openWithButton.value?.focus({preventScroll:true});return}
 if(!submenu&&event.key==='ArrowRight'&&event.target===openWithButton.value){event.preventDefault();showOpenWith(true);return}
 if(event.key==='Escape'||event.key==='Tab'){if(event.key==='Escape')event.preventDefault();close(true);return}
 const buttons=Array.from((submenu?openWithMenu.value:menu.value)?.querySelectorAll<HTMLButtonElement>('button:not(:disabled)')||[])
 const index=buttons.indexOf(document.activeElement as HTMLButtonElement)
 const next=event.key==='ArrowDown'?(index+1)%buttons.length:event.key==='ArrowUp'?(index+buttons.length-1)%buttons.length:event.key==='Home'?0:event.key==='End'?buttons.length-1:-1
 if(next>=0){event.preventDefault();buttons[next]?.focus()}
}
async function showOpenWith(focus=false){
 if(!singleFile.value||!shown.value)return
 const revision=menuRevision,path=actionEntries.value[0]!.path
 openWithShown.value=true
 if(!openWithProbe)openWithProbe=api<TextFile|null>('ReadTextFileForOpen',path).then(file=>{if(revision===menuRevision&&actionEntries.value[0]?.path===path)editorAvailable.value=!!file}).catch(()=>{})
 await positionOpenWith()
 await openWithProbe
 if(revision!==menuRevision||!shown.value||!openWithShown.value)return
 await positionOpenWith(focus)
}
async function positionOpenWith(focus=false){
 await nextTick()
 if(!shown.value||!openWithShown.value||!openWithMenu.value||!openWithButton.value||!menu.value)return
 const root=menu.value.getBoundingClientRect(),button=openWithButton.value.getBoundingClientRect(),box=openWithMenu.value.getBoundingClientRect()
 const left=root.right+box.width+4<=innerWidth-8?root.right+4:root.left-box.width-4
 openWithPosition.value={left:`${Math.max(8,Math.min(left,innerWidth-box.width-8))}px`,top:`${Math.max(8,Math.min(button.top,innerHeight-box.height-8))}px`}
 if(focus)openWithMenu.value.querySelector<HTMLButtonElement>('button')?.focus({preventScroll:true})
}
function menuHover(event:PointerEvent){if(!(event.target as HTMLElement).closest('[aria-controls="file-open-with"]'))openWithShown.value=false}
async function refreshClipboard(){
 try{const value=await api<{paths:string[];cut:boolean}>('FileClipboard');clipboard.value=value.paths}catch(e){emit('error',friendlyError(e))}
}
async function copyEntries(entries:Entry[],cut=false){
 if(props.running)return
 const paths=entries.map(e=>e.path);close(true)
 try{await props.validate?.(paths);const value=await api<{paths:string[];cut:boolean}>('SetFileClipboard',paths,cut);clipboard.value=value.paths;emit('notice',`已${cut?'剪切':'复制'} ${value.paths.length} 个项目`)}catch(e){emit('error',friendlyError(e))}
}
function copy(){copyEntries(actionEntries.value)}
function refresh(){
 if(!background.value||!props.directory||props.running||props.loading||!props.active)return
 close(true);emit('refresh')
}
async function openSelected(){
 const entry=actionEntries.value.length===1?actionEntries.value[0]:undefined
 close(true)
 if(!entry||entry.link||background.value||props.running||!props.active)return
 if(entry.dir){emit('navigate',entry.path);return}
 await openEntry(entry)
}
async function openEntry(entry:Entry,mode:'default'|'system'|'editor'='default'){
 if(entry.dir||entry.link||props.running||props.loading||!props.active||opening.value)return
 close(shown.value);opening.value=true
 try{
  if(mode==='system'){await api('OpenFile',entry.path);return}
  if(mode==='editor'){await textEditor.value?.open(parent(entry.path),entry.path);return}
  const file=await api<TextFile|null>('ReadTextFileForOpen',entry.path)
  if(file)await textEditor.value?.open(parent(entry.path),entry.path,file)
  else await api('OpenFile',entry.path)
 }catch(error){emit('error','打开文件失败：'+friendlyError(error))}finally{opening.value=false}
}
function openWith(mode:'system'|'editor'){const entry=actionEntries.value.length===1?actionEntries.value[0]:undefined;if(entry)void openEntry(entry,mode)}
async function openContainingDirectory(){
 const entry=actionEntries.value.length===1?actionEntries.value[0]:undefined
 close(true)
 if(!entry||entry.link)return
 try{if(props.large)await props.validate?.([entry.path]);await api('OpenContainingDirectory',entry.path)}catch(error){emit('error','无法打开文件所在目录：'+friendlyError(error))}
}
async function revealInFinder(){
 const entry=actionEntries.value.length===1?actionEntries.value[0]:undefined
 close(true)
 if(!entry||entry.link)return
 try{if(props.large)await props.validate?.([entry.path]);await api('RevealInFileManager',entry.path)}catch(error){emit('error',(isMac.value?'无法在访达中查看：':'无法在资源管理器中查看：')+friendlyError(error))}
}
function rename(){const entries=actionEntries.value;close(true);if(entries.length&&!props.running)renameDialog.value?.open(entries)}
function newText(){
 if(props.running||props.loading||!props.active||!props.directory)return
 const directory=props.directory
 close(true);textEditor.value?.open(directory)
}
async function groupSelected(){
 const entries=actionEntries.value
 if(props.running||working.value||!props.active||background.value||!props.directory||entries.length<2||entries.some(entry=>entry.link))return
 await groupFiles(entries.map(entry=>entry.path))
}
async function dropEntries(sources:Entry[],target:Entry){
 if(props.running||working.value||props.loading||!props.active||!sources.length||target.link||sources.some(entry=>entry.link))return
 if(target.dir){
  const paths=dropSources(sources,target).map(entry=>entry.path)
  if(paths.length)await perform('move',paths,target.path)
 }
 else if(sources.every(entry=>!entry.dir))await groupFiles(sources.map(entry=>entry.path),target.path)
}
async function groupFiles(paths:string[],target=''){
 const directory=props.directory
 if(!target)emit('grouping',paths)
 close(true);working.value=true;emit('notice','');emit('busy',true)
 let folder='',successfulPaths:string[]|undefined=target?undefined:[]
 try{
  const result=target?await api<GroupEntriesResult>('GroupFiles',paths,target):await api<GroupEntriesResult>('GroupEntries',paths,directory);folder=result.folder
  const successful=result.items.filter(item=>!item.error),failed=result.items.filter(item=>item.error)
  if(!target)successfulPaths=successful.map(item=>item.source)
  forgetMoved(successful.map(item=>item.source))
  if(failed.length)emit('error',`${failed.length} 个项目移动失败，请在任务中心查看详情`)
  else emit('notice',`已将 ${successful.length} 个项目移入 ${base(folder)}`)
 }catch(error){emit('error',friendlyError(error))}
 finally{working.value=false;emit('busy',false);emit('grouped',directory,folder,successfulPaths)}
}
function renamed(result:OperationResult){
 const successful=result.items.filter(i=>!i.error&&i.source!==i.target),failed=result.items.filter(i=>i.error)
 forgetMoved(successful.map(i=>i.source))
 if(successful.length)emit('notice',`已重命名 ${successful.length} 个项目`)
 if(failed.length)emit('error',failed.map(i=>`${base(i.source)}：${friendlyError(i.error)}`).join('\n'))
 emit('changed')
}
function textSaved(source:string,target:string){
 if(source&&source!==target)forgetMoved([source])
 emit('changed')
}
async function prepare(kind:'move'|'delete',entries:Entry[]=actionEntries.value){
 const paths=entries.map(e=>e.path);close(true)
 if(!paths.length||props.running)return
 try{
  if(kind==='move'){await directoryPicker.value?.open(props.directory,paths);return}
  pending.value={kind,paths,target:''};await nextTick();dialog.value?.showModal()
 }catch(e){emit('error',friendlyError(e))}
}
async function selectMoveTarget(target:string,paths:string[]){
 if(props.running||!props.active)return
 pending.value={kind:'move',paths,target};await nextTick();dialog.value?.showModal()
}
function forgetMoved(paths:string[]){
 emit('removed',paths)
 const normalized=(p:string)=>p.replace(/\\/g,'/').replace(/\/+$/,'')
 clipboard.value=clipboard.value.filter(p=>!paths.some(source=>normalized(p)===normalized(source)||normalized(p).startsWith(normalized(source)+'/')))
}
async function perform(kind:'copy'|'move'|'delete',paths:string[],target:string){
 if(props.running||working.value)return
 close();dialog.value?.close();working.value=true;emit('notice','');emit('busy',true)
 try{
  await props.validate?.(paths)
  const result=kind==='delete'?await api<OperationResult>('DeleteEntries',paths):await api<OperationResult>('TransferEntries',paths,target,kind==='move')
  const successful=result.items.filter(i=>!i.error),failed=result.items.filter(i=>i.error)
  if(kind!=='copy')forgetMoved(successful.map(i=>i.source))
  if(successful.length)emit('notice',`${kind==='copy'?'已粘贴':kind==='move'?'已移动':'已移入废纸篓或回收站'} ${successful.length} 个项目`)
  if(failed.length)emit('error',failed.map(i=>`${base(i.source)}：${friendlyError(i.error)}`).join('\n'))
 }catch(e){emit('error',friendlyError(e))}
 finally{working.value=false;emit('busy',false);emit('changed')}
}
function confirm(){const action=pending.value;if(action)perform(action.kind,action.paths,action.target)}
async function paste(){
 if(props.search||!props.directory||props.running||working.value)return
 const target=props.directory;close(true);working.value=true;emit('busy',true)
 try{
  const result=await api<OperationResult>('PasteFileClipboard',target)
  const successful=result.items.filter(i=>!i.error),failed=result.items.filter(i=>i.error)
  const moved=successful.filter(item=>item.changed)
  if(moved.length)forgetMoved(moved.map(item=>item.source))
  if(successful.length)emit('notice',`已粘贴 ${successful.length} 个项目`)
  if(failed.length)emit('error',failed.map(i=>`${base(i.source)}：${friendlyError(i.error)}`).join('\n'))
 }catch(e){emit('error',friendlyError(e))}
 finally{await refreshClipboard();working.value=false;emit('busy',false);emit('changed')}
}
</script>

<template>
 <Teleport to="body">
  <div v-if="shown" ref="menu" class="file-context-menu" :style="position" role="menu" aria-label="文件操作" @keydown="keydown" @pointerover="menuHover" @contextmenu.prevent>
   <div class="context-caption">{{background?'当前目录':contextEntries?'当前项目':`已选 ${actionEntries.length} 个项目`}}</div>
   <template v-if="background">
    <button role="menuitem" @click="close(true);emit('newFolder')">新建文件夹</button>
    <button role="menuitem" :disabled="loading" @click="newText">新建文本文件</button>
    <div class="context-separator" role="separator"></div>
    <button role="menuitem" @click="close(true);emit('info')">查看简介</button>
    <button role="menuitem" @click="close(true);emit('copyPath',directory)">复制路径</button>
    <div class="context-separator" role="separator"></div>
    <button role="menuitem" disabled>复制</button>
    <button role="menuitem" disabled>移动</button>
    <button role="menuitem" :disabled="!clipboard.length||!directory||working||loading" @click="paste">粘贴</button>
   </template>
   <template v-else>
   <template v-if="actionEntries.length">
    <button v-if="actionEntries.length===1&&actionEntries[0]!.dir&&!actionEntries[0]!.link" role="menuitem" @click="openSelected">进入</button>
    <button v-if="singleFile&&large" role="menuitem" @click="close(true);emit('navigate',actionEntries[0]!.path)">打开</button>
    <button v-if="singleFile&&!search" ref="openWithButton" role="menuitem" aria-haspopup="menu" :aria-expanded="openWithShown" aria-controls="file-open-with" :disabled="loading||opening" @pointerenter="showOpenWith()" @click="showOpenWith(true)">打开<ArrowRight class="context-submenu-arrow"/></button>
    <button v-if="(isWindows||isMac)&&actionEntries.length===1" role="menuitem" @click="openContainingDirectory">[系统]打开文件所在目录</button>
    <button v-if="(isMac||large&&isWindows)&&actionEntries.length===1" role="menuitem" @click="revealInFinder">{{isMac?'在访达中查看':'在资源管理器中查看'}}</button>
    <button v-if="!search" role="menuitem" @click="close(true);emit('info')">显示简介</button>
    <button v-if="search&&actionEntries.length===1" role="menuitem" @click="close(true);emit('locate',actionEntries[0]!)">在文件浏览窗口定位</button>
    <button role="menuitem" @click="close(true);emit('copyPath',actionEntries.map(entry=>entry.path).join('\n'))">复制路径</button>
    <div class="context-separator" role="separator"></div>
    <button role="menuitem" @click="copy">复制</button>
    <button role="menuitem" @click="copyEntries(actionEntries,true)">剪切</button>
   </template>
   <button v-if="!search&&clipboard.length" role="menuitem" :disabled="!directory" @click="paste">粘贴<span class="context-hint">到当前目录 · {{clipboard.length}} 项</span></button>
   <template v-if="actionEntries.length">
    <div class="context-separator" role="separator"></div>
    <button v-if="!search&&actionEntries.length>1" role="menuitem" :disabled="!directory||working||actionEntries.some(entry=>entry.link)" @click="groupSelected" :title="`用所选项目新建文件夹（${actionEntries.length}个项目）`"><Plus/><span class="context-label">用所选项目新建文件夹（{{actionEntries.length}}个项目）</span></button>
    <button v-if="!search" role="menuitem" @click="prepare('move')">移动<span class="context-hint">选择目标目录…</span></button>
    <button v-if="!search" role="menuitem" @click="rename">重命名<span class="context-hint">{{actionEntries.length>1?'批量配置…':'输入名称…'}}</span></button>
    <button class="danger-action" role="menuitem" @click="prepare('delete')">删除</button>
   </template>
   </template>
   <div class="context-separator" role="separator"></div>
   <button role="menuitem" :disabled="!background||!directory||running||loading" @click="refresh">刷新</button>
  </div>
  <div v-if="shown&&openWithShown" id="file-open-with" ref="openWithMenu" class="file-context-menu file-open-with-menu" :style="openWithPosition" role="menu" aria-label="打开方式" @keydown="keydown" @contextmenu.prevent>
   <button v-if="editorAvailable" role="menuitem" @click="openWith('editor')"><EditPen/>内置文本编辑器</button>
   <button role="menuitem" @click="openWith('system')">系统默认应用</button>
  </div>
 </Teleport>
 <MoveDirectoryPicker ref="directoryPicker" @select="selectMoveTarget"/>
 <RenameDialog ref="renameDialog" :running="running" @busy="working=$event;emit('busy',$event)" @complete="renamed"/>
 <TextEditor ref="textEditor" :running="running" @busy="working=$event;emit('busy',$event)" @saved="textSaved"/>
 <dialog v-scrollbars ref="dialog" class="confirm-dialog" @close="pending=null">
  <template v-if="pending">
   <div class="dialog-icon"><Delete v-if="pending.kind==='delete'"/><FolderOpened v-else/></div>
   <h2>{{pending.kind==='delete'?'删除所选项目？':'移动所选项目？'}}</h2>
   <p v-if="pending.kind==='delete'">将 {{pending.paths.length}} 个项目移入系统废纸篓或回收站。</p>
   <p v-else>将 {{pending.paths.length}} 个项目移动到以下目录。同名项目自动加序号，不覆盖现有内容。</p>
   <div v-if="pending.target" class="confirm-target">{{pending.target}}</div>
   <ul v-scrollbars class="operation-paths"><li v-for="p in pending.paths" :key="p" :title="p">{{p}}</li></ul>
   <div class="dialog-actions"><button class="button" @click="dialog?.close()">取消</button><button :class="['button',pending.kind==='delete'?'danger-button':'primary']" :disabled="running||working" @click="confirm">{{pending.kind==='delete'?'确认删除':'确认移动'}}</button></div>
  </template>
 </dialog>
</template>
