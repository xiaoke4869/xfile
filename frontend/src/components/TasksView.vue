<script setup lang="ts">
import { computed,nextTick,onBeforeUnmount,ref,watch } from 'vue'
import { Calendar,Clock,Search,Delete,FolderOpened,Download,RefreshLeft,ArrowDown,ArrowUp,Close,Warning } from '@element-plus/icons-vue'
import { getCoreRowModel,getFilteredRowModel,getSortedRowModel,useVueTable,type ColumnFiltersState } from '@tanstack/vue-table'
import type { DateRange } from 'react-day-picker'
import LazyDialog from './LazyDialog.vue'
import AppSelect from './AppSelect.vue'
import TaskStatusTag from './TaskStatusTag.vue'
import { vScrollbars } from '../scrollbars'
import { api } from '../api'
import { friendlyError } from '../errors'
import { base,taskName,taskStatus } from '../format'
import type { Task,RollbackPreview } from '../types'

const props=defineProps<{tasks:Task[];running:boolean;deleting:boolean}>()
const emit=defineEmits<{refresh:[];delete:[id:string];reports:[id:string];export:[id:string];inspect:[task:Task];recovery:[id:string];browse:[];busy:[value:boolean];error:[message:string];changed:[];'filter-count':[count:number]}>()
const query=ref(''),status=ref(''),kind=ref(''),selected=ref(''),detail=ref<Task|null>(null),loading=ref(false),detailError=ref(''),expanded=ref(false),onlyErrors=ref(false)
const previewName=ref('')
const preview=ref<RollbackPreview|null>(null),previewing=ref(false),rollingBack=ref(false),rollbackError=ref(''),rollbackDialog=ref<HTMLDialogElement>(),detailDialog=ref<HTMLDialogElement>(),searchInput=ref<HTMLInputElement>()
let detailOpener:HTMLElement|null=null
let revision=0
const rollbackLabels:Record<string,string>={running:'正在回滚',completed:'已回滚',interrupted:'回滚中断',needs_review:'回滚需核对'}
const stateOptions=[{value:'',label:'全部状态'},{value:'running',label:'处理中'},{value:'succeeded',label:'已完成'},{value:'partial_failed',label:'部分完成'},{value:'failed',label:'失败'},{value:'needs_review',label:'需要核对'},{value:'recovery_required',label:'归并中断'},{value:'cancelled',label:'已取消'},{value:'stale_plan',label:'计划过期'},{value:'rolled_back',label:'已回滚'},{value:'rollback_interrupted',label:'回滚中断'}]
const kindOptions=computed(()=>[{value:'',label:'全部类型'},...Array.from(new Set(props.tasks.map(t=>t.operation||'merge'))).map(value=>({value,label:taskName({operation:value==='merge'?'':value,total:1} as Task)}))])
const range=ref<DateRange>(),calendarOpen=ref(false),dateButton=ref<HTMLButtonElement>()
const dateText=computed(()=>{
 const {from,to}=range.value||{}
 if(!from)return '开始日期'
 const format=(day:Date)=>day.toLocaleDateString('zh-CN')
 return to&&to.getTime()!==from.getTime()?format(from)+' – '+format(to):format(from)
})
function closeCalendar(){
 calendarOpen.value=false
 nextTick(()=>dateButton.value?.focus({preventScroll:true}))
}
async function loadCalendar(){
 const {mountCalendar}=await import('../react/task-calendar')
 return (host:HTMLElement)=>mountCalendar(host,range.value,value=>{range.value=value;closeCalendar()})
}
const filters=computed<ColumnFiltersState>(()=>{
 const conditions:ColumnFiltersState=[]
 const keyword=query.value.trim().toLocaleLowerCase()
 if(keyword)conditions.push({id:'keyword',value:keyword})
 if(kind.value)conditions.push({id:'kind',value:kind.value})
 if(status.value)conditions.push({id:'status',value:status.value})
 if(range.value?.from){
  const {from,to}=range.value
  // Local calendar days may be shorter or longer than 24 hours.
  const until=new Date(to||from)
  until.setDate(until.getDate()+1)
  conditions.push({id:'started',value:[from.getTime(),until.getTime()]})
 }
 return conditions
})
function matchesStatus(task:Task,value:string){
 if(value==='rolled_back')return task.rollback?.status==='completed'
 if(value==='rollback_interrupted')return ['interrupted','needs_review'].includes(task.rollback?.status||'')
 return task.status===value
}
const table=useVueTable<Task>({
 get data(){return props.tasks},
 getRowId:task=>task.id,
 columns:[
  {id:'keyword',accessorFn:t=>[taskName(t),t.id,t.source,t.target,t.searchText,t.directory].join('\n').toLocaleLowerCase(),
   filterFn:(row,id,value)=>row.getValue<string>(id).includes(value)},
  {id:'kind',accessorFn:t=>t.operation||'merge',filterFn:'equals'},
  {accessorKey:'status',filterFn:(row,_,value)=>matchesStatus(row.original,value)},
  {id:'started',accessorFn:t=>Date.parse(t.started),
   filterFn:(row,id,[from,until])=>{
    const time=row.getValue<number>(id)
    return time>=from&&time<until&&!row.original.started.startsWith('0001')
   },
   sortingFn:(a,b,id)=>(a.getValue<number>(id)||0)-(b.getValue<number>(id)||0)||a.id.localeCompare(b.id)}
 ],
 state:{get columnFilters(){return filters.value},sorting:[{id:'started',desc:true}]},
 getCoreRowModel:getCoreRowModel(),getFilteredRowModel:getFilteredRowModel(),getSortedRowModel:getSortedRowModel()
})
const filtered=computed(()=>table.getRowModel().rows.map(row=>row.original))
const summary=computed(()=>props.tasks.find(t=>t.id===selected.value))
watch(()=>filtered.value.length,count=>emit('filter-count',count),{immediate:true})
const current=computed(()=>detail.value?.id===selected.value?detail.value:summary.value)
const active=computed(()=>props.running||rollingBack.value||current.value?.rollback?.status==='running')
const items=computed(()=>{
 const task=current.value
 if(!task)return []
 if(task.items?.length)return task.items.map((item,index)=>({source:item.source,target:item.target,error:item.error,state:item.rollbackState==='completed'?'rolled_back':task.status==='running'?'running':task.unknown?'needs_review':item.error?'failed':'succeeded',label:item.rollbackState==='completed'?'已回滚':task.status==='running'?'等待结果':task.unknown?'待核对':item.error?'失败':'已完成',key:index}))
 return (task.states||[]).map((item,index)=>({source:item.source,target:item.target,error:item.error,state:item.state==='completed'?'succeeded':item.state==='failed'?'failed':['needs_review','intent_logged','destination_committed','source_retained','copy_verified'].includes(item.state)?'needs_review':item.state,label:({completed:'已完成',failed:'失败',needs_review:'待核对',planned:'未执行',moving:'待核对',copying:'待核对',not_executed:'未执行',cancelled:'已取消',retained:'已保留',moved:'已移动',verified:'校验通过',source_retained:'来源保留',source_removed:'已完成',target_published:'待核对',copy_verified:'已校验'} as Record<string,string>)[item.state]||'待核对',key:index}))
})
const visibleItems=computed(()=>onlyErrors.value?items.value.filter(item=>item.error||['failed','needs_review'].includes(item.state)):items.value)
const rollbackSupported=computed(()=>current.value&&['rename','move'].includes(current.value.operation||''))
const canRollback=computed(()=>!!current.value?.rollbackAvailable&&!['running','needs_review'].includes(current.value.status)&&!['completed','needs_review'].includes(current.value.rollback?.status||''))
function rollbackMessage(error:unknown){
 const raw=error instanceof Error?error.message:typeof error==='string'?error:String((error as any)?.message||'')
 // Preserve the recovery instruction; shared filesystem messages otherwise reduce it to 文件夹不存在.
 return /回滚/.test(raw)?raw.replace(/^(?:Error|RuntimeError):\s*/,'').split(/[：\n]/)[0]!:friendlyError(error)
}
const date=(value?:string)=>!value||value.startsWith('0001')||!Number.isFinite(Date.parse(value))?'—':new Date(value).toLocaleString('zh-CN',{month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit',hour12:false})
const displayState=(task:Task)=>task.rollback?.status==='completed'?'rolled_back':task.rollback?.status==='running'?'running':task.rollback?.status==='interrupted'?'interrupted':task.rollback?.status==='needs_review'?'needs_review':task.status
const displayLabel=(task:Task)=>task.rollback?rollbackLabels[task.rollback.status]||taskStatus(task):({recovery_required:'中断待核对',needs_review:'待核对',stale_plan:'计划过期'} as Record<string,string>)[task.status]||taskStatus(task)
function resetFilters(){query.value='';status.value='';kind.value='';range.value=undefined}
async function loadDetail(){
 const id=selected.value,token=++revision
 if(!id){detail.value=null;loading.value=false;return}
 loading.value=true;detailError.value=''
 try{
  const task=await api<Task>('InspectTask',id)
  if(token===revision&&selected.value===id)detail.value=task
 }catch(error){if(token===revision){detail.value=null;detailError.value=friendlyError(error)}}
 finally{if(token===revision)loading.value=false}
}
async function select(task:Task,event:MouseEvent){
 detailOpener=event.currentTarget as HTMLElement
 selected.value=task.id
 await nextTick();detailDialog.value?.showModal()
}
async function detailClosed(){
 if(detailDialog.value?.open)return
 selected.value='';detail.value=null;expanded.value=false;onlyErrors.value=false;rollbackError.value=''
 await nextTick();(detailOpener?.isConnected?detailOpener:searchInput.value)?.focus({preventScroll:true})
}
watch(selected,()=>{detail.value=null;expanded.value=false;onlyErrors.value=false;rollbackError.value='';void loadDetail()})
watch(()=>props.tasks,()=>{
 if(!selected.value)return
 if(!summary.value){rollbackDialog.value?.close();detailDialog.value?.close()}
 else void loadDetail()
})
watch(()=>kindOptions.value,options=>{if(!options.some(option=>option.value===kind.value))kind.value=''})
async function prepareRollback(){
 if(!current.value||active.value||!canRollback.value||previewing.value)return
 const id=current.value.id
 previewName.value=taskName(current.value)
 previewing.value=true;rollbackError.value=''
 try{const result=await api<RollbackPreview>('PreviewRollback',id);if(selected.value===id&&detailDialog.value?.open){preview.value=result;await nextTick();rollbackDialog.value?.showModal()}}
 catch(error){if(selected.value===id){rollbackError.value=rollbackMessage(error);await loadDetail()}}
 finally{previewing.value=false}
}
async function executeRollback(){
 if(!preview.value||active.value||rollingBack.value)return
 const id=preview.value.taskId
 rollingBack.value=true;emit('busy',true);rollbackDialog.value?.close();rollbackError.value=''
 try{await api('RollbackOperation',id)}
 catch(error){if(selected.value===id)rollbackError.value=rollbackMessage(error);else emit('error',rollbackMessage(error))}
 finally{rollingBack.value=false;emit('busy',false);await loadDetail();emit('refresh');emit('changed')}
}
onBeforeUnmount(()=>{revision++})
</script>

<template>
 <section class="task-history" aria-label="任务记录">
  <div class="task-history-content">
   <div class="task-list-pane">
    <div class="task-filters">
     <label class="task-search"><Search aria-hidden="true"/><input ref="searchInput" v-model="query" type="search" aria-label="搜索任务" placeholder="搜索名称、路径或任务编号"/><button v-if="query" class="icon-button" aria-label="清除任务搜索" @click="query=''"><Close/></button></label>
     <AppSelect v-model="status" class="task-state-filter" :options="stateOptions" aria-label="筛选任务状态"/>
     <AppSelect v-model="kind" class="task-kind-filter" :options="kindOptions" aria-label="筛选操作类型"/>
     <button ref="dateButton" class="task-date-filter" :class="{applied:range}" aria-haspopup="dialog" :aria-expanded="calendarOpen" :aria-label="range?'开始日期 '+dateText:dateText" @click="calendarOpen=true"><Calendar aria-hidden="true"/>{{dateText}}</button>
    </div>
    <div v-scrollbars class="task-table-scroll">
     <table v-if="filtered.length" class="task-history-table" aria-label="任务列表">
      <thead><tr><th scope="col">任务 / 路径</th><th scope="col">状态</th><th scope="col" class="task-count-cell">完成</th><th scope="col" class="task-time-cell">时间</th><th scope="col" class="task-action-cell">操作</th></tr></thead>
      <tbody><tr v-for="task in filtered" :key="task.id" :class="{selected:selected===task.id}" :data-task-id="task.id">
       <td><span class="task-row-name">{{taskName(task)}}</span><div class="task-row-path" :title="task.source||task.directory||task.id">{{task.source||task.directory||task.id}}</div></td>
       <td><TaskStatusTag :status="displayState(task)" :label="displayLabel(task)"/></td>
       <td class="task-count-cell">{{task.moved}} / {{task.total}}</td><td class="task-time-cell">{{date(task.started).split(' ')[0]}}<small>{{date(task.started).split(' ')[1]}}</small></td><td class="task-action-cell"><button class="button small task-detail-trigger" aria-haspopup="dialog" @click="select(task,$event)">详情</button></td>
      </tr></tbody>
     </table>
     <div v-else class="task-empty"><Clock/><h2>{{tasks.length?'没有匹配的任务':'还没有执行记录'}}</h2><p>{{tasks.length?'调整筛选条件，或搜索其他名称和路径。':'文件操作结束后会在这里保留结果和日志。'}}</p><button class="button" @click="tasks.length?resetFilters():emit('browse')">{{tasks.length?'重置筛选':'浏览文件'}}</button></div>
    </div>
   </div>
  </div>
  <LazyDialog v-if="calendarOpen" class="task-calendar" title="开始日期" :load="loadCalendar" @close="closeCalendar"/>
  <dialog ref="detailDialog" class="task-detail-dialog" aria-labelledby="task-detail-title" @close="detailClosed">
   <div v-if="selected" class="task-detail-pane" :aria-busy="loading">
    <div class="task-detail-heading"><h2 id="task-detail-title">任务详情</h2><span v-if="loading">加载中…</span><button class="icon-button task-detail-close" aria-label="关闭任务详情" autofocus @click="detailDialog?.close()"><Close/></button></div>
    <div v-scrollbars class="task-detail-scroll">
     <template v-if="current">
      <section class="task-detail-section">
       <div class="task-detail-title"><h3>{{taskName(current)}}</h3><TaskStatusTag :status="displayState(current)" :label="displayLabel(current)"/></div>
       <dl class="task-metadata"><dt>任务编号</dt><dd class="mono">{{current.id}}</dd><dt>开始时间</dt><dd>{{date(current.started)}}</dd><dt>结束时间</dt><dd>{{date(current.finished)}}</dd><dt v-if="current.source">来源</dt><dd v-if="current.source" :title="current.source">{{current.source}}</dd><dt v-if="current.target">目标</dt><dd v-if="current.target" :title="current.target">{{current.target}}</dd></dl>
       <div class="task-metrics"><div><strong>{{current.total}}</strong>总项目</div><div><strong>{{current.moved}}</strong>已完成</div><div :class="{'has-error':current.total-current.moved>0}"><strong>{{Math.max(0,current.total-current.moved)}}</strong>{{current.unknown?'待核对':'未完成'}}</div></div>
       <p v-if="current.status==='running'" class="task-progress-caption">{{current.phase}}<span v-if="current.current"> · {{current.current}}</span></p>
       <div v-if="current.error" class="task-inline-alert" role="status"><Warning/><p>{{friendlyError(current.error)}}</p></div>
       <div v-if="current.rollback" class="task-rollback-summary"><TaskStatusTag :status="displayState(current)" :label="displayLabel(current)"/><span>已恢复 {{current.rollback.completed}} / {{current.rollback.total}} 项</span><p>原执行结果：{{taskStatus(current)}}（{{current.moved}} / {{current.total}}）</p><p v-if="current.rollback.error" class="error-text">{{rollbackMessage(current.rollback.error)}}</p></div>
       <p v-else-if="rollbackSupported&&!canRollback&&!loading" class="task-rollback-note">此记录没有可安全回滚的变更；旧记录或缺少校验信息的项目需手动核对。</p>
       <div v-if="rollbackError" class="task-inline-alert" role="alert"><Warning/><p>{{rollbackError}}</p></div>
      </section>
      <section class="task-detail-section">
       <div class="task-execution-heading"><h3>执行明细<span v-if="!loading"> · {{items.length}}</span></h3><button class="button small task-details-toggle" :aria-expanded="expanded" aria-controls="task-execution-content" @click="expanded=!expanded"><ArrowUp v-if="expanded"/><ArrowDown v-else/>{{expanded?'收起执行明细':'查看执行明细'}}</button></div>
       <div v-if="expanded" id="task-execution-content">
        <label class="task-errors-filter"><input v-model="onlyErrors" type="checkbox"/>仅异常</label>
        <p v-if="loading" class="task-muted">正在读取执行记录…</p><p v-else-if="!visibleItems.length" class="task-muted">{{onlyErrors?'没有异常项目':'没有项级执行记录'}}</p>
        <ol v-else class="task-execution-list"><li v-for="item in visibleItems" :key="item.key"><div class="task-item-heading"><span>{{base(item.source)||'项目'}}</span><TaskStatusTag :status="item.state" :label="item.label"/></div><dl><dt>来源</dt><dd>{{item.source||'—'}}</dd><dt>目标</dt><dd>{{item.target||'—'}}</dd></dl><p v-if="item.error" class="error-text">{{friendlyError(item.error)}}</p></li></ol>
       </div>
      </section>
     </template>
     <p v-else-if="!loading" class="task-detail-placeholder">选择一条任务查看结果与日志</p>
     <div v-if="detailError" class="task-detail-section task-inline-alert" role="alert"><p>{{detailError}}</p><button class="button small" @click="loadDetail">重试</button></div>
    </div>
    <div v-if="current" class="task-detail-actions">
     <button class="icon-button task-delete-record" :aria-label="`删除日志 ${current.id}`" title="删除记录" :disabled="active||deleting" @click="emit('delete',current.id)"><Delete/></button>
     <div class="task-detail-primary-actions">
     <button class="button" :disabled="loading||!!detailError" @click="emit('reports',current.id)"><FolderOpened/>日志</button><button class="button" :disabled="loading||!!detailError||active" @click="emit('export',current.id)"><Download/>导出报告</button>
     <button v-if="rollbackSupported" class="button danger-button task-rollback-trigger" :disabled="active||!canRollback||previewing||loading||!!detailError" @click="prepareRollback"><RefreshLeft/>{{rollingBack||current.rollback?.status==='running'?'正在回滚…':previewing?'正在检查…':current.rollback?.status==='completed'?'已回滚':current.rollback?.status==='interrupted'?'继续回滚':'回滚'}}</button>
     <button v-if="!current.operation" class="button" :disabled="active" @click="emit('inspect',current)">查看结果</button><button v-if="!current.operation&&['recovery_required','needs_review'].includes(current.status)" class="button primary" :disabled="active" @click="emit('recovery',current.id)">核对恢复</button>
     </div>
    </div>
   </div>
  </dialog>
  <dialog ref="rollbackDialog" class="task-rollback-dialog" aria-labelledby="task-rollback-title" @close="preview=null">
   <template v-if="preview"><h2 id="task-rollback-title">确认回滚 {{previewName}}</h2><p>将 {{preview.items.length}} 个成功变更恢复到原名称或原位置<span v-if="preview.completed">，已恢复的 {{preview.completed}} 项会跳过</span>。</p><p class="task-rollback-rule">回滚前逐项校验；原目录不存在、路径冲突或文件变化时中断，不创建原目录、不覆盖文件。</p><ol v-scrollbars class="task-rollback-paths"><li v-for="item in preview.items" :key="item.index"><span>当前路径</span><p>{{item.current}}</p><span>恢复到</span><p>{{item.original}}</p></li></ol><div class="dialog-actions"><button class="button" autofocus @click="rollbackDialog?.close()">取消</button><button class="button danger-button task-rollback-trigger" :disabled="active" @click="executeRollback">确认回滚 {{preview.items.length}} 项</button></div></template>
  </dialog>
 </section>
</template>

<style scoped>
.task-history{container-type:inline-size;display:flex;flex:1;min-height:0;min-width:0;background:var(--panel)}.task-history-content{display:flex;flex:1;min-width:0;min-height:0}.task-list-pane,.task-detail-pane{display:flex;flex-direction:column;min-width:0;min-height:0}.task-list-pane{flex:1}.task-detail-dialog{width:min(720px,calc(100% - 32px));height:min(640px,calc(100dvh - 32px));max-width:calc(100% - 32px);max-height:calc(100dvh - 32px);padding:0;border:1px solid var(--line);border-radius:9px;background:var(--panel);color:var(--text);overflow:hidden}.task-detail-dialog[open]{display:flex}.task-detail-dialog::backdrop{background:var(--backdrop)}.task-detail-pane{flex:1;width:100%;overflow:hidden}.task-filters{display:flex;flex-wrap:wrap;gap:8px;padding:12px 16px;border-bottom:1px solid var(--line-subtle)}.task-search{display:flex;align-items:center;gap:7px;min-width:160px;flex:1;background:var(--field-bg);border:1px solid transparent;border-radius:5px;padding-left:9px;height:32px}.task-search>svg{width:14px;height:14px;color:var(--muted)}.task-search input{width:100%;height:30px;border:0;background:transparent;padding:5px 3px;font-size:12px;box-shadow:none;outline:none}.task-search:focus-within{border-color:transparent}:global(.keyboard-navigation) .task-search:has(input:focus-visible){outline:1px solid var(--focus-ring);outline-offset:1px}.task-search input::-webkit-search-cancel-button{display:none}.task-search .icon-button{min-width:26px;min-height:26px;padding:4px}.task-filters :deep(.app-select){width:116px;font-size:12px;gap:5px}.task-filters :deep(.app-select:focus),.task-filters :deep(.app-select.expanded){border-color:transparent;box-shadow:none}.task-history :is(button,input):focus-visible{outline:1px solid var(--focus-ring);outline-offset:2px}.task-history input[type=search]:focus-visible{outline:none}.task-table-scroll{overflow:auto;min-height:0;flex:1}.task-history-table{width:100%;table-layout:fixed;border-collapse:collapse;font-size:12px}.task-history-table th{position:sticky;top:0;z-index:1;background:var(--surface-subtle);font-weight:400;font-size:11px;color:var(--text-secondary);text-align:left;padding:8px 12px;border-bottom:1px solid var(--line)}.task-history-table th:first-child{width:auto;padding-left:16px}.task-history-table th:nth-child(2){width:112px}.task-history-table th:nth-child(3){width:112px}.task-history-table th:nth-child(4){width:90px}.task-history-table th:nth-child(5){width:76px}.task-action-cell{text-align:right!important}.task-history-table td{padding:11px 12px;border-bottom:1px solid var(--line-subtle);vertical-align:middle;font-variant-numeric:tabular-nums}.task-history-table td:first-child{padding-left:16px}.task-history-table tbody tr:nth-child(even){background:var(--row-stripe)}.task-history-table tbody tr:hover{background:var(--hover)}.task-history-table tr.selected{background:var(--file-selected)!important}.task-row-name{display:block;max-width:100%;padding:0;min-height:22px;border:0;background:transparent;color:var(--text);font-size:13px;font-weight:500;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;text-align:left;border-radius:2px}.task-row-path{font-size:11px;color:var(--muted);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;margin-top:4px}.task-time-cell{font-size:11px;color:var(--text-secondary)}.task-time-cell small{display:block;color:var(--muted);font-size:11px;margin-top:3px}.task-detail-heading{display:flex;align-items:center;gap:8px;padding:12px 16px;min-height:53px;border-bottom:1px solid var(--line-subtle);flex:none}.task-detail-heading>span{font-size:11px;color:var(--muted)}.task-detail-close{margin-left:auto}.task-detail-scroll{overflow:auto;flex:1;min-height:0}.task-detail-section{padding:16px;border-bottom:1px solid var(--line-subtle)}.task-detail-title{display:flex;align-items:center;justify-content:space-between;gap:8px;margin-bottom:14px}.task-detail-title h3{font-size:13px}.task-metadata{display:grid;grid-template-columns:60px minmax(0,1fr);gap:8px;font-size:12px;margin:0}.task-metadata dt{color:var(--muted)}.task-metadata dd{margin:0;overflow-wrap:anywhere;min-width:0;line-height:1.6}.task-metadata .mono{font-size:11px}.task-metrics{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));margin-top:16px;font-size:11px;color:var(--muted)}.task-metrics>div{border-left:1px solid var(--line-subtle);padding:0 10px}.task-metrics>div:first-child{border:0;padding-left:0}.task-metrics strong{display:block;font-size:18px;color:var(--text);font-variant-numeric:tabular-nums}.task-metrics .has-error strong{color:var(--danger)}.task-inline-alert{display:flex;gap:7px;margin-top:12px;padding:10px;background:var(--danger-bg);color:var(--danger);border-radius:5px;overflow-wrap:anywhere}.task-inline-alert>svg{width:14px;height:14px;margin-top:3px}.task-inline-alert p{font-size:12px;min-width:0}.task-rollback-summary{padding-top:12px;margin-top:14px;border-top:1px solid var(--line-subtle);font-size:11px}.task-rollback-summary>span{margin-right:5px}.task-rollback-summary p,.task-rollback-note{margin-top:7px;font-size:11px;color:var(--text-secondary)}.task-rollback-summary .error-text{color:var(--danger)}.task-execution-heading{display:flex;align-items:center;justify-content:space-between;gap:8px}.task-execution-heading h3{font-size:12px;font-weight:500;white-space:nowrap}.task-execution-heading h3 span{color:var(--muted);font-weight:400}.task-history .button{height:32px;min-height:32px;border-radius:999px;box-shadow:none;font-size:12px;padding:4px 11px}.task-history .task-detail-trigger{height:28px;min-height:28px;padding:3px 10px;font-size:11px;border:0;border-radius:4px;background:transparent}.task-history .task-detail-trigger:hover:not(:disabled){background:var(--hover)}.task-history .task-details-toggle{height:28px;min-height:28px;font-size:11px;padding:3px 9px;gap:4px}.task-details-toggle svg{width:12px;height:12px}.task-errors-filter{display:flex;align-items:center;gap:6px;font-size:11px;color:var(--muted);margin:14px 0}.task-execution-list{padding:0;margin:0;list-style:none}.task-execution-list li{padding:12px 0;border-top:1px solid var(--line-subtle)}.task-execution-list li:first-child{border:0;padding-top:0}.task-item-heading{display:flex;align-items:flex-start;gap:8px;justify-content:space-between;font-size:12px}.task-item-heading>span:first-child{overflow-wrap:anywhere;min-width:0}.task-execution-list dl{display:grid;grid-template-columns:28px minmax(0,1fr);gap:5px 7px;font-size:11px;color:var(--muted);margin:8px 0 0}.task-execution-list dd{margin:0;overflow-wrap:anywhere}.task-execution-list .error-text{font-size:11px;margin-top:7px}.task-detail-actions{display:flex;align-items:center;gap:12px;flex:none;padding:10px 12px;border-top:1px solid var(--line);background:var(--panel)}.task-detail-primary-actions{display:flex;justify-content:flex-end;align-items:center;gap:6px;flex-wrap:wrap;margin-left:auto;min-width:0;flex:1}.task-detail-actions .task-delete-record{height:32px;width:32px;border-radius:50%;flex:none;align-self:flex-end}.task-delete-record:hover:not(:disabled){color:var(--danger);background:var(--danger-bg)}.task-history .task-rollback-trigger{background:var(--danger-fill);border-color:var(--danger-fill);color:var(--on-danger)}.task-history .task-rollback-trigger:hover:not(:disabled){background:var(--danger-fill-hover);border-color:var(--danger-fill-hover)}.task-history .task-rollback-trigger:disabled{background:var(--danger-fill);border-color:var(--danger-fill)}.task-detail-actions .button{font-size:11px;padding:4px 10px;gap:5px}.task-detail-actions svg{width:14px;height:14px}.task-empty{display:flex;flex-direction:column;align-items:center;justify-content:center;gap:12px;padding:32px;min-height:230px;height:100%;text-align:center;color:var(--muted)}.task-empty>svg{width:27px;height:27px}.task-empty h2{font-size:13px;font-weight:500;color:var(--text-secondary)}.task-empty p{font-size:12px;max-width:270px}.task-detail-placeholder{padding:32px 18px;text-align:center;font-size:12px;color:var(--muted)}.task-muted,.task-progress-caption{color:var(--muted);font-size:11px;margin-top:12px;overflow-wrap:anywhere}.task-rollback-dialog{width:min(480px,calc(100% - 32px));max-height:calc(100dvh - 32px);padding:20px;border:1px solid var(--line);border-radius:9px;background:var(--panel);color:var(--text);overflow:auto}.task-rollback-dialog::backdrop{background:var(--backdrop)}.task-rollback-dialog h2{font-size:14px;margin-bottom:12px}.task-rollback-dialog p{font-size:12px;overflow-wrap:anywhere}.task-rollback-rule{margin-top:8px;color:var(--muted);font-size:11px!important}.task-rollback-paths{overflow:auto;max-height:230px;padding:0;margin:14px 0 0;list-style:none}.task-rollback-paths li{padding:9px 0;border-top:1px solid var(--line-subtle)}.task-rollback-paths span{display:block;font-size:11px;color:var(--muted);margin-bottom:3px}.task-rollback-paths p{font-size:11px;margin-bottom:5px}.task-rollback-dialog .dialog-actions{margin-top:16px;flex-wrap:wrap}
@container(max-width:650px){.task-count-cell,.task-history-table .task-time-cell{display:none}.task-filters{padding:10px;gap:6px}.task-search{flex-basis:100%}.task-filters :deep(.app-select){flex:1;width:auto}.task-history-table th:nth-child(2){width:106px}.task-history-table th:nth-child(5){width:66px}.task-history-table td,.task-history-table th{padding-left:9px;padding-right:9px}}
@media(max-width:650px){.task-detail-section{padding:13px}.task-detail-heading{padding:10px 13px;min-height:49px}.task-detail-actions{padding:10px}.task-detail-actions .button{font-size:12px}}
.task-date-filter{display:flex;align-items:center;gap:6px;height:32px;padding:0 10px;border:none;border-radius:5px;background:var(--field-bg);color:var(--text);font-size:12px;white-space:nowrap}
.task-date-filter:hover{background:var(--field-hover)}
.task-date-filter.applied{background:var(--accent-subtle);color:var(--accent)}
.task-date-filter svg{width:14px;height:14px}
.task-calendar{width:296px}
@container(max-width:650px){.task-filters :deep(.app-select){min-width:106px}}
</style>
