<script setup lang="ts">
import {computed,onMounted,onUnmounted,ref,shallowRef,watch} from 'vue'
import {FolderOpened,Refresh} from '@element-plus/icons-vue'
import {api} from '../api'
import {friendlyError} from '../errors'
import {size} from '../format'
import type {DiskLocation} from '../local-disks'
import AppSelect from './AppSelect.vue'
import MoveDirectoryPicker from './MoveDirectoryPicker.vue'

type LargeHit={id:string;path:string;name:string;kind:'file';rootID:string;objectID:string;size:number;modified:number}
type Result={revision:number;items:LargeHit[]|null;scanned:number;bytes:number;total:number;issues:number;complete:boolean;cached:boolean;stopped:boolean;error:string}
const props=defineProps<{busy:boolean;selecting:boolean}>()
const emit=defineEmits<{reset:[];restart:[];results:[hits:LargeHit[],append:boolean]}>()
const disks=shallowRef<DiskLocation[]>([]),scope=ref(''),picker=ref<InstanceType<typeof MoveDirectoryPicker>>()
const options=computed(()=>{
 const all=[{value:'',label:'全部本地磁盘'},...disks.value.map(d=>({value:d.path,label:d.name}))]
 if(scope.value&&!all.some(o=>o.value===scope.value))all.push({value:scope.value,label:scope.value})
 return all
})
const presets=[100,500,1024,5120,0]
const units=[{value:'MB',label:'MB'},{value:'GB',label:'GB'}]
const categories=['全部','视频','音频','图片','压缩包','文档','其他'].map((label,i)=>({label,value:['','video','audio','image','archive','document','other'][i]!}))
const preset=ref(100),lower=ref('100'),upper=ref(''),unit=ref('MB'),category=ref(''),hidden=ref(false)
const filter=computed(()=>{
 const factor=unit.value==='GB'?2**30:2**20
 const min=preset.value?preset.value*2**20:Math.ceil(Number(lower.value)*factor)
 const max=preset.value?0:Math.floor(Number(upper.value)*factor)
 if(!Number.isSafeInteger(min)||!Number.isSafeInteger(max)||min<0||max<0||!preset.value&&(!lower.value&&!upper.value||!!upper.value&&(!max||max<min)))return null
 return {min,max,hidden:hidden.value,category:category.value}
})
const page=shallowRef<Result>(),failure=ref(''),stopping=ref(false),starting=ref(false),loading=ref(false)
const scanning=computed(()=>starting.value||!!session.value&&!page.value?.complete&&!failure.value)
const message=computed(()=>{
 if(!filter.value)return '请填写有效的大小范围，最大值不能小于最小值'
 if(failure.value)return failure.value
 if(page.value?.error)return page.value.error
 if(page.value?.issues)return page.value.issues+' 个位置受限或已跳过，结果可能不完整'
 return ''
})
const status=computed(()=>{
 const p=page.value
 if(!p)return failure.value?'加载已中断':filter.value?'正在扫描…':'等待有效条件'
 const state=p.stopped?(p.cached?'已停止 · 含未校准缓存':'已停止'):p.cached?'正在校准缓存':p.complete?'已扫描':'正在扫描'
 return state+' '+p.scanned.toLocaleString()+' 项 · 找到 '+p.total.toLocaleString()+' 个文件 · 合计 '+size(p.bytes)
})
const session=ref('')
let scan=0,query=0,offset=0,disposed=false,timer:ReturnType<typeof setTimeout>|undefined
const rawTotal=ref(0)
const more=computed(()=>!!page.value?.complete&&offset<rawTotal.value&&!failure.value)
function reset(){
 clearTimeout(timer);removedInQuery.clear();query++;offset=0;page.value=undefined;failure.value='';loading.value=false
 emit('reset')
}
const removedHits=new Set<string>()
const removedInQuery=new Map<string,number>()
function remove(hits:{id:string;size:number}[]){
 for(const h of hits){removedHits.add(h.id);removedInQuery.set(h.id,h.size)}
 if(page.value)page.value={...page.value,total:Math.max(0,page.value.total-hits.length),bytes:Math.max(0,page.value.bytes-hits.reduce((n,h)=>n+h.size,0))}
}
async function begin(refresh=false){
 const id=++scan
 removedHits.clear();emit('restart')
 reset();session.value='';starting.value=true;stopping.value=false
 try{
  const key=await api<string>('StartLargeSearch',String(id),scope.value,refresh)
  if(disposed||scan!==id)return
  session.value=key;starting.value=false
  if(stopping.value)await stop()
  else await fetchResults()
 }catch(e){if(!disposed&&id===scan){failure.value=friendlyError(e);starting.value=false;stopping.value=false}}
}
async function stop(){
 stopping.value=true
 if(!session.value)return
 const id=scan
 clearTimeout(timer);query++;loading.value=false
 try{await api('StopLargeSearch',session.value);if(id===scan&&!disposed)await fetchResults()}
 catch(e){if(id===scan)failure.value=friendlyError(e)}
 finally{if(id===scan)stopping.value=false}
}
async function fetchResults(append=false){
 if(disposed||!session.value||!filter.value||loading.value||append&&!more.value)return
 const id=query
 loading.value=true
 try{
  const result=await api<Result>('LargeSearchPage',session.value,filter.value,append?offset:0,append?0:page.value?.revision||0)
  if(disposed||id!==query)return
  if(props.selecting||props.busy||document.querySelector('.confirm-dialog[open]')){
   timer=setTimeout(()=>void fetchResults(append),100)
   return
  }
  if(result.items){
   offset=(append?offset:0)+result.items.length
   emit('results',result.items,append)
  }
  rawTotal.value=result.total
  if(removedHits.size){
   if(result.items&&!append)removedInQuery.clear()
   for(const h of result.items||[])if(removedHits.has(h.id))removedInQuery.set(h.id,h.size)
   result.total=Math.max(0,result.total-removedInQuery.size)
   for(const bytes of removedInQuery.values())result.bytes=Math.max(0,result.bytes-bytes)
  }
  page.value=result
  if(!result.complete)timer=setTimeout(()=>void fetchResults(),offset?125:65)
 }catch(e){if(id===query&&!disposed)failure.value=friendlyError(e)}
 finally{if(id===query)loading.value=false}
}
function loadMore(){if(more.value)void fetchResults(true)}
watch(scope,()=>void begin())
watch(filter,()=>{reset();void fetchResults()})
onMounted(()=>{
 void api<DiskLocation[]>('LargeDisks').then(value=>{disks.value=value||[]}).catch(e=>{if(!session.value&&!starting.value)failure.value=friendlyError(e)})
 void begin()
})
onUnmounted(()=>{disposed=true;clearTimeout(timer)})
defineExpose({remove,status,more,loading,scanning,message,loadMore})
</script>
<template>
 <div class="large-controls">
  <div class="large-row">
   <label class="large-scope">查找范围<AppSelect v-model="scope" :disabled="busy" :options="options" aria-label="查找范围" :title="scope||'全部本地磁盘'"/></label>
   <button class="button" :disabled="busy" @click="picker?.open(scope||disks[0]?.path||'/')"><FolderOpened/>选择目录</button>
   <button class="button" :disabled="busy||stopping" @click="begin(true)"><Refresh/>重新扫描</button>
   <button v-if="scanning" class="button" :disabled="stopping" @click="stop">{{stopping?'正在停止…':'停止扫描'}}</button>
  </div>
  <div class="large-row">
   <span>文件大小</span>
   <div class="large-presets" role="group" aria-label="文件大小">
    <button v-for="n in presets" :key="n" :disabled="busy" :aria-pressed="preset===n" @click="preset=n">{{n?(n>=1024?'≥ '+n/1024+' GB':'≥ '+n+' MB'):'自定义'}}</button>
   </div>
   <label class="large-type">文件类型<AppSelect v-model="category" :options="categories" aria-label="文件类型" :disabled="busy"/></label>
   <label><input v-model="hidden" type="checkbox" :disabled="busy"/>显示隐藏文件</label>
  </div>
  <div v-if="!preset" class="large-row large-range">
   <label>大小范围<input :value="lower" @input="lower=($event.target as HTMLInputElement).value" type="number" step="any" min="0" placeholder="最小值" aria-label="最小值" :disabled="busy" :aria-invalid="!filter"/></label>
   至
   <input :value="upper" @input="upper=($event.target as HTMLInputElement).value" type="number" step="any" min="0" placeholder="不限" aria-label="最大值" :disabled="busy" :aria-invalid="!filter"/>
   <AppSelect v-model="unit" :options="units" aria-label="大小单位" :disabled="busy"/>
  </div>
  <div v-if="message" role="alert" class="error-text">{{message}}</div>
  <MoveDirectoryPicker ref="picker" purpose="select" @select="path=>{if(path)scope=path}"/>
 </div>
