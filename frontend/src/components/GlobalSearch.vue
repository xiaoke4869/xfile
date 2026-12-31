<script setup lang="ts">
import {computed,nextTick,onMounted,onUnmounted,ref,shallowRef,watch} from 'vue'
import {Call,Clipboard,Events} from '@wailsio/runtime'
import {Search,Setting,Refresh,Plus,Close,Folder,FolderOpened,ArrowRight,ArrowDown,ArrowUp,CopyDocument,Document,Loading,Filter} from '@element-plus/icons-vue'
import {api} from '../api'
import {friendlyError} from '../errors'
import {base,parent,pathKey} from '../format'
import {vScrollbars} from '../scrollbars'
import LargeSearchBar from './LargeSearchBar.vue'
import AppSelect from './AppSelect.vue'
import FileRows from './FileRows.vue'
import FileActions from './FileActions.vue'
import TaskCenter from './TaskCenter.vue'
import {useMarqueeSelection} from '../marquee-selection'
import {sortSearchEntries} from '../search-results'
import type {Entry,SizeTask} from '../types'
import type {SortField} from '../format'
import MoveDirectoryPicker from './MoveDirectoryPicker.vue'
import SearchScanControls from './SearchScanControls.vue'

interface Root {id:string;path:string;fast:boolean}
interface ScanProgress {path:string;started:number;elapsed:number;directories:number;files:number}
interface ScanRecord extends ScanProgress {id:string;rootID:string;batchID:string;status:string}
interface DirectoryTiming {rootID:string;batchID:string;path:string;elapsed:number}
interface ActivityRow {key:string;path:string;rootID:string;depth:number;group:boolean;expanded?:boolean;record?:ScanRecord;directories:number;files:number;elapsed?:number;status:string}
interface SkipRule {id:string;path:string;enabled:boolean;preset:boolean}
interface SkipConfiguration {paths:string[];overrides:Record<string,boolean>}
interface RootState extends Root {scanning?:ScanProgress|null;volume:string;mode:string;status:string;count:number;issues:{path:string;error:string}[];issueCount:number;updated:number;error:string}
interface IndexState {roots:RootState[];stopped?:boolean;controlError?:string;scanHistory?:ScanRecord[];scanTimings?:DirectoryTiming[];generation:string;suggestions:Root[];fastAvailable:boolean;configError?:string;indexError?:string;skipRules:SkipRule[];skipConfiguration:SkipConfiguration;skipConfigError?:string}
interface Hit {id:string;path:string;name:string;kind:'file'|'directory'|'link';rootID:string;objectID:string;size?:number|null;modified?:number;metadataError?:string}
interface Page {session:string;generation:string;items:Hit[];cursor:string;total:number;complete:boolean;pending:boolean;partial:boolean;error:string}
const props=defineProps<{filesVersion?:number;running?:boolean;large?:boolean;platform?:string}>()
const largeBar=ref<InstanceType<typeof LargeSearchBar>>()
const deleted=new Set<string>()
const emit=defineEmits<{notice:[message:string,type?:'success'|'error']}>()
const state=shallowRef<IndexState>(),items=shallowRef<Hit[]>([]),page=shallowRef<Page>()
const text=ref(''),kind=ref(''),extensions=ref(''),rootID=ref(''),directory=ref(''),hidden=ref(false)
const input=ref<HTMLInputElement>(),settings=ref<HTMLDialogElement>()
const directoryPicker=ref<InstanceType<typeof MoveDirectoryPicker>>()
let pickerFor:'roots'|'skips'='roots'
const draft=ref<Root[]>([]),selected=ref<Entry[]>([]),error=ref(''),settingsError=ref(''),saving=ref(false),choosing=ref(false),starting=ref(false),fetching=ref(false),composing=ref(false),actionBusy=ref(false)
const fileActions=ref<InstanceType<typeof FileActions>>()
const working=ref(false),sortField=ref<SortField>(props.large?'size':'name'),sortDirection=ref<'asc'|'desc'>(props.large?'desc':'asc')
const expanded=ref<Record<string,boolean>>({}),children=shallowRef<Record<string,Entry[]>>({}),childLoading=ref<Record<string,boolean>>({})
const directorySizes=ref<Record<string,number>>({}),sizeLoading=ref<Record<string,boolean>>({}),sizeTasks=ref<SizeTask[]>([])
const blocked=computed(()=>!!props.running||working.value||actionBusy.value||composing.value)
const sortOptions=[{value:'name',label:'名称'},{value:'size',label:'大小'},{value:'type',label:'类型'},{value:'modified',label:'修改日期'}] as const
const rootEntries=computed<Entry[]>(()=>items.value.map(hit=>({path:hit.path,name:hit.name,dir:hit.kind==='directory',link:hit.kind==='link',size:hit.size??-1,modified:hit.modified||0})))
const ordered=computed(()=>props.large&&sortField.value==='size'&&sortDirection.value==='desc'?rootEntries.value:sortSearchEntries(rootEntries.value,sortField.value,sortDirection.value,directorySizes.value))
type ResultRow={entry:Entry;depth:number;id:string}
const rows=computed(()=>{
 const result:ResultRow[]=[],roots=new Set(rootEntries.value.map(entry=>entry.path)),seen=new Set<string>()
 function visit(entry:Entry,depth:number,id:string){
  if(seen.has(entry.path))return
  seen.add(entry.path);result.push({entry,depth,id})
  if(expanded.value[entry.path])for(const child of sortSearchEntries((children.value[entry.path]||[]).filter(entry=>hidden.value||!entry.name.startsWith('.')),sortField.value,sortDirection.value,directorySizes.value))if(!roots.has(child.path))visit(child,depth+1,id)
 }
 const ids=new Map(items.value.map(hit=>[hit.path,hit.id]))
 for(const entry of ordered.value)visit(entry,0,ids.get(entry.path)!)
 return result
})
const rowHeight=36,scrollTop=ref(0),viewportHeight=ref(400)
const visibleCount=computed(()=>Math.ceil(viewportHeight.value/rowHeight)+16)
const startRow=computed(()=>Math.max(0,Math.min(Math.floor((scrollTop.value-32)/rowHeight)-8,rows.value.length-visibleCount.value)))
const visibleRows=computed(()=>rows.value.slice(startRow.value,startRow.value+visibleCount.value))
const selectedPaths=computed(()=>selected.value.map(entry=>entry.path))
const {scroll:selectionScroll,box:selectionBox,start:startSelection,update:updateSelection,cancelDrag:cancelSelection}=useMarqueeSelection(selected,blocked,()=>({entries:rows.value.map(row=>row.entry),rowHeight,top:32}))
const sizeRequests=new Set<ReturnType<typeof Call.ByName>>()
let resizeObserver:ResizeObserver|undefined,nextCursor='',loadedCount=0,targetCount=1000
const hasMore=computed(()=>props.large?largeBar.value?.more:!!page.value&&(!!nextCursor||!page.value.complete)&&!page.value.error)
watch(selectionScroll,element=>{resizeObserver?.disconnect();if(element){resizeObserver=new ResizeObserver(()=>{viewportHeight.value=element.clientHeight});resizeObserver.observe(element)}})
function changeSort(field:SortField){cancelSelection();sortDirection.value=sortField.value===field&&sortDirection.value==='asc'?'desc':'asc';sortField.value=field}
function select(entry:Entry,event:MouseEvent){
 if(entry.link||blocked.value)return
 const index=selected.value.findIndex(item=>item.path===entry.path)
 if(event.metaKey||event.ctrlKey||event.shiftKey||(event.target as HTMLElement).tagName==='INPUT')selected.value=index<0?[...selected.value,entry]:selected.value.filter(item=>item.path!==entry.path)
 else selected.value=[entry]
}
function selectAll(invert=false){if(blocked.value)return;const previous=new Set(selectedPaths.value);selected.value=rows.value.map(row=>row.entry).filter(entry=>!entry.link&&(!invert||!previous.has(entry.path)))}
function selection(path:string){const row=rows.value.find(row=>row.entry.path===path);if(!row)throw Error('搜索结果已更新，请重新选择');return {id:row.id,path}}
async function validate(paths:string[]){
 const ids=new Map(rows.value.map(row=>[row.entry.path,row.id]))
 const batch=paths.map(path=>{const id=ids.get(path);if(!id)throw Error('搜索结果已更新，请重新选择');return {id,path}})
 await api('SearchResultPaths',batch)
}
function context(event:MouseEvent,entry:Entry){if(blocked.value||entry.link)return;if(props.large&&!selectedPaths.value.includes(entry.path))selected.value=[entry];void fileActions.value?.open(event,false,selectedPaths.value.includes(entry.path)?undefined:[entry])}
function removed(paths:string[]){
 if(props.large){
  const sources=new Set(paths)
  const removedHits=items.value.filter(hit=>sources.has(hit.path))
  for(const hit of removedHits)deleted.add(hit.id)
  largeBar.value?.remove(removedHits.map(h=>({id:h.id,size:h.size||0})))
 }
 const keep=(path:string)=>!paths.some(source=>withinPath(source,path))
 items.value=items.value.filter(hit=>keep(hit.path));selected.value=selected.value.filter(entry=>keep(entry.path))
 children.value=Object.fromEntries(Object.entries(children.value).map(([path,entries])=>[path,entries.filter(entry=>keep(entry.path))]))
 for(const path of Object.keys(directorySizes.value))if(paths.some(source=>withinPath(path,source)||withinPath(source,path)))delete directorySizes.value[path]
}
async function locate(entry:Entry,enter=false){try{await api('SearchEntryLocation',selection(entry.path),enter)}catch(e){emit('notice',friendlyError(e),'error')}}
async function openEntry(entry:Entry){
 if(blocked.value||entry.link)return
 if(entry.dir){await locate(entry,true);return}
 const hit=items.value.find(hit=>hit.path===entry.path)
 if(hit){await act(hit,'open');return}
 try{await validate([entry.path]);await api('OpenFile',entry.path)}catch(e){emit('notice',friendlyError(e),'error')}
}
async function expand(path:string,value:boolean){
 cancelSelection();expanded.value[path]=value
 if(!value||children.value[path]||childLoading.value[path])return
 const revision=request;childLoading.value[path]=true
 try{await validate([path]);if(revision!==request||disposed)return;const entries=await api<Entry[]>('List',path);if(revision===request&&!disposed)children.value={...children.value,[path]:entries}}
 catch(e){if(revision===request&&!disposed){expanded.value[path]=false;emit('notice',friendlyError(e),'error')}}
 finally{if(revision===request)delete childLoading.value[path]}
}
async function calculateSize(path:string){
 if(blocked.value||sizeLoading.value[path])return
 const revision=request,job:SizeTask={path,status:'running',bytes:0,files:0,folders:0,error:''}
 sizeLoading.value[path]=true;sizeTasks.value=[...sizeTasks.value.filter(task=>task.path!==path),job]
 let measurement:ReturnType<typeof Call.ByName>|undefined,offProgress:(()=>void)|undefined
 try{
  await validate([path])
  if(disposed||revision!==request)return
  const eventName=`directory-count:${crypto.randomUUID()}`
  offProgress=Events.On(eventName,event=>{if(revision===request&&!disposed){Object.assign(job,event.data);sizeTasks.value=[...sizeTasks.value]}})
  measurement=Call.ByName('main.FileService.MeasureDirectory',path,eventName);sizeRequests.add(measurement)
  const result=await measurement as {bytes:number;files:number;folders:number;error?:string}
  if(disposed||revision!==request)return
  Object.assign(job,result);job.status=result.error?'failed':'succeeded';job.error=result.error||''
  if(result.error)emit('notice',friendlyError(result.error),'error');else{cancelSelection();directorySizes.value[path]=result.bytes}
 }catch(e){if(revision===request){job.status='failed';job.error=friendlyError(e);emit('notice',job.error,'error')}}
 finally{offProgress?.();if(measurement)sizeRequests.delete(measurement);if(revision===request){delete sizeLoading.value[path];sizeTasks.value=[...sizeTasks.value]}}
}
function resultScroll(){
 const el=selectionScroll.value;if(!el)return
 scrollTop.value=el.scrollTop;updateSelection()
 if(!fetching.value&&!selectionBox.value&&el.scrollHeight-el.scrollTop-el.clientHeight<rowHeight*3)loadMore()
}
function resetLarge(){
 request++;cancelSelection();items.value=[];selected.value=[];scrollTop.value=0
 if(selectionScroll.value)selectionScroll.value.scrollTop=0
}
function largeResults(hits:Hit[],append:boolean){
 const scroll=selectionScroll.value,top=scroll?.scrollTop||0
 const index=Math.floor(top/rowHeight),anchor=top>0?rows.value[index]?.entry.path:undefined
 const fresh=hits.filter(h=>!deleted.has(h.id))
 if(!append&&selected.value.length){
  // Keep selected hits displaced by a larger file while the scan advances.
  const pinned=new Set(selectedPaths.value)
  const currentPaths=new Set(fresh.map(h=>h.path))
  if(hits.length===1000)for(const hit of items.value)if(pinned.has(hit.path)&&!currentPaths.has(hit.path)&&!deleted.has(hit.id))fresh.push(hit)
  const currentIDs=new Map(fresh.map(h=>[h.path,h.id]))
  const oldIDs=new Map(items.value.map(h=>[h.path,h.id]))
  selected.value=selected.value.filter(e=>currentIDs.has(e.path)&&currentIDs.get(e.path)===oldIDs.get(e.path))
 }
 if(append){
  const incoming=new Set(fresh.map(h=>h.path))
  items.value=[...items.value.filter(h=>!incoming.has(h.path)),...fresh]
 }else items.value=fresh
 if(!append&&anchor)nextTick(()=>{
  const now=rows.value.findIndex(r=>r.entry.path===anchor)
  if(scroll&&now>=0)scroll.scrollTop=top+(now-index)*rowHeight
 })
}
function loadMore(){if(props.large){largeBar.value?.loadMore();return}if(!hasMore.value||fetching.value||loadedCount<targetCount)return;targetCount+=1000;clearTimeout(poll);void fetchPage()}

