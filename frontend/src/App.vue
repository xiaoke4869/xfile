<script setup lang="ts">
import { friendlyError } from './errors'
import { recordSystemLog } from './system-log'
import { vScrollbars } from './scrollbars'
import { computed,nextTick,onMounted,onUnmounted,reactive,ref,shallowRef,watch } from 'vue'
import { Folder,FolderOpened,Document,ArrowLeft,ArrowRight,ArrowUp,ArrowDown,Refresh,Search,Plus,Close,Operation,Clock,Check,Warning,Download,House,Monitor,Files,Loading,Setting,Delete,CopyDocument,Switch } from '@element-plus/icons-vue'
import { Call,Clipboard,Events } from '@wailsio/runtime'
import { DragDropProvider,type DragDropManager,type DragStartEvent,type DragEndEvent } from '@dnd-kit/vue'
import { isSortable } from '@dnd-kit/vue/sortable'
import FavoriteRow from './components/FavoriteRow.vue'
import FilePane from './components/FilePane.vue'
import DiskOverview from './components/DiskOverview.vue'
import DiskInformation from './components/DiskInformation.vue'
const diskInformation=ref<InstanceType<typeof DiskInformation>>()
import type {DiskLocation,DiskDetails,DiskState} from './local-disks'
import { createBrowserPane,paneEntries,type BrowserPane } from './browser-pane'
import AppToast from './components/AppToast.vue'
import FileIcon from './components/FileIcon.vue'
import DirectoryCount from './components/DirectoryCount.vue'
import HelpTip from './components/HelpTip.vue'
import FileActions from './components/FileActions.vue'
import MoveDirectoryPicker from './components/MoveDirectoryPicker.vue'
import AppSettings from './components/AppSettings.vue'
import DiskAccessGuide from './components/DiskAccessGuide.vue'
import QuickJump from './components/QuickJump.vue'
import RecentDirectories from './components/RecentDirectories.vue'
import TaskCenter from './components/TaskCenter.vue'
import FileStation from './components/FileStation.vue'
import TaskDetails from './components/TaskDetails.vue'
import TasksView from './components/TasksView.vue'
import './task-history.css'
import { api,native } from './api'
import { useWindowState } from './window-state'
import type { FeatureKind } from './feature-window'
import { useFileDrag } from './file-drag'
import { createGroupFolderMotion } from './group-folder-motion'
import './group-folder-motion.css'
import { base,parent,size,statuses,taskName,taskStatus,extractionTarget,pathKey,pathBreadcrumbs,entryType,type SortField } from './format'
import type { Config,Entry,Plan,Task,TreeNode,Group,Move,SizeTask,SidebarFavorite,SidebarState,FavoriteEntriesResult,SearchIndexTask } from './types'

const view=ref<'files'|'tasks'>('files'),home=ref(''),locations=ref<{name:string;path:string}[]>([])
const isWindows=ref(false),isMac=ref(false),localDisks=ref<DiskLocation[]>([]),localDisksLoading=ref(false),localDisksError=ref('')
const diskAccessGuide=ref<InstanceType<typeof DiskAccessGuide>>()
const canShowComputer=computed(()=>isWindows.value||isMac.value)
const diskDetails=ref<Record<string,DiskState>>({})
const ejectingDisk=ref('')
let diskRevision=0
async function loadLocalDisks(withDetails=false){
 if(!native||!canShowComputer.value||!withDetails&&localDisksLoading.value)return
 const revision=++diskRevision
 localDisksLoading.value=true;localDisksError.value=''
 try{
  const disks=await api<DiskLocation[]>('LocalDisks')
  if(revision!==diskRevision)return
  localDisks.value=disks
  if(withDetails){
   diskDetails.value=Object.fromEntries(disks.map(disk=>[disk.path,{status:'loading'}]))
   let next=0
   async function worker(){
    while(revision===diskRevision&&next<disks.length){
     const disk=disks[next++]!;let timer:ReturnType<typeof setTimeout>|undefined
     try{
      const data=await Promise.race([api<DiskDetails>('LocalDisk',disk.path),new Promise<never>((_,reject)=>{timer=setTimeout(()=>reject(new Error('读取容量超时')),8000)})])
      if(revision===diskRevision)diskDetails.value[disk.path]={status:'ready',data}
     }catch{if(revision===diskRevision)diskDetails.value[disk.path]={status:'error'}}
     finally{clearTimeout(timer)}
    }
   }
   void Promise.all(Array.from({length:Math.min(4,disks.length)},worker))
  }
 }
 catch(error){if(revision===diskRevision)localDisksError.value='无法读取本地磁盘：'+friendlyError(error)}
 finally{if(revision===diskRevision)localDisksLoading.value=false}
}
onUnmounted(()=>{diskRevision++})

let nextPaneId=1
const cachedDirectorySizes=reactive<Record<string,number>>({}),recentSizePaths=new Set<string>()
const panes=ref([createBrowserPane(nextPaneId,'',cachedDirectorySizes)]),activePaneId=ref(nextPaneId)
const activePane=computed(()=>panes.value.find(pane=>pane.id===activePaneId.value)||panes.value[0]!)
const atComputer=computed(()=>activePane.value.location==='computer')
function paneField<K extends keyof BrowserPane>(key:K){return computed({get:()=>activePane.value[key],set:(value:BrowserPane[K])=>{activePane.value[key]=value}})}
const path=paneField('path'),entries=paneField('entries'),selected=paneField('selected'),search=paneField('search'),showHidden=paneField('showHidden'),browserLoading=paneField('browserLoading')
const expandedDirectories=paneField('expandedDirectories'),history=paneField('history'),historyIndex=paneField('historyIndex'),page=paneField('page')
const browserVersion=paneField('browserVersion'),sortField=paneField('sortField'),sortDirection=paneField('sortDirection'),navigationError=paneField('navigationError')
const directorySizes=paneField('directorySizes'),sizeLoading=paneField('sizeLoading'),revealFolder=paneField('revealFolder')
const paneScrolls=new Map<number,HTMLElement>(),selectionScroll=shallowRef<HTMLElement>()
const groupFolderMotion=createGroupFolderMotion()
watch(()=>[view.value,activePaneId.value,...panes.value.flatMap(pane=>[pane.id,pane.path,pane.location,pane.page,pane.search,pane.showHidden,pane.sortField,pane.sortDirection])],groupFolderMotion.cancel,{flush:'sync'})
watch(()=>panes.value.map(pane=>pane.browserVersion),groupFolderMotion.cancelPlayback,{flush:'sync'})
const paneMinWidth=480,paneWidths=ref<Record<number,number>>({}),resizingPane=ref(false)
let paneDrag:{pointerId:number;element:HTMLElement;startX:number;left:number;right:number;leftWidth:number;rightWidth:number}|undefined
function panePair(element:HTMLElement){
 const left=element.previousElementSibling as HTMLElement|null,right=element.nextElementSibling as HTMLElement|null
 if(!left||!right)return
 return {left:Number(left.dataset.paneId),right:Number(right.dataset.paneId),leftWidth:left.getBoundingClientRect().width,rightWidth:right.getBoundingClientRect().width}
}
function rememberPaneWidths(element:HTMLElement){
 paneWidths.value=Object.fromEntries([...element.parentElement!.querySelectorAll<HTMLElement>('.file-panel')].map(panel=>[Number(panel.dataset.paneId),panel.getBoundingClientRect().width]))
}
function setPanePair(pair:{left:number;right:number;leftWidth:number;rightWidth:number},delta:number){
 const width=Math.max(paneMinWidth,Math.min(pair.leftWidth+pair.rightWidth-paneMinWidth,pair.leftWidth+delta))
 paneWidths.value[pair.left]=width;paneWidths.value[pair.right]=pair.leftWidth+pair.rightWidth-width
}
function startPaneResize(event:PointerEvent){
 if(event.button!==0||paneDrag)return
 const element=event.currentTarget as HTMLElement,pair=panePair(element)
 if(!pair)return
 event.preventDefault();cancelFileDrag();rememberPaneWidths(element)
 element.focus({preventScroll:true});element.setPointerCapture(event.pointerId)
 paneDrag={...pair,element,pointerId:event.pointerId,startX:event.clientX};resizingPane.value=true
}
function resizePane(event:PointerEvent){if(paneDrag?.pointerId===event.pointerId)setPanePair(paneDrag,event.clientX-paneDrag.startX)}
function finishPaneResize(event?:Event){
 if(!paneDrag||event instanceof PointerEvent&&event.pointerId!==paneDrag.pointerId)return
 const {element,pointerId}=paneDrag;paneDrag=undefined;resizingPane.value=false
 if(element.hasPointerCapture(pointerId))element.releasePointerCapture(pointerId)
}
function paneResizeKeys(event:KeyboardEvent){
 if(event.key==='Escape'){finishPaneResize();return}
 if(!['ArrowLeft','ArrowRight','Home','End'].includes(event.key))return
 event.preventDefault();cancelFileDrag()
 const element=event.currentTarget as HTMLElement,pair=panePair(element)
 if(!pair)return
 rememberPaneWidths(element)
 setPanePair(pair,event.key==='Home'?-pair.leftWidth:event.key==='End'?pair.rightWidth:event.key==='ArrowLeft'?-16:16)
}
function registerPaneScroll(pane:BrowserPane,element:HTMLElement|undefined){
 if(element)paneScrolls.set(pane.id,element);else paneScrolls.delete(pane.id)
 if(pane.id===activePaneId.value)selectionScroll.value=element
}
function activatePane(pane:BrowserPane){
 if(activePaneId.value===pane.id||!panes.value.includes(pane))return
 cancelFileDrag();resetDirectorySizes(activePane.value);activeMenu.value=''
 activePaneId.value=pane.id;selectionScroll.value=paneScrolls.get(pane.id)
}
async function splitPane(){
 if(panes.value.length>=5)return
 cancelFileDrag();finishPaneResize();paneWidths.value={}
 const source=panes.value[0]!,pane=reactive(createBrowserPane(++nextPaneId,source.path,cachedDirectorySizes))
 panes.value.push(pane);activatePane(pane)
 if(source.location==='computer')await navigate(null,true,false,pane)
 else if(pane.path)await navigate(pane.path,false,false,pane)
 await nextTick()
 if(activePaneId.value===pane.id){
  const panel=document.querySelector<HTMLElement>(`.file-panel[data-pane-id="${pane.id}"]`)
  panel?.scrollIntoView({block:'nearest',inline:'nearest'});panel?.focus({preventScroll:true})
 }
}
function closePane(pane:BrowserPane){
 if(panes.value.length<=1)return
 cancelFileDrag();finishPaneResize();paneWidths.value={};pane.navRevision++
 const next=panes.value.find(other=>other.id!==pane.id)!
 if(activePaneId.value===pane.id)activatePane(next)
 panes.value=panes.value.filter(other=>other.id!==pane.id)
 paneScrolls.delete(pane.id)
 nextTick(()=>document.querySelector<HTMLElement>(`.file-panel[data-pane-id="${activePaneId.value}"]`)?.focus({preventScroll:true}))
}

