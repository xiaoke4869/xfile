<script setup lang="ts">
import { computed,nextTick,onUnmounted,ref,watch } from 'vue'
import { FolderOpened,Loading,Refresh } from '@element-plus/icons-vue'
import { vScrollbars } from '../scrollbars'
import { api } from '../api'
import { friendlyError } from '../errors'
import type { DirectoryCreationPlan,OperationResult } from '../types'
import FileIcon from './FileIcon.vue'
import AppSelect from './AppSelect.vue'
import MoveDirectoryPicker from './MoveDirectoryPicker.vue'
import DirectoryCard from './DirectoryCard.vue'
import {useDirectoryValidation} from '../directory-validation'
import FeatureHeader from './FeatureHeader.vue'

const props=defineProps<{running:boolean;active:boolean}>()
const emit=defineEmits<{busy:[value:boolean];changed:[];back:[]}>()
const picker=ref<InstanceType<typeof MoveDirectoryPicker>>(),input=ref<HTMLTextAreaElement>()
const directory=ref(''),format=ref<'paths'|'tabs'>('paths'),text=ref(''),loading=ref(false),working=ref(false)
const directories=useDirectoryValidation(()=>({directory:directory.value}))
function commitDirectory(){void directories.commit('directory').then(valid=>{if(valid)schedule()})}
const error=ref(''),preview=ref<DirectoryCreationPlan>(),result=ref<OperationResult>()
let revision=0,timer:ReturnType<typeof setTimeout>|undefined
const options=[{value:'paths' as const,label:'路径列表（每行一个相对路径）'},{value:'tabs' as const,label:'Tab 缩进（每行一个目录名称）'}]
const canCreate=computed(()=>directories.valid&&!props.running&&!working.value&&!loading.value&&!error.value&&!result.value&&!!preview.value?.create&&!preview.value.issues.length)
const placeholder=computed(()=>format.value==='paths'?'项目甲/01_需求资料\n项目甲/02_原始素材/图片':'项目甲\n\t01_需求资料\n\t02_原始素材\n\t\t图片')
function invalidate(){clearTimeout(timer);revision++;loading.value=false;preview.value=undefined}
function schedule(){
 invalidate();error.value='';result.value=undefined
 if(!props.active||props.running||working.value)return
 if(!text.value.trim()){void directories.validate();return}
 loading.value=true
 const id=revision,args=[directory.value,text.value,format.value]
 timer=setTimeout(async()=>{
  if(!await directories.validate()||id!==revision){if(id===revision)loading.value=false;return}
  try{const data=await api<DirectoryCreationPlan>('PreviewTextDirectories',...args);if(id===revision)preview.value=data}
  catch(e){if(id===revision)error.value=friendlyError(e)}
  finally{if(id===revision)loading.value=false}
 },180)
}
watch([directory,format,text],schedule)
watch(()=>props.active,active=>{
 if(active){if(!result.value)schedule()}
 else{clearTimeout(timer);revision++;loading.value=false;picker.value?.cancel()}
})
async function open(initial:string){
 invalidate();directory.value=initial;error.value='';result.value=undefined
 await nextTick();schedule();input.value?.focus({preventScroll:true})
}
function back(){if(!working.value)emit('back')}
function chooseDirectory(target:string){directory.value=target}
function tabKey(event:KeyboardEvent){
 if(event.key!=='Tab'||format.value!=='tabs'||event.altKey||event.ctrlKey||event.metaKey)return
 event.preventDefault()
 const el=event.target as HTMLTextAreaElement,start=el.selectionStart,end=el.selectionEnd,value=text.value
 if(!event.shiftKey&&start===end){
  text.value=value.slice(0,start)+'\t'+value.slice(end)
  nextTick(()=>el.setSelectionRange(start+1,start+1));return
 }
 const from=value.lastIndexOf('\n',start-1)+1
 const to=end>start&&value[end-1]==='\n'?end-1:end
 const block=value.slice(from,to),lines=block.split('\n')
 const changed=lines.map(line=>event.shiftKey?line.replace(/^\t/,''):'\t'+line).join('\n')
 const firstDelta=event.shiftKey?(lines[0]?.startsWith('\t')?-1:0):1
 text.value=value.slice(0,from)+changed+value.slice(to)
 nextTick(()=>el.setSelectionRange(Math.max(from,start+firstDelta),Math.max(from,to+changed.length-block.length)))
}
async function create(){
 if(!canCreate.value||!preview.value)return
 if(!await directories.validate(true)){invalidate();return}
 if(!canCreate.value||!preview.value)return
 const plan=preview.value
 working.value=true;emit('busy',true);error.value=''
 try{
  result.value=await api<OperationResult>('CreateTextDirectories',directory.value,text.value,format.value,plan.id)
  emit('changed')
 }catch(e){error.value=friendlyError(e);preview.value=undefined;emit('changed')}
 finally{working.value=false;emit('busy',false)}
}
function refresh(){if(!working.value&&!result.value)schedule()}
watch(()=>props.running,value=>{if(!working.value){if(value)invalidate();else refresh()}})
defineExpose({open,refresh})
onUnmounted(invalidate)
</script>