const filtersOpen=ref(false),filterButton=ref<HTMLButtonElement>(),filterPanel=ref<HTMLElement>()
const settingsTabs=['activity','roots','skips'] as const
const settingsTab=ref<typeof settingsTabs[number]>('activity'),skipTab=ref<'custom'|'preset'>('custom')
const scanList=ref<HTMLElement>(),scanRows=shallowRef<ScanRecord[]>([]),followScans=ref(true),expandedGroups=ref<Record<string,boolean>>({}),activityError=ref('')
const selectedActivity=ref('')
const scanTimings=shallowRef(new Map<string,number>())
let scanScrollTop=0,scanViewportHeight=0
const scansPaused=computed(()=>!followScans.value)
const scanStatusNames:Record<string,string>={reading:'正在读取',finished:'已结束',cancelled:'已中断',skipped:'已跳过',partial_skipped:'部分跳过',stopped:'已停止',stopping:'正在停止…'}
const skipDraft=ref<SkipConfiguration>({paths:[],overrides:{}}),skipBusy=ref<string[]>([])
const filterCount=computed(()=>Number(!!kind.value)+Number(!!rootID.value)+Number(!!extensions.value.trim())+Number(!!directory.value.trim())+Number(hidden.value))
const presets=computed(()=>state.value?.skipRules?.filter(r=>r.preset)||[])
const building=computed(()=>state.value?.roots.some(r=>r.status==='building'||r.status==='catching_up'))
const summary=computed(()=>building.value?'正在索引':unready.value.length?unready.value.map(r=>statusNames[r.status]||r.status).filter((v,i,a)=>a.indexOf(v)===i).join(' · '):'索引已就绪')
const pressedSkips=new Map<string,string>()
function captureSkip(id:string,path:string,event?:PointerEvent){if(event&&event.button>0)return;pressedSkips.set(id,path)}
function releaseSkip(id:string){if(pressedSkips.delete(id))syncScans()}
function clickSkip(event:MouseEvent,id:string,path:string){const captured=pressedSkips.get(id);pressedSkips.delete(id);void skipDirectory(event.detail>0&&captured?captured:path)}
function elapsed(ms:number){const seconds=Math.floor(ms/1000);return `${Math.floor(seconds/60).toString().padStart(2,'0')}:${(seconds%60).toString().padStart(2,'0')}`}
function timingKey(rootID:string,batchID:string,path:string){return JSON.stringify([rootID,batchID,pathKey(path)])}
function syncScans(){
 const records=state.value?.scanHistory||[]
 const holding=scansPaused.value||pressedSkips.size>0
 const retained=holding?new Set(scanRows.value.flatMap(row=>activityAncestors(state.value?.roots.find(root=>root.id===row.rootID)?.path||parent(row.path),row.path).map(path=>timingKey(row.rootID,row.batchID,path)))):undefined
 const timings=retained?new Map([...scanTimings.value].filter(([key])=>retained.has(key))):new Map<string,number>()
 for(const item of state.value?.scanTimings||[]){const key=timingKey(item.rootID,item.batchID,item.path);if(!retained||retained.has(key))timings.set(key,item.elapsed)}
 scanTimings.value=timings
 if(scansPaused.value||pressedSkips.size){const latest=new Map(records.map(row=>[row.id,row]));scanRows.value=scanRows.value.map(row=>latest.get(row.id)||row);return}
 scanRows.value=records
 expandActiveScan(records)
 nextTick(()=>{if(!scansPaused.value&&settingsTab.value==='activity'&&settings.value?.open&&scanList.value){scanList.value.scrollTop=Math.max(0,scanList.value.scrollHeight-scanList.value.clientHeight);scanScrollTop=scanList.value.scrollTop;scanViewportHeight=scanList.value.clientHeight}})
}
function resumeScans(){followScans.value=true;syncScans()}
function scansAtBottom(){const el=scanList.value;return !!el&&el.scrollHeight-el.clientHeight-el.scrollTop<=2}
function scanWheel(event:WheelEvent){if(event.deltaY<0)followScans.value=false;else if(event.deltaY>0&&scansPaused.value&&scansAtBottom())resumeScans()}
function scanScroll(){
 const el=scanList.value;if(!el)return
 if(el.clientHeight!==scanViewportHeight){if(followScans.value)el.scrollTop=Math.max(0,el.scrollHeight-el.clientHeight);scanScrollTop=Math.max(0,el.scrollTop);scanViewportHeight=el.clientHeight;return}
 const top=Math.max(0,el.scrollTop)
 if(top<scanScrollTop&&!(followScans.value&&scansAtBottom()))followScans.value=false
 else if(top>scanScrollTop&&scansPaused.value&&scansAtBottom())resumeScans()
 scanScrollTop=top
}
function scanKeys(event:KeyboardEvent){if(['ArrowUp','PageUp','Home'].includes(event.key))followScans.value=false;else if(event.key==='End'||['ArrowDown','PageDown'].includes(event.key)&&scansAtBottom())resumeScans()}
function withinPath(root:string,p:string){const a=pathKey(root),b=pathKey(p);return a===b||b.startsWith(a==='/'?'/':`${a}/`)}
function activityAncestors(root:string,p:string){const out=[root],seen=new Set([pathKey(root)]);let current=p;const parents:string[]=[];while(!withinPath(root,current)&&current!==root){const next=parent(current);if(next===current)break;current=next}
 while(pathKey(current)!==pathKey(root)){parents.unshift(current);current=parent(current)}
 for(const item of parents)if(!seen.has(pathKey(item))){out.push(item);seen.add(pathKey(item))}
 return out
}
function expandActiveScan(records:ScanRecord[]){
  const active=records.find(row=>row.status==='reading')
  if(!active)return
  const root=state.value?.roots.find(item=>item.id===active.rootID)?.path
  if(!root)return
  const next={...expandedGroups.value};for(const path of activityAncestors(root,active.path))next[pathKey(path)]=true;expandedGroups.value=next
}
function activityRows(records:ScanRecord[]):ActivityRow[]{
 const roots=new Map<string,{path:string,rootID:string,children:Map<string,any>,records:ScanRecord[]}>()
 for(const record of records){
  const root=state.value?.roots.find(item=>item.id===record.rootID)?.path||parent(record.path)
  let node=roots.get(record.rootID);if(!node){node={path:root,rootID:record.rootID,children:new Map(),records:[]};roots.set(record.rootID,node)}
  let current=node;for(const path of activityAncestors(root,record.path).slice(1)){let child=current.children.get(pathKey(path));if(!child){child={path,rootID:record.rootID,children:new Map(),records:[]};current.children.set(pathKey(path),child)}current=child}
  current.records.push(record);let ancestor:any=node;if(ancestor!==current)ancestor.records.push(record);for(const path of activityAncestors(root,record.path).slice(1)){ancestor=ancestor.children.get(pathKey(path));if(ancestor&&ancestor!==current)ancestor.records.push(record)}
 }
 const flatten=(node:any,depth:number):ActivityRow[]=>{
  const records=node.records as ScanRecord[],exact=records.filter(row=>pathKey(row.path)===pathKey(node.path)),children=[...node.children.values()].sort((a:any,b:any)=>a.path.localeCompare(b.path)),group=children.length>0
  const excluded=state.value?.skipConfiguration?.paths.some(path=>withinPath(path,node.path))||state.value?.skipRules?.some(rule=>rule.enabled&&withinPath(rule.path,node.path))
  const rootStatus=state.value?.roots.find(root=>root.id===node.rootID)?.status
  const status=excluded?'skipped':rootStatus==='stopped'||rootStatus==='stopping'?rootStatus:records.some(row=>row.status==='reading')?'reading':records.some(row=>row.status==='cancelled')?'cancelled':records.some(row=>row.status==='skipped')?group?'partial_skipped':'skipped':'finished'
  const row:ActivityRow={key:`${node.rootID}:${pathKey(node.path)}`,path:node.path,rootID:node.rootID,depth,group,expanded:expandedGroups.value[pathKey(node.path)]!==false,record:!group?exact.at(-1):undefined,directories:records.reduce((n,item)=>n+item.directories,0),files:records.reduce((n,item)=>n+item.files,0),elapsed:scanTimings.value.get(timingKey(node.rootID,records.at(-1)?.batchID||'',node.path)),status};const out=[row];if(!group||row.expanded)for(const child of children)out.push(...flatten(child,depth+1));return out
 }
 return [...roots.values()].flatMap(root=>flatten(root,0))
}
const activityList=computed(()=>activityRows(scanRows.value))
const activitySelection=computed(()=>activityList.value.find(row=>row.key===selectedActivity.value)||activityList.value.find(row=>row.record?.status==='reading')||activityList.value.find(row=>row.status==='reading')||activityList.value.at(-1))
function toggleActivity(row:ActivityRow){if(!row.group)return;expandedGroups.value={...expandedGroups.value,[pathKey(row.path)]:row.expanded===false}}
function resetFilters(){kind.value='';rootID.value='';extensions.value='';directory.value='';hidden.value=false}
function closeFilters(){filtersOpen.value=false;filterButton.value?.focus()}
function toggleFilters(){filtersOpen.value=!filtersOpen.value;if(filtersOpen.value)nextTick(()=>filterPanel.value?.querySelector<HTMLElement>('button,input')?.focus())}
async function skipDirectory(path:string){
 if(skipBusy.value.includes(path))return
 activityError.value=''
 skipBusy.value.push(path)
 try{await api('SkipSearchDirectory',path);if(!skipDraft.value.paths.includes(path))skipDraft.value.paths.push(path);scanRows.value=scanRows.value.map(row=>withinPath(path,row.path)?{...row,status:'skipped'}:row);await loadState()}
 catch(e){activityError.value=friendlyError(e);error.value=activityError.value}finally{skipBusy.value=skipBusy.value.filter(p=>p!==path)}
}
async function addDirectory(target:'roots'|'skips'){
 if(saving.value||choosing.value||target==='roots'&&draft.value.length>=32)return
 pickerFor=target;choosing.value=true;settingsError.value=''
 const initial=(target==='skips'?skipDraft.value.paths.at(-1):'')||draft.value.at(-1)?.path||state.value?.suggestions[0]?.path||'/'
 try{await directoryPicker.value?.open(initial)}
 catch(e){settingsError.value=friendlyError(e)}finally{choosing.value=false}
}
function directorySelected(path:string){
 if(!path)return
 if(pickerFor==='roots'){
  if(draft.value.length<32&&!draft.value.some(root=>pathKey(root.path)===pathKey(path)))draft.value.push({id:'',path,fast:false})
 }else if(!skipDraft.value.paths.some(existing=>pathKey(existing)===pathKey(path)))skipDraft.value.paths.push(path)
}
async function saveSkips(){
 saving.value=true;settingsError.value=''
 try{await api('SaveSearchSkips',{paths:[...skipDraft.value.paths],overrides:{...skipDraft.value.overrides}});await loadState();settings.value?.close()}
 catch(e){settingsError.value=friendlyError(e)}finally{saving.value=false}
}
function settingsTabKeys(event:KeyboardEvent){
 if(!['ArrowLeft','ArrowRight','Home','End'].includes(event.key)||saving.value||skipBusy.value.length)return
 event.preventDefault();const index=settingsTabs.indexOf(settingsTab.value);settingsTab.value=event.key==='Home'?'activity':event.key==='End'?'skips':settingsTabs[(index+(event.key==='ArrowRight'?1:2))%3]!
 nextTick(()=>settings.value?.querySelector<HTMLButtonElement>(`#search-${settingsTab.value}-tab`)?.focus())
}
function presetEnabled(rule:SkipRule){return skipDraft.value.overrides[rule.id]??rule.enabled}
function setPreset(rule:SkipRule,event:Event){skipDraft.value.overrides[rule.id]=(event.target as HTMLInputElement).checked}

