<script setup lang="ts">
import {computed,onUnmounted,ref,watch} from 'vue'
import {Close,Download,Loading,Refresh,SetUp} from '@element-plus/icons-vue'
import {api} from '../api'
import {base} from '../format'
import {friendlyError} from '../errors'
import {vScrollbars} from '../scrollbars'
import FeatureHeader from './FeatureHeader.vue'
import DirectoryCard from './DirectoryCard.vue'
import {useDirectoryValidation} from '../directory-validation'
import MoveDirectoryPicker from './MoveDirectoryPicker.vue'
import HelpTip from './HelpTip.vue'
const props=defineProps<{running:boolean}>()
const emit=defineEmits<{back:[];busy:[value:boolean];notice:[message:string,type?:'success'|'error']}>()
interface DirectoryEntry {name:string;relative:string;size:string;type:string;extension:string;created:string;modified:string;absolute:string;parent:string;depth:number;bytes:string}
interface DirectoryPreview {text:string;entries:DirectoryEntry[];skippedDirectories:string[];limited:boolean}
const columnDefinitions=[
 {id:'name',label:'名称',width:180},{id:'relative',label:'相对路径',width:240},{id:'type',label:'类型',width:80},{id:'extension',label:'文件类型',width:90},
 {id:'size',label:'大小',width:110},{id:'created',label:'创建时间',width:170},{id:'modified',label:'修改时间',width:170},
 {id:'absolute',label:'完整路径',width:300},{id:'parent',label:'父级路径',width:200},{id:'depth',label:'层级',width:70},{id:'bytes',label:'大小（字节）',width:130},
] as const
type ColumnID=typeof columnDefinitions[number]['id']
const selectedColumnIDs=ref<ColumnID[]>(columnDefinitions.slice(0,7).map(column=>column.id))
const visibleColumns=computed(()=>columnDefinitions.filter(column=>selectedColumnIDs.value.includes(column.id)))
const tableWidth=computed(()=>visibleColumns.value.reduce((sum,column)=>sum+column.width,0)+'px')
const columnsDialog=ref<HTMLDialogElement>(),structureRecursive=ref(true)
function exportOptions(){return {recursive:structureRecursive.value,columns:visibleColumns.value.map(column=>column.id)}}
function columnClass(id:ColumnID){return ['size','depth','bytes'].includes(id)?'structure-size':['created','modified'].includes(id)?'structure-time':''}
function cellValue(entry:DirectoryEntry,id:ColumnID){const value=entry[id];return value===undefined||value===''?'—':value}
const structureSource=ref(''),structureHidden=ref(false),structureText=ref(''),structureLoading=ref(false),structureError=ref(''),exportingStructure=ref(false)
const directories=useDirectoryValidation(()=>({source:structureSource.value}))
function editDirectory(){directories.edit('source');revision++;structureLoading.value=false;structureText.value='';structureEntries.value=[];structureError.value=''}
function commitDirectory(){void directories.commit('source').then(valid=>{if(valid)void refreshStructure()})}
const structureFormat=ref<'txt'|'csv'>('txt'),structureEntries=ref<DirectoryEntry[]>([])
const skippedDirectories=ref<string[]>([]),structureLimited=ref(false)
const skippedDetails=computed(()=>'以下目录没有读取权限，已跳过不可读内容：\n'+skippedDirectories.value.join('\n'))
const structureLimitSuffix='\n\n（已达 10000 项上限，已停止扫描）\n'
const structurePreviewText=computed(()=>structureText.value.endsWith(structureLimitSuffix)?structureText.value.slice(0,-structureLimitSuffix.length)+'\n':structureText.value)
const picker=ref<InstanceType<typeof MoveDirectoryPicker>>()
let revision=0,disposed=false
function open(path:string){structureSource.value=path;void refreshStructure()}
function setFormat(format:'txt'|'csv'){if(structureFormat.value!==format){structureFormat.value=format;void refreshStructure()}}
async function refreshStructure(){
 const current=++revision,format=structureFormat.value,options=exportOptions();structureError.value='';structureText.value='';structureEntries.value=[];skippedDirectories.value=[];structureLimited.value=false
 if(props.running){structureLoading.value=false;return}
 structureLoading.value=true
 try{
  if(!await directories.validate()||current!==revision)return
  const preview=await api<DirectoryPreview>('DirectoryPreview',structureSource.value,structureHidden.value,format==='csv',options)
  if(current===revision&&!disposed){structureEntries.value=preview.entries||[];structureText.value=preview.text;skippedDirectories.value=preview.skippedDirectories;structureLimited.value=preview.limited}
 }
 catch(e){if(current===revision&&!disposed)structureError.value=friendlyError(e)}finally{if(current===revision)structureLoading.value=false}
}
async function exportStructure(){
 if(exportingStructure.value||props.running||structureLoading.value||structureError.value||!directories.valid||!visibleColumns.value.length)return
 if(!await directories.validate(true)||!directories.valid)return
 if(exportingStructure.value||props.running||structureLoading.value||structureError.value)return
 exportingStructure.value=true;emit('busy',true)
 try{const path=await api<string>(structureFormat.value==='csv'?'ExportDirectoryCSV':'ExportDirectoryText',structureSource.value,structureHidden.value,exportOptions());if(path)emit('notice','目录结构已保存：'+path);await refreshStructure()}
 catch(e){emit('notice',friendlyError(e),'error')}finally{exportingStructure.value=false;emit('busy',false)}
}
watch(()=>props.running,()=>{if(structureSource.value)void refreshStructure()})
defineExpose({open,refresh:refreshStructure})
onUnmounted(()=>{disposed=true;revision++})
</script>

