<script setup lang="ts">
import { friendlyError } from '../errors'
import { vScrollbars } from '../scrollbars'
import { computed,nextTick,onUnmounted,ref,useId } from 'vue'
import { ArrowLeft,ArrowRight,ArrowUp,Check,Close,EditPen,FolderOpened,House,Loading,Monitor,Warning } from '@element-plus/icons-vue'
import FileIcon from './FileIcon.vue'
import DiskOverview from './DiskOverview.vue'
import { api } from '../api'
import type { DiskDetails,DiskLocation,DiskState } from '../local-disks'
import { base,parent,pathBreadcrumbs,pathKey as key,size } from '../format'
import type { Entry,SidebarFavorite,SidebarState } from '../types'

const props=withDefaults(defineProps<{purpose?:'move'|'favorite'|'browse'|'create'|'select';mode?:'directory'|'file';multiple?:boolean}>(),{purpose:'move',mode:'directory',multiple:false})
const titleId=useId()
const emit=defineEmits<{select:[target:string,sources:string[]];'select-many':[targets:string[]]}>()
const picked=ref<string[]>([])
function togglePicked(path:string){const index=picked.value.findIndex(item=>key(item)===key(path));if(index>=0)picked.value.splice(index,1);else picked.value.push(path)}
type Column={path:string;entries:Entry[]}
type Visit={columns:Column[];current:string;selected:string;computer:boolean}
const dialog=ref<HTMLDialogElement>(),viewport=ref<HTMLElement>(),pathBar=ref<HTMLElement>(),addressInput=ref<HTMLInputElement>(),editButton=ref<HTMLButtonElement>()
const current=ref(''),pathInput=ref(''),selected=ref(''),sources=ref<string[]>([]),columns=ref<Column[]>([])
const locations=ref<{name:string;path:string}[]>([]),favorites=ref<SidebarFavorite[]>([]),favoritesLoading=ref(false),favoritesError=ref('')
const showHidden=ref(false),loading=ref(false),error=ref(''),editing=ref(false),dragging=ref(false)
const platform=ref(''),atComputer=ref(false),disks=ref<DiskLocation[]>([]),diskDetails=ref<Record<string,DiskState>>({}),disksLoading=ref(false),disksError=ref('')
const canShowComputer=computed(()=>platform.value==='windows'||platform.value==='darwin')
const atDiskRoot=computed(()=>canShowComputer.value&&(platform.value==='windows'?/^[a-z]:[\\/]$/i.test(current.value):current.value==='/'||disks.value.some(disk=>key(disk.path)===key(current.value))))
const canGoUp=computed(()=>!atComputer.value&&!!current.value&&(atDiskRoot.value||key(current.value)!==key(filesystemRoot.value)))
const history=ref<Visit[]>([]),historyIndex=ref(-1)
let revision=0,session=0,favoritesRevision=0,diskRevision=0,suppressClick=false,suppressionTimer:ReturnType<typeof setTimeout>|undefined
let drag:{id:number;x:number;y:number;left:number;active:boolean}|undefined
const fileMode=computed(()=>props.mode==='file')
const title=computed(()=>fileMode.value?'选择文件':props.purpose==='favorite'?'收藏目录':props.purpose==='browse'?'打开目录':props.purpose==='create'?'选择创建位置':props.purpose==='select'?'选择目录':'选择移动目标')
const confirmLabel=computed(()=>props.multiple?`添加 ${picked.value.length} 个目录`:fileMode.value?'选择此文件':props.purpose==='favorite'?'固定到侧边栏':props.purpose==='browse'?'打开此目录':'选择此目录')
const breadcrumbs=computed(()=>pathBreadcrumbs(current.value))
const filesystemRoot=computed(()=>breadcrumbs.value[0]?.path||'/')
const target=computed(()=>fileMode.value?selected.value:current.value)
const dirty=computed(()=>editing.value&&pathInput.value.trim()!==current.value)
function withinSource(p:string){const candidate=key(p);return sources.value.some(source=>{const sourceKey=key(source);return candidate===sourceKey||candidate.startsWith(sourceKey==='/'?'/':sourceKey+'/')})}
const targetIssue=computed(()=>{
 if(!target.value)return ''
 if(withinSource(target.value))return '不能选择来源目录或其子目录'
 if(sources.value.some(source=>key(parent(source))===key(target.value)))return '有项目已在此目录，请选择其他目标'
 return ''
})
const canSelect=computed(()=>!atComputer.value&&(props.multiple?picked.value.length>0:!!target.value&&!targetIssue.value)&&!loading.value&&!error.value&&!dirty.value)
function visibleEntries(column:Column){return column.entries.filter(e=>!e.link&&(fileMode.value||e.dir)&&(showHidden.value||!e.name.startsWith('.')))}
function isSelected(entry:Entry,index:number){return entry.dir?key(columns.value[index+1]?.path||'')===key(entry.path)||!fileMode.value&&key(current.value)===key(entry.path):key(selected.value)===key(entry.path)}
function remember(){
 history.value=history.value.slice(0,historyIndex.value+1)
 history.value.push({columns:columns.value.map(column=>({...column})),current:current.value,selected:selected.value,computer:atComputer.value})
 historyIndex.value=history.value.length-1
}
async function reveal(){
 await nextTick()
 if(viewport.value)viewport.value.scrollLeft=viewport.value.scrollWidth
 if(pathBar.value)pathBar.value.scrollLeft=pathBar.value.scrollWidth
}
async function navigate(to:string,{index,visit,fromAddress=false}:{index?:number;visit?:Visit;fromAddress?:boolean}={}){
 if(!to.trim())return false
 const id=++revision;loading.value=true;error.value=''
 try{
  const entry=await api<Entry>('EntryInfo',to.trim())
  if(id!==revision||!dialog.value?.open)return false
  if(entry.link)throw new Error('不能选择链接，请选择实际文件或目录')
  if(!entry.dir&&!fileMode.value)throw new Error('请输入目录路径，不能跳转到文件')
  const directory=entry.dir?entry.path:parent(entry.path)
  const data=await api<Entry[]>('List',directory)
  if(id!==revision||!dialog.value?.open)return false
  if(!entry.dir&&!data.some(item=>!item.dir&&!item.link&&key(item.path)===key(entry.path)))throw new Error('文件不存在，请重新选择')
  let trail:Column[]
  if(visit){
   trail=visit.columns.map(column=>({...column}));trail[trail.length-1]={path:directory,entries:data}
  }else{
   const existing=columns.value.findIndex(column=>key(column.path)===key(directory))
   if(index!==undefined)trail=[...columns.value.slice(0,index+1),{path:directory,entries:data}]
   else if(existing>=0)trail=[...columns.value.slice(0,existing),{path:directory,entries:data}]
   else{
    trail=[{path:directory,entries:data}]
    const ancestor=parent(directory)
    if(key(ancestor)!==key(directory)&&key(directory)!==key(pathBreadcrumbs(directory)[0]?.path||'/')){
     // A readable target remains usable when its parent cannot be listed.
     try{const entries=await api<Entry[]>('List',ancestor);trail.unshift({path:ancestor,entries})}catch{}
    }
   }
  }
  if(id!==revision||!dialog.value?.open)return false
  atComputer.value=false;columns.value=trail.slice(-10);current.value=directory;pathInput.value=directory
  selected.value=entry.dir?(visit?.selected&&data.some(item=>!item.dir&&!item.link&&key(item.path)===key(visit.selected))?visit.selected:''):entry.path
  editing.value=false
  if(!visit)remember()
  await reveal()
  if(id!==revision)return false
  if(dialog.value&&!dialog.value.contains(document.activeElement))viewport.value?.focus({preventScroll:true})
  return true
 }catch(e){
  if(id===revision){error.value=friendlyError(e,fileMode.value?'item':'folder');if(fromAddress){await nextTick();addressInput.value?.focus({preventScroll:true})}}
  return false
 }finally{if(id===revision)loading.value=false}
}
async function goHistory(delta:number){
 const index=historyIndex.value+delta,visit=history.value[index]
 if(!visit)return
 if(visit.computer){showComputer(false);historyIndex.value=index}
 else if(await navigate(visit.current,{visit}))historyIndex.value=index
}
function goUp(){if(atDiskRoot.value)showComputer();else if(canGoUp.value)void navigate(parent(current.value))}
function showComputer(rememberVisit=true){
 if(!canShowComputer.value)return
 revision++;loading.value=false;error.value='';editing.value=false;endDrag()
 atComputer.value=true;current.value='';selected.value='';pathInput.value='';columns.value=[]
 if(rememberVisit)remember()
 void loadDisks(true)
}
async function loadDisks(withDetails=false){
 if(!canShowComputer.value||!dialog.value?.open)return
 const id=++diskRevision,activeSession=session
 const active=()=>id===diskRevision&&activeSession===session&&!!dialog.value?.open
 disksLoading.value=true;disksError.value=''
 try{
  const data=await api<DiskLocation[]>('LocalDisks')
  if(!active())return
  disks.value=data
  if(withDetails){
   diskDetails.value=Object.fromEntries(data.map(disk=>[disk.path,{status:'loading'}]))
   let next=0
   async function worker(){
    while(active()&&next<data.length){
     const disk=data[next++]!;let timer:ReturnType<typeof setTimeout>|undefined
     try{
      const details=await Promise.race([api<DiskDetails>('LocalDisk',disk.path),new Promise<never>((_,reject)=>{timer=setTimeout(()=>reject(new Error('读取容量超时')),8000)})])
      if(active())diskDetails.value[disk.path]={status:'ready',data:details}
     }catch{if(active())diskDetails.value[disk.path]={status:'error'}}
     finally{clearTimeout(timer)}
    }
   }
   void Promise.all(Array.from({length:Math.min(4,data.length)},worker))
  }
 }catch(e){if(active())disksError.value='无法读取本地磁盘：'+friendlyError(e)}
 finally{if(active())disksLoading.value=false}
}
async function selectEntry(entry:Entry,index:number){
 if(withinSource(entry.path)||!entry.dir&&!fileMode.value)return
 await navigate(entry.path,entry.dir?{index}:{})
}
async function editPath(){
 if(!editing.value){pathInput.value=current.value||pathInput.value;editing.value=true;error.value=''}
 await nextTick();addressInput.value?.focus({preventScroll:true});addressInput.value?.select()
}
function pathChanged(){revision++;loading.value=false;error.value=''}
async function cancelEdit(){
 revision++;loading.value=false;editing.value=false;error.value='';pathInput.value=current.value
 await nextTick();if(pathBar.value)pathBar.value.scrollLeft=pathBar.value.scrollWidth
 editButton.value?.focus({preventScroll:true})
}
async function loadFavorites(){
 const activeSession=session,id=++favoritesRevision;favoritesLoading.value=true;favoritesError.value=''
 try{
  const state=await api<SidebarState|null>('LoadSidebar')
  if(activeSession!==session||id!==favoritesRevision||!dialog.value?.open)return
  const seen=new Set<string>()
  favorites.value=(state?.favorites||[]).filter(favorite=>{
   if(!favorite.dir||!favorite.path?.trim()||seen.has(key(favorite.path)))return false
   seen.add(key(favorite.path));return true
  })
 }catch(e){if(activeSession===session&&id===favoritesRevision)favoritesError.value=friendlyError(e)}
 finally{if(activeSession===session&&id===favoritesRevision)favoritesLoading.value=false}
}
async function open(initial:string,paths:string[]=[]){
 invalidate();const activeSession=session
 picked.value=[];sources.value=[...paths];current.value='';pathInput.value=initial;selected.value='';columns.value=[];locations.value=[];favorites.value=[];favoritesError.value=''
 platform.value='';atComputer.value=false;disks.value=[];diskDetails.value={};disksError.value=''
 showHidden.value=false;history.value=[];historyIndex.value=-1;error.value='';editing.value=false
 await nextTick();if(activeSession!==session)return
 if(!dialog.value?.open)dialog.value?.showModal()
 void navigate(initial)
 void loadFavorites()
 try{
  const info=await api<{locations:{name:string;path:string}[];platform?:string}>('Home')
  if(activeSession===session&&dialog.value?.open){locations.value=info.locations;platform.value=info.platform||'';if(canShowComputer.value)void loadDisks()}
 }catch{}
}
function endDrag(event?:PointerEvent){
 if(!drag||event&&drag.id!==event.pointerId)return
 const previous=drag;drag=undefined;dragging.value=false
 if(viewport.value?.hasPointerCapture(previous.id))viewport.value.releasePointerCapture(previous.id)
 if(previous.active){suppressClick=true;clearTimeout(suppressionTimer);suppressionTimer=setTimeout(()=>{suppressClick=false},0)}
}
function startDrag(event:PointerEvent){
 if(event.button!==0||!event.isPrimary||(event.target as HTMLElement).closest('.os-scrollbar'))return
 const element=viewport.value!,bounds=element.getBoundingClientRect()
 if(event.target===element&&event.clientY>=bounds.bottom-12)return
 drag={id:event.pointerId,x:event.clientX,y:event.clientY,left:element.scrollLeft,active:false}
}
function moveDrag(event:PointerEvent){
 if(!drag||drag.id!==event.pointerId)return
 const dx=event.clientX-drag.x,dy=event.clientY-drag.y
 if(!drag.active){
  if(Math.abs(dy)>8&&Math.abs(dy)>Math.abs(dx)){drag=undefined;return}
  if(Math.abs(dx)<6||Math.abs(dx)<=Math.abs(dy)*1.15)return
  drag.active=true;dragging.value=true;viewport.value?.setPointerCapture(event.pointerId)
 }
 event.preventDefault();if(viewport.value)viewport.value.scrollLeft=drag.left-dx
}
function suppressDragClick(event:MouseEvent){if(suppressClick){event.preventDefault();event.stopImmediatePropagation()}}
function wheel(event:WheelEvent){
 if(!event.ctrlKey&&!event.metaKey&&event.shiftKey&&Math.abs(event.deltaY)>Math.abs(event.deltaX)&&viewport.value){event.preventDefault();viewport.value.scrollLeft+=event.deltaY}
}
function keydown(event:KeyboardEvent){
 if((event.metaKey||event.ctrlKey)&&event.key.toLowerCase()==='l'){event.preventDefault();event.stopPropagation();void editPath();return}
 if(event.key==='Escape'&&editing.value){event.preventDefault();event.stopPropagation();void cancelEdit();return}
 if(event.target!==viewport.value||!['ArrowLeft','ArrowRight','Home','End'].includes(event.key))return
 event.preventDefault()
 const element=viewport.value!,width=element.querySelector('.picker-column')?.getBoundingClientRect().width||240
 if(event.key==='Home')element.scrollLeft=0
 else if(event.key==='End')element.scrollLeft=element.scrollWidth
 else element.scrollLeft+=(event.key==='ArrowLeft'?-1:1)*width
}
function invalidate(){revision++;session++;favoritesRevision++;diskRevision++;loading.value=false;favoritesLoading.value=false;disksLoading.value=false;endDrag();clearTimeout(suppressionTimer);suppressClick=false}
function cancel(){invalidate();dialog.value?.close()}
function choose(){if(!canSelect.value)return;const destination=target.value,paths=[...sources.value],selectedPaths=[...picked.value];cancel();if(props.multiple)emit('select-many',selectedPaths);else emit('select',destination,paths)}
defineExpose({open,cancel})
onUnmounted(invalidate)
</script>