const favorites=ref<SidebarFavorite[]>([]),favoritePicker=ref<InstanceType<typeof MoveDirectoryPicker>>()
const sidebarReady=ref(false),favoriteBusy=ref(false)
const favoriteDrag=shallowRef<DragDropManager>(),pendingOrder=ref<SidebarFavorite[]>()
const canSortFavorites=computed(()=>sidebarReady.value&&!running.value&&!favoriteBusy.value&&!sidebarHidden.value&&!dragPreview.value&&!resizingSidebar.value&&favorites.value.length>1)
const canCollectFavorite=computed(()=>sidebarReady.value&&!running.value&&!favoriteBusy.value&&!sidebarHidden.value&&!favoriteDrag.value)
let savedSidebar:SidebarState={version:1,width:220,hidden:false,favorites:[]},sidebarWrites=Promise.resolve(true)
function writeSidebar(change:(state:SidebarState)=>SidebarState){
 const write=sidebarWrites.then(async()=>{
  if(!sidebarReady.value)return false
  try{
   const state=change(savedSidebar)
   savedSidebar=native?await api<SidebarState>('SaveSidebar',state):state
   favorites.value=savedSidebar.favorites
   return true
  }catch(e){showToast('保存侧边栏失败：'+friendlyError(e),'error');return false}
 })
 sidebarWrites=write
 return write
}
async function loadSidebar(){
 try{
  const saved=native?await api<SidebarState|null>('LoadSidebar'):null
  if(saved)savedSidebar=saved
  else{
   const legacy:unknown=JSON.parse(localStorage.getItem('xfile.favorites')||'[]')
   const width=Number(localStorage.getItem('xfile.sidebarWidth'))
   setSidebarWidth(Number.isFinite(width)&&width>0?width:220)
   savedSidebar={version:1,width:sidebarWidth.value,hidden:localStorage.getItem('xfile.sidebarHidden')==='true',favorites:Array.isArray(legacy)?legacy.filter((p):p is string=>typeof p==='string'&&!!p.trim()).filter((p,i,all)=>all.findIndex(other=>pathKey(other)===pathKey(p))===i).map(path=>({path,dir:true})):[]}
   favorites.value=savedSidebar.favorites
   // Keep the legacy keys until the independent configuration is safely on disk.
   if(native){
    try{savedSidebar=await api<SidebarState>('SaveSidebar',savedSidebar)}
    catch(e){showToast('保存侧边栏配置失败：'+friendlyError(e),'error');return}
   }
  }
  favorites.value=savedSidebar.favorites;setSidebarWidth(savedSidebar.width);sidebarHidden.value=savedSidebar.hidden;sidebarReady.value=true
  if(native)for(const key of ['xfile.favorites','xfile.sidebarWidth','xfile.sidebarHidden'])try{localStorage.removeItem(key)}catch{}
 }catch(e){showToast('读取侧边栏配置失败：'+friendlyError(e),'error')}
}
const browsePicker=ref<InstanceType<typeof MoveDirectoryPicker>>()
let browsePane:BrowserPane|undefined
const recentDirectories=ref<InstanceType<typeof RecentDirectories>>()
const taskCenter=ref<InstanceType<typeof TaskCenter>>()
const fileStation=ref<InstanceType<typeof FileStation>>(),stationEntries=ref<Entry[]>([])
function collectStation(sources:Entry[]){
 const keys=new Set(stationEntries.value.map(entry=>pathKey(entry.path)))
 const added:Entry[]=[]
 for(const entry of sources){
  const key=pathKey(entry.path)
  if(!entry.link&&!keys.has(key)){keys.add(key);added.push(entry)}
 }
 stationEntries.value=[...stationEntries.value,...added]
 showToast(added.length?`已暂存 ${added.length} 个项目`:'这些项目已在中转站')
}
function removeStation(paths:string[]){
 stationEntries.value=stationEntries.value.filter(entry=>!paths.some(source=>pathKey(entry.path)===pathKey(source)||pathKey(entry.path).startsWith(pathKey(source)+'/')))
}
function unstageStation(entries:Entry[]){
 const paths=new Set(entries.map(entry=>pathKey(entry.path)))
 stationEntries.value=stationEntries.value.filter(entry=>!paths.has(pathKey(entry.path)))
}
async function stationInfo(entries:Entry[]){
 const results=await Promise.allSettled(entries.map(entry=>api<Entry>('EntryInfo',entry.path)))
 const current:Entry[]=[],errors:string[]=[]
 results.forEach((result,index)=>{if(result.status==='fulfilled')current.push(result.value);else errors.push(`${entries[index]!.name}：${friendlyError(result.reason)}`)})
 if(errors.length)showToast(errors.join('\n'),'error')
 if(current.length){infoEntries.value=current;infoDialog.value?.showModal()}
}
const sidebarMin=180,sidebarMax=ref(Math.min(360,Math.max(sidebarMin,window.innerWidth-640))),sidebarWidth=ref(220),sidebarHidden=ref(false),resizingSidebar=ref(false)
const sidebarToggle=ref<HTMLButtonElement>()
let sidebarDrag:{pointerId:number;element:HTMLElement;startX:number;startWidth:number}|undefined
function setSidebarWidth(width:number){sidebarWidth.value=Math.round(Math.max(sidebarMin,Math.min(sidebarMax.value,width)))}
function saveSidebarWidth(){
 const width=sidebarWidth.value,hidden=sidebarHidden.value
 void writeSidebar(state=>({...state,width,hidden}))
}
function fitSidebar(){finishSidebarResize();finishPaneResize();sidebarMax.value=Math.min(360,Math.max(sidebarMin,window.innerWidth-640));if(!sidebarHidden.value)setSidebarWidth(sidebarWidth.value)}
function toggleSidebar(){
 finishSidebarResize();finishPaneResize();cancelFileDrag();activeMenu.value=''
 sidebarHidden.value=!sidebarHidden.value
 if(!sidebarHidden.value)setSidebarWidth(sidebarWidth.value)
 sidebarToggle.value?.focus({preventScroll:true})
 saveSidebarWidth()
}
function startSidebarResize(event:PointerEvent){
 if(event.button!==0||sidebarHidden.value||sidebarDrag)return
 event.preventDefault();cancelFileDrag();finishPaneResize()
 const element=event.currentTarget as HTMLElement
 element.focus({preventScroll:true});element.setPointerCapture(event.pointerId)
 sidebarDrag={pointerId:event.pointerId,element,startX:event.clientX,startWidth:sidebarWidth.value};resizingSidebar.value=true
}
function resizeSidebar(event:PointerEvent){
 if(sidebarDrag?.pointerId!==event.pointerId)return
 const width=sidebarDrag.startWidth+event.clientX-sidebarDrag.startX
 setSidebarWidth(width)
 if(width<sidebarMin-sidebarMin/2)toggleSidebar()
}
function finishSidebarResize(event?:Event){
 if(!sidebarDrag||event instanceof PointerEvent&&event.pointerId!==sidebarDrag.pointerId)return
 const {element,pointerId}=sidebarDrag;sidebarDrag=undefined;resizingSidebar.value=false
 if(element.hasPointerCapture(pointerId))element.releasePointerCapture(pointerId)
 saveSidebarWidth()
}
function sidebarKeys(event:KeyboardEvent){
 if(event.key==='Escape'){finishSidebarResize();return}
 if(!['ArrowLeft','ArrowRight','Home','End'].includes(event.key))return
 event.preventDefault();setSidebarWidth(event.key==='Home'?sidebarMin:event.key==='End'?sidebarMax.value:sidebarWidth.value+(event.key==='ArrowLeft'?-16:16));saveSidebarWidth()
}
function setDirectoryExpanded(directory:string,value:boolean,pane=activePane.value){
 if(value)pane.expandedDirectories[directory]=true
 else{
  const key=pathKey(directory),prefix=key.replace(/\/$/,'')+'/'
  for(const expanded of Object.keys(pane.expandedDirectories))if(pathKey(expanded)===key||pathKey(expanded).startsWith(prefix))delete pane.expandedDirectories[expanded]
 }
}
function pruneExpandedDirectories(directory:string,listing:Entry[],pane=activePane.value){
 const prefix=pathKey(directory).replace(/\/$/,'')+'/'
 const directories=new Set(listing.filter(entry=>entry.dir&&!entry.link).map(entry=>pathKey(entry.path)))
 for(const expanded of Object.keys(pane.expandedDirectories)){
  const key=pathKey(expanded)
  if(key.startsWith(prefix)&&!directories.has(prefix+key.slice(prefix.length).split('/')[0]))delete pane.expandedDirectories[expanded]
 }
}
const task=ref<Task|null>(null),tasks=ref<Task[]>([]),taskVisibleCount=ref(0)
const inspectedMerge=ref<Task|null>(null)
const mergeResultDialog=ref<HTMLDialogElement>()
const centerKind=ref<'sizes'|'operation'|null>(null),centerOperation=ref<Task|null>(null),centerRevision=ref(0)
const toast=ref<InstanceType<typeof AppToast>>()
function showToast(message:string,type:'success'|'error'='success'){toast.value?.show(message,type)}
const sizeTasks=ref<SizeTask[]>([])
const sizeRequests=new Map<string,ReturnType<typeof Call.ByName>>()
const sizeQueue:SizeTask[][]=[]
const sizeDirectories=computed(()=>entries.value.filter(entry=>entry.dir&&!entry.link))
const sizesPending=computed(()=>sizeTasks.value.some(t=>t.status==='running'||t.status==='queued'))
const batchSizeLoading=ref(false)
watch(sizesPending,pending=>{if(!pending)batchSizeLoading.value=false})
const sizeRevision=ref(0)
let sizeWorkerRevision=-1
function beginCenterTask(kind:'sizes'|'operation'){
 centerKind.value=kind;centerOperation.value=null;sizeTasks.value=[];centerRevision.value++
}
// Cancel transient tasks while keeping the shared session cache.
function resetDirectorySizes(pane=activePane.value){
 pane.sizeLoading={}
 if(pane.id!==activePaneId.value)return
 sizeRevision.value++;sizeRequests.forEach(request=>{void request.cancel()});sizeRequests.clear();sizeQueue.length=0
 sizeTasks.value=[];batchSizeLoading.value=false
 if(centerKind.value==='sizes'){centerKind.value=null;centerRevision.value++}
}
async function runSizeQueue(current:number){
 if(sizeWorkerRevision===current)return
 sizeWorkerRevision=current
 while(current===sizeRevision.value&&sizeQueue.length){
  const jobs=sizeQueue.shift()!,job=jobs[0]!
  jobs.forEach(item=>{item.status='running'})
  let off:(()=>void)|undefined
  try{
   const eventName=`directory-count:${crypto.randomUUID()}`
   off=Events.On(eventName,event=>{if(current===sizeRevision.value)Object.assign(job,event.data)})
   const request=jobs.length>1
    ?Call.ByName('main.FileService.MeasureDirectoryTree',job.path,eventName,jobs.slice(1).map(item=>item.path))
    :Call.ByName('main.FileService.MeasureDirectory',job.path,eventName)
   sizeRequests.set(job.path,request)
   type Measurement={bytes:number;files:number;folders:number;error?:string}
   const result=await request as Measurement&{directories?:Record<string,Measurement>}
   if(current!==sizeRevision.value)return
   for(const item of jobs){
    const measured=item===job?result:result.directories?.[item.path]
    if(!measured){item.status='failed';item.error='目录未完成统计';continue}
    item.bytes=measured.bytes;item.files=measured.files;item.folders=measured.folders
    if(measured.error){item.status='failed';item.error=measured.error}
    else{
     cachedDirectorySizes[item.path]=measured.bytes
     recentSizePaths.delete(item.path);recentSizePaths.add(item.path)
     if(recentSizePaths.size>100){
      const oldest=recentSizePaths.values().next().value!
      recentSizePaths.delete(oldest);delete cachedDirectorySizes[oldest]
     }
     item.status='succeeded'
    }
   }
  }catch(e){
   if(current===sizeRevision.value)for(const item of jobs){item.status='failed';item.error=friendlyError(e,'folder')}
  }finally{
   off?.()
   if(current===sizeRevision.value){sizeRequests.delete(job.path);jobs.forEach(item=>{delete sizeLoading.value[item.path]})}
  }
 }
 if(sizeWorkerRevision===current)sizeWorkerRevision=-1
}
function queueDirectorySizes(targets:string[],combine=false){
 const eligible=[...new Set(targets)].filter(target=>!sizeLoading.value[target])
 if(!eligible.length)return
 if(!sizesPending.value)beginCenterTask('sizes')
 const jobs:SizeTask[]=[]
 for(const target of eligible){
  const job=reactive<SizeTask>({path:target,status:'queued',bytes:0,files:0,folders:0,error:''})
  sizeTasks.value.push(job)
  sizeLoading.value[target]=true;jobs.push(job)
 }
 if(combine&&eligible[0]===targets[0])sizeQueue.push(jobs)
 else sizeQueue.push(...jobs.map(job=>[job]))
 void runSizeQueue(sizeRevision.value)
}
function calculateDirectorySize(target:string,descendants:string[]=[]){
 if(running.value||browserLoading.value)return
 if(!native){showToast('请在桌面客户端中计算文件夹大小','error');return}
 queueDirectorySizes([target,...descendants],true)
}
function calculateAllDirectorySizes(){
 if(batchSizeLoading.value||running.value||browserLoading.value)return
 if(!native){showToast('请在桌面客户端中计算文件夹大小','error');return}
 batchSizeLoading.value=true;queueDirectorySizes(sizeDirectories.value.map(entry=>entry.path))
 if(!sizesPending.value)batchSizeLoading.value=false
}
const fileActions=ref<InstanceType<typeof FileActions>>(),fileBusy=ref(false)
async function openFeature(kind:FeatureKind,directory=path.value){
 if(atComputer.value)return
 activeMenu.value=''
 try{await api('OpenFeature',kind,{directory,otherDirectory:panes.value.find(p=>p.id!==activePaneId.value)?.path||'',sources:selected.value.length?selected.value.map(entry=>({path:entry.path,depth:0})):[{path:directory,depth:0}]})}
 catch(e){showToast(friendlyError(e),'error')}
}
function beginTextDirectories(){if(path.value&&!browserLoading.value)void openFeature('directories')}
function beginCompare(){if(path.value&&!browserLoading.value)void openFeature('compare')}
function beginArchive(){if(path.value&&!browserLoading.value)void openFeature('archive')}
function operationStateLabel(t:Task,index:number){
 if(t.operation==='compare_merge'){
  const state=t.states?.[index]?.state
  if(t.status==='needs_review'&&t.unknown===t.total)return '待核对'
  return ({completed:'已完成',not_executed:'未执行',planned:'未执行',cancelled:'已取消',failed:'失败',needs_review:'待核对'} as Record<string,string>)[state||'']||'待核对'
 }
 return t.status==='running'?'等待结果':t.unknown?'待核对':t.items?.[index]?.error?'失败':'已完成'
}
function archiveTaskChanged(t:Task){
 liveOperation.value=t
 if(centerKind.value!=='operation'||centerOperation.value?.id!==t.id)beginCenterTask('operation')
 centerOperation.value=t
 tasks.value=[t,...tasks.value.filter(item=>item.id!==t.id)]
}
const directoriesOnly=computed(()=>selected.value.every(e=>e.dir&&!e.link))
const toolsDisabled=computed(()=>!directoriesOnly.value||(!selected.value.length&&!path.value))
const liveOperation=ref<Task|null>(null)
const {state:windowState}=useWindowState((next,previous)=>{
 if(!next)return
 const current=next.task?.id?next.task:null
 liveOperation.value=current
 if(!current||current.operation)task.value=null
 if(current){
  if(!current.operation)task.value=current
  if(next.running){
   if(centerOperation.value?.id!==current.id){resetDirectorySizes();beginCenterTask('operation')}
   centerOperation.value=current
  }else if(centerOperation.value?.id===current.id)centerOperation.value=current
 }
 if(previous&&next.filesVersion!==previous.filesVersion){void refreshFiles();void loadTasks()}
 if(previous&&next.logsVersion!==previous.logsVersion){
  void loadTasks();inspectedMerge.value=null;mergeResultDialog.value?.close();operationDialog.value?.close()
  if(!next.running){centerOperation.value=null;centerKind.value=null;centerRevision.value++}
 }
})
const rollbackBusy=ref(false)
const running=computed(()=>rollbackBusy.value||!!ejectingDisk.value||fileBusy.value||creatingFolder.value||windowState.value?.running===true||task.value?.status==='running'||liveOperation.value?.status==='running')
const sortOptions:ReadonlyArray<{value:SortField;label:string}>=[{value:'name',label:'名称'},{value:'size',label:'大小'},{value:'type',label:'类型'},{value:'modified',label:'修改日期'}]
const activeMenu=ref(''),toolbarMenus=ref<HTMLElement>()
const folderDialog=ref<HTMLDialogElement>(),folderInput=ref<HTMLInputElement>(),folderName=ref(''),folderError=ref(''),creatingFolder=ref(false)
const infoDialog=ref<HTMLDialogElement>(),infoEntries=ref<Entry[]>([])
const operationDialog=ref<HTMLDialogElement>(),operationTask=ref<Task|null>(null)
const logDeleteDialog=ref<HTMLDialogElement>(),pendingLogDelete=ref<string|null>(null),deletingLogs=ref(false)
const searchDialog=ref<HTMLDialogElement>(),searchInput=ref<HTMLInputElement>()
const jumpDialog=ref<HTMLDialogElement>(),jumpInput=ref<HTMLInputElement>(),jumpPath=ref(''),jumping=ref(false)
function recentPaths(){return recentDirectories.value?.snapshot()||[]}
async function quickNavigate(target:string,signal:AbortSignal){
 const pane=activePane.value,revision=pane.navRevision
 const entry=await api<Entry>('EntryInfo',target)
 if(signal.aborted)return
 if(!entry.dir||entry.link)throw new Error('请选择实际目录，不支持文件或链接')
 if(pane!==activePane.value||revision!==pane.navRevision||running.value)throw new Error('当前状态已变化，请重试')
 const success=await navigate(entry.path,true,true,pane,false,signal)
 if(!success&&!signal.aborted)throw new Error(pane.navigationError||'无法打开目录，请重试')
}
async function openJump(){
 activeMenu.value='';jumpPath.value=path.value||home.value;navigationError.value='';jumpDialog.value?.showModal()
 await nextTick();jumpInput.value?.focus();jumpInput.value?.select()
}
async function jumpDirectory(){
 const target=jumpPath.value.trim();if(!target||jumping.value)return
 jumping.value=true;navigationError.value=''
 try{
  const entry=await api<Entry>('EntryInfo',target)
  if(!entry.dir)throw new Error('请输入目录路径，不能跳转到文件')
  if(await navigate(entry.path))jumpDialog.value?.close()
 }catch(e){navigationError.value=friendlyError(e,'folder')}finally{jumping.value=false}
}
async function openSearch(){
 if(atComputer.value)return
 activeMenu.value='';searchDialog.value?.showModal()
 await nextTick();searchInput.value?.focus();searchInput.value?.select()
}
type SearchLocation={directory:string;select:string}
let searchNavigationReady=false,pendingSearchNavigation=false
async function navigateSearchResult(location?:SearchLocation|null){
 if(!searchNavigationReady&&!location){pendingSearchNavigation=true;return}
 try{
  const target=location||await api<SearchLocation|null>('TakeSearchLocation')
  if(!target)return
  const pane=activePane.value;view.value='files'
  if(!await navigate(target.directory,true,false,pane))return
  if(target.select){const entry=pane.entries.find(item=>pathKey(item.path)===pathKey(target.select));if(!entry){showToast('文件已变化，已进入所在目录。','error');return};if(entry.name.startsWith('.')&&!pane.showHidden){pane.showHidden=true;await nextTick()};pane.selected=[entry];const index=paneEntries(pane).findIndex(item=>item.path===entry.path);pane.page=Math.max(0,Math.floor(index/200));pane.revealFolder=entry.path}
 }catch(error){showToast('无法定位搜索结果：'+friendlyError(error),'error')}
}
const statusPath=computed(()=>selected.value.length===1?selected.value[0].path:path.value)
const breadcrumbs=computed(()=>pathBreadcrumbs(statusPath.value)),pathBar=ref<HTMLElement>()
function breadcrumbIsFolder(index:number){return index<breadcrumbs.value.length-1||selected.value.length!==1||selected.value[0].dir&&!selected.value[0].link}
watch(statusPath,async()=>{await nextTick();if(pathBar.value)pathBar.value.scrollLeft=pathBar.value.scrollWidth})
// Keep one active sort field shared by the header and menu.
function changeSort(field:SortField){
 sortDirection.value=sortField.value===field&&sortDirection.value==='asc'?'desc':'asc';sortField.value=field;page.value=0
}
function dismissMenu(event:PointerEvent){if(!toolbarMenus.value?.contains(event.target as Node))activeMenu.value=''}
function menuKeys(event:KeyboardEvent){
 const group=(event.target as HTMLElement).closest('.toolbar-menu');if(!group)return
 if(event.key==='Escape'){event.preventDefault();activeMenu.value='';group.querySelector<HTMLButtonElement>('.menu-trigger')?.focus();return}
 if(event.key==='Tab'){activeMenu.value='';return}
 if(!['ArrowDown','ArrowUp','Home','End'].includes(event.key))return
 event.preventDefault()
 const buttons=Array.from(group.querySelectorAll<HTMLButtonElement>('.toolbar-menu-popup button:not(:disabled)'))
 const index=buttons.indexOf(document.activeElement as HTMLButtonElement)
 const next=event.key==='Home'?0:event.key==='End'?buttons.length-1:event.key==='ArrowUp'?(index<0?buttons.length-1:(index+buttons.length-1)%buttons.length):(index+1)%buttons.length
 buttons[next]?.focus()
}
async function copyPath(target=statusPath.value){
 if(!target)return
 try{if(native)await Clipboard.SetText(target);else await navigator.clipboard.writeText(target);showToast('已复制路径')}catch(e){recordSystemLog('error','Clipboard.SetText',e);showToast('复制路径失败：'+friendlyError(e),'error')}
}
async function newFolder(){
 if(!path.value||atComputer.value)return
 activeMenu.value='';folderName.value='新建文件夹';folderError.value='';folderDialog.value?.showModal()
 await nextTick();folderInput.value?.select()
}
async function createFolder(){
 if(creatingFolder.value||running.value||!path.value||atComputer.value)return
 creatingFolder.value=true;folderError.value=''
 try{await api<string>('CreateFolder',path.value,folderName.value);folderDialog.value?.close();await refreshFiles();showToast('文件夹已创建')}catch(e){folderError.value=friendlyError(e)}finally{creatingFolder.value=false}
}
async function showInfo(){
 if(atComputer.value)return
 activeMenu.value=''
 try{infoEntries.value=selected.value.length?[...selected.value]:[await api<Entry>('EntryInfo',path.value)];infoDialog.value?.showModal()}catch(e){showToast(friendlyError(e),'error')}
}
function directoryName(to:string){return (isMac.value?localDisks.value.find(disk=>pathKey(disk.path)===pathKey(to))?.name:'')||base(to)||'文件'}
const currentName=computed(()=>atComputer.value?'此电脑':directoryName(path.value))
const visible=computed(()=>paneEntries(activePane.value))
function recordLocation(pane:BrowserPane,to:string|null){
 pane.history=pane.history.slice(0,pane.historyIndex+1);pane.history.push(to);pane.historyIndex=pane.history.length-1
}
function rememberDirectorySort(pane:BrowserPane){
 if(pane.location==='directory'&&pane.path)pane.directorySorts.set(pathKey(pane.path),{field:pane.sortField,direction:pane.sortDirection})
}
function showComputer(record=true,pane=activePane.value,afterEject=false){
 if(!canShowComputer.value||running.value&&!afterEject||!panes.value.includes(pane))return false
 cancelFileDrag();resetDirectorySizes(pane);activeMenu.value=''
 taskCenter.value?.close();fileStation.value?.close();recentDirectories.value?.close();fileActions.value?.close()
 const changed=pane.location!=='computer'
 rememberDirectorySort(pane)
 pane.navRevision++;pane.location='computer';pane.path='';pane.entries=[];pane.selected=[];pane.search='';pane.page=0
 pane.expandedDirectories={};pane.browserVersion++;pane.browserLoading=false;pane.refreshPending=false;pane.navigationError='';pane.revealFolder=''
 if(record&&changed)recordLocation(pane,null)
 view.value='files';if(!afterEject)void loadLocalDisks(true)
 return true
}
async function ejectDiskImage(disk:DiskLocation){
 if(!isMac.value||!disk.diskImage||running.value)return
 ejectingDisk.value=disk.path
 try{
  const removed=await api<string[]>('EjectDiskImage',disk.path)
  const inside=(path:string)=>removed.some(root=>path===root||path.startsWith(root+'/'))
  for(const pane of panes.value){
   if(pane.location==='directory'&&inside(pane.path))showComputer(true,pane,true)
  }
  // Invalidate capacity/enumeration responses captured before the device was removed.
  diskRevision++
  localDisks.value=localDisks.value.filter(item=>!removed.includes(item.path))
  await loadLocalDisks(true)
  showToast(`已推出 ${disk.name}`)
 }catch(error){showToast('推出失败：'+friendlyError(error),'error')}
 finally{ejectingDisk.value=''}
}
function showFiles(){
 view.value='files'
 if(atComputer.value){const previous=activePane.value.history.slice(0,historyIndex.value+1).reverse().find(item=>item!==null);void navigate(previous||home.value)}
}
function isDiskRoot(to:string){
 return canShowComputer.value&&(isWindows.value?/^[a-z]:[\\/]$/i.test(to):to==='/'||localDisks.value.some(disk=>pathKey(disk.path)===pathKey(to)))
}
function canGoUp(to:string){return !!to&&(isDiskRoot(to)||parent(to)!==to)}
function navigateUp(pane=activePane.value){
 if(!pane.path||pane.location==='computer')return
 if(isDiskRoot(pane.path))void navigate(null,true,false,pane)
 else if(parent(pane.path)!==pane.path)void navigate(parent(pane.path),true,true,pane)
}
async function navigate(to:string|null,record=true,remember=record,pane=activePane.value,preserve=false,signal?:AbortSignal){
 if(!panes.value.includes(pane))return false
 if(to===null)return showComputer(record,pane)
 if(!to)return false
 activeMenu.value=''
 const same=pathKey(to)===pathKey(pane.path)
 if(!preserve)groupFolderMotion.cancel()
 if(!same&&pane.id===activePaneId.value)taskCenter.value?.close()
 cancelFileDrag();resetDirectorySizes(pane)
 const id=++pane.navRevision;pane.browserLoading=true;pane.navigationError=''
 function finishNavigation(){
  if(id!==pane.navRevision)return
  pane.browserLoading=false
  if(pane.refreshPending){pane.refreshPending=false;void refreshPane(pane)}
 }
 // Closing a quick jump must free the pane even if a network directory is slow.
 signal?.addEventListener('abort',finishNavigation,{once:true})
 try{
  const data=await api<Entry[]>('List',to)
  if(id!==pane.navRevision||!panes.value.includes(pane)||signal?.aborted)return false
  if(!same){
   rememberDirectorySort(pane)
   const sort=pane.directorySorts.get(pathKey(to))
   pane.sortField=sort?.field||'name';pane.sortDirection=sort?.direction||'asc';pane.expandedDirectories={}
  }
  pruneExpandedDirectories(to,data,pane);pane.entries=data;pane.browserVersion++;pane.location='directory';pane.path=to;pane.revealFolder=''
  if(!preserve||!same){pane.selected=[];pane.page=0;pane.search=''}
  else{
   pane.selected=pane.selected.filter(entry=>data.some(current=>current.path===entry.path))
   pane.page=Math.min(pane.page,Math.max(0,Math.ceil(paneEntries(pane).length/200)-1))
  }
  if(record)recordLocation(pane,to)
  if(remember)recentDirectories.value?.record(to)
  return true
 }catch(e){
  if(!signal?.aborted&&id===pane.navRevision&&panes.value.includes(pane)){
   pane.navigationError=friendlyError(e,'folder')
   if(!jumping.value&&!signal)showToast(pane.navigationError,'error')
  }
  return false
 }finally{
  signal?.removeEventListener('abort',finishNavigation)
  if(!signal?.aborted)finishNavigation()
 }
}
async function chooseBrowse(pane=activePane.value){
 activeMenu.value='';cancelFileDrag();browsePane=pane
 try{await browsePicker.value?.open(pane.path||home.value)}catch(e){showToast(friendlyError(e),'error')}
}
async function browseSelected(to:string){
 const pane=browsePane;browsePane=undefined
 if(pane&&panes.value.includes(pane))await navigate(to,true,true,pane)
}
function cancelFavoriteSort(){
 favoriteDrag.value?.actions.stop({canceled:true})
}
function startFavoriteSort(_:DragStartEvent,manager:DragDropManager){
 favoriteDrag.value=manager
 window.addEventListener('blur',cancelFavoriteSort)
}
watch(canSortFavorites,enabled=>{if(!enabled)cancelFavoriteSort()})
onUnmounted(()=>window.removeEventListener('blur',cancelFavoriteSort))
async function finishFavoriteSort(event:DragEndEvent){
 window.removeEventListener('blur',cancelFavoriteSort)
 favoriteDrag.value=undefined
 const {source,target}=event.operation
 if(event.canceled||!isSortable(source)||source.initialIndex===source.index)return
 const from=source.initialIndex,to=source.index
 const moving=favorites.value[from],anchor=favorites.value[to]
 // dnd kit has already repositioned the row. Keep Vue in sync even if saving fails.
 const preview=favorites.value.slice()
 if(!moving||!anchor||moving.path!==source.id)return
 preview.splice(from,1)
 preview.splice(to,0,moving)
 pendingOrder.value=preview
 if(!target||!canSortFavorites.value){
  await nextTick()
  pendingOrder.value=undefined
  return
 }
 favoriteBusy.value=true
 try{
  await writeSidebar(state=>{
   const next=state.favorites.slice()
   const start=next.findIndex(item=>item.path===moving.path)
   const end=next.findIndex(item=>item.path===anchor.path)
   if(start<0||end<0)return state
   const [item]=next.splice(start,1)
   next.splice(end,0,item!)
   return {...state,favorites:next}
  })
 }finally{pendingOrder.value=undefined;favoriteBusy.value=false}
}
async function chooseFavorite(){try{await favoritePicker.value?.open(path.value||home.value)}catch(e){showToast(friendlyError(e),'error')}}
async function collectFavorites(paths:string[]){
 if(!canCollectFavorite.value||!paths.length)return false
 favoriteBusy.value=true
 try{
  const result=await api<FavoriteEntriesResult>('FavoriteEntries',paths)
  let added=0
  const saved=!result.entries.length||await writeSidebar(state=>{
   const keys=new Set([...locations.value.map(loc=>pathKey(loc.path)),...state.favorites.map(favorite=>pathKey(favorite.path))])
   const next=[...state.favorites]
   for(const entry of result.entries)if(!keys.has(pathKey(entry.path))){keys.add(pathKey(entry.path));next.push({path:entry.path,dir:entry.dir});added++}
   return {...state,favorites:next}
  })
  if(!saved)return false
  const message=result.entries.length?(added?`已收藏 ${added} 个项目`:'这些项目已在侧边栏'):''
  showToast([message,...result.issues.map(issue=>`${base(issue.path)}：${friendlyError(issue.error)}`)].filter(Boolean).join('\n'),result.issues.length?'error':undefined)
  return result.entries.length>0
 }catch(e){showToast('收藏失败：'+friendlyError(e),'error');return false}finally{favoriteBusy.value=false}
}
async function pinFavorite(target:string){if(await collectFavorites([target])){view.value='files';await navigate(target)}}
function unpinFavorite(target:string){void writeSidebar(state=>({...state,favorites:state.favorites.filter(favorite=>pathKey(favorite.path)!==pathKey(target))}))}
async function openFavorite(favorite:SidebarFavorite){
 if(running.value||favoriteBusy.value||!favorite.dir&&browserLoading.value)return
 favoriteBusy.value=true
 try{
  const result=await api<FavoriteEntriesResult>('FavoriteEntries',[favorite.path])
  const entry=result.entries[0]
  if(!entry)throw new Error(result.issues[0]?.error||'收藏目标不存在')
  view.value='files';await nextTick()
  if(entry.dir)await navigate(entry.path)
  else await fileActions.value?.openEntry(entry)
 }catch(e){showToast('无法打开收藏：'+friendlyError(e),'error')}finally{favoriteBusy.value=false}
}
async function goHistory(n:number,pane=activePane.value){
 const next=pane.historyIndex+n
 if(next<0||next>=pane.history.length||pane.browserLoading)return
 if(await navigate(pane.history[next]!,false,true,pane))pane.historyIndex=next
}
function fileContext(event:MouseEvent,entry?:Entry){
 if(running.value||atComputer.value)return
 if(entry?.link)return
 if(!entry)selected.value=[]
 const target=entry&&!selected.value.some(e=>e.path===entry.path)?[entry]:undefined
 fileActions.value?.open(event,!entry,target)
}
async function refreshPane(pane:BrowserPane){
 if(!panes.value.includes(pane))return
 if(pane.location==='computer'){await loadLocalDisks(true);return}
 if(pane.browserLoading){pane.refreshPending=true;return}
 if(pane.path)await navigate(pane.path,false,false,pane,true)
}
async function refreshCurrentFiles(){await refreshPane(activePane.value);await loadTasks()}
async function refreshFiles(){await Promise.all(panes.value.map(refreshPane));await loadTasks()}
async function groupedFiles(_directory:string,folder:string,successful?:string[]){
 if(!folder||!successful?.length)groupFolderMotion.cancel()
 if(view.value!=='files'){await loadTasks();return}
 const origins=panes.value.map(pane=>({pane,path:pane.path,revision:pane.navRevision}))
 await refreshFiles()
 for(const {pane,path,revision} of origins){
  if(pane.path===path&&pane.navRevision===revision+1&&pathKey(path)===pathKey(_directory))pane.selected=[]
 }
 if(!folder||view.value!=='files')return
 let entry:Entry|undefined
 for(const origin of origins){
  const pane=origin.pane
  if(!panes.value.includes(pane)||pane.path!==origin.path||pane.navRevision!==origin.revision+1)continue
  if(pane.search&&pane.entries.some(item=>pathKey(item.path)===pathKey(folder)||item.dir&&pathKey(folder).startsWith(pathKey(item.path)+'/'))){pane.search='';await nextTick()}
  const listing=paneEntries(pane)
  const index=listing.findIndex(item=>pathKey(item.path)===pathKey(folder)||item.dir&&pathKey(folder).startsWith(pathKey(item.path)+'/'))
  if(index<0)continue
  if(!entry){try{entry=listing[index]!.path===folder?listing[index]!:await api<Entry>('EntryInfo',folder)}catch(error){showToast('无法读取新文件夹：'+friendlyError(error),'error');return}}
  if(!panes.value.includes(pane)||pane.path!==origin.path||pane.navRevision!==origin.revision+1)continue
  pane.page=Math.floor(index/200);pane.selected=[entry];pane.revealFolder=folder
 }
 await nextTick()
 if(view.value==='files'&&successful?.length)groupFolderMotion.play(folder,successful)
}
function beginMerge(mode:'merge'|'extract'='merge'){
 if(!toolsDisabled.value)void openFeature(mode)
}
function beginStructure(){
 if(toolsDisabled.value)return
 if(selected.value.length>1){showToast('导出目录结构时请选择一个目录，或取消选择后导出当前目录','error');return}
 void openFeature('structure',selected.value[0]?.path||path.value)
}
watch(view,()=>{activeMenu.value='';if(view.value!=='files')resetDirectorySizes()})
watch(running,value=>{
 if(!value)return
 for(const pane of panes.value)resetDirectorySizes(pane)
 if(centerKind.value!=='operation'||centerOperation.value&&centerOperation.value.status!=='running')beginCenterTask('operation')
})
async function cancelTask(id= centerOperation.value?.id||''){try{await api('Cancel',id)}catch(e){showToast(friendlyError(e),'error')}}
async function loadTasks(){try{tasks.value=await api<Task[]>('Tasks')}catch(e){showToast(friendlyError(e),'error')}}
async function requestLogDelete(id=''){
 if(running.value||deletingLogs.value)return
 pendingLogDelete.value=id;await nextTick();logDeleteDialog.value?.showModal()
}
async function deleteLogs(){
 const id=pendingLogDelete.value
 if(id===null||running.value||deletingLogs.value)return
 deletingLogs.value=true
 try{
  if(id)await api('DeleteTask',id);else await api('ClearTasks')
  if(task.value&&(!id||task.value.id===id)){task.value=null}
  if(inspectedMerge.value&&(!id||inspectedMerge.value.id===id))inspectedMerge.value=null
  if(liveOperation.value&&(!id||liveOperation.value.id===id))liveOperation.value=null
  if(centerOperation.value&&(!id||centerOperation.value.id===id)){centerOperation.value=null;centerKind.value=null;centerRevision.value++}
  if(operationTask.value&&(!id||operationTask.value.id===id))operationDialog.value?.close()
  logDeleteDialog.value?.close();showToast(id?'记录已删除':'全部记录已清空')
 }catch(e){showToast(friendlyError(e),'error')}
 finally{await loadTasks();deletingLogs.value=false}
}
async function openReports(id:string){try{await api('OpenReports',id)}catch(e){showToast(friendlyError(e),'error')}}
async function exportReports(id:string){try{const p=await api<string>('ExportReports',id);if(p)showToast('报告已导出到 '+p)}catch(e){showToast(friendlyError(e),'error')}}
async function inspectTask(t:Task){
 if(t.operation){try{operationTask.value=await api<Task>('InspectTask',t.id);await nextTick();operationDialog.value?.showModal()}catch(e){showToast(friendlyError(e),'error')};return}
 inspectedMerge.value=t;if(t.status==='recovery_required'){try{inspectedMerge.value=await api<Task>('InspectTask',t.id);await loadTasks()}catch(e){showToast(friendlyError(e),'error')}}
 await nextTick();mergeResultDialog.value?.showModal()
}
async function prepareRecovery(id:string){
 mergeResultDialog.value?.close();taskCenter.value?.close()
 try{await api('OpenRecovery',id)}catch(e){showToast(friendlyError(e),'error')}
}
let externalDragOriginPaneId:number|undefined
function rememberExternalDragOrigin(event:PointerEvent){
 const target=event.target as Element|null
 const pane=target?.closest<HTMLElement>('[data-pane-id]')
 if(!pane||!target?.closest('.file-entry-target')){externalDragOriginPaneId=undefined;return}
 const paneId=Number(pane.dataset.paneId)
 externalDragOriginPaneId=paneId!==activePaneId.value?activePaneId.value:undefined
}
function restoreExternalDragOrigin(){
 const paneId=externalDragOriginPaneId
 externalDragOriginPaneId=undefined
 if(paneId===undefined||!panes.value.some(pane=>pane.id===paneId))return
 activePaneId.value=paneId
 selectionScroll.value=paneScrolls.get(paneId)
}
async function startExternalFileDrag(paths:string[]){
 restoreExternalDragOrigin()
 try{await api('StartExternalFileDrag',paths)}
 catch(error){showToast(friendlyError(error),'error')}
}
const {preview:dragPreview,start:startFileDrag,registerRow:registerDragRow,cancelDrag:cancelFileDrag,startEntries:startStationDrag}=useFileDrag(selected,computed(()=>running.value||browserLoading.value||view.value!=='files'||atComputer.value),selectionScroll,(sources,target)=>fileActions.value?.dropEntries(sources,target),extraDropTarget,()=>[...paneScrolls.values()].filter(element=>!panes.value.find(pane=>pane.id===Number(element.closest<HTMLElement>('[data-pane-id]')?.dataset.paneId))?.browserLoading),{hit:(x,y)=>fileStation.value?.hit(x,y)??false,collect:collectStation},{hit:element=>canCollectFavorite.value&&!!element.closest('#sidebar-favorites'),collect:sources=>{void collectFavorites(sources.map(entry=>entry.path))}},startExternalFileDrag)
function extraDropTarget(element:Element,insideList:boolean){
 const pane=panes.value.find(pane=>pane.id===Number(element.closest<HTMLElement>('[data-pane-id]')?.dataset.paneId))
 const blank=insideList&&pane&&!pane.browserLoading&&!element.closest('.file-entry-target,button,input,select,textarea,a,thead')
 const directory=blank?pane.path:''
 if(!directory)return
 return {entry:{path:directory,name:base(directory),dir:true,link:false,size:0,modified:0},area:'blank' as const}
}
watch(()=>panes.value.map(pane=>[pane.id,pane.page,pane.search,pane.showHidden,pane.browserVersion,pane.sortField,pane.sortDirection]),cancelFileDrag,{flush:'sync'})
watch(view,()=>{cancelFileDrag();finishPaneResize()},{flush:'sync'})
const searchIndexTask=shallowRef<SearchIndexTask>({roots:[],history:[],error:''}),searchIndexError=ref('')
let searchTaskLoading=false,searchTaskPending=false,searchTaskDisposed=false
async function loadSearchIndexTask(){
 if(searchTaskDisposed)return
 if(searchTaskLoading){searchTaskPending=true;return}
 searchTaskLoading=true
 try{
  do{
   searchTaskPending=false
   try{const state=await api<SearchIndexTask>('SearchIndexTask');if(!searchTaskDisposed){searchIndexTask.value=state;searchIndexError.value=''}}
   catch(error){if(!searchTaskDisposed)searchIndexError.value='无法读取文件变动记录：'+friendlyError(error)}
  }while(searchTaskPending&&!searchTaskDisposed)
 }finally{searchTaskLoading=false}
}
let offOperation:(()=>void)|undefined,offFavoriteDrop:(()=>void)|undefined,offClose:(()=>void)|undefined,offSearchLocate:(()=>void)|undefined,offSearchState:(()=>void)|undefined
onMounted(async()=>{
 window.addEventListener('pointerdown',dismissMenu)
 window.addEventListener('pointerdown',rememberExternalDragOrigin,true)
 window.addEventListener('resize',fitSidebar)
 window.addEventListener('blur',finishPaneResize)
 window.addEventListener('blur',finishSidebarResize)
 fitSidebar();await loadSidebar()
 if(!native)return
 offSearchState=Events.On('xfile:search-state',()=>void loadSearchIndexTask())
 void loadSearchIndexTask()
 offSearchLocate=Events.On('xfile:search-locate',()=>void navigateSearchResult())
 offClose=Events.On('xfile:close-blocked',event=>{if(event.data==='main')showToast('操作尚未结束，请等待完成或先取消任务后再关闭。','error')})
 offFavoriteDrop=Events.On('xfile:favorite-drop',event=>{if(Array.isArray(event.data))void collectFavorites(event.data.filter((path):path is string=>typeof path==='string'))})
 offOperation=Events.On('xfile:operation',event=>{
  liveOperation.value=event.data as Task
  if((liveOperation.value.status==='running'||liveOperation.value.rollback?.status==='running')&&centerOperation.value?.id!==liveOperation.value.id){resetDirectorySizes();beginCenterTask('operation');centerOperation.value=liveOperation.value}
  if(centerKind.value==='operation'&&centerOperation.value?.id===liveOperation.value.id)centerOperation.value=liveOperation.value
  tasks.value=[liveOperation.value,...tasks.value.filter(t=>t.id!==liveOperation.value!.id)]
  if(operationTask.value?.id===liveOperation.value.id&&liveOperation.value.status!=='running')void inspectTask(liveOperation.value)
 })
 try{
  const info=await api<{home:string;locations:{name:string;path:string}[];platform?:string;searchLocation?:SearchLocation;showDiskAccessGuide?:boolean}>('Home')
  home.value=info.home;locations.value=info.locations
  isWindows.value=info.platform==='windows';isMac.value=info.platform==='darwin'
  if(isMac.value&&info.showDiskAccessGuide){
   await nextTick()
   await diskAccessGuide.value?.open()
   sidebarToggle.value?.focus({preventScroll:true})
  }
  void loadLocalDisks()
  await navigate(home.value)
  searchNavigationReady=true
  if(info.searchLocation)await navigateSearchResult(info.searchLocation)
  if(pendingSearchNavigation){pendingSearchNavigation=false;await navigateSearchResult()}
  await loadTasks()
 }catch(e){searchNavigationReady=true;showToast(friendlyError(e),'error')}
})
onUnmounted(()=>{searchTaskDisposed=true;offSearchState?.();groupFolderMotion.cancel();finishSidebarResize();finishPaneResize();resetDirectorySizes();offOperation?.();offFavoriteDrop?.();offClose?.();offSearchLocate?.();window.removeEventListener('pointerdown',dismissMenu);window.removeEventListener('pointerdown',rememberExternalDragOrigin,true);window.removeEventListener('resize',fitSidebar);window.removeEventListener('blur',finishPaneResize);window.removeEventListener('blur',finishSidebarResize)})
</script>

