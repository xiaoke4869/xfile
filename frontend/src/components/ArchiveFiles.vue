<script setup lang="ts">
import { computed,nextTick,onUnmounted,reactive,ref,watch } from 'vue'
import { ArrowRight,Close,Delete,FolderOpened,Loading,Plus,Refresh } from '@element-plus/icons-vue'
import { api } from '../api'
import { friendlyError } from '../errors'
import { base,size,taskStatus } from '../format'
import { vScrollbars } from '../scrollbars'
import type { ArchiveConfig,ArchivePlan,ArchiveTypeRules,Task,TreeNode } from '../types'
import AppSelect from './AppSelect.vue'
import MoveDirectoryPicker from './MoveDirectoryPicker.vue'
import FileIcon from './FileIcon.vue'
import VirtualList from './VirtualList.vue'
import DirectoryCard from './DirectoryCard.vue'
import {useDirectoryValidation} from '../directory-validation'
import FeatureHeader from './FeatureHeader.vue'

const props=defineProps<{active:boolean;running:boolean}>()
const emit=defineEmits<{back:[];busy:[value:boolean];changed:[];task:[value:Task];saving:[value:boolean]}>()
const config=reactive<ArchiveConfig>({source:'',target:'',primary:'type',secondary:'',dateGranularity:'month',recursive:true,hidden:false,duplicate:'suffix'})
const directories=useDirectoryValidation(()=>({source:config.source,target:config.target}),['target'])
function commitDirectory(key:string){void directories.commit(key).then(valid=>{if(valid)schedule()})}
const picker=ref<InstanceType<typeof MoveDirectoryPicker>>(),confirm=ref<HTMLDialogElement>()
const preview=ref<ArchivePlan>(),result=ref<Task>(),detail=ref<Task>(),error=ref(''),loading=ref(false),working=ref(false),cancelling=ref(false)
const tab=ref<'tree'|'changes'|'excluded'>('tree'),selectedNode=ref<TreeNode>()
const dimensions=[{value:'type',label:'文件类型'},{value:'date',label:'修改日期'},{value:'size',label:'文件大小'}]
const secondaryOptions=computed(()=>[{value:'',label:'不使用次级分类'},...dimensions.filter(option=>option.value!==config.primary)])
const dateOptions=[{value:'month',label:'按年月（2026-11）'},{value:'year',label:'按年（2026）'}]
const duplicateOptions=[{value:'suffix',label:'自动追加 __2、__3'},{value:'block',label:'重名时阻止整批归档'}]
const typeUsed=computed(()=>config.primary==='type'||config.secondary==='type')
const typeDraft=ref<ArchiveTypeRules>(),savedTypes=ref(''),typesLoading=ref(false),typesSaving=ref(false),typesError=ref(''),typesNotice=ref('')
const typeDialog=ref<HTMLDialogElement>(),typesBody=ref<HTMLElement>(),typesOpen=ref(false)
type TypeKey=number|'other'|'noExtension'
const selectedType=ref<TypeKey>(0),extensionInput=ref(''),extensionField=ref<HTMLInputElement>(),typeNameField=ref<HTMLInputElement>(),typesValidated=ref(false)
const deletedType=ref<{category:ArchiveTypeRules['categories'][number];index:number}>()
const typeDirty=computed(()=>!!typeDraft.value&&(JSON.stringify(typeDraft.value)!==savedTypes.value||!!extensionInput.value.trim()))
const selectedCategory=computed(()=>typeof selectedType.value==='number'?typeDraft.value?.categories[selectedType.value]:undefined)
const selectedTypeName=computed({
 get:()=>selectedCategory.value?.name||(typeDraft.value&&typeof selectedType.value==='string'?typeDraft.value[selectedType.value]:''),
 set:(value:string)=>{if(selectedCategory.value)selectedCategory.value.name=value;else if(typeDraft.value&&typeof selectedType.value==='string')typeDraft.value[selectedType.value]=value},
})
const typeEntries=computed(()=>typeDraft.value?[
 ...typeDraft.value.categories.map((category,key)=>({key:key as TypeKey,name:category.name||'未命名分类',count:splitExtensions(category.extensions).length,retained:false})),
 {key:'other' as TypeKey,name:typeDraft.value.other||'其他文件',count:0,retained:true},
 {key:'noExtension' as TypeKey,name:typeDraft.value.noExtension||'无扩展名',count:0,retained:true},
]:[])
const typeErrors=computed(()=>{
 const errors:Record<string,{name:string;extensions:string}>={},names=new Map<string,TypeKey>(),extensions=new Map<string,number>()
 if(!typeDraft.value)return errors
 for(const entry of typeEntries.value){
  const value:string=typeof entry.key==='number'?typeDraft.value.categories[entry.key]!.name:typeDraft.value[entry.key]
  const error=errors[entry.key]={name:directoryNameError(value),extensions:''},key:string=value.normalize('NFC').toLowerCase()
  if(names.has(key)){
   const previous=names.get(key)!
   error.name||=`目录名称与“${typeEntries.value.find(item=>item.key===previous)!.name}”重复`
   errors[previous]!.name||=`目录名称“${value}”重复`
  }else names.set(key,entry.key)
 }
 typeDraft.value.categories.forEach((category,index)=>{
  const tokens=splitExtensions(category.extensions),error=errors[index]!
  if(!tokens.length)error.extensions='请至少添加一个后缀'
  for(const ext of tokens){
   if(ext==='.'||ext.split('.').length!==2||directoryNameError('file'+ext))error.extensions||=`后缀“${ext}”无效，请填写单段后缀，例如 .jpg`
   const previous=extensions.get(ext)
   if(previous!==undefined&&previous!==index){
    error.extensions||=`后缀 ${ext} 同时属于“${typeDraft.value!.categories[previous]!.name||'未命名分类'}”`
    errors[previous]!.extensions||=`后缀 ${ext} 同时属于“${category.name||'未命名分类'}”`
   }else extensions.set(ext,index)
  }
 })
 return errors
})
const selectedTypeErrors=computed(()=>typesValidated.value?typeErrors.value[selectedType.value]:undefined)
function directoryNameError(name:string){
 if(!name)return '请填写归档目录名'
 if(name==='.'||name==='..'||/[\\/\x00-\x1f<>:"|?*]/.test(name)||/[. ]$/.test(name))return '目录名称无效：不能使用路径、特殊字符或以空格、句点结尾'
 if(/^(CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9])(?:\.|$)/i.test(name))return '目录名称无效：请避开 Windows 保留名称'
 return ''
}
function splitExtensions(value:string){return [...new Set(value.split(/[\s,，]+/).filter(Boolean).map(ext=>ext.startsWith('.')?ext.toLowerCase():'.'+ext.toLowerCase()))]}
function commitExtensions(value=extensionInput.value){
 if(!selectedCategory.value)return
 selectedCategory.value.extensions=splitExtensions(selectedCategory.value.extensions+' '+value).join(' ')
 extensionInput.value=''
}
function inputExtensions(event:Event){extensionInput.value=(event.target as HTMLInputElement).value;if(!(event as InputEvent).isComposing&&/[\s,，]/.test(extensionInput.value))commitExtensions()}
function pasteExtensions(event:ClipboardEvent){commitExtensions(event.clipboardData?.getData('text')||'')}
function selectType(key:TypeKey){commitExtensions();selectedType.value=key}
function navigateTypes(event:KeyboardEvent){
 const index=typeEntries.value.findIndex(entry=>entry.key===selectedType.value)
 const next=event.key==='ArrowDown'?Math.min(index+1,typeEntries.value.length-1):event.key==='ArrowUp'?Math.max(index-1,0):event.key==='Home'?0:event.key==='End'?typeEntries.value.length-1:-1
 if(next<0||typesSaving.value)return
 event.preventDefault();selectType(typeEntries.value[next]!.key)
 void nextTick(()=>typeDialog.value?.querySelector<HTMLButtonElement>('[role="option"][aria-selected="true"]')?.focus())
}
function addType(){
 if(!typeDraft.value)return
 commitExtensions();typeDraft.value.categories.push({name:'',extensions:''});selectedType.value=typeDraft.value.categories.length-1;typesValidated.value=false
 void nextTick(()=>{typeNameField.value?.focus();typeDialog.value?.querySelector('[role="option"][aria-selected="true"]')?.scrollIntoView({block:'nearest'})})
}
function deleteType(){
 if(!typeDraft.value||typeof selectedType.value!=='number')return
 commitExtensions()
 const index=selectedType.value,category=typeDraft.value.categories.splice(index,1)[0]!
 deletedType.value={category,index};selectedType.value=typeDraft.value.categories.length?Math.min(index,typeDraft.value.categories.length-1):'other'
 void nextTick(()=>typeDialog.value?.querySelector<HTMLButtonElement>('.types-undo button')?.focus())
}
function undoDeleteType(){
 if(!deletedType.value||!typeDraft.value)return
 commitExtensions()
 const {category,index}=deletedType.value,position=Math.min(index,typeDraft.value.categories.length)
 typeDraft.value.categories.splice(position,0,category);selectedType.value=position;deletedType.value=undefined
 void nextTick(()=>{typeNameField.value?.focus();typeDialog.value?.querySelector('[role="option"][aria-selected="true"]')?.scrollIntoView({block:'nearest'})})
}
function removeExtension(index:number){
 if(!selectedCategory.value)return
 const tokens=splitExtensions(selectedCategory.value.extensions);tokens.splice(index,1);selectedCategory.value.extensions=tokens.join(' ')
 void nextTick(()=>{
  const buttons=typeDialog.value?.querySelectorAll<HTMLButtonElement>('.extension-tag button')
  if(buttons?.length)buttons[Math.min(index,buttons.length-1)]!.focus();else extensionField.value?.focus()
 })
}
const typesBlocking=computed(()=>typesOpen.value||typesSaving.value||typeUsed.value&&(typesLoading.value||!!typesError.value||!savedTypes.value))
let typesRevision=0
let typesTrigger:HTMLElement|undefined
const canExecute=computed(()=>directories.valid&&!typesBlocking.value&&!props.running&&!working.value&&!loading.value&&!error.value&&!result.value&&!!preview.value?.files.length&&!preview.value.issues.length)
const dateUsed=computed(()=>config.primary==='date'||config.secondary==='date')
let revision=Date.now()*1000,timer:ReturnType<typeof setTimeout>|undefined,poll:ReturnType<typeof setTimeout>|undefined,pickerFor:'source'|'target'='source',disposed=false
let automaticTarget=true
let scanRevision:number|undefined
const scanNotice=ref(''),collapsed=ref(new Set<string>())
function defaultTarget(source:string){return source.replace(/[\\/]+$/,'')+(source.includes('\\')?'\\':'/')+'归档结果'}
function invalidate(){
 clearTimeout(timer);revision++
 if(scanRevision!==undefined){const cancelledRevision=scanRevision;scanRevision=undefined;void api('CancelArchivePreview',cancelledRevision).catch(()=>{})}
 loading.value=false;preview.value=undefined;selectedNode.value=undefined;confirm.value?.close()
}
function cancelScan(){invalidate();error.value='';scanNotice.value='扫描已取消，可重新预览。'}
function schedule(){
 invalidate();error.value='';scanNotice.value='';result.value=undefined;detail.value=undefined
 if(!props.active||props.running||working.value||typesBlocking.value||!config.source||!config.target.trim())return
 loading.value=true
 const id=revision,args={...config}
 timer=setTimeout(async()=>{
  if(!await directories.validate()||id!==revision){if(id===revision)loading.value=false;return}
  scanRevision=id
  try{const plan=await api<ArchivePlan>('PreviewArchiveWithRevision',args,id);if(id===revision){collapsed.value=new Set();preview.value=plan}}
  catch(e){if(id===revision)error.value=friendlyError(e)}
  finally{if(scanRevision===id)scanRevision=undefined;if(id===revision)loading.value=false}
 },250)
}
async function loadTypes(){
 const id=++typesRevision
 typesLoading.value=true;typesError.value='';typesNotice.value='';typeDraft.value=undefined;savedTypes.value='';invalidate()
 try{
  const rules=await api<ArchiveTypeRules>('ArchiveTypeRules')
  if(id!==typesRevision||!props.active)return
  savedTypes.value=JSON.stringify(rules);typeDraft.value=rules
  selectedType.value=rules.categories.length?0:'other'
 }catch(e){if(id===typesRevision)typesError.value=friendlyError(e)}
 finally{if(id===typesRevision){typesLoading.value=false;if(!typesError.value)schedule();if(typesOpen.value&&typeDraft.value){await nextTick();typeNameField.value?.focus()}}}
}
async function saveTypes(){
 if(!typesOpen.value||!typeDirty.value||!typeDraft.value||working.value||props.running||typesLoading.value||typesSaving.value)return
 commitExtensions();typesValidated.value=true
 const invalid=typeEntries.value.find(entry=>typeErrors.value[entry.key]?.name||typeErrors.value[entry.key]?.extensions)
 if(invalid){
  if(!typeErrors.value[selectedType.value]?.name&&!typeErrors.value[selectedType.value]?.extensions)selectedType.value=invalid.key
  await nextTick();if(selectedTypeErrors.value?.name)typeNameField.value?.focus();else extensionField.value?.focus()
  return
 }
 typesSaving.value=true;emit('saving',true);typesError.value='';typesNotice.value='';invalidate()
 let saved=false
 try{
  const rules=await api<ArchiveTypeRules>('SaveArchiveTypeRules',JSON.parse(JSON.stringify(typeDraft.value)))
  savedTypes.value=JSON.stringify(rules);typeDraft.value=rules;typesNotice.value='配置已保存';saved=true
 }catch(e){typesError.value=friendlyError(e)}
 finally{typesSaving.value=false;emit('saving',false);if(saved){closeTypes();schedule()}}
}
async function editTypes(){
 if(working.value||props.running||typesSaving.value)return
 typesTrigger=document.activeElement instanceof HTMLElement?document.activeElement:undefined
 typeDraft.value=savedTypes.value?JSON.parse(savedTypes.value):undefined
 selectedType.value=typeDraft.value?.categories.length?0:'other';extensionInput.value='';deletedType.value=undefined;typesValidated.value=false
 if(savedTypes.value)typesError.value=''
 typesOpen.value=true
 await nextTick();typeDialog.value?.showModal();if(typesBody.value)typesBody.value.scrollTop=0
 typeNameField.value?.focus()
 if(!savedTypes.value&&!typesLoading.value)void loadTypes()
}
function closeTypes(){
 const wasOpen=typesOpen.value
 typesOpen.value=false;typeDialog.value?.close()
 extensionInput.value='';deletedType.value=undefined;typesValidated.value=false
 typeDraft.value=savedTypes.value?JSON.parse(savedTypes.value):undefined
 if(savedTypes.value)typesError.value=''
 if(wasOpen)void nextTick(()=>{if(props.active&&typesTrigger?.isConnected)typesTrigger.focus({preventScroll:true})})
}
function cancelTypes(){
 if(typesSaving.value||!typesOpen.value)return
 closeTypes()
 if(!preview.value&&!result.value)schedule()
}
watch(typeDraft,()=>{
 if(typesOpen.value&&typeDraft.value)typesError.value=''
},{deep:true})
watch([()=>props.active,typeUsed],([active,used])=>{
 if(active&&used&&!savedTypes.value&&!typesLoading.value)void loadTypes()
 if(!active){typesRevision++;typesLoading.value=false}
})
watch(()=>config.primary,()=>{if(config.secondary===config.primary)config.secondary=''})
watch(config,schedule)
watch(()=>props.active,active=>{if(active){if(!working.value&&!result.value)schedule()}else{cancelTypes();invalidate();picker.value?.cancel()}})
async function open(source:string){
 closeTypes();invalidate();automaticTarget=true;config.source=source;config.target=defaultTarget(source);result.value=undefined;detail.value=undefined;tab.value='tree';typeDraft.value=undefined;savedTypes.value='';typesError.value='';typesNotice.value='';await nextTick();if(typeUsed.value){if(!typesLoading.value)void loadTypes()}else schedule()
}
function choose(which:'source'|'target'){
 if(working.value)return
 pickerFor=which;picker.value?.open(config.source)
}
function selectedDirectory(path:string){
 if(pickerFor==='source'){
  config.source=path;if(automaticTarget||!config.target.trim()){automaticTarget=true;config.target=defaultTarget(path)}
 }else{automaticTarget=false;config.target=path}
}
const tree=computed(()=>{
 const root:TreeNode[]=[],nodes=new Map<string,TreeNode>()
 function add(path:string,dir:boolean,existing:boolean,source?:string,renamed=false){
  const parts=path.replace(/\\/g,'/').split('/').filter(Boolean)
  let children=root,key=''
  parts.forEach((name,index)=>{
   key+=(key?'/':'')+name
   let node=nodes.get(key)
   if(!node){node={key,name,dir:index<parts.length-1||dir,existing,renamed:false,sources:[],children:[]};nodes.set(key,node);children.push(node)}
   if(index===parts.length-1){node.existing=existing;node.renamed=renamed;if(source)node.sources.push(source)}
   children=node.children
  })
 }
 const target=preview.value?.config.target.replace(/\\/g,'/').replace(/\/$/,'')
 for(const entry of preview.value?.existing||[])add(entry.path.replace(/\\/g,'/').slice((target?.length||0)+1),entry.dir,true,entry.path)
 for(const file of preview.value?.files||[])add(file.relative,false,false,file.source,file.renamed)
 function sort(items:TreeNode[]){items.sort((a,b)=>Number(b.dir)-Number(a.dir)||a.name.localeCompare(b.name,'zh-CN'));for(const node of items)sort(node.children)}
 sort(root);return root
})
const treeRows=computed(()=>{
 const rows:{node:TreeNode;depth:number}[]=[]
 function add(nodes:TreeNode[],depth:number){for(const node of nodes){rows.push({node,depth});if(node.dir&&!collapsed.value.has(node.key))add(node.children,depth+1)}}
 add(tree.value,0);return rows
})
const treeDirectoryKeys=computed(()=>{
 const keys:string[]=[]
 function collect(nodes:TreeNode[]){for(const node of nodes)if(node.dir){keys.push(node.key);collect(node.children)}}
 collect(tree.value);return keys
})
const treeReset=ref(0)
const treeControlsDisabled=computed(()=>loading.value||!preview.value||!treeDirectoryKeys.value.length)
function setTreeExpanded(expanded:boolean){
 if(treeControlsDisabled.value)return
 collapsed.value=new Set(expanded?[]:treeDirectoryKeys.value);treeReset.value++
 if(!expanded)selectedNode.value=undefined
}
function toggleNode(key:string){if(collapsed.value.has(key))collapsed.value.delete(key);else collapsed.value.add(key)}
const failures=computed(()=>detail.value?.items?.filter(item=>item.error)||[])
async function readTask(id:string){
 if(disposed)return
 try{
  const task=await api<Task>('ArchiveTask',id);if(disposed)return
  result.value=task;emit('task',task);error.value=''
  if(task.status==='running'){poll=setTimeout(()=>readTask(id),400);return}
  working.value=false;cancelling.value=false;emit('busy',false);emit('changed')
  try{detail.value=await api<Task>('InspectTask',id)}catch(e){error.value=friendlyError(e)}
 }catch(e){if(disposed)return;error.value=friendlyError(e);poll=setTimeout(()=>readTask(id),1200)}
}
async function start(){
 if(!canExecute.value||!preview.value)return
 confirm.value?.close()
 if(!await directories.validate(true)){invalidate();return}
 if(!canExecute.value||!preview.value)return
 const plan=preview.value,args={...config};working.value=true;emit('busy',true);error.value=''
 try{const task=await api<Task>('StartArchive',args,plan.id);result.value=task;emit('task',task);void readTask(task.id)}
 catch(e){error.value=friendlyError(e);preview.value=undefined;working.value=false;emit('busy',false)}
}
async function cancel(){cancelling.value=true;try{await api('Cancel',result.value?.id)}catch(e){error.value=friendlyError(e);cancelling.value=false}}
function back(){if(!working.value&&!typesSaving.value)emit('back')}
function refresh(){if(!working.value&&!result.value)schedule()}
watch(()=>props.running,value=>{if(!working.value){if(value)invalidate();else refresh()}})
defineExpose({open,refresh})
onUnmounted(()=>{disposed=true;typesRevision++;invalidate();clearTimeout(poll)})
</script>

<template>
 <div class="archive-page" aria-labelledby="archive-title">
  <FeatureHeader title="按属性归档" title-id="archive-title" :disabled="working||typesSaving" @back="back"/>
  <div class="merge-workspace">
   <section v-scrollbars class="config-panel" aria-label="归档配置">
    <fieldset :disabled="working||typesSaving">
     <div class="form-section"><h2>来源目录</h2><DirectoryCard v-model:path="config.source" input-label="归档来源目录" :error="directories.errors.source" :pending="directories.pending.source" :disabled="working||typesSaving" @edit="directories.edit('source')" @commit="commitDirectory('source')" @choose="choose('source')"/><label class="inline-check"><input v-model="config.recursive" type="checkbox"/>包含子目录中的文件</label><label class="inline-check"><input v-model="config.hidden" type="checkbox"/>包含隐藏文件和目录</label><p class="archive-hint archive-limits">来源与目标合计最多扫描 10,000 个文件及目录，每次最长 30 秒。超限时请缩小目录或关闭递归。</p></div>
     <div class="form-section directory-group-continuation"><h2>目标目录</h2><DirectoryCard :path="config.target" input-label="归档目标目录" label="选择目标目录" :error="directories.errors.target" :pending="directories.pending.target" :disabled="working||typesSaving" @update:path="config.target=$event;automaticTarget=false" @edit="directories.edit('target')" @commit="commitDirectory('target')" @choose="choose('target')"/></div>
     <div class="form-section"><h2>分类规则</h2><label class="form-label">主分类<AppSelect v-model="config.primary" :options="dimensions" :disabled="working||typesSaving" aria-label="主分类"/></label><button v-if="config.primary==='type'" class="text-button type-config-entry" :disabled="working||typesSaving" @click="editTypes">编辑类型配置</button><label class="form-label">次级分类<AppSelect v-model="config.secondary" :options="secondaryOptions" :disabled="working||typesSaving" aria-label="次级分类"/></label><button v-if="config.secondary==='type'" class="text-button type-config-entry" :disabled="working||typesSaving" @click="editTypes">编辑类型配置</button><label v-if="dateUsed" class="form-label">修改日期分组<AppSelect v-model="config.dateGranularity" :options="dateOptions" :disabled="working||typesSaving" aria-label="修改日期分组"/></label><p v-if="config.primary==='size'||config.secondary==='size'" class="archive-hint">小于 1 MiB、1–10 MiB、10–100 MiB、100 MiB–1 GiB、至少 1 GiB；每档包含下限，不含上限。</p></div>
     <div v-if="typeUsed&&!typesOpen&&(typesLoading||typesError)" class="types-feedback" :class="{'error-text':!!typesError}" :role="typesError?'alert':'status'"><span>{{typesLoading?'正在读取类型配置…':typesError}}</span><button v-if="typesError" class="text-button" :disabled="typesLoading||working" @click="loadTypes">重新读取</button></div><p v-if="typeUsed&&typesNotice&&!typesOpen" class="types-saved" role="status">{{typesNotice}}</p><div class="form-section"><h2>重名处理</h2><AppSelect v-model="config.duplicate" :options="duplicateOptions" :disabled="working||typesSaving" aria-label="归档重名处理"/></div>
    </fieldset>
   </section>
   <section class="preview-panel" aria-label="归档预览" :aria-busy="loading">
    <div class="preview-heading"><div><h2>结果预览</h2><p :title="config.target">{{config.target||'请选择目标目录'}}</p></div><button v-if="loading" class="button small" @click="cancelScan">取消扫描</button><button v-else class="button small" :disabled="working||!config.target.trim()" @click="schedule"><Refresh/>刷新预览</button></div>
    <div class="preview-tabs"><button :class="{active:tab==='tree'}" @click="tab='tree'">目录结构</button><button :class="{active:tab==='changes'}" @click="tab='changes'">变更明细</button><button :class="{active:tab==='excluded'}" @click="tab='excluded'">排除项 {{preview?.excluded.length||0}}</button><span v-if="loading" class="updating"><Loading class="spin"/>正在更新…</span><div v-if="tab==='tree'" class="archive-tree-actions" role="group" aria-label="目录树操作"><button type="button" class="text-button" :disabled="treeControlsDisabled" @click="setTreeExpanded(true)">全部展开</button><button type="button" class="text-button" :disabled="treeControlsDisabled" @click="setTreeExpanded(false)">全部收起</button></div></div>

    <div v-if="error||preview?.issues.length" class="archive-errors inline-error" role="alert"><p v-if="error">{{error}}</p><VirtualList v-if="preview?.issues.length" :items="preview.issues" :row-height="36" :reset-key="preview.id" :style="{height:Math.min(preview.issues.length*36,108)+'px',flex:'none'}"><template #default="{item}"><p class="archive-issue ellipsis" :title="item">{{item}}</p></template></VirtualList></div>
    <div v-if="result" class="archive-result" role="status"><strong>{{taskStatus(result)}} · {{result.moved}} / {{result.total}} 个文件</strong><div class="progress-track"><div :style="{width:(result.total?result.moved/result.total*100:0)+'%'}"></div></div><p v-if="working" class="archive-path" :title="result.current">{{base(result.current||'正在核对…')}}<template v-if="result.copyBytes"> · 已复制 {{size(result.copyBytes)}}</template></p><p v-if="result.error" class="error-text">{{friendlyError(result.error)}}</p><p v-if="!working">结果已记录到任务与日志，已完成的移动不会自动回滚。</p></div>
    <div class="preview-body archive-preview-body archive-virtual-body">
     <div v-if="!preview" class="empty-state"><FolderOpened/><h2>{{loading?'正在扫描文件…':scanNotice||'配置归档规则后查看结果'}}</h2></div>
     <template v-else-if="tab==='tree'">
      <VirtualList v-if="tree.length" :items="treeRows" :row-height="35" :reset-key="`${preview.id}:${treeReset}`" aria-label="归档目录树"><template #default="{item:{node,depth}}">
       <div class="tree-row" :style="{paddingLeft:`${18+depth*22}px`}" :title="node.name" @click="selectedNode=node">
        <button v-if="node.dir" class="icon-button disclosure" :aria-label="`${collapsed.has(node.key)?'展开':'收起'} ${node.name}`" @click.stop="toggleNode(node.key)"><ArrowRight :class="{rotated:!collapsed.has(node.key)}"/></button><span v-else class="disclosure-spacer"></span>
        <FileIcon :name="node.name" :dir="node.dir"/><span class="ellipsis">{{node.name}}</span><span v-if="node.renamed" class="badge amber">重名改名</span><span v-else-if="node.existing" class="badge neutral">已有</span><span v-else class="badge green">{{node.dir?'将创建':'将移入'}}</span>
       </div>
      </template></VirtualList>
      <div v-else class="empty-state"><h2>没有可归档的文件</h2></div>
      <div v-if="selectedNode" class="archive-inspect"><strong>{{selectedNode.name}}</strong><VirtualList :items="selectedNode.sources" :row-height="30" :reset-key="selectedNode.key" :style="{height:Math.min(selectedNode.sources.length*30,60)+'px',flex:'none'}"><template #default="{item}"><p class="ellipsis" :title="item">{{item}}</p></template></VirtualList></div>
     </template>
     <VirtualList v-else-if="tab==='changes'" :key="'changes'" :items="preview.files" :row-height="112" :reset-key="preview.id" aria-label="归档变更明细"><template #default="{item:file}"><article class="archive-change"><strong class="ellipsis" :title="base(file.target)">{{base(file.target)}} <small v-if="file.renamed" class="badge amber">重名改名</small></strong><p class="ellipsis" :title="file.source">来源：{{file.source}}</p><p class="ellipsis" :title="file.target">目标：{{file.target}}</p><span>{{size(file.size)}}</span></article></template></VirtualList>
     <template v-else-if="tab==='excluded'"><VirtualList v-if="preview.excluded.length" :key="'excluded'" :items="preview.excluded" :row-height="40" :reset-key="preview.id" aria-label="归档排除项"><template #default="{item}"><p class="archive-excluded ellipsis" :title="item">{{item}}</p></template></VirtualList><div v-else class="empty-state"><h2>没有排除项</h2></div></template>
     <div v-if="failures.length" class="archive-errors archive-failures" aria-label="归档失败明细"><h3>未完成项目</h3><VirtualList :items="failures" :row-height="40" :style="{height:Math.min(failures.length*40,80)+'px',flex:'none'}"><template #default="{item}"><p class="archive-issue ellipsis" :title="`${item.source} → ${item.target}：${friendlyError(item.error)}`">{{item.source}} → {{item.target}}：{{friendlyError(item.error)}}</p></template></VirtualList></div>
    </div>

   </section>
  </div>
  <footer class="merge-footer"><div><strong>{{preview?.files.length||0}}</strong> 个文件 <span>·</span> {{size(preview?.bytes||0)}} <span>·</span> 重名改名 {{preview?.renamed||0}}<small>{{working?'归档进行中，取消只停止后续处理':result?'归档结果已显示':loading?'正在更新预览':preview?.issues.length||error?'请处理问题后重新预览':'文件将移出原位置，已有内容不覆盖'}}</small></div><button v-if="working" class="button" :disabled="cancelling" @click="cancel">{{cancelling?'正在取消…':'取消归档'}}</button><button v-else class="button primary" :disabled="!canExecute" @click="confirm?.showModal()">执行归档</button></footer>
  <dialog ref="typeDialog" class="confirm-dialog archive-types-dialog" aria-labelledby="archive-types-title" @cancel.prevent="cancelTypes" @close="cancelTypes">
   <form @submit.prevent="saveTypes">
    <header class="types-dialog-heading"><div><h2 id="archive-types-title">文件类型配置</h2><p>设置文件后缀与归档目录的对应关系。</p></div><button type="button" class="icon-button" aria-label="关闭类型配置" :disabled="typesSaving" @click="cancelTypes"><Close/></button></header>
    <div v-if="typesLoading||typesError" class="types-feedback" :class="{'error-text':!!typesError}" :role="typesError?'alert':'status'"><span>{{typesLoading?'正在读取类型配置…':typesError}}</span><button v-if="typesError&&!typeDraft" type="button" class="text-button" :disabled="typesLoading||typesSaving" @click="loadTypes">重新读取</button></div>
    <fieldset v-if="typeDraft" class="types-workspace" :disabled="working||typesSaving||typesLoading">
     <aside class="types-sidebar">
      <div class="types-list-heading"><h3>文件分类 <span>{{typeDraft.categories.length+2}}</span></h3><button type="button" class="button small" @click="addType"><Plus/>新增分类</button></div>
      <div ref="typesBody" v-scrollbars="'y'" class="types-category-list" role="listbox" aria-label="文件分类" @keydown="navigateTypes">
       <button v-for="entry in typeEntries" :key="entry.key" type="button" role="option" :aria-label="entry.name" :aria-selected="selectedType===entry.key" :tabindex="selectedType===entry.key?0:-1" class="types-category" :class="{selected:selectedType===entry.key,'retained-category':entry.retained,'invalid-category':typesValidated&&(typeErrors[entry.key]?.name||typeErrors[entry.key]?.extensions)}" @click="selectType(entry.key)">
        <span class="types-category-name">{{entry.name}}</span><span class="types-category-count">{{entry.retained?'保留':entry.count}}</span>
       </button>
      </div>
     </aside>
     <div class="types-detail">
      <div v-scrollbars="'y'" class="types-detail-body" :key="selectedType">
       <div class="types-detail-heading"><h3>{{selectedCategory?selectedCategory.name||'新建分类':selectedType==='other'?'其他文件':'无扩展名'}}</h3><p>{{selectedCategory?'匹配以下后缀的文件将归入此目录。':'此分类用于接收未归入普通分类的文件。'}}</p></div>
       <div class="type-field">
        <label for="archive-type-name">归档目录名</label>
        <input id="archive-type-name" ref="typeNameField" v-model="selectedTypeName" aria-label="归档目录名" :aria-invalid="!!selectedTypeErrors?.name" :aria-describedby="selectedTypeErrors?.name?'archive-type-name-error':'archive-type-name-help'" placeholder="例如：图片" autocomplete="off" @keydown.enter="if(!$event.isComposing){$event.preventDefault();extensionField?.focus()}"/>
        <p v-if="selectedTypeErrors?.name" id="archive-type-name-error" class="type-field-error" role="alert">{{selectedTypeErrors.name}}</p><p v-else id="archive-type-name-help" class="type-field-help">归档时创建的文件夹名称，不含路径。</p>
       </div>
       <div v-if="selectedCategory" class="type-field">
        <div class="type-field-heading"><label id="archive-type-extensions-label" for="archive-type-extension-input">匹配后缀</label><span>{{splitExtensions(selectedCategory.extensions).length}} 个后缀</span></div>
        <div class="extension-editor" :class="{'has-error':selectedTypeErrors?.extensions}" role="group" aria-labelledby="archive-type-extensions-label">
         <div v-scrollbars="'y'" class="extension-tags">
          <span v-for="(ext,index) in splitExtensions(selectedCategory.extensions)" :key="ext" class="extension-tag"><span>{{ext}}</span><button type="button" :aria-label="`移除后缀 ${ext}`" @click="removeExtension(index)"><Close/></button></span>
          <p v-if="!splitExtensions(selectedCategory.extensions).length" class="extensions-empty">尚未添加后缀</p>
         </div>
         <input id="archive-type-extension-input" ref="extensionField" :value="extensionInput" aria-label="添加匹配后缀" :aria-invalid="!!selectedTypeErrors?.extensions" :aria-describedby="selectedTypeErrors?.extensions?'archive-type-extensions-error':'archive-type-extensions-help'" placeholder="输入后缀，按 Enter 添加" autocomplete="off" spellcheck="false" @input="inputExtensions" @blur="commitExtensions()" @paste.prevent="pasteExtensions" @keydown.enter="if(!$event.isComposing){$event.preventDefault();commitExtensions()}"/>
        </div>
        <p v-if="selectedTypeErrors?.extensions" id="archive-type-extensions-error" class="type-field-error" role="alert">{{selectedTypeErrors.extensions}}</p>
        <p id="archive-type-extensions-help" class="type-field-help">可粘贴多个后缀，用逗号、空格或换行分隔。<br/>自动补点、转小写并去重，按文件名最后一段后缀匹配。</p>
       </div>
       <div v-else class="type-retained-note"><h4>保留分类</h4><p>{{selectedType==='other'?'接收未匹配任何已配置后缀的文件。':'接收没有后缀的文件，以及 .env 等单段点文件。'}}</p><p>可以修改目录名，此分类不可删除。</p></div>
      </div>
      <div v-if="selectedCategory" class="types-delete-action"><button type="button" class="types-delete-button" @click="deleteType"><Delete/>删除分类</button><span>仅删除规则，实际文件不受影响。</span></div>
     </div>
    </fieldset>
    <div v-else class="types-loading empty-state"><h3>{{typesLoading?'正在读取配置…':'类型配置未加载'}}</h3></div>
    <div v-if="deletedType" class="types-undo" role="status"><span>已删除“{{deletedType.category.name||'未命名分类'}}”</span><button type="button" class="text-button" :disabled="typesSaving" @click="undoDeleteType">撤销删除</button></div>
    <footer class="types-actions"><span role="status">{{typesSaving?'正在保存…':typeDirty?'有未保存的修改':'已保存到本地'}}</span><button type="button" class="button small" :disabled="typesSaving" @click="cancelTypes">取消</button><button type="submit" class="button small primary" :disabled="!typeDirty||working||typesSaving||typesLoading">{{typesSaving?'正在保存…':'保存配置'}}</button></footer>
   </form>
  </dialog>
  <MoveDirectoryPicker ref="picker" purpose="select" @select="selectedDirectory"/>
  <dialog ref="confirm" class="confirm-dialog" aria-labelledby="archive-confirm-title"><h2 id="archive-confirm-title">确认按预览移动文件？</h2><p>将 {{preview?.files.length||0}} 个文件（{{size(preview?.bytes||0)}}）从以下目录移出：</p><div class="confirm-target">{{config.source}}</div><p>归档到：</p><div class="confirm-target">{{config.target}}</div><p class="muted">目标已有内容不覆盖，来源空目录保留。取消任务不回滚已完成的移动。</p><div class="dialog-actions"><button class="button" @click="confirm?.close()">返回调整</button><button class="button primary" :disabled="!canExecute" @click="start">确认归档</button></div></dialog>
 </div>
</template>

<style scoped>
.type-config-entry{display:flex;margin-top:-6px}.types-saved{padding:10px 22px;font-size:11px;color:var(--success)}
.archive-types-dialog{width:780px;max-width:calc(100vw - 40px);height:620px;max-height:calc(100dvh - 40px);padding:0;overflow:hidden;background:var(--panel);color:var(--text);border-color:var(--line)}
.archive-types-dialog form{display:flex;flex-direction:column;height:100%;min-height:0}
.types-dialog-heading{display:flex;align-items:flex-start;justify-content:space-between;gap:16px;padding:16px 24px;border-bottom:1px solid var(--line);flex-shrink:0}
.types-dialog-heading h2{font-size:16px;margin:0 0 4px;color:var(--text)}.types-dialog-heading p{font-size:12px;color:var(--muted)}.types-dialog-heading .icon-button{flex-shrink:0}
.types-workspace{display:grid;grid-template-columns:208px minmax(0,1fr);flex:1;min-width:0;min-height:0;padding:0;border:0;margin:0}
.types-sidebar{display:flex;flex-direction:column;min-height:0;min-width:0;border-right:1px solid var(--line);background:var(--surface-muted)}
.types-list-heading{display:flex;flex-direction:column;gap:12px;padding:18px 14px 14px;flex-shrink:0}.types-list-heading h3{display:flex;align-items:center;justify-content:space-between;font-size:11px;font-weight:500;color:var(--text-secondary)}.types-list-heading h3 span{font-variant-numeric:tabular-nums}.types-list-heading .button{width:100%;justify-content:center}
.types-category-list{flex:1;min-height:0;overflow:auto;padding:0 8px 12px}.types-category{display:flex;align-items:center;gap:8px;width:100%;min-height:36px;margin-bottom:3px;padding:8px 10px;border:1px solid transparent;border-radius:6px;text-align:left;color:var(--text);background:transparent;font:inherit;font-size:12px}
.types-category:hover:not(:disabled){background:var(--hover)}.types-category.selected,.types-category.selected:hover:not(:disabled){background:var(--accent-soft);color:var(--accent);border-color:var(--line)}.types-category-name{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.types-category-count{flex-shrink:0;font-size:11px;font-variant-numeric:tabular-nums;color:var(--text-secondary)}.selected .types-category-count{color:var(--accent)}.retained-category .types-category-count{font-size:10px}.types-category.invalid-category .types-category-name{color:var(--danger)}.types-category:not(.retained-category)+.retained-category{margin-top:12px}
.types-detail{display:flex;flex-direction:column;min-width:0;min-height:0}.types-detail-body{flex:1;min-height:0;overflow:auto;padding:18px 26px}.types-detail-heading{margin-bottom:14px}.types-detail-heading h3{font-size:15px;font-weight:600;margin-bottom:5px;overflow-wrap:anywhere}.types-detail-heading p{font-size:12px;color:var(--muted)}
.type-field+.type-field{margin-top:18px}.type-field label{display:block;font-size:12px;font-weight:500;margin-bottom:8px;color:var(--text)}.type-field input{width:100%;min-width:0;height:32px;padding:5px 9px;border:1px solid transparent;border-radius:5px;background:var(--field-bg);font:inherit;font-size:13px;color:var(--text)}.type-field input[aria-invalid="true"]{border-color:var(--field-error)}.type-field-heading{display:flex;align-items:baseline;justify-content:space-between;gap:10px}.type-field-heading>span{font-size:11px;color:var(--muted)}.archive-types-dialog .type-field-help{font-size:11px;line-height:1.7;color:var(--muted);margin-top:7px}.archive-types-dialog .type-field-error{font-size:12px;color:var(--danger);line-height:1.6;margin-top:7px;overflow-wrap:anywhere}
.extension-editor{border:1px solid transparent;border-radius:5px;overflow:hidden;background:var(--field-bg)}
.extension-editor:hover:not(:has(input:disabled)){background:var(--field-hover)}
.extension-editor:focus-within{border-color:var(--accent-border)}.extension-editor.has-error{border-color:var(--field-error)}.extension-tags{display:flex;align-content:flex-start;flex-wrap:wrap;gap:6px;padding:10px;min-height:90px;max-height:116px;overflow:auto}.extension-tag{display:inline-flex;align-items:center;max-width:100%;gap:5px;padding:3px 4px 3px 8px;border:1px solid var(--line);border-radius:5px;background:var(--surface-muted);color:var(--text-secondary);font:11px/1.5 ui-monospace,SFMono-Regular,Menlo,Consolas,monospace}.extension-tag>span{overflow-wrap:anywhere;min-width:0}.extension-tag button{display:grid;place-items:center;border:0;border-radius:3px;background:transparent;color:var(--muted);flex-shrink:0;width:20px;height:20px;padding:3px}.extension-tag button:hover:not(:disabled){background:var(--hover);color:var(--text)}.extension-tag svg{width:12px;height:12px}.extension-editor input{border:0;border-top:1px solid var(--line);border-radius:0;font-size:13px;padding:5px 9px;background:transparent}.archive-types-dialog .extensions-empty{font-size:12px;color:var(--muted);margin:auto}
.type-retained-note{margin-top:24px;padding:16px;background:var(--surface-muted);border:1px solid var(--line);border-radius:7px}.type-retained-note h4{font-size:12px;font-weight:500;margin-bottom:8px}.type-retained-note p{font-size:12px;color:var(--muted);margin-top:4px}
.types-delete-action{display:flex;align-items:center;flex-wrap:wrap;gap:10px;padding:12px 26px;border-top:1px solid var(--line-subtle);flex-shrink:0}.types-delete-button{display:inline-flex;align-items:center;gap:6px;padding:6px 0;border:0;background:none;color:var(--danger);font:inherit;font-size:12px}.types-delete-button svg{width:14px;height:14px}.types-delete-button:hover:not(:disabled){text-decoration:underline}.types-delete-action>span{font-size:11px;color:var(--muted)}
.types-undo{display:flex;align-items:center;justify-content:space-between;gap:12px;padding:10px 20px;background:var(--accent-subtle);border-top:1px solid var(--line);font-size:12px;flex-shrink:0}.types-undo>span{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.types-undo button{font-size:12px;flex-shrink:0}
.types-actions{display:flex;align-items:center;gap:10px;padding:14px 20px;border-top:1px solid var(--line);background:var(--surface-subtle);flex-shrink:0}.types-actions>span{font-size:11px;color:var(--muted);margin-right:auto}.archive-types-dialog .button{font-size:12px;min-height:30px;white-space:nowrap}.types-actions .button{min-width:72px}.archive-types-dialog .button svg{width:14px;height:14px}.archive-types-dialog button:focus-visible,.archive-types-dialog input:focus-visible{outline-offset:2px}.extension-editor input:focus-visible{outline-offset:-3px}.archive-types-dialog input::placeholder{color:var(--muted)}.types-loading{flex:1;min-height:0}.archive-types-dialog .types-feedback{max-height:84px;overflow:auto}
@media(max-width:640px){.types-workspace{grid-template-columns:160px minmax(0,1fr)}.types-detail-body{padding:18px 16px}.types-delete-action{padding:10px 16px}.types-dialog-heading{padding:16px 20px}.types-actions{padding:12px 16px}.types-list-heading{padding:16px 12px 12px}.types-category{padding:8px}.types-delete-action>span{display:none}}

.archive-limits{margin-top:14px}.archive-virtual-body{display:flex;flex-direction:column;overflow:hidden}.archive-virtual-body>.empty-state{flex:1}.archive-inspect{flex-shrink:0;max-height:120px;overflow:auto}.archive-virtual-body .archive-change{height:112px}.archive-change>strong{display:block}.archive-virtual-body .archive-change p{white-space:nowrap}.archive-excluded{height:40px;margin:0}.archive-issue{height:100%;line-height:36px;margin:0!important}.archive-virtual-body .tree-row{height:35px;flex-wrap:nowrap}.tree-row .ellipsis{min-width:0}.archive-failures{overflow:hidden}
.archive-page{display:flex;flex-direction:column;flex:1;min-width:0;min-height:0}.archive-path{overflow-wrap:anywhere;color:var(--muted);font-size:11px;margin-bottom:10px}.inline-check{margin-top:12px}.archive-hint{font-size:11px;line-height:1.7;color:var(--muted);margin-top:10px}.archive-preview-body{position:relative}.archive-errors{display:block;flex-shrink:0;max-height:150px;overflow:auto;padding:12px 22px;font-size:12px;color:var(--danger);overflow-wrap:anywhere}.archive-errors p{margin:5px 0}.archive-result{padding:14px 22px;border-bottom:1px solid var(--line);background:var(--success-bg);font-size:12px;flex-shrink:0}.archive-result p{font-size:11px;margin-top:10px;overflow-wrap:anywhere}.archive-inspect,.archive-change{padding:14px 22px;border-bottom:1px solid var(--line);font-size:12px}.archive-inspect p,.archive-change p{margin:7px 0;overflow-wrap:anywhere;font-size:11px;color:var(--muted)}.archive-change>span{font-size:10px;color:var(--muted)}.archive-excluded{font-size:11px;line-height:1.7;padding:10px 22px;overflow-wrap:anywhere;border-bottom:1px solid var(--line)}
.preview-tabs{flex-wrap:wrap}.archive-tree-actions{display:flex;align-items:center;gap:10px;margin-left:auto;padding:8px 0}.archive-tree-actions .text-button{font-size:11px;white-space:nowrap;color:var(--text-secondary)}.archive-tree-actions .text-button:hover:not(:disabled){color:var(--text);text-decoration:underline}.types-feedback{display:flex;align-items:center;justify-content:space-between;gap:10px;padding:10px 20px;font-size:11px;background:var(--warning-bg);border-bottom:1px solid var(--line);flex-shrink:0;overflow-wrap:anywhere}.types-feedback .text-button{white-space:nowrap}

.type-field input:not(:disabled):hover{background:var(--field-hover)}
.type-field input:focus{border-color:var(--accent-border)}
.type-field input[aria-invalid=true],.extension-editor.has-error{border-color:var(--field-error)}
.extension-editor input:is(:hover,:focus){border-color:var(--line);background:transparent}
</style>