<template>
 <dialog ref="dialog" class="confirm-dialog directory-picker" :aria-labelledby="titleId" @close="!dialog?.open&&invalidate()" @cancel="invalidate" @keydown="keydown">
  <header class="picker-header">
   <h2 :id="titleId">{{title}}</h2>
   <div class="picker-navigation">
    <button type="button" class="icon-button" aria-label="返回上个目录" title="后退" :disabled="loading||historyIndex<=0" @click="goHistory(-1)"><ArrowLeft/></button>
    <button type="button" class="icon-button" aria-label="前往下个目录" title="前进" :disabled="loading||historyIndex>=history.length-1" @click="goHistory(1)"><ArrowRight/></button>
    <span class="picker-nav-divider"></span>
    <button type="button" class="icon-button" aria-label="返回上一级目录" title="上一级" :disabled="loading||!canGoUp" @click="goUp"><ArrowUp/></button>
   </div>
   <div class="picker-address" :class="{editing}">
    <FolderOpened aria-hidden="true"/>
    <form v-if="editing" class="picker-address-form" @submit.prevent="navigate(pathInput,{fromAddress:true})">
     <input ref="addressInput" v-model="pathInput" aria-label="目标选择路径" :aria-invalid="!!error" :placeholder="fileMode?'输入文件或目录路径':'输入目录路径'" autocomplete="off" spellcheck="false" @input="pathChanged"/>
     <button type="submit" class="picker-go" :disabled="loading||!pathInput.trim()" :aria-label="fileMode?'打开输入的路径':'打开输入的目录'">前往</button>
     <button type="button" class="icon-button" aria-label="取消路径编辑" title="取消路径编辑 (Esc)" @click="cancelEdit"><Close/></button>
    </form>
    <template v-else>
     <nav v-scrollbars="'x'" ref="pathBar" class="picker-breadcrumbs" aria-label="目录层级">
      <template v-if="canShowComputer"><button type="button" class="picker-crumb" aria-label="跳转到此电脑" :aria-current="atComputer?'location':undefined" @click="showComputer()">此电脑</button><ArrowRight v-if="breadcrumbs.length" class="picker-separator" aria-hidden="true"/></template>
      <template v-for="(crumb,index) in breadcrumbs" :key="crumb.path"><ArrowRight v-if="index" class="picker-separator" aria-hidden="true"/><button type="button" class="picker-crumb" :title="crumb.path" :aria-label="`跳转到 ${crumb.path}`" :aria-current="key(crumb.path)===key(current)?'location':undefined" @click="navigate(crumb.path)">{{crumb.name}}</button></template>
      <span v-if="!current&&!atComputer" class="muted">{{loading?'正在读取…':'输入路径选择位置'}}</span>
     </nav>
     <button ref="editButton" type="button" class="icon-button" aria-label="编辑路径" title="编辑路径 (⌘/Ctrl+L)" @click="editPath"><EditPen/></button>
    </template>
   </div>
   <button type="button" class="icon-button picker-close" aria-label="关闭目录选择" @click="cancel"><Close/></button>
  </header>
  <div class="picker-body">
   <nav v-scrollbars="'y'" class="picker-locations" aria-label="目录选择常用位置和收藏">
    <section>
     <h3>常用位置</h3>
     <button v-if="canShowComputer" type="button" :class="{active:atComputer}" :aria-current="atComputer?'location':undefined" @click="showComputer()"><Monitor aria-hidden="true"/><span>此电脑</span></button>
     <button v-else type="button" :class="{active:key(current)===key(filesystemRoot)}" @click="navigate(filesystemRoot)"><Monitor aria-hidden="true"/><span>{{filesystemRoot==='/'?'磁盘根目录':filesystemRoot}}</span></button>
     <button v-for="loc in locations" :key="loc.path" type="button" :title="loc.path" :class="{active:key(current)===key(loc.path)}" @click="navigate(loc.path)"><House/><span>{{loc.name}}</span></button>
    </section>
    <section v-if="platform==='windows'" class="picker-disks" aria-label="本地磁盘" :aria-busy="disksLoading">
     <h3>本地磁盘<span v-if="!disksLoading&&!disksError&&disks.length">{{disks.length}}</span></h3>
     <p v-if="disksLoading" class="picker-side-message" role="status">正在读取磁盘…</p>
     <div v-else-if="disksError" class="picker-side-message" role="status">{{disksError}}<button type="button" class="picker-retry" @click="loadDisks(atComputer)">重新读取</button></div>
     <p v-else-if="!disks.length" class="picker-side-message">未发现可用盘符</p>
     <template v-else><button v-for="disk in disks" :key="disk.path" type="button" :title="disk.path" :class="{active:key(current)===key(disk.path)}" :aria-current="key(current)===key(disk.path)?'location':undefined" @click="navigate(disk.path)"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m5 5-3 9v4a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-4l-3-9Z"/><path d="M2 14h20M6 17h.01M9 17h.01"/></svg><span>{{disk.name}}</span></button></template>
    </section>
    <section class="picker-favorites" aria-label="收藏目录">
     <h3>收藏目录<span v-if="favorites.length">{{favorites.length}}</span></h3>
     <p v-if="favoritesLoading" class="picker-side-message" role="status">正在读取收藏…</p>
     <div v-else-if="favoritesError" class="picker-side-message" role="alert">读取收藏失败：{{favoritesError}}<button type="button" class="picker-retry" @click="loadFavorites">重试</button></div>
     <p v-else-if="!favorites.length" class="picker-side-message">暂无收藏目录</p>
     <button v-for="favorite in favorites" :key="favorite.path" type="button" :title="favorite.path" :aria-label="`收藏目录 ${favorite.path}`" :class="{active:key(current)===key(favorite.path)}" @click="navigate(favorite.path)"><FileIcon :name="base(favorite.path)" dir/><span>{{base(favorite.path)}}</span></button>
    </section>
   </nav>
   <section class="picker-content" :aria-busy="loading" :aria-label="fileMode?'可选文件和目录':'可选目录'">
    <div v-if="!atComputer" class="picker-list-heading"><span>{{current?base(current):'目录'}}<small v-if="columns.length">已展开 {{columns.length}} / 10 层</small></span><label class="inline-check"><input v-model="showHidden" type="checkbox"/>显示隐藏{{fileMode?'项目':'目录'}}</label></div>
    <div v-if="error" v-scrollbars="'y'" class="picker-error" role="alert"><Warning/><span>{{error}}</span></div>
    <div v-if="loading" class="picker-loading" role="status"><Loading class="spin"/>正在读取目录…</div>
    <DiskOverview v-if="atComputer" :disks="disks" :details="diskDetails" :loading="disksLoading" :error="disksError" :running="false" :allow-eject="false" :allow-details="false" :empty-label="platform==='darwin'?'未发现可用磁盘':undefined" @navigate="navigate($event)" @refresh="loadDisks(true)"/>
    <div v-else v-scrollbars="'x'" ref="viewport" class="picker-trail" :class="{dragging}" tabindex="0" role="region" aria-label="横向目录列，可按住拖动或使用左右方向键浏览" @pointerdown="startDrag" @pointermove="moveDrag" @pointerup="endDrag" @pointercancel="endDrag" @lostpointercapture="endDrag" @click.capture="suppressDragClick" @wheel="wheel">
     <section v-for="(column,index) in columns" :key="column.path" class="picker-column" :aria-label="`第 ${index+1} 列 ${base(column.path)}`">
      <ul v-scrollbars="'y'" class="picker-folders" :aria-label="column.path">
       <li v-for="entry in visibleEntries(column)" :key="entry.path" :class="{selected:isSelected(entry,index),blocked:withinSource(entry.path)}">
        <input v-if="multiple&&entry.dir" type="checkbox" :checked="picked.some(path=>key(path)===key(entry.path))" :disabled="withinSource(entry.path)" :aria-label="`添加目录 ${entry.name}`" @click.stop @change="togglePicked(entry.path)"/><button type="button" class="picker-folder-choice" :disabled="withinSource(entry.path)" :aria-pressed="isSelected(entry,index)" :aria-label="`选择${entry.dir?'目录':'文件'} ${entry.name}`" :title="entry.path" @click="selectEntry(entry,index)" @keydown.enter.prevent="selectEntry(entry,index)"><FileIcon :name="entry.name" :dir="entry.dir"/><span>{{entry.name}}</span><small v-if="withinSource(entry.path)">来源目录</small><Check v-else-if="key(target)===key(entry.path)" class="picker-check"/></button>
        <button v-if="entry.dir" type="button" class="icon-button" :aria-label="`进入目录 ${entry.name}`" :disabled="withinSource(entry.path)" @click="selectEntry(entry,index)"><ArrowRight/></button>
        <span v-else class="picker-file-size">{{size(entry.size)}}</span>
       </li>
       <li v-if="!visibleEntries(column).length" class="picker-empty"><FolderOpened/><span>{{fileMode?'此目录没有可选文件':'此目录没有子目录'}}</span></li>
      </ul>
     </section>
     <div v-if="!columns.length&&!loading&&!error" class="picker-empty">请选择位置或输入路径</div>
    </div>
    <span class="picker-announcement" role="status" aria-live="polite">{{atComputer?'当前位置 此电脑':current?`当前目录 ${current}，已展开 ${columns.length} 列`:''}}</span>
   </section>
  </div>
  <footer class="picker-footer"><div class="picker-destination"><span v-if="multiple">已选择 {{picked.length}} 个来源目录</span><span v-else>{{fileMode?'目标文件':props.purpose==='favorite'?'收藏目录':props.purpose==='browse'?'打开目录':'目标目录'}}</span><strong v-if="!multiple" :title="target">{{target||(fileMode?'尚未选择文件':'请选择目录')}}</strong><p v-if="targetIssue&&!loading&&!error" class="picker-target-issue">{{targetIssue}}</p></div><div class="dialog-actions"><button type="button" class="button" @click="cancel">取消</button><button type="button" class="button primary" :disabled="!canSelect" @click="choose">{{confirmLabel}}</button></div></footer>
 </dialog>