<template>
 <div class="text-directories-page" aria-labelledby="text-directories-title">
  <FeatureHeader title="从文本创建目录" title-id="text-directories-title" :disabled="working" @back="back"/>
  <div class="merge-workspace">
   <section v-scrollbars class="config-panel directory-input" aria-label="目录创建配置">
    <fieldset :disabled="working">
     <div class="form-section"><h2>创建位置</h2><DirectoryCard v-model:path="directory" input-label="创建位置" label="选择目录" :error="directories.errors.directory" :pending="directories.pending.directory" :disabled="working" @edit="directories.edit('directory')" @commit="commitDirectory" @choose="picker?.open(directory)"/></div>
     <div class="form-section"><h2>输入格式</h2><label class="form-label">目录文本格式<AppSelect v-model="format" :options="options" :disabled="working" aria-label="目录文本格式"/></label></div>
     <div class="form-section directory-text-section directory-group-continuation"><label for="directory-text-input">目录文本</label><textarea id="directory-text-input" ref="input" v-model="text" :disabled="working" :placeholder="placeholder" spellcheck="false" @keydown="tabKey"></textarea><p>{{format==='paths'?'每行一个相对路径，用 / 分隔层级。':'行首每个 Tab 表示一层，Shift+Tab 取消缩进；使用鼠标离开输入区。'}}所有名称均创建为目录；已有目录保留。</p></div>
    </fieldset>
   </section>
   <section class="preview-panel directory-preview" aria-label="目录创建预览" :aria-busy="loading">
    <div class="preview-heading"><div><h2>结果预览</h2><p :title="directory">{{directory||'请选择创建位置'}}</p></div><button type="button" class="button small" :disabled="working||!text.trim()" @click="schedule"><Refresh :class="{spin:loading}"/>刷新预览</button></div>
    <div class="preview-tabs"><span>目录结构</span><span v-if="loading" class="updating"><Loading class="spin"/>正在更新…</span><span v-else-if="preview&&!error&&!preview.issues.length" class="ready">预览已就绪</span></div>
    <div v-scrollbars v-if="error||preview?.issues.length" class="directory-errors inline-error" role="alert"><p v-if="error">{{error}}</p><p v-for="(issue,index) in preview?.issues||[]" :key="index">{{issue}}</p></div>
    <div v-scrollbars v-if="result" class="directory-results" role="status"><strong>已创建 {{result.items.filter(item=>!item.error).length}} 个目录<span v-if="result.items.some(item=>item.error)">，失败 {{result.items.filter(item=>item.error).length}} 个</span></strong><p v-for="item in result.items.filter(item=>item.error)" :key="item.target">{{item.target}}：{{friendlyError(item.error)}}</p></div>
    <div v-scrollbars class="preview-body directory-preview-scroll">
     <div v-if="!preview" class="empty-state"><FolderOpened/><h2>{{loading?'正在检查目录…':'输入文本后查看最终目录结构'}}</h2></div>
     <div v-for="item in preview?.items||[]" :key="item.path" class="directory-preview-row" :class="{'directory-conflict':!!item.error}" :style="{paddingLeft:`${22+item.depth*18}px`}" :title="item.error?`${item.relative}：${item.error}`:item.path"><FileIcon :name="item.relative" dir/><span>{{item.relative.split('/').pop()}}</span><small class="badge neutral">{{item.error?'冲突':item.existing?'已有':'新建'}}</small></div>
    </div>
   </section>
  </div>
  <footer class="merge-footer"><div><strong>{{preview?.create??0}}</strong> 个新建目录 <span>·</span> 已有 {{preview?.existing??0}}<small>{{loading?'正在更新预览':result?'创建结果已显示，请核对结果':error||preview?.issues.length?'请先处理预览中的问题':'仅创建目录，不覆盖或删除已有内容'}}</small></div><button type="button" class="button primary" :disabled="!canCreate" @click="create">{{working?'正在创建…':`创建目录${preview?.create?'（'+preview.create+'）':''}`}}</button></footer>
  <MoveDirectoryPicker ref="picker" purpose="select" @select="chooseDirectory"/>
 </div>
</template>

<style scoped>
.text-directories-page{display:flex;flex-direction:column;flex:1;min-width:0;min-height:0}
.directory-input fieldset{display:flex;flex-direction:column;min-height:100%}.directory-text-section{display:flex;flex-direction:column;flex:1;gap:12px}.directory-text-section>label{font-size:13px;font-weight:650}.directory-text-section textarea{resize:vertical;min-height:220px;flex:1;width:100%;border:1px solid transparent;border-radius:5px;padding:10px;font:13px/1.8 ui-monospace,SFMono-Regular,Menlo,monospace;tab-size:4;white-space:pre;overflow:auto;background:var(--field-bg);color:inherit}.directory-text-section p{font-size:11px;line-height:1.7;color:var(--muted)}
.preview-tabs>span:first-child{font-size:11px;padding:11px 0;border-bottom:2px solid var(--muted);color:var(--accent)}.directory-preview-scroll{padding:8px 0}.directory-preview-row{display:flex;align-items:center;gap:8px;min-width:max-content;padding:8px 22px;font-size:12px}.directory-preview-row :deep(svg){width:20px;height:20px;flex-shrink:0}.directory-conflict,.directory-conflict small{color:var(--danger)}
.directory-errors{display:block;max-height:150px;overflow:auto;flex-shrink:0}.directory-results{max-height:150px;overflow:auto;padding:14px 22px;border-bottom:1px solid var(--line);background:var(--success-bg);font-size:12px;flex-shrink:0}.directory-results p{color:var(--danger);overflow-wrap:anywhere}.directory-errors p,.directory-results p{margin:4px 0}
.directory-text-section textarea:not(:disabled):hover{background:var(--field-hover)}
.directory-text-section textarea:focus{border-color:var(--accent-border);background:var(--field-bg)}
.directory-text-section textarea:disabled{background:var(--field-disabled-bg);color:var(--field-disabled-text)}
</style>
