<script setup lang="ts">
import {computed,onUnmounted,reactive,ref,watch} from 'vue'
import {ArrowRight,Check,Close,FolderOpened,Loading,Operation,Plus,Refresh,Warning} from '@element-plus/icons-vue'
import {api} from '../api'
import {friendlyError} from '../errors'
import {vScrollbars} from '../scrollbars'
import {base,size,extractionTarget,pathKey} from '../format'
import type {Config,Entry,Group,Move,Plan,Task,TreeNode} from '../types'
import type {FeatureContext} from '../feature-window'
import FeatureHeader from './FeatureHeader.vue'
import HelpTip from './HelpTip.vue'
import DirectoryCard from './DirectoryCard.vue'
import {useDirectoryValidation} from '../directory-validation'
import MoveDirectoryPicker from './MoveDirectoryPicker.vue'
import AppSelect from './AppSelect.vue'
import PreviewTree from './PreviewTree.vue'
import FileIcon from './FileIcon.vue'
import TaskDetails from './TaskDetails.vue'
const props=defineProps<{running:boolean}>()
const emit=defineEmits<{back:[];busy:[value:boolean];notice:[message:string,type?:'success'|'error']}>()
const config=reactive<Config>({mode:'merge',duplicate:'suffix',sources:[],target:'',prefix:false,rule:'numeric',separator:'whitespace',length:3,pattern:'^([A-Z]+-[0-9]+)',unmatched:'keep',strict:true})
const directories=useDirectoryValidation(()=>Object.fromEntries([...config.sources.map((source,i)=>['source'+i,source.path]),['target',config.target]]),['target'])
const duplicateSources=computed(()=>new Set(config.sources.map(source=>pathKey(source.path))).size!==config.sources.length)
function commitDirectory(key:string){void directories.commit(key).then(valid=>{if(valid)schedulePreview()})}
function sourceError(i:number){return config.sources.some((source,j)=>i!==j&&pathKey(source.path)===pathKey(config.sources[i]!.path))?'该目录已在来源列表中':directories.errors['source'+i]}
const plan=ref<Plan|null>(null),previewLoading=ref(false),previewError=ref(''),previewTab=ref('tree'),filter=ref('all'),detail=ref<TreeNode|null>(null),previewPage=ref(0),loadingMore=ref(false)
const confirmDialog=ref<HTMLDialogElement>(),featurePicker=ref<InstanceType<typeof MoveDirectoryPicker>>()
const working=ref(false),task=ref<Task|null>(null),recoveryMode=ref(false)
const running=computed(()=>props.running||working.value)
const operationName=computed(()=>config.mode==='extract'?'递归提取文件':'归并目录')
const canExecute=computed(()=>directories.valid&&!duplicateSources.value&&!running.value&&!previewLoading.value&&!previewError.value&&!!plan.value&&!plan.value.issues.length&&plan.value.fileCount>0&&plan.value.revision===revision)
let automaticTarget=true,revision=0,disposed=false,initialized=false
let previewTimer:ReturnType<typeof setTimeout>|undefined,poll:ReturnType<typeof setTimeout>|undefined
const multiSourcePicker=ref(false)
let pickerFor:'add'|'target'|Config['sources'][number]='add'
function addDirectories(paths:string[]){for(const path of paths)if(!config.sources.some(source=>pathKey(source.path)===pathKey(path)))config.sources.push({path,depth:0})}
function showToast(message:string,type:'success'|'error'='success'){emit('notice',message,type)}
function defaultTarget(source:string){return config.mode==='extract'?extractionTarget(source):source.replace(/[\\/]+$/,'')+(source.includes('\\')?'\\':'/')+'归并结果'}
function invalidate(){clearTimeout(previewTimer);revision++;plan.value=null;detail.value=null;previewLoading.value=false;confirmDialog.value?.close()}
function saveSettings(){const {sources,target,mode,...settings}=config;localStorage.setItem('xfile.settings.'+mode,JSON.stringify(settings))}
function open(context:FeatureContext){
 initialized=false
 try{const saved=JSON.parse(localStorage.getItem('xfile.settings.'+context.kind)||localStorage.getItem('xfile.settings')||'{}');for(const key of ['duplicate','prefix','rule','separator','length','pattern','unmatched','strict'] as const)if(key in saved)(config as any)[key]=saved[key]}catch{}
 config.mode=context.kind;config.sources=context.sources?.length?(context.kind==='extract'?context.sources.slice(0,1):context.sources).map(source=>({...source})):[{path:context.directory,depth:0}]
 automaticTarget=true;config.target=defaultTarget(config.sources[0]?.path||'');initialized=true
 if(context.recoveryId)void prepareRecovery(context.recoveryId);else schedulePreview()
}
function chooseFeatureDirectory(which:typeof pickerFor){if(working.value||recoveryMode.value)return;pickerFor=which;multiSourcePicker.value=which==='add'&&config.mode==='merge';void featurePicker.value?.open(typeof which==='object'?which.path:config.sources[0]?.path||'/')}
function addSource(){chooseFeatureDirectory('add')}
function chooseTarget(){chooseFeatureDirectory('target')}
function featureDirectorySelected(directory:string){
 if(working.value||recoveryMode.value)return
 if(pickerFor==='target'){automaticTarget=false;config.target=directory;return}
 const source=typeof pickerFor==='object'?pickerFor:undefined
 if(source&&!config.sources.includes(source))return
 if(config.sources.some(other=>other!==source&&pathKey(other.path)===pathKey(directory))){showToast('该目录已在来源列表中','error');return}
 if(source)source.path=directory;else config.sources.push({path:directory,depth:0})
}
function schedulePreview(refresh=false){
 if(!initialized||working.value||recoveryMode.value)return
 invalidate();previewError.value=''
 if(props.running||!config.sources.length||!config.target||duplicateSources.value)return
 const current=revision;previewLoading.value=true
 previewTimer=setTimeout(async()=>{
  if(!await directories.validate()||current!==revision){if(current===revision)previewLoading.value=false;return}
  try{const result=await api<Plan>('Preview',JSON.parse(JSON.stringify(config)),current,refresh);if(current===revision&&!disposed){plan.value=result;previewPage.value=0;saveSettings()}}
  catch(e){if(current===revision&&!disposed)previewError.value=friendlyError(e)}
  finally{if(current===revision)previewLoading.value=false}
 },250)
}
watch(()=>config.sources[0]?.path,source=>{if(!recoveryMode.value&&(automaticTarget||!config.target.trim())){automaticTarget=true;config.target=source?defaultTarget(source):''}})
watch(()=>JSON.stringify(config),()=>schedulePreview())
watch(()=>props.running,value=>{if(value){invalidate()}else if(!working.value){if(recoveryMode.value&&recoveryID)void prepareRecovery(recoveryID);else schedulePreview(true)}})
async function loadMore(){
 if(!plan.value||loadingMore.value)return
 loadingMore.value=true;const id=plan.value.id
 try{
  if(plan.value.files.length<plan.value.fileCount){const data=await api<Move[]>('PlanPage',id,plan.value.files.length,false);if(plan.value?.id===id)plan.value.files.push(...data)}
  if(plan.value?.id===id&&plan.value.existing.length<plan.value.existingCount){const data=await api<Entry[]>('PlanPage',id,plan.value.existing.length,true);if(plan.value?.id===id)plan.value.existing.push(...data)}
 }catch(e){previewError.value=friendlyError(e)}finally{loadingMore.value=false}
}
async function start(){
 if(!plan.value||!canExecute.value)return
 confirmDialog.value?.close()
 if(!await directories.validate(true)){invalidate();return}
 if(!canExecute.value||!plan.value)return
 const current=plan.value
 working.value=true;emit('busy',true)
 try{const id=await api<string>('Start',current.id,current.revision);task.value={...await api<Task>('MergeTask',id),id};void refreshTask(id)}
 catch(e){showToast(friendlyError(e),'error');working.value=false;emit('busy',false);schedulePreview(true)}
}
async function refreshTask(id:string){
 if(disposed)return
 try{
  const current=await api<Task>('MergeTask',id)
  if(current.id!==id){working.value=false;emit('busy',false);showToast('任务已结束，请在任务与日志中查看结果');schedulePreview(true);return}
  task.value=current
  if(current.status!=='running'){
   working.value=false;emit('busy',false);recoveryMode.value=false;recoveryID=''
   if(current.status==='succeeded')showToast('移动完成，文件数量与内容校验通过')
   schedulePreview(true);return
  }
 }catch(e){showToast(friendlyError(e),'error')}
 if(!disposed)poll=setTimeout(()=>refreshTask(id),400)
}
async function cancelTask(){if(task.value)try{await api('Cancel',task.value.id)}catch(e){showToast(friendlyError(e),'error')}}
async function openReports(id:string){try{await api('OpenReports',id)}catch(e){showToast(friendlyError(e),'error')}}
async function exportReports(id:string){try{const path=await api<string>('ExportReports',id);if(path)showToast('报告已导出到 '+path)}catch(e){showToast(friendlyError(e),'error')}}
let recoveryID=''
async function prepareRecovery(id:string){
 recoveryID=id;recoveryMode.value=true
 if(running.value){invalidate();return}
 invalidate();recoveryMode.value=true;previewLoading.value=true;previewError.value=''
 const current=revision
 try{
  const result=await api<Plan>('PrepareRecovery',id,current)
  if(current!==revision||disposed)return
  Object.assign(config,{mode:config.mode,duplicate:'suffix'},result.config);await directories.validate(true);if(current!==revision||disposed)return;plan.value=result
  showToast('恢复计划仅包含尚未移动的文件。已完成文件不会重复处理。')
 }catch(e){if(current===revision)previewError.value=friendlyError(e)}finally{if(current===revision)previewLoading.value=false}
}
function inspectGroup(group:Group){detail.value={key:group.name,name:group.name||base(config.target),dir:true,existing:false,renamed:!!group.name&&group.original!==group.name,sources:[group.source],children:[],group:[group]}}
function refresh(){if(!initialized||working.value||props.running)return;if(recoveryMode.value&&recoveryID)void prepareRecovery(recoveryID);else schedulePreview(true)}
defineExpose({open,prepareRecovery,refresh})
onUnmounted(()=>{disposed=true;invalidate();clearTimeout(poll)})
const filteredMoves=computed(()=>plan.value?.files.filter(f=>filter.value!=='renamed'||f.renamed)||[])
const movePage=computed(()=>filteredMoves.value.slice(previewPage.value*100,previewPage.value*100+100))
const unmatched=computed(()=>plan.value?.groups.filter(g=>!g.matched).length||0)
const tree=computed(()=>{
 const root:TreeNode={key:'',name:'',dir:true,existing:false,renamed:false,sources:[],children:[]}
 const byPath=new Map<string,TreeNode>()
 function add(target:string,dir:boolean,existing:boolean,source?:string,renamed=false){
  const targetRoot=plan.value!.config.target.replace(/[\\/]+$/,'')
  const rel=target.slice(targetRoot.length).replace(/^[\\/]+/,'');if(!rel)return
  const parts=rel.split(/[\\/]/);let node=root;let key=''
  parts.forEach((name,index)=>{key+=(key?'/':'')+name;let child=byPath.get(key);if(!child){child={key,name,dir:index<parts.length-1||dir,existing,renamed:false,sources:[],children:[]};node.children.push(child);byPath.set(key,child)};if(existing)child.existing=true;if(index===parts.length-1){if(source&&!child.sources.includes(source))child.sources.push(source);child.renamed=renamed};node=child})
 }
 if(!plan.value)return []
 for(const e of plan.value.existing)add(e.path,e.dir,true)
 for(const g of plan.value.groups){const dest=plan.value.config.target.replace(/[\\/]+$/,'')+'/'+g.name;add(dest,true,false,g.source);const n=byPath.get(g.name);if(n){n.group??=[];n.group.push(g)}}
 for(const f of plan.value.files)add(f.target,false,false,f.source,f.renamed)
 function sort(n:TreeNode){n.children.sort((a,b)=>Number(b.dir)-Number(a.dir)||a.name.localeCompare(b.name,'zh-CN',{numeric:true}));n.children.forEach(sort)}sort(root);return root.children
})