<template>
 <AppToast ref="toast"/>
 <DiskAccessGuide v-if="isMac" ref="diskAccessGuide" @error="showToast($event,'error')"/>
 <div class="app-shell" :class="{'tasks-page':view==='tasks','sidebar-hidden':sidebarHidden,'sidebar-resizing':resizingSidebar,'pane-resizing':resizingPane,'file-dragging':dragPreview}" :style="{'--sidebar-width':`${sidebarHidden?0:sidebarWidth}px`}">
  <div class="window-drag-region" aria-hidden="true"></div>
  <aside v-show="!sidebarHidden" id="app-sidebar" class="sidebar" aria-label="侧边栏">
   <div class="sidebar-section">工作空间</div>
   <button v-if="canShowComputer" :class="['nav-item',{active:view==='files'&&atComputer}]" aria-label="此电脑" title="此电脑" :disabled="running" @click="showComputer()"><Monitor/><span class="nav-label">此电脑</span></button>
   <button :class="['nav-item',{active:view==='files'&&!atComputer}]" aria-label="文件浏览" title="文件浏览" :disabled="running" @click="showFiles"><FolderOpened/><span class="nav-label">文件浏览</span></button>
   <button :class="['nav-item',{active:view==='tasks'}]" aria-label="任务与日志" title="任务与日志" @click="view='tasks';loadTasks()"><Clock/><span class="nav-label">任务与日志</span><span v-if="tasks.length" class="nav-count">{{tasks.length}}</span></button>
   <div v-scrollbars="'y'" class="sidebar-shortcuts" :class="{'has-local-disks':isWindows}">
   <section v-if="isWindows" class="sidebar-disks" aria-label="本地磁盘" :aria-busy="localDisksLoading">
    <div class="sidebar-section locations-heading"><span>本地磁盘</span><span v-if="!localDisksLoading&&!localDisksError&&localDisks.length" class="nav-count">{{localDisks.length}}</span></div>
    <p v-if="localDisksLoading" class="sidebar-disk-state" role="status">正在读取磁盘…</p>
    <div v-else-if="localDisksError" class="sidebar-disk-state" role="status"><p class="error-text">{{localDisksError}}</p><button type="button" class="text-button" @click="loadLocalDisks(atComputer)">重新读取</button></div>
    <p v-else-if="!localDisks.length" class="sidebar-disk-state" role="status">未发现可用盘符</p>
    <button v-for="disk in localDisks" v-else :key="disk.path" type="button" :class="['nav-item location disk-location',{active:view==='files'&&pathKey(path)===pathKey(disk.path)}]" :aria-current="view==='files'&&pathKey(path)===pathKey(disk.path)?'location':undefined" :title="disk.path" :disabled="running" @click="view='files';navigate(disk.path)"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m5 5-3 9v4a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-4l-3-9Z"/><path d="M2 14h20M6 17h.01M9 17h.01"/></svg><span class="nav-label ellipsis">{{disk.name}}</span></button>
   </section>
   <section id="sidebar-favorites" class="sidebar-favorites" :class="{collecting:dragPreview?.area==='favorite'}" :data-file-drop-target="canCollectFavorite?'favorites':undefined" aria-label="常用位置与收藏" :aria-busy="favoriteBusy">
   <div class="sidebar-section locations-heading"><span>常用位置</span><button class="icon-button" aria-label="收藏目录" title="收藏目录" :disabled="!sidebarReady||running||favoriteBusy" @click="chooseFavorite"><Plus/></button></div>
   <div v-scrollbars="isWindows?false:undefined" class="sidebar-locations">
    <button v-for="(loc,i) in locations" :key="loc.path" :class="['nav-item location',{active:view==='files'&&pathKey(path)===pathKey(loc.path)}]" :aria-label="loc.name" :title="`${loc.name}：${loc.path}`" @click="view='files';navigate(loc.path)"><House v-if="i===0"/><Monitor v-else-if="loc.name==='桌面'"/><Download v-else-if="loc.name==='下载'"/><Document v-else/><span class="nav-label ellipsis">{{loc.name}}</span></button>
    <DragDropProvider v-if="favorites.length" @dragStart="startFavoriteSort" @dragEnd="finishFavoriteSort">
     <FavoriteRow v-for="(favorite,index) in pendingOrder||favorites" :key="favorite.path" :favorite="favorite" :index="index"
      :active="favorite.dir&&view==='files'&&pathKey(path)===pathKey(favorite.path)" :sortable="canSortFavorites"
      :disabled="running||favoriteBusy||!favorite.dir&&browserLoading" :unpin-disabled="!sidebarReady||favoriteBusy"
      @open="openFavorite(favorite)" @unpin="unpinFavorite(favorite.path)"/>
    </DragDropProvider>
   </div>
   </section>
   </div>
   <div class="sidebar-footer"><AppSettings :is-mac="isMac" @disk-access="diskAccessGuide?.open()" @error="showToast($event,'error')"/></div>
   <div class="sidebar-resizer" role="separator" tabindex="0" aria-label="调整侧边栏宽度" aria-orientation="vertical" aria-controls="app-sidebar" :aria-valuemin="sidebarMin" :aria-valuemax="sidebarMax" :aria-valuenow="sidebarWidth" @pointerdown="startSidebarResize" @pointermove="resizeSidebar" @pointerup="finishSidebarResize" @pointercancel="finishSidebarResize" @lostpointercapture="finishSidebarResize" @keydown="sidebarKeys"></div>
  </aside>
  <main :class="{'browser-preview':!native}">
   <div v-if="!native" class="banner amber-banner">浏览器界面预览 · 本地文件功能请在 XFile 桌面客户端中使用</div>

   <template v-if="view==='files'">
    <header class="toolbar browser-toolbar">
     <button ref="sidebarToggle" type="button" class="icon-button sidebar-toggle" :aria-label="sidebarHidden?'显示侧边栏':'隐藏侧边栏'" :title="sidebarHidden?'显示侧边栏':'隐藏侧边栏'" :aria-expanded="!sidebarHidden" :aria-pressed="!sidebarHidden" aria-controls="app-sidebar" @click="toggleSidebar"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 4h18v16H3ZM9 4v16M5 8h2M5 12h2"/></svg></button>
     <div class="nav-buttons"><button class="icon-button" aria-label="后退" :disabled="historyIndex<=0" @click="goHistory(-1)"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m15 18-6-6 6-6"/></svg></button><button class="icon-button" aria-label="前进" :disabled="historyIndex>=history.length-1" @click="goHistory(1)"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m9 6 6 6-6 6"/></svg></button><button class="icon-button" aria-label="上一级" :disabled="!canGoUp(path)" @click="navigateUp()"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m6 15 6-6 6 6"/></svg></button></div>
     <h1 class="directory-title" :title="path||currentName">{{currentName}}</h1>
     <div class="toolbar-actions">
      <div v-if="!atComputer" ref="toolbarMenus" class="toolbar-menus" @keydown="menuKeys">
       <div v-for="menu in ['文件','功能','操作','查看']" :key="menu" class="toolbar-menu">
        <button class="menu-trigger" aria-haspopup="menu" :aria-expanded="activeMenu===menu" @click="activeMenu=activeMenu===menu?'':menu" @keydown.down.prevent.stop="activeMenu=menu;nextTick(()=>toolbarMenus?.querySelector<HTMLButtonElement>('.toolbar-menu-popup button:not(:disabled)')?.focus())">{{menu}}<ArrowDown/></button>
        <div v-if="activeMenu===menu" class="toolbar-menu-popup" role="menu" :aria-label="menu+'菜单'" @click="($event.target as HTMLElement).closest('button')&&(activeMenu='')">
         <template v-if="menu==='文件'">
          <button role="menuitem" :disabled="!path||running||browserLoading" @click="newFolder"><Plus/>新建文件夹</button>
          <button role="menuitem" :disabled="!path||browserLoading" @click="showInfo"><Document/>显示简介</button>
          <div class="context-separator" role="separator"></div><div class="context-caption">排序方式</div>
          <button v-for="option in sortOptions" :key="option.value" role="menuitemradio" :aria-checked="sortField===option.value" @click="changeSort(option.value)"><Check v-if="sortField===option.value"/><span v-else class="menu-icon-space"></span>{{option.label}}<span v-if="sortField===option.value" class="sort-direction">{{sortDirection==='asc'?'升序':'降序'}}</span></button>
         </template>
         <template v-else-if="menu==='功能'">
          <button role="menuitem" @click="openFeature('search')"><Search/>全局搜索</button>
          <button role="menuitem" @click="openFeature('large')"><Files/>查找大文件</button>
          <div class="context-separator" role="separator"></div>
          <button role="menuitem" :disabled="!path||browserLoading" @click="beginArchive"><Operation/>按属性归档</button>
          <button role="menuitem" :disabled="toolsDisabled" @click="beginMerge()"><Operation/>归并目录</button>
          <button role="menuitem" :disabled="toolsDisabled" @click="beginMerge('extract')"><Files/>递归提取文件</button>
          <div class="context-separator" role="separator"></div>
          <button role="menuitem" :disabled="!path||browserLoading" @click="beginTextDirectories"><FolderOpened/>从文本创建目录</button>
          <button role="menuitem" :disabled="toolsDisabled||selected.length>1" @click="beginStructure"><Document/>导出目录结构</button>
          <div class="context-separator" role="separator"></div>
          <button role="menuitem" :disabled="!path||browserLoading" @click="beginCompare"><Switch/>双目录对比与合并</button>
         </template>
         <button v-else-if="menu==='操作'" role="menuitem" @click="openJump"><ArrowRight/>跳转目录</button>
         <button v-else role="menuitemcheckbox" :aria-checked="showHidden" @click="showHidden=!showHidden"><Check v-if="showHidden"/><span v-else class="menu-icon-space"></span>查看隐藏项目</button>
        </div>
       </div>
      </div>
      <QuickJump :mac="isMac" :favorites="favorites" :recent="recentPaths" :navigate="quickNavigate"
       :disabled="running||browserLoading||favoriteBusy||!!favoriteDrag||!!dragPreview||resizingPane||resizingSidebar"/>
      <button class="icon-button split-button" :class="{active:panes.length>1}" aria-label="分屏" :title="panes.length>=5?'已达到最多 5 屏':'分屏（最多 5 屏）'" :disabled="panes.length>=5" @click="splitPane"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="3" y="4" width="18" height="16" rx="1.5"/><path d="M12 4v16"/></svg></button>
      <button v-if="!atComputer" class="icon-button" aria-label="刷新当前目录" title="刷新当前目录" :disabled="!path||browserLoading" @click="refreshCurrentFiles"><Refresh :class="{spin:browserLoading}"/></button>
      <button v-if="!atComputer" class="icon-button" :class="{'search-active':search}" aria-label="搜索当前目录" :title="search?`搜索：${search}`:'搜索当前目录'" @click="openSearch"><Search/></button>
      <button v-if="search" class="icon-button" aria-label="清除搜索" title="清除搜索" @click="search=''"><Close/></button>
     </div>
    </header>
    <div v-scrollbars="panes.length>1?'x':false" class="browser-content" :class="{'split-content':panes.length>1}">
     <template v-for="(pane,index) in panes" :key="pane.id">
     <div v-if="index>0" class="pane-resizer" role="separator" tabindex="0" :aria-label="`调整分屏 ${index} 和 ${index+1} 宽度`" aria-orientation="vertical" aria-valuemin="0" aria-valuemax="100" :aria-valuenow="Math.round((paneWidths[panes[index-1]!.id]||1)/((paneWidths[panes[index-1]!.id]||1)+(paneWidths[pane.id]||1))*100)" @pointerdown="startPaneResize" @pointermove="resizePane" @pointerup="finishPaneResize" @pointercancel="finishPaneResize" @lostpointercapture="finishPaneResize" @keydown="paneResizeKeys"></div>
     <FilePane :pane="pane" :index="index" :active="pane.id===activePaneId" :multiple="panes.length>1" :can-go-up="canGoUp(pane.path)" :directory-name="directoryName(pane.path)" :style="panes.length>1&&paneWidths[pane.id]?{flex:`${paneWidths[pane.id]} 0 0px`}:undefined" :running="running" :batch-size-loading="pane.id===activePaneId&&batchSizeLoading" :drag-preview="dragPreview"
      @activate="activatePane(pane)" @close="closePane(pane)" @navigate="(to,record=true)=>navigate(to,record,true,pane)" @history="goHistory($event,pane)" @up="navigateUp(pane)" @refresh="refreshPane(pane)" @browse="activatePane(pane);chooseBrowse(pane)"
      @context="fileContext" @open-file="activatePane(pane);fileActions?.openEntry($event)" @error="showToast($event,'error')" @drag-start="startFileDrag" @cancel-drag="cancelFileDrag" @scroll-element="registerPaneScroll(pane,$event)" @row="(entry,element)=>registerDragRow(entry,element,String(pane.id))"
      @expanded="(path,value)=>setDirectoryExpanded(path,value,pane)" @listed="(path,entries)=>pruneExpandedDirectories(path,entries,pane)" @calculate-size="(path,descendants)=>{activatePane(pane);calculateDirectorySize(path,descendants)}" @calculate-all="activatePane(pane);calculateAllDirectorySizes()">
      <template #computer><DiskOverview :empty-label="isMac?'未发现可用磁盘':undefined" :disks="localDisks" :details="diskDetails" :loading="localDisksLoading" :error="localDisksError" :running="running" :ejecting="ejectingDisk" @details="diskInformation?.open($event)" @eject="ejectDiskImage" @navigate="navigate($event,true,true,pane)" @refresh="loadLocalDisks(true)"/></template>
     </FilePane>
     </template>
    </div>

   </template>

   <template v-else-if="view==='tasks'">
    <header class="page-heading tasks-heading task-history-heading"><button ref="sidebarToggle" type="button" class="icon-button sidebar-toggle" :aria-label="sidebarHidden?'显示侧边栏':'隐藏侧边栏'" :title="sidebarHidden?'显示侧边栏':'隐藏侧边栏'" :aria-expanded="!sidebarHidden" :aria-pressed="!sidebarHidden" aria-controls="app-sidebar" @click="toggleSidebar"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 4h18v16H3ZM9 4v16M5 8h2M5 12h2"/></svg></button><h1 class="with-help">任务与日志<HelpTip label="任务与日志说明" text="记录文件操作的执行结果。重命名、批量重命名和移动的新记录可回滚；回滚时原目录不存在则中断。"/></h1><div class="heading-actions"><button class="button" :disabled="!tasks.length||running||deletingLogs" @click="requestLogDelete()"><Delete/><span>清空记录</span></button><button class="button" :disabled="deletingLogs" @click="loadTasks"><Refresh/><span>刷新</span></button></div></header>
    <TasksView :tasks="tasks" :running="running" :deleting="deletingLogs" @refresh="loadTasks" @delete="requestLogDelete" @reports="openReports" @export="exportReports" @inspect="inspectTask" @recovery="prepareRecovery" @browse="view='files'" @busy="rollbackBusy=$event" @error="showToast($event,'error')" @changed="refreshFiles" @filter-count="taskVisibleCount=$event"/>
   </template>

    <footer v-show="view==='files'&&!atComputer||view==='tasks'" class="browser-status">
     <template v-if="view==='files'">
     <nav v-scrollbars="'x'" ref="pathBar" class="path-breadcrumbs" aria-label="目录路径"><ol v-if="breadcrumbs.length"><li v-for="(crumb,index) in breadcrumbs" :key="crumb.path"><ArrowRight v-if="index" class="breadcrumb-separator" aria-hidden="true"/><button class="breadcrumb-button" :title="crumb.path" :aria-label="`${breadcrumbIsFolder(index)?'进入目录':'文件'} ${crumb.path}`" :aria-current="pathKey(crumb.path)===pathKey(path)?'location':undefined" :disabled="!breadcrumbIsFolder(index)" @click="navigate(crumb.path)"><Monitor v-if="index===0" class="breadcrumb-root" aria-hidden="true"/><FileIcon v-else :name="crumb.name" :dir="breadcrumbIsFolder(index)"/><span>{{crumb.name}}</span></button></li></ol><span v-else class="muted">尚未选择目录</span></nav>
     <span class="status-count" role="status" aria-live="polite">{{visible.length}} 个项目</span>
     <button class="icon-button copy-status-path" :disabled="!statusPath" :title="statusPath?`复制路径：${statusPath}`:'复制路径'" aria-label="复制当前路径" @click="copyPath()"><CopyDocument/></button>
     <RecentDirectories ref="recentDirectories" @open="taskCenter?.close();fileStation?.close()" @navigate="navigate($event)" @error="showToast($event,'error')"/>
     </template>
     <template v-else><span class="task-history-count" role="status" aria-live="polite">{{taskVisibleCount}} 条记录<span v-if="taskVisibleCount!==tasks.length"> / 共 {{tasks.length}} 条</span></span><span class="task-history-order">按时间倒序</span><span class="status-spacer"></span></template>
     <TaskCenter ref="taskCenter" animate-count :size-tasks="sizeTasks" :operation="centerOperation" :running="running" :session="centerRevision" :search-index="searchIndexTask" :search-error="searchIndexError" @retry="calculateDirectorySize" @open="recentDirectories?.close();fileStation?.close()" @inspect="inspectTask">
      <TaskDetails animate-count v-if="centerOperation&&!centerOperation.operation" :task="centerOperation" @close="taskCenter?.close()" @cancel="cancelTask" @reports="openReports" @export="exportReports" @recovery="prepareRecovery" @rescan="prepareRecovery(centerOperation.id)"/>

     </TaskCenter>
     <FileStation ref="fileStation" :entries="stationEntries" :running="running||view!=='files'" :drag-preview="dragPreview" @open="taskCenter?.close();recentDirectories?.close();fileActions?.close()" @clear="stationEntries=[]" @copy="fileActions?.copyEntries($event)" @copy-path="copyPath" @move="fileActions?.moveEntries($event)" @remove="unstageStation" @delete="fileActions?.deleteEntries($event)" @info="stationInfo" @drag-start="startStationDrag" @cancel-drag="cancelFileDrag"/>
    </footer>
   <Teleport to="body"><div v-if="dragPreview&&dragPreview.area!=='station'" class="file-drag-preview" :class="{'invalid':!dragPreview.target&&dragPreview.area!=='favorite'}" :style="{left:`min(${dragPreview.x+16}px, calc(100vw - 240px))`,top:`min(${dragPreview.y+18}px, calc(100vh - 48px))`}" aria-hidden="true"><FileIcon :name="dragPreview.sources[0]!.name" :dir="dragPreview.sources[0]!.dir"/><span>{{dragPreview.area==='favorite'?`收藏 ${dragPreview.count} 个项目`:dragPreview.target?(dragPreview.target.dir?`移动 ${dragPreview.count} 个项目`:'合成文件夹'):`${dragPreview.sources.length} 个项目 · 请选择目标`}}</span></div></Teleport>
   <FileActions ref="fileActions" :selected="selected" :directory="path" :running="running" :loading="browserLoading" :active="view==='files'&&!atComputer" :pane-id="activePaneId" :platform="isMac?'darwin':isWindows?'windows':''" @navigate="navigate" @busy="fileBusy=$event" @refresh="refreshCurrentFiles" @changed="refreshFiles" @removed="removeStation" @grouping="groupFolderMotion.capture(paneScrolls.get(activePaneId),$event)" @grouped="groupedFiles" @new-folder="newFolder" @info="showInfo" @copy-path="copyPath" @notice="showToast($event)" @error="showToast($event,'error')"/>
  </main>
  <MoveDirectoryPicker ref="favoritePicker" purpose="favorite" @select="pinFavorite"/>
  <MoveDirectoryPicker ref="browsePicker" purpose="browse" @select="browseSelected"/>
  <dialog v-scrollbars ref="jumpDialog" class="confirm-dialog" aria-labelledby="jump-title" @cancel="jumping&&$event.preventDefault()">
   <form @submit.prevent="jumpDirectory"><h2 id="jump-title">跳转目录</h2><label class="form-label">目录路径<input ref="jumpInput" v-model="jumpPath" aria-label="跳转目录路径" placeholder="输入目录路径" :disabled="jumping" :aria-invalid="!!navigationError" :aria-describedby="navigationError?'jump-error':undefined" required/></label><p v-if="navigationError" id="jump-error" class="error-text" role="alert">{{navigationError}}</p><div class="dialog-actions"><button type="button" class="button" :disabled="jumping" @click="jumpDialog?.close()">取消</button><button type="submit" class="button primary" :disabled="jumping||!jumpPath.trim()">{{jumping?'正在跳转…':'跳转'}}</button></div></form>
  </dialog>
  <dialog v-scrollbars ref="folderDialog" class="confirm-dialog" @close="folderError=''">
   <form @submit.prevent="createFolder"><h2>新建文件夹</h2><label class="form-label">文件夹名称<input ref="folderInput" v-model="folderName" aria-label="文件夹名称" :disabled="creatingFolder" required/></label><p v-if="folderError" class="error-text" role="alert">{{folderError}}</p><div class="dialog-actions"><button type="button" class="button" :disabled="creatingFolder" @click="folderDialog?.close()">取消</button><button class="button primary" :disabled="creatingFolder||!folderName.trim()">{{creatingFolder?'正在创建…':'创建'}}</button></div></form>
  </dialog>
  <dialog v-scrollbars ref="searchDialog" class="confirm-dialog search-dialog" aria-labelledby="search-title"><form @submit.prevent="searchDialog?.close()"><div class="info-heading"><h2 id="search-title">搜索当前目录</h2><button type="button" class="icon-button" aria-label="关闭搜索" @click="searchDialog?.close()"><Close/></button></div><p class="search-scope" :title="path">{{path||'当前目录'}} · 不含子目录</p><label class="dialog-search-field"><Search/><input ref="searchInput" v-model="search" type="search" placeholder="输入文件或文件夹名称" aria-label="搜索文件或文件夹名称"/></label><p role="status" aria-live="polite">{{search?`找到 ${visible.length} 个项目`:'按名称搜索当前目录的文件和文件夹'}}</p><div class="dialog-actions"><button type="button" class="button" :disabled="!search" @click="search='';searchInput?.focus()">清除搜索</button><button type="submit" class="button primary">查看结果</button></div></form></dialog>
  <dialog v-scrollbars ref="logDeleteDialog" class="confirm-dialog" aria-labelledby="log-delete-title" @cancel="deletingLogs&&$event.preventDefault()" @close="pendingLogDelete=null">
   <h2 id="log-delete-title">{{pendingLogDelete===''?'清空全部记录？':'删除这条记录？'}}</h2>
   <p>仅删除日志和报告，不影响已操作的文件。删除后无法再通过这些记录查看详情、回滚操作或恢复任务。</p>
   <div class="dialog-actions"><button class="button" autofocus :disabled="deletingLogs" @click="logDeleteDialog?.close()">取消</button><button class="button danger-button" :disabled="deletingLogs||running" @click="deleteLogs">{{deletingLogs?'正在删除…':pendingLogDelete===''?'清空全部记录':'删除记录'}}</button></div>
  </dialog>
  <dialog v-scrollbars ref="mergeResultDialog" class="confirm-dialog merge-result-dialog" aria-label="归并与提取结果" @close="inspectedMerge=null">
   <TaskDetails v-if="inspectedMerge" :task="inspectedMerge.id===task?.id?task:inspectedMerge" @close="mergeResultDialog?.close()" @cancel="cancelTask(inspectedMerge.id)" @reports="openReports" @export="exportReports" @recovery="prepareRecovery" @rescan="prepareRecovery(inspectedMerge.id)"/>
  </dialog>
  <dialog v-scrollbars ref="operationDialog" class="confirm-dialog operation-dialog" aria-labelledby="operation-title" @close="operationTask=null">
   <template v-if="operationTask">
    <div class="info-heading"><h2 id="operation-title">{{taskName(operationTask)}}结果</h2><button class="icon-button" aria-label="关闭操作结果" @click="operationDialog?.close()"><Close/></button></div>
    <p>{{taskStatus(operationTask)}} · {{operationTask.moved}} / {{operationTask.total}} 个项目已完成</p>
    <p class="operation-time">{{new Date(operationTask.started).toLocaleString('zh-CN')}}</p>
    <p v-if="operationTask.error" class="error-text" role="alert">{{friendlyError(operationTask.error)}}</p>
    <article v-for="(item,index) in operationTask.items" :key="index" class="entry-info operation-item">
     <div class="operation-item-heading"><h3 :title="base(item.source)||base(item.target)">{{base(item.source)||base(item.target)}}</h3><span :class="item.error?'error-text':'muted'">{{operationStateLabel(operationTask,index)}}</span></div>
     <dl><dt>来源</dt><dd><button class="info-path" :title="item.source" @click="copyPath(item.source)">{{item.source||'—'}}</button></dd><dt>目标</dt><dd><button v-if="item.target" class="info-path" :title="item.target" @click="copyPath(item.target)">{{item.target}}</button><span v-else>{{operationTask.operation==='delete'&&!item.error&&!operationTask.unknown?'系统废纸篓或回收站':'—'}}</span></dd><template v-if="item.error"><dt>错误</dt><dd class="error-text">{{friendlyError(item.error)}}</dd></template></dl>
    </article>
    <div class="dialog-actions"><button class="button" @click="openReports(operationTask.id)">打开日志</button><button class="button" @click="exportReports(operationTask.id)">导出报告</button></div>
   </template>
  </dialog>
  <DiskInformation ref="diskInformation"/>
  <dialog v-scrollbars ref="infoDialog" class="confirm-dialog info-dialog" aria-label="显示简介" @close="infoEntries=[]">
   <div class="info-heading"><h2>显示简介</h2><button class="icon-button" aria-label="关闭简介" @click="infoDialog?.close()"><Close/></button></div>
   <article v-if="infoEntries.length>1" class="entry-info"><h3>{{infoEntries.length}} 个项目</h3><dl><dt>大小</dt><dd><DirectoryCount :entries="infoEntries" metric="size"/></dd><dt>文件数量</dt><dd><DirectoryCount :entries="infoEntries"/></dd></dl></article>
   <template v-else><article v-for="entry in infoEntries" :key="entry.path" class="entry-info"><h3><FileIcon :name="entry.name" :dir="entry.dir"/>{{entry.name}}</h3><dl><dt>位置</dt><dd><button class="info-path" title="单击复制路径" @click="copyPath(entry.path)">{{entry.path}}</button></dd><dt>类型</dt><dd>{{entryType(entry)}}</dd><dt>修改日期</dt><dd>{{new Date(entry.modified).toLocaleString('zh-CN')}}</dd><dt>大小</dt><dd><DirectoryCount v-if="entry.dir&&!entry.link" :entries="[entry]" metric="size"/><template v-else>{{size(entry.size)}}</template></dd><template v-if="entry.dir&&!entry.link"><dt>文件数量</dt><dd><DirectoryCount :entries="[entry]"/></dd></template></dl></article></template>
  </dialog>
 </div>
</template>