const kindOptions=[{value:'',label:'文件与文件夹'},{value:'file',label:'仅文件'},{value:'directory',label:'仅文件夹'},{value:'link',label:'仅链接'}]
const statusNames:Record<string,string>={building:'正在建立索引',catching_up:'正在校准',ready:'已就绪',partial:'部分范围受限',stale:'等待校准',offline:'磁盘离线',error:'无法读取',skipped:'已跳过',stopped:'已停止',stopping:'正在停止…'}
const modeNames:Record<string,string>={scan:'目录扫描 · 定期校准',fsevents:'目录索引 · FSEvents',directory_events:'目录索引 · 变化通知','ntfs-usn':'NTFS · USN 增量'}
const rootOptions=computed<{value:string;label:string}[]>(previous=>{
 const options=[{value:'',label:'全部已启用范围'},...(state.value?.roots||[]).map(r=>({value:r.id,label:r.path}))]
 const retained=previous?.find(option=>option.value===rootID.value)
 if(retained&&!options.some(option=>option.value===retained.value))options.push(retained)
 return options
})
const current=computed(()=>selected.value.length===1?selected.value[0]:undefined)
const unready=computed(()=>state.value?.roots.filter(r=>r.status!=='ready')||[])
const indexed=computed(()=>state.value?.roots.reduce((n,r)=>n+r.count,0)||0)
const busy=computed(()=>starting.value||fetching.value||!!page.value&&!page.value.complete&&!page.value.error)
const countText=computed(()=>props.large?largeBar.value?.status:!text.value.trim()?`${indexed.value.toLocaleString()} 个项目已索引`:starting.value?'正在搜索…':page.value?`${page.value.complete?'共':'已找到至少'} ${page.value.total.toLocaleString()} 项${page.value.partial?' · 覆盖尚不完整':''}`:'等待搜索')
let disposed=false,request=0,session='',loadingState=false,againState=false
let debounce:ReturnType<typeof setTimeout>|undefined,poll:ReturnType<typeof setTimeout>|undefined,stateTimer:ReturnType<typeof setInterval>|undefined,off:(()=>void)|undefined