<template>
 <div class="structure-page">
    <FeatureHeader title="导出目录结构" :disabled="exportingStructure" @back="emit('back')"/>
    <div class="merge-workspace">
     <section v-scrollbars class="config-panel" aria-label="目录结构配置">
      <div class="form-section"><h2>来源目录</h2><DirectoryCard v-model:path="structureSource" input-label="目录结构来源目录" :error="directories.errors.source" :pending="directories.pending.source" :disabled="exportingStructure" @edit="editDirectory" @commit="commitDirectory" @choose="picker?.open(structureSource)"/></div>
      <div class="form-section"><h2>导出格式</h2><div class="structure-formats" role="group" aria-label="导出格式"><button type="button" :aria-pressed="structureFormat==='txt'" :disabled="exportingStructure" @click="setFormat('txt')">文本（.txt）</button><button type="button" :aria-pressed="structureFormat==='csv'" :disabled="exportingStructure" @click="setFormat('csv')">表格（.csv）</button></div></div>
      <div class="form-section"><h2>导出层级</h2><div class="structure-formats" role="group" aria-label="导出层级"><button type="button" :aria-pressed="!structureRecursive" :disabled="exportingStructure" @click="structureRecursive=false;refreshStructure()">仅当前层级</button><button type="button" :aria-pressed="structureRecursive" :disabled="exportingStructure" @click="structureRecursive=true;refreshStructure()">递归</button></div></div>
      <div class="form-section"><h2>显示范围</h2><label class="option-check"><input v-model="structureHidden" type="checkbox" :disabled="exportingStructure" @change="refreshStructure"/><span>包含隐藏项</span></label></div>
     </section>
     <section class="preview-panel" aria-label="目录结构预览" :aria-busy="structureLoading">
      <div class="preview-heading"><div><h2>结果预览</h2><p :title="structureSource">{{structureFormat==='csv'&&!structureLoading&&!structureError?structureEntries.length+' 项 · '+visibleColumns.length+' 列':structureSource}}</p></div><div class="structure-preview-actions"><button type="button" class="button small" :disabled="running||structureLoading||exportingStructure" @click="refreshStructure"><Refresh :class="{spin:structureLoading}"/>刷新</button><button v-if="structureFormat==='csv'" type="button" class="icon-button" aria-label="自定义列" title="自定义列" aria-haspopup="dialog" aria-controls="structure-columns-dialog" :disabled="exportingStructure" @click="columnsDialog?.showModal()"><SetUp/></button></div></div>
      <p v-if="!structureLoading&&!structureError&&structureLimited" class="structure-limit" role="status">已达 10000 项上限，已停止扫描</p>
      <div v-if="!structureLoading&&!structureError&&skippedDirectories.length" class="structure-incomplete" role="status"><span>结果不完整，已跳过 {{skippedDirectories.length}} 个无权限目录</span><HelpTip label="查看无权限目录" :text="skippedDetails"/></div>
      <div v-if="structureError" class="inline-error" role="alert">{{structureError}}</div>
      <div v-if="structureLoading" class="empty-state"><Loading class="spin"/><p>正在读取目录结构…</p></div>
      <pre v-scrollbars v-else-if="!structureError&&structureFormat==='txt'" class="structure-text" aria-label="目录结构文本">{{structurePreviewText||'（空目录）'}}</pre>
      <div v-scrollbars v-else-if="!structureError" class="structure-table-scroll"><table class="structure-table" aria-label="目录结构表格" :style="{minWidth:tableWidth}"><colgroup><col v-for="column in visibleColumns" :key="column.id" :style="{width:column.width+'px'}"/></colgroup><thead><tr><th v-for="column in visibleColumns" :key="column.id" scope="col" :class="columnClass(column.id)">{{column.label}}</th></tr></thead><tbody><tr v-for="entry in structureEntries" :key="entry.relative"><td v-for="column in visibleColumns" :key="column.id" :class="columnClass(column.id)">{{cellValue(entry,column.id)}}</td></tr></tbody></table><div v-if="!structureEntries.length" class="empty-state"><p>（空目录）</p></div></div>
     </section>
    </div>
    <footer class="merge-footer"><div class="structure-filename">{{base(structureSource)+(structureFormat==='csv'?'-目录结构.csv':'-目录结构.txt')}}</div><button class="button primary" :disabled="running||structureLoading||!!structureError||exportingStructure||!directories.valid||!visibleColumns.length" @click="exportStructure"><Download/>{{exportingStructure?'正在保存…':structureFormat==='csv'?'保存 CSV':'保存 TXT'}}</button></footer>

 <dialog id="structure-columns-dialog" ref="columnsDialog" class="structure-columns-dialog" aria-labelledby="structure-columns-title"><header class="structure-columns-heading"><h2 id="structure-columns-title">自定义列</h2><button type="button" class="icon-button" aria-label="关闭自定义列" @click="columnsDialog?.close()"><Close/></button></header><div class="structure-column-options"><label v-for="column in columnDefinitions" :key="column.id"><input v-model="selectedColumnIDs" type="checkbox" :value="column.id" :disabled="exportingStructure||(selectedColumnIDs.length===1&&selectedColumnIDs.includes(column.id))"/><span>{{column.label}}</span></label></div><div class="structure-columns-actions"><button type="button" class="button" @click="columnsDialog?.close()">完成</button></div></dialog>
 <MoveDirectoryPicker ref="picker" purpose="select" @select="structureSource=$event;refreshStructure()"/>
 </div>
