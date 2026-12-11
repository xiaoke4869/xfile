<script setup lang="ts">
import {computed,onMounted,onUnmounted,reactive,ref,watch} from 'vue'
import {Events} from '@wailsio/runtime'
import {Refresh,Search,Loading,FolderOpened,Download} from '@element-plus/icons-vue'
import {api,native} from '../api'
import {friendlyError} from '../errors'
import {size,taskStatus} from '../format'
import {vScrollbars} from '../scrollbars'
import type {CompareConfig,ComparePlan,CompareProgress,CompareRow,CompareSide,Task} from '../types'
import FeatureHeader from './FeatureHeader.vue'
import DirectoryCard from './DirectoryCard.vue'
import {useDirectoryValidation} from '../directory-validation'
import MoveDirectoryPicker from './MoveDirectoryPicker.vue'
import AppSelect from './AppSelect.vue'
import VirtualList from './VirtualList.vue'

const props=defineProps<{active:boolean;running:boolean}>()
const emit=defineEmits<{back:[];busy:[value:boolean];task:[value:Task];changed:[]}>()
const config=reactive<CompareConfig>({left:'',right:'',direction:'left_to_right',conflict:'skip'})
const directories=useDirectoryValidation(()=>({left:config.left,right:config.right}))
function commitDirectory(key:string){void directories.commit(key).then(valid=>{if(valid)schedule()})}
const preview=ref<ComparePlan>(),result=ref<Task>(),progress=ref<CompareProgress>(),error=ref(''),notice=ref(''),loading=ref(false),working=ref(false),cancelling=ref(false)
const picker=ref<InstanceType<typeof MoveDirectoryPicker>>(),confirm=ref<HTMLDialogElement>()
const query=ref(''),filter=ref('all')
let pickerFor:'left'|'right'='left',revision=Date.now()*1000,issuedRevision:number|undefined,timer:ReturnType<typeof setTimeout>|undefined,poll:ReturnType<typeof setTimeout>|undefined,disposed=false,offProgress:(()=>void)|undefined
const labels:Record<string,string>={left_only:'仅左侧',right_only:'仅右侧',same:'内容相同',different:'内容不同',both_directories:'两侧目录',type_conflict:'类型冲突',name_conflict:'名称冲突',excluded:'排除项',unreadable:'读取失败'}
const actionLabels:Record<string,string>={none:'无操作',copy:'复制',mkdir:'新建目录',skip:'跳过',block:'阻止执行'}
const directions=[{value:'left_to_right' as const,label:'左目录 → 右目录'},{value:'right_to_left' as const,label:'右目录 → 左目录'}]
const conflicts=[{value:'skip' as const,label:'跳过，保留目标原文件'},{value:'keep_both' as const,label:'保留两份，来源副本追加编号'}]
const filters=[{value:'all',label:'全部项目'},...Object.entries(labels).map(([value,label])=>({value,label}))]
const target=computed(()=>config.direction==='left_to_right'?config.right:config.left)
const destination=computed(()=>config.direction==='left_to_right'?'右目录':'左目录')
const rows=computed(()=>(preview.value?.rows||[]).filter(row=>(filter.value==='all'||row.status===filter.value)&&(!query.value||row.relative.toLocaleLowerCase().includes(query.value.toLocaleLowerCase()))))
const summary=computed(()=>preview.value?.summary)
const resultItems=computed(()=>(result.value?.items||[]).map((item,index)=>({...item,state:result.value?.states?.[index]?.state})))
const canExecute=computed(()=>directories.valid&&!props.running&&!working.value&&!loading.value&&!result.value&&!error.value&&!!preview.value?.id&&!preview.value.issues.length&&!!summary.value&&(summary.value.copyFiles+summary.value.createDirectories>0))
function invalidate(){
 clearTimeout(timer);revision++;confirm.value?.close();preview.value=undefined;progress.value=undefined;loading.value=false
 if(issuedRevision!==undefined){const old=issuedRevision;issuedRevision=undefined;void api('CancelComparePreview',old).catch(()=>{})}
}
function schedule(){
 if(working.value)return
 invalidate();result.value=undefined;error.value='';notice.value=''
 if(!props.active||props.running||!config.left||!config.right)return
 loading.value=true
 const id=revision,args={...config}
 timer=setTimeout(async()=>{
  if(!await directories.validate()||id!==revision){if(id===revision)loading.value=false;return}
  issuedRevision=id
  try{const plan=await api<ComparePlan>('PreviewCompare',args,id);if(id===revision&&!disposed){preview.value=plan}}
  catch(e){if(id===revision&&!disposed)error.value=friendlyError(e)}
  finally{if(id===revision)loading.value=false}
 },250)
}
function open(left:string,right=''){
 if(working.value)return
 config.left=left;config.right=right;query.value='';filter.value='all';schedule()
}
function choose(side:'left'|'right'){if(working.value)return;pickerFor=side;picker.value?.open(config[side]||config.left||config.right||'/')}
function cancelPreview(){invalidate();notice.value='对比已取消，可刷新重试。'}
async function start(){
 if(!canExecute.value||!preview.value)return
 confirm.value?.close()
 if(!await directories.validate(true)){invalidate();return}
 if(!canExecute.value||!preview.value)return
 const id=preview.value.id,version=preview.value.revision
 working.value=true;cancelling.value=false;emit('busy',true);error.value='';notice.value=''
 try{const task=await api<Task>('StartCompare',id,version);result.value=task;emit('task',task);void refreshTask()}
 catch(e){error.value=friendlyError(e);working.value=false;emit('busy',false);preview.value=undefined}
}
async function refreshTask(){
 if(disposed||!working.value)return
 try{
  const task=await api<Task>('CompareTask',result.value?.id)
  if(task.id===result.value?.id){
   result.value=task;emit('task',task)
   if(task.status!=='running'){
    working.value=false;cancelling.value=false;emit('busy',false);emit('changed');preview.value=undefined
    try{result.value=await api<Task>('InspectTask',task.id)}catch(e){error.value=friendlyError(e)}
    return
   }
  }
 }catch(e){error.value=friendlyError(e)}
 if(!disposed&&working.value)poll=setTimeout(refreshTask,300)
}
async function cancelTask(){
 if(cancelling.value)return
 cancelling.value=true
 try{await api('Cancel',result.value?.id)}catch(e){error.value=friendlyError(e);cancelling.value=false}
}
async function reports(exporting=false){if(!result.value)return;try{await api(exporting?'ExportReports':'OpenReports',result.value.id)}catch(e){error.value=friendlyError(e)}}
function attributes(side:CompareSide|null){
 if(!side)return '—'
 if(side.kind!=='file')return side.kind==='directory'?'目录':'链接／特殊文件'
 const millis=Number(BigInt(side.modifiedNs)/1000000n)
 return size(side.size)+' · '+new Date(millis).toLocaleString('zh-CN')
}
function rowTitle(row:CompareRow){return [row.relative,'左：'+(row.left?.path||'不存在'),'右：'+(row.right?.path||'不存在'),row.target?'目标：'+row.target:'',row.reason].filter(Boolean).join('\n')}
watch(()=>JSON.stringify(config),schedule)
watch(()=>props.active,value=>{if(!value&&!working.value){invalidate();picker.value?.cancel()}else if(value&&!working.value)schedule()})
watch(()=>props.running,value=>{if(!working.value){if(value)invalidate();else refresh()}})
onMounted(()=>{if(native)offProgress=Events.On('xfile:compare-preview',event=>{const value=event.data as CompareProgress;if(value.revision===revision&&loading.value)progress.value=value})})
onUnmounted(()=>{disposed=true;invalidate();clearTimeout(poll);offProgress?.()})
function refresh(){if(!working.value&&!result.value)schedule()}
defineExpose({open,refresh})
</script>