async function loadState(){
 if(disposed)return
 if(loadingState){againState=true;return}
 loadingState=true
 try{
  const next=await api<IndexState>('SearchIndexState')
  if(disposed)return
  state.value=next
  if(next.configError||next.skipConfigError||next.indexError)error.value=next.configError||next.skipConfigError||next.indexError||''
 }catch(e){if(!disposed)error.value=friendlyError(e)}
 finally{loadingState=false;if(againState&&!disposed){againState=false;void loadState()}}
}
function schedule(delay=120){
 const id=++request
 clearTimeout(debounce);clearTimeout(poll)
 if(id>1)void api('CancelSearch',String(id-1)).catch(()=>{})
 sizeRequests.forEach(job=>{void job.cancel().catch(()=>{})});sizeRequests.clear();cancelSelection();items.value=[];page.value=undefined;selected.value=[];session='';nextCursor='';loadedCount=0;targetCount=1000;expanded.value={};children.value={};childLoading.value={};sizeLoading.value={};sizeTasks.value=[];if(selectionScroll.value)selectionScroll.value.scrollTop=0;scrollTop.value=0;error.value='';starting.value=false;fetching.value=false
 if(disposed||composing.value||!text.value.trim())return
 starting.value=true
 debounce=setTimeout(()=>void start(id),delay)
}
async function start(id:number){
 try{
  const value=await api<string>('StartSearch',String(id),{text:text.value,kind:kind.value,extensions:extensions.value,rootID:rootID.value,directory:directory.value,hidden:hidden.value})
  if(disposed||id!==request){void api('CancelSearch',String(id)).catch(()=>{});return}
  session=value;starting.value=false;await fetchPage(id)
 }catch(e){if(!disposed&&id===request){starting.value=false;error.value=friendlyError(e)}}
}
async function fetchPage(id=request){
 if(!session||id!==request||disposed||fetching.value)return
 const expectedSession=session,cursor=nextCursor,remaining=targetCount-loadedCount
 fetching.value=true
 try{
  const result=await api<Page>('SearchPage',expectedSession,cursor,remaining>0?Math.min(1000,remaining):1)
  if(disposed||id!==request||expectedSession!==session)return
  const top=selectionScroll.value?.scrollTop||0
  page.value=result
  if(remaining>0){
   const existing=new Set(items.value.map(item=>item.id))
   items.value=[...items.value,...(result.items||[]).filter(item=>!existing.has(item.id))]
   loadedCount+=(result.items||[]).length;nextCursor=result.cursor
   await nextTick();if(selectionScroll.value)selectionScroll.value.scrollTop=top
  }
  if(disposed||id!==request||expectedSession!==session)return
  error.value=result.error||''
  if(!result.error&&(!result.complete||loadedCount<targetCount&&nextCursor))poll=setTimeout(()=>void fetchPage(id),200)
 }catch(e){if(!disposed&&id===request)error.value=friendlyError(e)}
 finally{if(id===request)fetching.value=false}
}
function compositionStart(){composing.value=true;const old=request++;clearTimeout(debounce);clearTimeout(poll);if(old)void api('CancelSearch',String(old)).catch(()=>{})}
function compositionEnd(){composing.value=false;schedule()}
function focusResults(){if(!rows.value.length)return;if(!selected.value.length){const first=rows.value.find(row=>!row.entry.link);if(first)selected.value=[first.entry]}nextTick(()=>selectionScroll.value?.focus())}
function resultKeys(event:KeyboardEvent){
 if((event.metaKey||event.ctrlKey)&&event.key.toLowerCase()==='a'){event.preventDefault();selectAll();return}
 if(['ArrowDown','ArrowUp','Home','End'].includes(event.key)){
  event.preventDefault();if(!rows.value.length||blocked.value)return
  const at=rows.value.findIndex(row=>row.entry.path===selected.value.at(-1)?.path),step=event.key==='ArrowUp'||event.key==='End'?-1:1
  let index=event.key==='Home'?0:event.key==='End'?rows.value.length-1:Math.max(0,Math.min(rows.value.length-1,at+step))
  while(rows.value[index]?.entry.link&&index>=0&&index<rows.value.length)index+=step
  const entry=rows.value[index]?.entry;if(!entry)return
  selected.value=event.shiftKey?[...selected.value.filter(item=>item.path!==entry.path),entry]:[entry]
  const el=selectionScroll.value;if(el){const top=32+index*rowHeight;if(top<el.scrollTop+32)el.scrollTop=top-32;else if(top+rowHeight>el.scrollTop+el.clientHeight)el.scrollTop=top+rowHeight-el.clientHeight}
  if(event.key==='End')loadMore()
 }else if(event.key==='Enter'&&current.value){event.preventDefault();void openEntry(current.value)}
 else if(event.key==='ContextMenu'||event.shiftKey&&event.key==='F10'){event.preventDefault();const rect=selectionScroll.value?.getBoundingClientRect();if(rect&&current.value)context(new MouseEvent('contextmenu',{clientX:rect.left+40,clientY:rect.top+40}),current.value)}
 else if(event.key==='Escape'){event.preventDefault();selected.value=[];input.value?.focus()}
}
async function act(hit:Hit,action:'open'|'locate'|'copy'){
 if(actionBusy.value||composing.value||!items.value.some(item=>item.id===hit.id))return
 actionBusy.value=true
 try{const path=await api<string>('SearchResultAction',hit.id,action);if(action==='copy'){await Clipboard.SetText(path);emit('notice','路径已复制')}}
 catch(e){emit('notice',friendlyError(e),'error');if(!props.large)void loadState()}
 finally{actionBusy.value=false}
}
async function copyPaths(){try{const paths=selected.value.map(entry=>entry.path);await validate(paths);await Clipboard.SetText(paths.join('\n'));emit('notice','路径已复制')}catch(e){emit('notice',friendlyError(e),'error')}}
function openSettings(){settingsTab.value='activity';skipDraft.value={paths:[...(state.value?.skipConfiguration?.paths||[])],overrides:{...(state.value?.skipConfiguration?.overrides||{})}};draft.value=(state.value?.roots||[]).map(({id,path,fast})=>({id,path,fast}));settingsError.value='';settings.value?.showModal();resumeScans()}
async function saveRoots(){
 saving.value=true;settingsError.value=''
 try{await api('SaveSearchRoots',draft.value);if(disposed)return;settings.value?.close();await loadState()}
 catch(e){settingsError.value=friendlyError(e)}finally{saving.value=false}
}
async function useSuggestions(){draft.value=(state.value?.suggestions||[]).map(r=>({...r,fast:false}));await saveRoots();if(settingsError.value)error.value=settingsError.value}
async function rebuild(id:string){try{await api('RebuildSearchIndex',id);await loadState()}catch(e){emit('notice',friendlyError(e),'error')}}
watch([text,kind,extensions,rootID,directory,hidden],()=>{if(!composing.value)schedule()})
watch(()=>props.filesVersion,(value,old)=>{if(!props.large&&old!==undefined&&value!==old)void api('RefreshSearchIndex').catch(()=>{})})
watch([()=>state.value?.scanHistory,scansPaused,settingsTab],syncScans)
watch(settingsTab,tab=>{if(tab!=='activity')followScans.value=true})
onMounted(()=>{if(props.large)return;void loadState();off=Events.On('xfile:search-state',()=>void loadState());stateTimer=setInterval(loadState,1000);input.value?.focus()})
onUnmounted(()=>{disposed=true;resizeObserver?.disconnect();sizeRequests.forEach(job=>{void job.cancel().catch(()=>{})});clearTimeout(debounce);clearTimeout(poll);clearInterval(stateTimer);off?.();if(request&&!props.large)void api('CancelSearch',String(request)).catch(()=>{})})
</script>