</template>
<style scoped>
.large-controls{display:flex;flex-direction:column;gap:10px;padding:12px 20px;font-size:12px;color:var(--text-secondary);border-bottom:1px solid var(--line)}
.large-row,.large-row label,.large-presets{display:flex;align-items:center;gap:10px;min-width:0}
.large-row{flex-wrap:wrap}
.large-row label{white-space:nowrap}
.large-scope{flex:1 1 220px}
.large-scope :deep(.app-select){min-width:0;flex:1}
.large-row>.button{height:32px;font-size:13px}
.large-presets{gap:2px;padding:2px;background:var(--surface-subtle);border-radius:6px;flex-wrap:wrap}
.large-presets button{height:28px;font:inherit;font-size:13px;padding:0 10px;border:none;border-radius:4px;color:var(--text-secondary);background:transparent;white-space:nowrap;cursor:pointer}
.large-presets button:hover{background:var(--hover)}
.large-presets button[aria-pressed=true]{color:var(--accent);background:var(--accent-subtle);font-weight:600}
.large-type{margin-left:auto}
.large-type :deep(.app-select){width:104px}
.large-range input{height:32px;width:110px;font-size:13px}
.large-range :deep(.app-select){width:80px}
.large-range input[aria-invalid=true]{border-color:var(--danger)}
@media(max-width:870px){.large-type{margin-left:0}.large-controls{padding:10px 12px}}
</style>