<template>
 <div class="compare-page">
 <FeatureHeader title="双目录对比与合并" :disabled="working" @back="emit('back')"/>
 <div class="merge-workspace compare-workspace">
  <section v-scrollbars class="config-panel"><fieldset :disabled="working">
   <div class="form-section"><h2>左目录</h2><DirectoryCard v-model:path="config.left" input-label="左目录" :error="directories.errors.left" :pending="directories.pending.left" @edit="directories.edit('left')" @commit="commitDirectory('left')" :label="config.left?'更换左目录':'选择左目录'" :disabled="working" @choose="choose('left')"/></div>
   <div class="form-section directory-group-continuation"><h2>右目录</h2><DirectoryCard v-model:path="config.right" input-label="右目录" :error="directories.errors.right" :pending="directories.pending.right" @edit="directories.edit('right')" @commit="commitDirectory('right')" :label="config.right?'更换右目录':'选择右目录'" :disabled="working" @choose="choose('right')"/></div>
   <div class="form-section"><h2>合并规则</h2><label class="form-label"><span>合并方向</span><AppSelect v-model="config.direction" :options="directions" :disabled="working" aria-label="合并方向"/></label><label class="form-label"><span>同名内容不同</span><AppSelect v-model="config.conflict" :options="conflicts" :disabled="working" aria-label="同名处理"/></label><p class="compare-note">递归比较，包含隐藏项目。来源和目标独有内容保留；相同文件不重复复制。</p><p class="compare-note">不跟随链接。类型、名称冲突或读取失败时先处理问题，再执行整批合并。</p></div>
  </fieldset></section>
  <section class="preview-panel">
   <div class="preview-heading"><div><h2>对比与操作预览</h2><p :title="target">{{target||'选择两个目录后查看差异'}}</p></div><button class="button small" :disabled="working||!config.left||!config.right" @click="schedule"><Refresh :class="{spin:loading}"/>刷新对比</button></div>
   <div v-if="loading" class="compare-feedback" role="status"><Loading class="spin"/><span>{{progress?.phase||'正在准备对比…'}}<small v-if="progress">已枚举 {{progress.entries}} 项<template v-if="progress.totalBytes"> · 已校验 {{size(progress.doneBytes)}} / {{size(progress.totalBytes)}}</template></small></span><button class="text-button" @click="cancelPreview">取消对比</button></div>
   <p v-if="error" class="compare-feedback error-text" role="alert">{{error}}</p><p v-if="notice" class="compare-feedback" role="status">{{notice}}</p>
   <div v-if="preview?.issues.length" v-scrollbars class="compare-issues" role="alert"><strong>{{preview.issues.length}} 项问题阻止执行</strong><p v-for="issue in preview.issues" :key="issue">{{issue}}</p></div>
   <template v-if="preview">
    <div class="compare-filters"><label class="compare-search"><Search/><input v-model="query" type="search" aria-label="搜索相对路径" placeholder="搜索相对路径"/></label><div class="compare-filter-select"><AppSelect v-model="filter" :options="filters" aria-label="差异状态"/></div><span>{{rows.length}} / {{preview.rows.length}} 项</span></div>
    <div class="compare-columns" aria-hidden="true"><span>相对路径</span><span>左侧／右侧</span><span>状态与操作</span></div>
    <VirtualList :items="rows" :row-height="76" :reset-key="filter+query" class="compare-list"><template #default="{item}"><div class="compare-row" :class="{'compare-block':item.action==='block'}" :title="rowTitle(item)"><div class="compare-path"><strong>{{item.relative}}</strong><small v-if="item.action==='copy'||item.action==='mkdir'" :title="item.target">→ {{item.target}}</small><small v-else>{{item.reason||'保留现有内容'}}</small></div><div class="compare-sides"><span :title="item.left?.path">{{attributes(item.left)}}</span><span :title="item.right?.path">{{attributes(item.right)}}</span></div><div class="compare-action"><span>{{labels[item.status]||item.status}}</span><small>{{actionLabels[item.action]}}</small></div></div></template></VirtualList>
    <p class="compare-scope">筛选仅影响展示；执行包含完整计划中的全部 {{summary!.copyFiles+summary!.createDirectories}} 个操作。</p>
   </template>
   <div v-else-if="!loading&&!result&&!error" class="empty-state compact"><p>选择左、右目录，查看文件内容及目录差异。</p></div>
   <section v-if="result" class="compare-result" aria-label="合并结果"><h2>{{taskStatus(result)}} · {{result.phase}}</h2><p>{{result.moved}} / {{result.total}} 个项目已完成 · {{size(result.doneBytes)}} / {{size(result.bytes)}}</p><p v-if="result.copyBytes">当前文件已复制 {{size(result.copyBytes)}}</p><p v-if="result.current" class="compare-current" :title="result.current">{{result.current}}</p><p v-if="result.error" class="error-text" role="alert">{{friendlyError(result.error)}}</p><p class="compare-note">来源保留。已完成的副本和目录不会自动回滚；再次操作前请刷新对比。</p><VirtualList v-if="resultItems.length" :items="resultItems" :row-height="64" class="compare-result-list"><template #default="{item}"><div class="compare-result-item"><strong :title="item.target">{{item.target}}</strong><span :class="{'error-text':item.error}">{{item.state==='completed'?'已完成':item.state==='not_executed'?'未执行':item.error||'待核对'}}</span></div></template></VirtualList><div v-if="!working" class="result-actions"><button class="button small" @click="reports()"><FolderOpened/>打开日志</button><button class="button small" @click="reports(true)"><Download/>导出报告</button></div></section>
  </section>
 </div>
 <footer class="merge-footer compare-footer"><div><strong v-if="summary">复制 {{summary.copyFiles}} 个文件 · 新建 {{summary.createDirectories}} 个目录 · {{size(summary.copyBytes)}}</strong><strong v-else>{{working?'正在复制合并':result?'合并已结束':'尚无完整对比计划'}}</strong><small>{{working?'取消会保留已完成的副本和目录':summary?`相同 ${summary.same} · 内容不同 ${summary.different} · 跳过 ${summary.skipped} · 排除 ${summary.excluded}`:'请先完成对比'}}</small></div><button v-if="working" class="button" :disabled="cancelling" @click="cancelTask">{{cancelling?'正在取消…':'取消任务'}}</button><button v-else class="button primary" :disabled="!canExecute" @click="confirm?.showModal()">合并到{{destination}}</button></footer>
 <MoveDirectoryPicker ref="picker" purpose="select" @select="config[pickerFor]=$event"/>
 <dialog ref="confirm" class="confirm-dialog compare-confirm" aria-labelledby="compare-confirm-title"><h2 id="compare-confirm-title">确认合并到{{destination}}？</h2><p>复制 {{summary?.copyFiles}} 个文件，新建 {{summary?.createDirectories}} 个目录，合计 {{size(summary?.copyBytes||0)}}。</p><p class="confirm-target">{{target}}</p><p>同名处理：{{config.conflict==='skip'?'跳过，保留目标原文件':'保留两份，来源副本追加编号'}}。来源与目标独有内容保留。执行前重新核对；取消不自动回滚。</p><div class="dialog-actions"><button class="button" @click="confirm?.close()">返回调整</button><button class="button primary" :disabled="!canExecute" @click="start">确认复制合并</button></div></dialog>
 </div>