</template>

<style scoped>
.directory-picker{width:980px;max-width:calc(100vw - 40px);height:548px;max-height:calc(100dvh - 40px);padding:0;overflow:hidden;background:var(--panel);text-align:left;box-shadow:0 8px 28px #27314015}
.directory-picker[open]{display:flex;flex-direction:column}
.picker-header{display:flex;align-items:center;gap:10px;padding:8px 12px;border-bottom:1px solid var(--line);flex-shrink:0;min-height:49px}
.picker-header h2{margin:0;font-size:13px;white-space:nowrap}
.picker-navigation{display:flex;align-items:center;gap:1px;flex-shrink:0}
.directory-picker .icon-button{width:28px;height:28px;flex-shrink:0;border-radius:4px}
.directory-picker .icon-button svg{width:15px;height:15px}
.picker-nav-divider{width:1px;height:18px;background:var(--line);margin:0 4px}
.picker-address{display:flex;align-items:center;gap:5px;min-width:0;flex:1;height:32px;padding:0 4px 0 8px;border:1px solid var(--line);border-radius:5px;background:var(--surface-subtle)}
.picker-address>svg{width:15px;height:15px;color:var(--muted);flex-shrink:0}
.picker-address.editing{border-color:var(--line);background:var(--field-bg)}
.picker-address.editing:has([aria-invalid=true]){border-color:var(--field-error)}
.picker-address .icon-button{width:24px;height:24px}
.picker-address-form{display:flex;align-items:center;gap:4px;flex:1;min-width:0}
.directory-picker .picker-address-form input{flex:1;min-width:0;width:0;height:28px;min-height:0;padding:0 3px;margin:0;border:0;border-radius:0;background:transparent;box-shadow:none;font-size:12px;outline:none}
.picker-address-form input[aria-invalid=true]{color:var(--danger)}
.directory-picker .picker-address-form input:is(:hover,:focus){background:transparent;border:0}
.picker-go{border:0;border-radius:3px;background:var(--subtle-overlay);padding:4px 8px;font-size:11px;white-space:nowrap}
.picker-breadcrumbs{display:flex;align-items:center;gap:2px;flex:1;min-width:0;height:28px;overflow-x:auto;overflow-y:hidden;white-space:nowrap;scroll-padding:3px}
.picker-breadcrumbs>.muted{font-size:11px}
.picker-crumb{flex:0 0 auto;border:0;border-radius:3px;padding:5px;font-size:11px;background:transparent;white-space:nowrap;color:var(--text-secondary)}
.picker-crumb:hover{background:var(--subtle-overlay)}
.picker-crumb[aria-current=location]{font-weight:600;color:var(--text)}
.picker-separator{width:10px;height:10px;flex-shrink:0;color:var(--muted)}
.picker-body{display:grid;grid-template-columns:164px minmax(0,1fr);min-height:0;flex:1}
.picker-locations{padding:12px 8px;background:var(--surface-subtle);border-right:1px solid var(--line);overflow:auto;min-height:0}
.picker-locations section+section{margin-top:18px}
.picker-locations h3{display:flex;align-items:center;justify-content:space-between;font-weight:500;font-size:11px;color:var(--muted);margin:0;padding:0 7px 6px}
.picker-locations h3 span{font-size:10px}
.picker-locations section>button{display:flex;align-items:center;gap:8px;width:100%;min-height:31px;padding:7px;margin-bottom:2px;border:0;border-radius:4px;background:transparent;text-align:left;font-size:12px;color:var(--text-secondary)}
.picker-locations button svg{width:15px;height:15px;flex-shrink:0}
.picker-locations button span{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;min-width:0}
.picker-locations section>button:hover{background:var(--hover)}
.picker-locations section>button.active{background:var(--directory-selected);color:var(--directory-selected-text)}
.directory-picker .picker-side-message{font-size:11px;line-height:1.6;margin:0;padding:5px 7px;color:var(--muted);overflow-wrap:anywhere}
.picker-retry{display:block;border:1px solid var(--line);background:var(--panel);border-radius:4px;padding:3px 8px;margin-top:6px;font-size:11px}
.picker-content{position:relative;min-width:0;min-height:0;display:flex;flex-direction:column;overflow:hidden}
.picker-content :deep(.disk-overview){padding:12px}
.picker-content :deep(.disk-overview-heading){margin-bottom:8px}
.picker-content :deep(.disk-overview-heading h2){margin:0;font-size:13px}
.picker-content :deep(.disk-grid){gap:6px}
.picker-content :deep(.drive-card){gap:10px;padding:10px 8px}
.picker-content :deep(.drive-icon){width:32px;height:32px}
.picker-list-heading{display:flex;align-items:center;justify-content:space-between;gap:8px;min-height:35px;padding:6px 12px;color:var(--muted);font-size:11px;border-bottom:1px solid var(--line);flex-shrink:0}
.picker-list-heading>span{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;min-width:0}
.picker-list-heading small{font-size:10px;margin-left:8px}
.picker-list-heading .inline-check{margin:0;white-space:nowrap;font-size:11px}
.picker-trail{display:flex;overflow-x:auto;overflow-y:hidden;min-height:0;min-width:0;flex:1;cursor:grab;user-select:none;touch-action:pan-y;overscroll-behavior-x:contain}
.picker-trail.dragging,.picker-trail.dragging *{cursor:grabbing!important}
.picker-column{flex:0 0 50%;min-width:230px;display:flex;flex-direction:column;min-height:0;overflow:hidden;border-right:1px solid var(--line)}
.picker-column:last-of-type{border-right:0}
.picker-folders{list-style:none;overflow:auto;padding:6px;margin:0;min-height:0;flex:1}
.picker-folders>li:not(.picker-empty){display:flex;align-items:center;gap:3px;border-radius:4px;margin:1px 0;min-height:33px}
.picker-folders>li:nth-child(even){background:var(--row-stripe)}
.picker-folders>li:not(.blocked):hover{background:var(--hover)}
.picker-folders>li.selected,.picker-folders>li.selected:hover{background:var(--directory-selected);color:var(--directory-selected-text)}
.picker-folders>li.selected .picker-folder-choice{color:inherit}
.picker-folders>li.selected :is(.icon-button,.picker-file-size){color:inherit}
.picker-folders>li.selected>.icon-button:hover{background:var(--subtle-overlay)}
.picker-folders>li>input{margin-left:8px;accent-color:var(--directory-marker)}
.picker-folder-choice{display:flex;align-items:center;gap:8px;height:33px;border:0;background:transparent;text-align:left;padding:0 8px;min-width:0;flex:1;font-size:12px;color:var(--text-secondary)}
.picker-folder-choice svg{width:16px;height:16px;flex-shrink:0}
.picker-folder-choice>span{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.picker-folder-choice small{font-size:10px;color:var(--muted);margin-left:auto;white-space:nowrap}
.picker-folder-choice .picker-check{margin-left:auto;width:14px;height:14px;color:var(--directory-selected-text)}
.picker-folders>li>.icon-button{width:24px;height:26px;margin-right:2px}
.picker-file-size{font-size:10px;color:var(--muted);margin-right:8px;white-space:nowrap}
.picker-empty{display:flex;flex-direction:column;align-items:center;justify-content:center;gap:9px;min-height:100px;padding:24px 10px;color:var(--muted);font-size:11px;text-align:center}
.picker-empty svg{width:17px;height:17px}
.picker-loading{position:absolute;top:38px;right:10px;z-index:1;display:flex;align-items:center;gap:6px;padding:6px 8px;border:1px solid var(--line);border-radius:4px;background:var(--panel);font-size:11px;color:var(--muted)}
.picker-loading svg{width:14px;height:14px}
.picker-error{display:flex;gap:7px;align-items:flex-start;padding:10px 12px;background:var(--danger-bg);color:var(--danger);font-size:11px;overflow-wrap:anywhere;overflow:auto;max-height:90px;flex-shrink:0}
.picker-error svg{width:15px;height:15px;flex-shrink:0}
.picker-footer{display:flex;align-items:center;justify-content:space-between;gap:16px;padding:12px 16px;min-height:68px;border-top:1px solid var(--line);flex-shrink:0;background:var(--panel)}
.picker-destination{min-width:0;flex:1;font-size:10px;color:var(--muted)}
.picker-destination strong{display:block;font-size:11px;line-height:1.6;font-weight:400;color:var(--text-secondary);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;margin-top:3px}
.directory-picker .picker-target-issue{font-size:10px;color:var(--warning);margin:4px 0 0;line-height:1.5}
.picker-footer .dialog-actions{margin:0;flex-shrink:0}.picker-footer .button{height:32px;min-height:32px;min-width:0;padding:5px 14px;border-radius:999px}
.picker-announcement{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%);white-space:nowrap}
:root:not([data-theme="dark"]) .directory-picker{border-color:#DCE2E9}
:root:not([data-theme="dark"]) .picker-header{background:#FFFFFF;border-bottom-color:#E7EAEE}
:root:not([data-theme="dark"]) .picker-address{background:#FFFFFF;border-color:#E3E7EC}
:root:not([data-theme="dark"]) .picker-address>svg{color:#697383}
:root:not([data-theme="dark"]) .picker-address.editing:not(:has([aria-invalid=true])){border-color:#C8CFD8}
:root:not([data-theme="dark"]) .picker-address.editing:has([aria-invalid=true]){border-color:var(--field-error)}
:root:not([data-theme="dark"]) .picker-crumb{color:#4E5967}
:root:not([data-theme="dark"]) .picker-crumb[aria-current=location]{color:#252D38}
:root:not([data-theme="dark"]) .picker-locations{background:#FFFFFF;border-right-color:#E7EAEE}
:root:not([data-theme="dark"]) .picker-locations h3{color:#626B78}
:root:not([data-theme="dark"]) .picker-locations section>button:hover:not(.active){background:#F4F6F8}
@media(max-width:720px){.directory-picker{max-width:calc(100vw - 24px);max-height:calc(100dvh - 24px)}.picker-header{gap:6px;padding:8px}.picker-navigation .icon-button{width:24px}.picker-nav-divider{margin:0 2px}.picker-body{grid-template-columns:140px minmax(0,1fr)}.picker-list-heading small{display:none}.picker-footer{gap:10px;padding:10px 12px}}
@media(max-width:540px){.picker-header{flex-wrap:wrap}.picker-header h2{margin-right:auto}.picker-address{flex-basis:100%;order:3}.picker-body{grid-template-columns:120px minmax(0,1fr)}.picker-locations{padding:10px 5px}.picker-locations section>button{gap:6px;font-size:11px}.picker-list-heading{padding:6px 8px}.picker-list-heading>span{display:none}.picker-list-heading .inline-check{margin-left:auto}.picker-footer{flex-wrap:wrap;gap:8px}.picker-destination{flex-basis:100%}.picker-footer .dialog-actions{margin-left:auto}}
@media(max-height:460px){.picker-footer{min-height:58px;padding-top:8px;padding-bottom:8px}.picker-locations{padding-top:8px}.picker-locations section+section{margin-top:10px}}
</style>