</template>
<style scoped>
.structure-page{display:flex;flex:1;flex-direction:column;min-width:0;min-height:0}
.structure-limit{margin:0;padding:0 20px 12px;color:var(--muted);font-size:12px}
.structure-incomplete{display:flex;align-items:center;gap:4px;padding:0 20px 12px;color:var(--muted);font-size:12px}
.structure-formats{display:flex;margin-top:12px;border:1px solid var(--border-control);border-radius:var(--radius);overflow:hidden}
.structure-formats button{flex:1;min-width:0;padding:8px 4px;border:0;background:var(--panel);color:var(--muted);font-size:12px;white-space:nowrap}
.structure-formats button+button{border-left:1px solid var(--border-control)}
.structure-formats button[aria-pressed=true]{background:var(--selected-neutral);color:var(--text)}
.structure-formats button:hover:not(:disabled){background:var(--hover)}
.structure-formats button[aria-pressed=true]:hover:not(:disabled){background:var(--selected-neutral)}
.structure-table-scroll{flex:1;min-height:0;overflow:auto;padding:0 20px 20px}
.structure-table{width:100%;border-collapse:collapse;table-layout:fixed;text-align:left;font-size:12px}
.structure-table th,.structure-table td{padding:9px 10px;border-bottom:1px solid var(--line);vertical-align:middle;overflow-wrap:anywhere}
.structure-table th{position:sticky;top:0;background:var(--surface-muted);color:var(--muted);font-weight:500;z-index:1}
.structure-table .structure-size{text-align:right;white-space:nowrap;font-variant-numeric:tabular-nums}
.structure-table .structure-time{white-space:nowrap;font-variant-numeric:tabular-nums}
.structure-preview-actions{display:flex;align-items:center;gap:8px;flex-shrink:0}
.structure-columns-dialog{width:360px;max-width:calc(100vw - 32px);max-height:calc(100dvh - 32px);overflow:auto;padding:18px;border:1px solid var(--line);border-radius:8px;background:var(--panel);color:var(--text);box-shadow:none}
.structure-columns-dialog::backdrop{background:var(--backdrop)}
.structure-columns-heading{display:flex;align-items:center;justify-content:space-between;margin-bottom:12px;gap:12px}
.structure-columns-heading h2{font-size:14px}
.structure-column-options{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:4px 12px}
.structure-column-options label{display:flex;align-items:center;gap:8px;min-height:36px;padding:5px 8px;border-radius:4px;font-size:12px;cursor:pointer}
.structure-column-options label:hover{background:var(--hover)}
.structure-column-options input{accent-color:var(--text-secondary)}
.structure-column-options label:has(input:disabled){color:var(--muted);cursor:default}
.structure-columns-actions{display:flex;justify-content:flex-end;margin-top:16px}
.structure-columns-actions .button{min-width:72px}
.structure-filename{min-width:0;overflow-wrap:anywhere}
.structure-page .merge-footer>.button{flex-shrink:0}
</style>