</template>

<style scoped>
.compare-page{display:flex;flex:1;flex-direction:column;min-width:0;min-height:0}
.compare-note{font-size:12px;color:var(--muted);margin-top:12px;line-height:1.6}.compare-feedback{display:flex;align-items:center;gap:10px;padding:12px 16px;font-size:12px;border-bottom:1px solid var(--line);overflow-wrap:anywhere}.compare-feedback small{display:block;color:var(--muted);margin-top:4px}.compare-feedback .text-button{margin-left:auto;white-space:nowrap}.compare-issues{max-height:120px;flex-shrink:0;padding:10px 16px;background:var(--danger-bg);color:var(--danger);font-size:12px;overflow:auto}.compare-issues p{overflow-wrap:anywhere}.compare-filters{display:flex;gap:10px;align-items:center;padding:10px 14px;border-bottom:1px solid var(--line);font-size:11px;color:var(--muted)}.compare-filter-select{width:138px;flex-shrink:0}.compare-filters>span{white-space:nowrap}.compare-search{min-width:0;flex:1;display:flex;align-items:center;gap:6px}.compare-search svg{width:14px;height:14px}.compare-search input{width:100%;min-width:0;font-size:12px;padding:7px 8px}.compare-columns,.compare-row{display:grid;grid-template-columns:minmax(0,1.35fr) minmax(0,1fr) 96px;gap:10px}.compare-columns{padding:9px 16px;border-bottom:1px solid var(--line);font-size:11px;color:var(--muted);background:var(--surface-subtle)}.compare-row{height:76px;padding:12px 16px;border-bottom:1px solid var(--line-subtle);align-items:center;font-size:12px}.compare-path,.compare-sides,.compare-action{min-width:0}.compare-path strong{display:block;font-weight:500;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.compare-path small,.compare-sides span,.compare-action small{display:block;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;color:var(--muted);font-size:11px;margin-top:5px}.compare-sides span:first-child{margin-top:0}.compare-block{background:var(--danger-bg)}.compare-block .compare-action{color:var(--danger)}.compare-scope{padding:9px 16px;border-top:1px solid var(--line);color:var(--muted);font-size:11px;flex-shrink:0}.compare-result{display:flex;flex-direction:column;padding:16px;overflow:hidden;min-height:0;flex:1;font-size:12px}.compare-result-list{min-height:80px}.compare-result>p,.compare-result>h2,.compare-result>.result-actions{flex-shrink:0}.compare-result h2{margin-bottom:8px}.compare-current{overflow-wrap:anywhere}.compare-result-item{height:64px;display:flex;gap:14px;justify-content:space-between;padding:10px 0;border-bottom:1px solid var(--line)}.compare-result-item strong{min-width:0;font-weight:400;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.compare-result-item span{max-width:45%;overflow-wrap:anywhere;flex-shrink:0}.compare-footer>div{min-width:0}.compare-footer strong{font-size:12px}.compare-footer small{display:block;margin-top:4px;color:var(--muted);font-size:11px}.compare-footer>.button{flex-shrink:0}.compare-confirm p{margin-top:12px;overflow-wrap:anywhere}.compare-workspace .preview-panel>.empty-state{flex:1}.compare-workspace .config-panel .form-section{padding:16px}.compare-list{min-height:76px}
</style>