<template>
 <section class="global-search" :aria-label="large?'查找大文件':'全局搜索'">
  <LargeSearchBar v-if="large" ref="largeBar" :busy="blocked" :selecting="!!selectionBox" @reset="resetLarge" @results="largeResults" @restart="deleted.clear()"/>
  <template v-else>
  <div class="global-search-toolbar">
   <div class="global-search-input"><Search aria-hidden="true"/><input ref="input" v-model="text" type="search" aria-label="全局搜索名称" placeholder="搜索文件或文件夹" autocomplete="off" @compositionstart="compositionStart" @compositionend="compositionEnd" @keydown.down.prevent="focusResults"/><button v-if="text" class="icon-button" aria-label="清空全局搜索" @click="text='';input?.focus()"><Close/></button><button ref="filterButton" class="global-search-filter-toggle" :class="{active:filterCount}" :aria-label="filterCount?`搜索筛选，已启用 ${filterCount} 项条件`:'搜索筛选'" :aria-expanded="filtersOpen" aria-controls="search-filters" @click="toggleFilters"><Filter aria-hidden="true"/><span v-if="filterCount">{{filterCount}}</span></button></div>
  </div>
  <div v-if="filtersOpen" id="search-filters" ref="filterPanel" class="global-search-filters" @keydown.esc.stop.prevent="closeFilters">
   <label>类型<AppSelect v-model="kind" :options="kindOptions" aria-label="搜索类型"/></label>
   <label>范围<AppSelect v-model="rootID" :options="rootOptions" aria-label="搜索范围"/></label>
   <label class="global-search-extension">扩展名<input v-model="extensions" type="text" aria-label="搜索扩展名" placeholder="如 txt, pdf"/></label>
   <label class="global-search-subdirectory">子目录<input v-model="directory" type="text" aria-label="搜索子目录范围" placeholder="可选：绝对目录路径"/></label>
   <label class="global-search-hidden"><input v-model="hidden" type="checkbox"/>显示隐藏项目</label><button class="text-button" @click="resetFilters">重置</button>
  </div>
  <div v-if="error" class="global-search-feedback error-text" role="alert"><span>{{error}}</span><button class="text-button" @click="schedule(0)">重新搜索</button></div>
  <div class="global-search-index-status"><button class="text-button global-search-status-button" aria-haspopup="dialog" @click="openSettings"><Loading v-if="building" class="spin" aria-hidden="true"/>{{state?.roots.length?summary:'尚未设置索引范围'}}</button><span>{{indexed.toLocaleString()}} 项</span><button class="text-button" aria-label="索引设置" @click="openSettings"><Setting aria-hidden="true"/>索引设置</button></div>
  </template>
  <div v-if="items.length" class="search-selection-bar selection-actions" role="group" aria-label="批量选择"><span>已选 {{selected.length}} 项</span><button class="text-button" :disabled="blocked" title="全选已加载结果" @click="selectAll()">全选</button><button class="text-button" :disabled="blocked" title="反选已加载结果" @click="selectAll(true)">反选</button><button class="icon-button" aria-label="取消选择" :disabled="blocked" @click="selected=[]"><Close/></button></div>
  <div v-if="items.length" ref="selectionScroll" v-scrollbars class="global-search-results table-scroll" :class="{'marquee-selecting':selectionBox}" role="region" aria-label="搜索结果" :aria-busy="fetching" tabindex="0" @keydown="resultKeys" @pointerdown="startSelection" @scroll="resultScroll" @lostpointercapture="cancelSelection" @dragstart.prevent>
   <table class="file-table search-file-table" role="grid" aria-label="搜索结果列表" aria-multiselectable="true" :aria-rowcount="rows.length+1" aria-colcount="5"><colgroup><col/><col/><col/><col/><col/></colgroup><thead><tr><th v-for="option in sortOptions" :key="option.value" :aria-sort="sortField===option.value?(sortDirection==='asc'?'ascending':'descending'):'none'"><div class="column-heading"><button class="sort-heading" @click="changeSort(option.value)">{{option.label}}<ArrowUp v-if="sortField===option.value&&sortDirection==='asc'"/><ArrowDown v-else-if="sortField===option.value"/></button></div></th><th>所在目录</th></tr></thead><tbody>
    <tr v-if="startRow" class="search-spacer" aria-hidden="true"><td colspan="5" :style="{height:startRow*rowHeight+'px'}"></td></tr>
    <FileRows v-for="(row,index) in visibleRows" :key="row.entry.path" :entries="[row.entry]" :depth="row.depth" :row-index="startRow+index+2" :selected="selectedPaths" :expanded="expanded" :directory-sizes="directorySizes" :size-loading="sizeLoading" :loading-paths="childLoading" :size-disabled="blocked" :session="request" show-hidden show-location flat preserve-order @select="select" @expanded="expand" @calculate-size="calculateSize" @navigate="path=>{const entry=rows.find(row=>row.entry.path===path)?.entry;if(entry)openEntry(entry)}" @open-file="openEntry" @context="context"/>
    <tr v-if="startRow+visibleRows.length<rows.length" class="search-spacer" aria-hidden="true"><td colspan="5" :style="{height:(rows.length-startRow-visibleRows.length)*rowHeight+'px'}"></td></tr>
   </tbody></table>
   <div v-if="selectionBox" class="selection-marquee" aria-hidden="true" :style="{left:selectionBox.left+'px',top:selectionBox.top+'px',width:selectionBox.width+'px',height:selectionBox.height+'px'}"></div>
  </div>
  <div v-else class="global-search-empty" role="status">
   <Search aria-hidden="true"/>
   <template v-if="large"><h2>{{largeBar?.message?'当前可用范围暂无匹配':largeBar?.scanning?'正在扫描…':'没有匹配的文件'}}</h2></template>
   <template v-else-if="state&&!state.roots.length"><h2>先选择索引范围</h2><div class="global-search-empty-actions"><button v-if="state.suggestions.length" class="button primary" :disabled="saving" @click="useSuggestions">{{state.fastAvailable?'索引本地磁盘':'索引个人目录'}}</button><button class="button" @click="openSettings">选择其他范围</button></div></template>
   <template v-else-if="!text.trim()"><h2>按名称查找文件和文件夹</h2></template>
   <template v-else-if="busy"><h2>正在搜索…</h2></template>
   <template v-else><h2>{{page?.partial?'当前可用范围暂无匹配':'没有匹配的项目'}}</h2></template>
  </div>
  <footer class="global-search-footer">
   <div class="global-search-actions"><button class="button" :disabled="!current||current.link||blocked" @click="current&&openEntry(current)"><Document aria-hidden="true"/>{{current?.dir?'进入目录':'打开'}}</button><button class="button" :disabled="!current||current.link||blocked" @click="current&&locate(current)"><FolderOpened aria-hidden="true"/>在主窗口定位</button><button class="button" :disabled="!selected.length||blocked" @click="copyPaths"><CopyDocument aria-hidden="true"/>复制路径</button><span class="global-search-count" role="status" aria-live="polite">{{countText}}</span></div>
   <div class="search-loaded-status" role="status">已加载 {{items.length.toLocaleString()}} 项<span v-if="fetching||largeBar?.loading"> · 正在加载…</span><span v-else-if="error"> · 加载已中断</span><span v-else-if="hasMore"> · 向下滚动加载更多</span><span v-else-if="items.length&&!largeBar?.scanning"> · 已全部加载</span></div>
   <TaskCenter v-if="sizeTasks.length" :size-tasks="sizeTasks" :operation="null" :running="!!running||working" :session="request" @retry="calculateSize"/>
  </footer>
  <FileActions ref="fileActions" :selected="selected" directory="" :running="blocked" active search :large="large" :platform="large?platform:undefined" :pane-id="request" :validate="validate" @busy="working=$event" @removed="removed" @changed="!large&&api('RefreshSearchIndex').catch(()=>{})" @notice="emit('notice',$event)" @error="emit('notice',$event,'error')" @navigate="path=>{const entry=rows.find(row=>row.entry.path===path)?.entry;if(entry)openEntry(entry)}" @locate="entry=>locate(entry)" @copy-path="copyPaths"/>
  <dialog v-if="!large" ref="settings" v-scrollbars class="global-search-settings" aria-labelledby="search-settings-title" @cancel="saving&&$event.preventDefault()">
   <div class="info-heading"><h2 id="search-settings-title">索引设置</h2><button class="icon-button" aria-label="关闭索引设置" :disabled="saving" @click="settings?.close()"><Close/></button></div>
   <div class="search-settings-tabs" role="tablist" aria-label="索引设置分类" @keydown="settingsTabKeys">
    <button id="search-activity-tab" role="tab" :aria-selected="settingsTab==='activity'" :tabindex="settingsTab==='activity'?0:-1" :disabled="saving||!!skipBusy.length" aria-controls="search-activity-panel" @click="settingsTab='activity'">正在索引</button>
    <button id="search-roots-tab" role="tab" :aria-selected="settingsTab==='roots'" :tabindex="settingsTab==='roots'?0:-1" :disabled="saving||!!skipBusy.length" aria-controls="search-roots-panel" @click="settingsTab='roots'">索引范围</button>
    <button id="search-skips-tab" role="tab" :aria-selected="settingsTab==='skips'" :tabindex="settingsTab==='skips'?0:-1" :disabled="saving||!!skipBusy.length" aria-controls="search-skips-panel" @click="settingsTab='skips'">跳过目录</button>
   </div>
   <div v-if="settingsTab==='activity'" id="search-activity-panel" role="tabpanel" aria-labelledby="search-activity-tab">
    <div class="search-activity-toolbar"><span>{{building?'正在索引':state?.stopped?'已停止':'索引记录'}} · 最近 {{(state?.scanHistory||[]).length}} 个目录</span><SearchScanControls :roots="state?.roots||[]" :stopped="state?.stopped" :disabled="saving||!!skipBusy.length" @changed="loadState"/></div>
    <p v-if="state?.controlError" class="error-text global-search-settings-error" role="alert">{{friendlyError(state.controlError)}}</p>
    <div class="search-activity-head" aria-hidden="true"><span>目录</span><span>总用时</span><span>状态</span><span>操作</span></div>
    <div ref="scanList" v-scrollbars="'y'" class="search-activity-list" aria-label="索引目录列表" tabindex="0" @wheel.passive="scanWheel" @scroll.passive="scanScroll" @keydown="scanKeys">
     <div v-for="row in activityList" :key="row.key" class="search-activity-row" :class="{'search-activity-group':row.group,'selected':activitySelection?.key===row.key,'reading':row.record?.status==='reading'}" :style="{'--activity-depth':row.depth}">
      <div class="search-activity-directory"><button v-if="row.group" class="search-activity-expander" :aria-label="`${row.expanded?'折叠':'展开'} ${row.path}`" :aria-expanded="row.expanded" @click="toggleActivity(row)"><ArrowDown v-if="row.expanded" aria-hidden="true"/><ArrowRight v-else aria-hidden="true"/></button><span v-else class="search-activity-indent" aria-hidden="true"></span><button class="search-activity-select" :aria-label="`查看索引目录 ${row.path}`" :aria-pressed="activitySelection?.key===row.key" :title="row.path" @click="selectedActivity=row.key"><FolderOpened v-if="row.record?.status==='reading'" aria-hidden="true"/><Folder v-else aria-hidden="true"/><span>{{base(row.path)}}</span></button></div>
      <span class="scan-metric" aria-label="目录总用时">{{row.elapsed===undefined?'—':elapsed(row.elapsed)}}</span><span class="search-activity-state">{{scanStatusNames[row.status]||row.status}}</span>
      <button class="global-search-skip" :aria-label="`跳过 ${row.path}`" :disabled="row.status==='skipped'||skipBusy.includes(row.path)||!state?.roots.some(root=>root.id===row.rootID)" @pointerdown="captureSkip(row.key,row.path,$event)" @pointercancel="releaseSkip(row.key)" @pointerleave="releaseSkip(row.key)" @click="clickSkip($event,row.key,row.path)">{{skipBusy.includes(row.path)?'跳过中…':'跳过'}}</button>
     </div>
     <p v-if="!scanRows.length" class="search-activity-empty">{{building?'等待目录扫描…':'暂无索引目录记录'}}</p>
    </div>
    <div v-if="activitySelection" class="search-activity-selection"><span class="search-activity-selection-label">所选目录</span><span class="search-activity-selection-path">{{activitySelection.path}}</span><div class="search-activity-counts"><span>近期读取</span><span>{{activitySelection.directories.toLocaleString()}} 目录 · {{activitySelection.files.toLocaleString()}} 文件</span></div></div>
    <p v-if="activityError" class="error-text global-search-settings-error" role="alert">{{activityError}}</p>
   </div>
   <div v-else-if="settingsTab==='roots'" id="search-roots-panel" role="tabpanel" aria-labelledby="search-roots-tab">
   <div v-scrollbars class="global-search-root-list">
    <div v-for="(root,index) in draft" :key="root.path" class="global-search-root">
     <div class="global-search-root-path"><FolderOpened aria-hidden="true"/><span>{{root.path}}</span><button class="icon-button" :aria-label="`移除索引范围 ${root.path}`" :disabled="saving" @click="draft.splice(index,1)"><Close/></button></div>
     <template v-for="live in state?.roots.filter(r=>r.path===root.path)" :key="live.id"><p>{{statusNames[live.status]||live.status}} · {{live.count.toLocaleString()}} 项 · {{modeNames[live.mode]||live.mode}} <button class="text-button" :disabled="live.status==='building'||saving" @click="rebuild(live.id)"><Refresh aria-hidden="true"/>重新校准</button></p><p v-if="live.error" class="error-text">{{live.error}}</p><details v-if="live.issueCount"><summary>{{live.issueCount}} 个受限或跳过的目录</summary><ul><li v-for="issue in live.issues" :key="issue.path">{{issue.path}}：{{issue.error}}</li></ul></details></template>
     <SearchScanControls v-if="root.id" class="search-root-scan-controls" :roots="state?.roots||[]" :root-id="root.id" :disabled="saving||!!skipBusy.length" @changed="loadState"/>
     <label v-if="state?.fastAvailable" class="global-search-fast"><input v-model="root.fast" type="checkbox" :disabled="saving"/>启用 NTFS 加速（需系统授权，主窗口保持普通权限）</label>
    </div>
    <p v-if="!draft.length" class="muted">尚未选择范围。</p>
   </div>
   <button class="button" :disabled="saving||choosing||draft.length>=32" @click="addDirectory('roots')"><Plus aria-hidden="true"/>添加目录</button>
   </div>
   <div v-else id="search-skips-panel" role="tabpanel" aria-labelledby="search-skips-tab">
    <div class="search-skip-tabs"><button class="text-button" :aria-pressed="skipTab==='custom'" @click="skipTab='custom'">自定义 · {{skipDraft.paths.length}}</button><button class="text-button" :aria-pressed="skipTab==='preset'" @click="skipTab='preset'">预置 · {{presets.length}}</button></div>
    <div v-scrollbars class="global-search-rule-list">
     <template v-if="skipTab==='custom'"><div v-for="(path,index) in skipDraft.paths" :key="path" class="global-search-rule"><span>{{path}}</span><button class="text-button" :disabled="saving" @click="skipDraft.paths.splice(index,1)">恢复</button></div><p v-if="!skipDraft.paths.length" class="muted">暂无自定义跳过目录</p></template>
     <template v-else><label v-for="rule in presets" :key="rule.id" class="global-search-rule"><span>{{rule.path}}</span><input type="checkbox" :checked="presetEnabled(rule)" :aria-label="`跳过 ${rule.path}`" :disabled="saving" @change="setPreset(rule,$event)"/></label></template>
    </div>
    <button v-if="skipTab==='custom'" class="button" :disabled="saving||choosing" @click="addDirectory('skips')"><Plus aria-hidden="true"/>添加目录</button>
    <p v-if="state?.skipConfigError" class="error-text">{{state.skipConfigError}}</p>
   </div>
   <p v-if="settingsError" class="error-text global-search-settings-error" role="alert">{{settingsError}}</p>
   <div v-if="settingsTab==='activity'" class="dialog-actions"><button class="button" @click="settings?.close()">关闭</button></div>
   <div v-else class="dialog-actions"><button class="button" :disabled="saving" @click="settings?.close()">取消</button><button class="button primary" :disabled="saving||choosing" @click="settingsTab==='roots'?saveRoots():saveSkips()">{{saving?'保存中…':settingsTab==='roots'?'保存范围':'保存跳过'}}</button></div>
  </dialog>
  <MoveDirectoryPicker v-if="!large" ref="directoryPicker" purpose="select" @select="directorySelected"/>
 </section>