</script>
<template>
 <div class="merge-page">
    <FeatureHeader :title="operationName" :help="config.mode==='extract'?'递归提取所有普通文件，集中移动到一个目录。':'调整规则，在右侧查看操作后的目录结构。'" @back="emit('back')"/>
    <div class="merge-workspace">
     <section v-scrollbars class="config-panel"><fieldset :disabled="working||recoveryMode">
      <div class="form-section"><div class="section-title"><h2 class="with-help">来源目录<HelpTip label="来源目录说明" :text="config.mode==='extract'?'递归处理全部层级，目标子目录会自动排除。':'深度 0：直接处理选中目录及其全部内容。'"/></h2><button v-if="config.mode!=='extract'" class="text-button" @click="addSource"><Plus/>添加</button></div>
       <DirectoryCard v-for="(source,i) in config.sources" :key="i" v-model:path="source.path" :input-label="config.mode==='extract'?'提取来源目录':`来源目录 ${i+1}`" :error="sourceError(i)" :pending="directories.pending['source'+i]" :disabled="working||recoveryMode" :removable="config.mode!=='extract'" @edit="directories.edit('source'+i)" @commit="commitDirectory('source'+i)" @choose="chooseFeatureDirectory(source)" @remove="config.sources.splice(i,1)"><label v-if="config.mode!=='extract'" class="depth-field"><span class="with-help">查找相对深度<HelpTip label="查找深度说明" text="深度 0 直接处理选中目录及其全部内容；深度 1 从直接子目录查找，依此类推。"/></span><input type="number" v-model.number="source.depth" min="0" max="128" aria-label="查找相对深度"/></label></DirectoryCard>
       <div v-if="!config.sources.length" class="mini-empty">请添加至少一个来源目录</div>
      </div>
      <div class="form-section directory-group-continuation"><h2 class="with-help">目标目录<HelpTip label="目标目录说明" :text="(config.mode==='extract'?'默认保存到第一个来源目录下的 result-当天日期，可自行修改目标路径。':'默认保存到第一个来源目录下的归并结果，可自行修改目标路径。')+'目标目录不存在时将在执行时自动创建。可以位于来源目录内；整个目标目录会从来源扫描中排除，已有文件保留。'"/></h2><DirectoryCard :path="config.target" input-label="目标目录" label="选择目标目录" :error="directories.errors.target" :pending="directories.pending.target" :disabled="working||recoveryMode" @update:path="config.target=$event;automaticTarget=false" @edit="directories.edit('target')" @commit="commitDirectory('target')" @choose="chooseTarget"/>
      </div>
      <div v-if="config.mode!=='extract'" class="form-section"><h2 class="with-help">目标目录名<HelpTip label="目标目录名说明" text="默认使用完整目录名，例如“1.2 检验资料”。启用前缀后，可按规则提取目录名。"/></h2><label class="option-check"><input type="checkbox" v-model="config.prefix"/><span>仅保留目录名前缀</span></label>
       <template v-if="config.prefix"><label class="form-label"><span class="with-help">提取方式<HelpTip label="前缀提取说明" :text="config.rule==='numeric'?'1.2 检验资料 → 1.2。支持 001、1.2.3；编号后须为空白或名称结束。':config.rule==='separator'?'取第一个分隔符之前的内容。':config.rule==='length'?'提取名称开头指定数量的可见字符。':'从开头匹配，有捕获组时取第一组。使用 Go 正则语法。'"/></span><AppSelect v-model="config.rule" :disabled="working||recoveryMode" aria-label="前缀提取方式" :options="[{value:'numeric',label:'数字编号（推荐）'},{value:'separator',label:'分隔符之前'},{value:'length',label:'前 N 个字符'},{value:'regex',label:'自定义正则（高级）'}]"/></label>
        <template v-if="config.rule==='separator'"><label class="form-label"><span class="with-help">分隔文本<HelpTip label="分隔文本说明" text="取第一个分隔符之前的内容。whitespace 表示空白，也可输入 _、- 等。"/></span><input v-model="config.separator" aria-label="分隔文本" placeholder="输入分隔文本"/></label><div class="preset-buttons"><button @click="config.separator='whitespace'">空白</button><button @click="config.separator='_'">下划线 _</button><button @click="config.separator='-'">短横线 -</button></div></template>
        <label v-if="config.rule==='length'" class="form-label"><span class="with-help">字符数量<HelpTip label="字符数量说明" text="中文与 emoji 按可见字符计算。"/></span><input type="number" v-model.number="config.length" min="1" max="255" aria-label="前缀字符数量"/></label>
        <label v-if="config.rule==='regex'" class="form-label"><span class="with-help">正则表达式<HelpTip label="正则表达式说明" text="从开头匹配，有捕获组时取第一组。使用 Go 正则语法。"/></span><input class="mono" v-model="config.pattern" aria-label="正则表达式"/></label>
        <label class="form-label">未匹配时<AppSelect v-model="config.unmatched" :disabled="working||recoveryMode" aria-label="未匹配处理" :options="[{value:'keep',label:'保留完整名称并提示'},{value:'block',label:'阻止执行，先修正规则'}]"/></label>
       </template>
      </div>
      <div v-if="config.mode==='extract'" class="form-section"><h2 class="with-help">重复名称如何命名<HelpTip label="重名处理说明" text="保留扩展名，连续寻找可用名称。已有文件和本批次文件均不会被覆盖。"/></h2><label class="form-label">重名处理<AppSelect v-model="config.duplicate" :disabled="working||recoveryMode" aria-label="重名处理" :options="[{value:'suffix',label:'追加序号：文件名__2.ext'},{value:'parentheses',label:'括号序号：文件名 (2).ext'},{value:'block',label:'遇到重名阻止执行'}]"/></label></div>
      <div class="form-section safety-summary"><h2 class="with-help">文件保护<HelpTip label="文件保护说明" :text="(config.mode==='extract'?'按所选规则处理重名，不覆盖文件；文件集中到目标根目录，保留源空目录。':'同名文件自动添加 __2、__3；保留内部子目录结构。')+'逐文件校验内容并记录移动日志；跨磁盘验证副本后才删除来源。'"/></h2></div>
     </fieldset></section>
     <section class="preview-panel">
      <div class="preview-heading"><div><h2 class="with-help">{{recoveryMode?'恢复任务预览':'结果预览'}}<HelpTip label="结果预览说明" text="设置完成后，目录结构、合并关系和文件改名会自动显示在这里。更改配置后自动更新，也可刷新预览。"/></h2><p :title="config.target">{{config.target||'请选择目标目录'}}</p></div><button class="button small" :disabled="running" @click="recoveryMode&&plan?.recoveryFrom?prepareRecovery(plan.recoveryFrom):schedulePreview(true)"><Refresh :class="{spin:previewLoading}"/>刷新预览</button></div>
      <div v-scrollbars v-if="task" class="feature-task-result"><TaskDetails :task="task" @close="task=null" @cancel="cancelTask" @reports="openReports" @export="exportReports" @recovery="prepareRecovery" @rescan="schedulePreview(true)"/></div>
      <div class="preview-tabs"><button :class="{active:previewTab==='tree'}" @click="previewTab='tree'">目录结构</button><button :class="{active:previewTab==='mapping'}" @click="previewTab='mapping'">目录映射</button><button :class="{active:previewTab==='changes'}" @click="previewTab='changes'">文件明细</button><span v-if="previewLoading" class="updating"><Loading class="spin"/>正在更新…</span><span v-else-if="plan&&!previewError" class="ready"><Check/>预览已就绪</span></div>
      <div v-if="previewError" class="inline-error" role="alert"><Warning/>{{previewError}}</div>
      <div v-scrollbars v-if="plan?.issues.length" class="issue-box"><strong>请先处理 {{plan.issues.length}} 个问题</strong><ul><li v-for="issue in plan.issues.slice(0,8)" :key="issue">{{friendlyError(issue)}}</li></ul><span v-if="plan.issues.length>8">还有 {{plan.issues.length-8}} 项，请缩小范围后检查。</span></div>
      <div v-scrollbars :class="['preview-body',{stale:previewLoading||previewError}]" :aria-busy="previewLoading">
       <div v-if="!plan" class="empty-state"><Operation/><h2>{{previewLoading?'正在构建预览…':'先选择来源与目标'}}</h2></div>
       <template v-else>
        <div v-if="previewTab==='tree'" class="tree-view"><div class="tree-root"><FileIcon :name="plan.config.target" dir/>{{base(plan.config.target)}}<span class="badge neutral">目标目录</span></div><PreviewTree :nodes="tree" @inspect="detail=$event"/></div>
        <div v-else-if="previewTab==='mapping'" class="mapping-view"><div v-for="g in plan.groups" :key="g.source" class="mapping-row" @click="inspectGroup(g)"><div><strong>{{g.original}}</strong><p :title="g.source">{{g.source}}</p></div><ArrowRight/><div><strong>{{g.name||base(config.target)}}</strong><p>{{g.count}} 个文件 <span v-if="!g.matched" class="amber-text">· 未匹配，保留原名</span></p></div></div></div>
        <template v-else><div class="detail-filters"><button :class="{active:filter==='all'}" @click="filter='all';previewPage=0">全部文件</button><button :class="{active:filter==='renamed'}" @click="filter='renamed';previewPage=0">重名改名 {{plan.renamedCount}}</button></div><div class="changes-list"><div v-for="f in movePage" :key="f.source" class="change-row"><FileIcon :name="f.target"/><div><div :title="f.source">{{f.source}}</div><div class="target-line" :title="f.target">→ {{f.target}}</div></div><span v-if="f.renamed" class="badge amber">重名改名</span><span class="file-size">{{size(f.size)}}</span></div></div><div v-if="filteredMoves.length>100" class="pagination"><button class="button small" :disabled="previewPage===0" @click="previewPage--">上一页</button><span>{{previewPage+1}} / {{Math.ceil(filteredMoves.length/100)}}</span><button class="button small" :disabled="(previewPage+1)*100>=filteredMoves.length" @click="previewPage++">下一页</button></div></template>
        <div v-if="plan.files.length<plan.fileCount||plan.existing.length<plan.existingCount" class="load-more"><p class="with-help">已显示 {{plan.files.length}} / {{plan.fileCount}} 个任务文件、{{plan.existing.length}} / {{plan.existingCount}} 个已有项目<HelpTip label="预览分页说明" text="计划已完整计算；加载更多仅增加预览中显示的项目，不影响移动范围。"/></p><button class="button small" :disabled="loadingMore" @click="loadMore">{{loadingMore?'正在加载…':'加载更多预览项目'}}</button></div>
        <details v-if="plan.excluded.length" class="excluded"><summary>{{plan.excluded.length}} 个排除项<HelpTip label="排除项说明" text="链接、特殊文件或选定深度以上的文件不会参与移动。"/></summary><p v-for="x in plan.excluded.slice(0,100)" :key="x">{{x}}</p></details>
       </template>
      </div>
      <div v-scrollbars v-if="detail" class="node-detail"><button class="icon-button" aria-label="关闭条目详情" @click="detail=null"><Close/></button><strong class="with-help">{{detail.name}}<HelpTip v-if="detail.existing||detail.renamed" label="条目说明" :text="(detail.existing?'目标中已有的内容会保留。':'')+(detail.renamed?(detail.dir?'按前缀规则映射目标目录名。':'同名文件将自动改名，不覆盖已有文件。'):'')"/></strong><p>目标：{{config.target}}/{{detail.key}}</p><p v-for="s in detail.sources" :key="s">来源：{{s}}</p></div>
     </section>
    </div>
    <footer class="merge-footer"><div :class="{stale:previewLoading||previewError}"><strong>{{plan?.fileCount??0}}</strong> 个文件 <span>·</span> {{plan?.groups.length??0}} 个来源 → {{plan?.groupCount??0}} 个{{config.mode==='extract'?'目标目录':'分组'}} <span>·</span> 改名 {{plan?.renamedCount??0}} <span>·</span> 未匹配 {{unmatched}}<small>{{previewLoading?'正在更新，上一版结果仅供参考':plan?size(plan.bytes)+(plan.issues.length?' · 请先处理问题':''):'等待配置'}}</small></div><button class="button primary" :disabled="!canExecute" @click="confirmDialog?.showModal()"><Operation/>执行移动</button></footer>

 <MoveDirectoryPicker ref="featurePicker" :multiple="multiSourcePicker" @select-many="addDirectories" purpose="select" @select="featureDirectorySelected"/>
  <dialog v-scrollbars ref="confirmDialog" class="confirm-dialog"><div class="dialog-icon"><Operation/></div><h2>确认按当前预览移动？</h2><p>将 {{plan?.fileCount}} 个文件{{config.mode==='extract'?'提取到目标目录':'归并到 '+(plan?.groupCount??0)+' 个目标分组'}}，重名改名 {{plan?.renamedCount}} 个。</p><div class="confirm-target">{{config.target}}</div><p class="muted">执行前会重新核对来源与目标。文件将离开原位置，目标已有文件保留，原目录中的空文件夹会保留。</p><div class="dialog-actions"><button class="button" @click="confirmDialog?.close()">返回调整</button><button class="button primary" :disabled="!canExecute" @click="start">确认移动</button></div></dialog>
 </div>
</template>
<style scoped>
.merge-page{display:flex;flex:1;flex-direction:column;min-width:0;min-height:0}.feature-task-result{max-height:240px;overflow:auto;flex-shrink:0;border-bottom:1px solid var(--line)}
</style>