</template>

<style scoped>
.global-search{display:flex;flex-direction:column;flex:1;min-width:0;min-height:0}
.global-search-toolbar{display:flex;padding:16px 20px 12px;flex-shrink:0}
.global-search-input{display:flex;align-items:center;gap:8px;flex:1;min-width:0;border:1px solid transparent;border-radius:5px;padding:0 10px;background:var(--field-bg);--wails-draggable:no-drag}
.global-search-input>svg{width:17px;height:17px;color:var(--muted)}
.global-search-input input{flex:1;min-width:0;width:100%;height:40px;border:0;background:transparent;color:var(--text);font-size:14px;outline:none}
.global-search-input input::-webkit-search-cancel-button{appearance:none}
.global-search-input:hover{background:var(--field-hover)}
.global-search-input:focus-within{border-color:var(--accent-border);background:var(--field-bg)}
.global-search-input input:is(:hover,:focus){background:transparent;border:0}
.keyboard-navigation .global-search-input:focus-within{outline:1px solid var(--focus-ring);outline-offset:-1px}
.global-search-filter-toggle{display:flex;align-items:center;gap:4px;flex-shrink:0;padding:6px 8px;border:0;border-radius:4px;background:transparent;color:var(--muted);cursor:pointer}
.global-search-filter-toggle:hover,.global-search-filter-toggle.active{background:var(--hover);color:var(--text)}
.global-search-filter-toggle svg{width:16px;height:16px}
.global-search-filter-toggle span{font-size:12px;font-variant-numeric:tabular-nums}
.global-search-filters{display:flex;flex-wrap:wrap;align-items:flex-end;gap:10px;padding:0 20px 12px;flex-shrink:0}
.global-search-filters>label{display:flex;flex-direction:column;gap:5px;font-size:12px;color:var(--muted);min-width:0;flex:0 0 130px}
.global-search-filters>label:nth-child(2){flex-basis:180px}
.global-search-filters .global-search-extension{flex-basis:115px}
.global-search-filters .global-search-subdirectory{flex:1 1 210px}
.global-search-filters input[type=text]{height:32px;font-size:13px}
.global-search-filters :deep(.app-select){min-height:32px;height:32px;padding:5px 9px}
.global-search-filters .global-search-hidden{flex:0 0 auto;flex-direction:row;align-items:center;gap:6px;height:34px;color:var(--text-secondary);white-space:nowrap}
.global-search-filters>.text-button{height:34px}
.global-search-feedback{display:flex;align-items:center;gap:8px;padding:8px 20px;font-size:12px;border-top:1px solid var(--line);background:var(--danger-bg);color:var(--danger);overflow-wrap:anywhere;max-height:86px;overflow:auto;flex-shrink:0}
.global-search-feedback>.text-button{margin-left:auto;white-space:nowrap}
.global-search-scan-path{min-width:0;overflow-wrap:anywhere;line-height:1.5;color:var(--text-secondary)}
.scan-metric{font-variant-numeric:tabular-nums;white-space:nowrap;text-align:right;color:var(--muted)}
.global-search-skip{border:0;border-radius:4px;background:var(--surface-subtle);color:var(--text-secondary);padding:5px 8px;font-size:12px;cursor:pointer;white-space:nowrap}
.global-search-skip:hover{background:var(--hover);color:var(--text)}
.global-search-skip:disabled{opacity:.5;cursor:default}
.global-search-index-status{display:flex;align-items:center;gap:10px;padding:9px 20px 12px;font-size:12px;color:var(--muted);flex-shrink:0}
.global-search-status-button{display:inline-flex;align-items:center;gap:6px;min-width:0;text-align:left}
.global-search-status-button>svg{width:13px;height:13px;flex-shrink:0}
.global-search-index-status>.text-button:last-child{margin-left:auto}
.global-search-results{min-height:0;flex:1;overflow-anchor:none}
.search-selection-bar{flex-shrink:0;border-top:1px solid var(--line);background:var(--surface-subtle)}
.search-file-table col:nth-child(1){width:35%}.search-file-table col:nth-child(2){width:12%}.search-file-table col:nth-child(3){width:13%}.search-file-table col:nth-child(4){width:14%}.search-file-table col:nth-child(5){width:26%}
.search-file-table :deep(tbody tr:not(.search-spacer)){height:36px}
.search-file-table :deep(td){box-sizing:border-box;height:36px;padding-top:7px;padding-bottom:7px}
.search-file-table :deep(.file-name){height:36px;overflow:hidden;min-width:0;gap:6px}
.search-file-table :deep(.file-entry-target){min-width:0;overflow:hidden}
.search-file-table :deep(.search-spacer td){padding:0;border:0;background:transparent}
.search-file-table :deep(.file-label){min-width:0}
.search-loaded-status{font-size:12px;color:var(--muted);flex-basis:100%}
.global-search-empty{display:flex;align-items:center;justify-content:center;flex-direction:column;gap:10px;flex:1;min-height:100px;padding:24px;color:var(--muted);text-align:center}
.global-search-empty>svg{width:28px;height:28px;color:var(--placeholder);margin-bottom:4px}
.global-search-empty h2{font-size:14px;font-weight:500;color:var(--text-secondary)}
.global-search-empty-actions{display:flex;gap:8px;margin-top:8px}
.global-search-footer{position:relative;flex-shrink:0;border-top:1px solid var(--line);background:var(--bar-surface);padding:8px 20px;display:flex;flex-direction:row;align-items:center;flex-wrap:wrap;gap:8px 16px}
.global-search-actions{display:flex;align-items:center;gap:8px;flex:1;flex-wrap:wrap}
.global-search-actions>.button{padding:5px 8px;font-size:12px}
.global-search-count{margin-left:auto;font-size:12px;color:var(--muted);font-variant-numeric:tabular-nums;text-align:right}
.global-search-settings{width:640px;max-width:calc(100vw - 40px);max-height:calc(100dvh - 48px);padding:20px;border:1px solid var(--line);border-radius:8px;color:var(--text);background:var(--panel)}
.global-search-settings[open]{display:flex;flex-direction:column;overflow:hidden}
.global-search-settings>.info-heading,.global-search-settings>.search-settings-tabs,.global-search-settings>.dialog-actions{flex-shrink:0}
.global-search-settings>[role=tabpanel]{min-height:0;overflow:auto}
#search-activity-panel{display:flex;flex-direction:column;overflow:auto}
.search-activity-toolbar{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:8px 12px;margin-bottom:12px;font-size:12px;color:var(--muted);flex-shrink:0}.search-root-scan-controls{margin-top:8px}
.search-activity-head,.search-activity-row{display:grid;grid-template-columns:minmax(0,1fr) 50px 60px 58px;gap:10px;align-items:center;font-size:12px}
.search-activity-head{padding:7px 8px;color:var(--muted);border-bottom:1px solid var(--line);flex-shrink:0}
.search-activity-head>span:not(:first-child){text-align:right}
.search-activity-list{height:360px;min-height:80px;overflow:auto;overflow-anchor:none}
.search-activity-row{padding:3px 8px;min-height:36px}
.search-activity-row:hover{background:var(--hover)}
.search-activity-row.reading{background:var(--directory-selected);color:var(--directory-selected-text)}
.search-activity-row.selected{background:var(--hover)}
.search-activity-directory{display:flex;align-items:center;gap:4px;min-width:0;padding-left:min(calc(var(--activity-depth, 0) * 14px),45%)}
.search-activity-group .search-activity-directory{font-weight:500;color:var(--text)}
.search-activity-expander{display:flex;align-items:center;justify-content:center;width:18px;height:26px;flex:none;padding:0;border:0;border-radius:3px;background:transparent;color:var(--muted);cursor:pointer}
.search-activity-expander:hover{background:var(--surface-subtle)}
.search-activity-expander>svg{width:12px;height:12px}
.search-activity-indent{width:18px;flex:none}
.search-activity-select{display:flex;align-items:center;gap:6px;min-width:0;flex:1;padding:4px 0;border:0;background:transparent;color:var(--text-secondary);text-align:left;font:inherit;cursor:pointer}
.search-activity-select>svg{width:15px;height:15px;flex:none;color:var(--muted)}
.search-activity-select>span{min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.search-activity-selection{display:flex;flex-direction:column;gap:4px;border-top:1px solid var(--line);padding:10px 8px 0;font-size:12px;flex-shrink:0}
.search-activity-selection-label{color:var(--muted)}
.search-activity-selection-path{overflow-wrap:anywhere;max-height:54px;overflow:auto;color:var(--text-secondary)}
.search-activity-counts{display:flex;flex-wrap:wrap;gap:4px 10px;color:var(--muted);font-variant-numeric:tabular-nums}
.search-activity-state{color:var(--text-secondary);text-align:right}
.search-activity-row>.global-search-skip{justify-self:end}
.search-activity-empty{padding:40px 8px;text-align:center;color:var(--muted);font-size:12px}
.global-search-root-list{max-height:360px;overflow:auto;margin-bottom:14px}
.global-search-root{padding:10px 0;border-bottom:1px solid var(--line)}
.global-search-root:first-child{padding-top:0}
.global-search-root-path{display:flex;align-items:center;gap:8px;min-width:0;font-size:12px}
.global-search-root-path>svg{width:16px;height:16px;color:var(--muted)}
.global-search-root-path>span{flex:1;overflow-wrap:anywhere}
.global-search-root p{font-size:12px;color:var(--muted);margin:5px 0 0 24px}
.global-search-root p.error-text{color:var(--danger)}
.global-search-root details{font-size:12px;margin:6px 0 0 24px;overflow-wrap:anywhere}
.global-search-root summary{cursor:pointer;color:var(--muted)}
.global-search-root ul{padding-left:16px;line-height:1.7}
.global-search-fast{display:flex;align-items:center;gap:6px;margin:8px 0 0 24px;font-size:12px;color:var(--text-secondary)}
.global-search-settings-error{margin-top:12px}
.global-search-settings .dialog-actions{margin-top:20px}
.global-search-settings::backdrop{background:#0005}
.search-settings-tabs{display:flex;gap:16px;border-bottom:1px solid var(--line);margin:12px 0 16px}
.search-settings-tabs>button{border:0;background:transparent;color:var(--muted);padding:8px 0;border-bottom:2px solid transparent;cursor:pointer;font-size:13px}
.search-settings-tabs>button[aria-selected=true]{color:var(--text);border-bottom-color:var(--text-secondary)}
.search-skip-tabs{display:flex;gap:16px;margin-bottom:12px}
.search-skip-tabs [aria-pressed=true]{color:var(--text);font-weight:600}
.global-search-rule-list{max-height:330px;overflow:auto;min-height:90px;margin-bottom:14px}
.global-search-rule{display:flex;align-items:center;gap:12px;padding:9px 0;border-bottom:1px solid var(--line);font-size:12px}
.global-search-rule>span{flex:1;min-width:0;overflow-wrap:anywhere}
.global-search-rule>button,.global-search-rule>input{flex-shrink:0}
@media(max-width:720px){
 .global-search-toolbar{padding:12px}
 .global-search-head,.global-search-row{grid-template-columns:minmax(100px,1fr) minmax(100px,1.15fr) 52px;gap:10px;padding:0 12px}
 .global-search-filters{padding:0 12px 12px}.global-search-index-status{padding:8px 12px}.global-search-footer{position:relative;padding:8px 12px}
 .global-search-count{flex:1;white-space:nowrap}.global-search-actions{gap:5px}.global-search-empty{padding:16px}
}
@media(max-width:540px){
 .global-search-settings{padding:14px;max-width:calc(100vw - 24px)}
 .search-activity-head,.search-activity-row{grid-template-columns:minmax(0,1fr) 52px 52px 48px;gap:6px}
 .global-search-head,.global-search-row{grid-template-columns:minmax(0,1fr) minmax(0,1fr) 48px}
 .global-search-footer{position:relative;gap:8px}.global-search-actions{flex-basis:100%}.global-search-pages{margin-left:auto}
 .global-search-empty-actions{flex-wrap:wrap;justify-content:center}
}
@media(prefers-reduced-motion:reduce){.spin{animation:none}}
</style>
