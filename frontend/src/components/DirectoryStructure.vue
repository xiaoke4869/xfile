<script setup lang="ts">
import {onUnmounted,ref,watch} from 'vue'
import {Download,Loading,Refresh} from '@element-plus/icons-vue'
import {api} from '../api'
import {friendlyError} from '../errors'
import {vScrollbars} from '../scrollbars'
import FeatureHeader from './FeatureHeader.vue'
import DirectoryCard from './DirectoryCard.vue'
import MoveDirectoryPicker from './MoveDirectoryPicker.vue'
const props=defineProps<{running:boolean}>()
const emit=defineEmits<{back:[];busy:[value:boolean];notice:[message:string,type?:'success'|'error']}>()
const structureSource=ref(''),structureHidden=ref(false),structureText=ref(''),structureLoading=ref(false),structureError=ref(''),exportingStructure=ref(false)
const picker=ref<InstanceType<typeof MoveDirectoryPicker>>()
let revision=0,disposed=false
function open(path:string){structureSource.value=path;void refreshStructure()}
async function refreshStructure(){
 const current=++revision;structureError.value=''
 if(props.running){structureText.value='';structureLoading.value=false;return}
 structureLoading.value=true
 try{const text=await api<string>('DirectoryText',structureSource.value,structureHidden.value);if(current===revision&&!disposed)structureText.value=text}
 catch(e){if(current===revision&&!disposed)structureError.value=friendlyError(e)}finally{if(current===revision)structureLoading.value=false}
}
async function exportStructure(){
 if(exportingStructure.value||props.running||structureLoading.value||structureError.value)return
 exportingStructure.value=true;emit('busy',true)
 try{const path=await api<string>('ExportDirectoryText',structureSource.value,structureHidden.value);if(path)emit('notice','目录结构已保存：'+path);await refreshStructure()}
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
     <section v-scrollbars class="config-panel" aria-label="目录结构配置"><div class="form-section"><h2>来源目录</h2><DirectoryCard :path="structureSource" :disabled="exportingStructure" @choose="picker?.open(structureSource)"/><label class="option-check"><input v-model="structureHidden" type="checkbox" :disabled="exportingStructure" @change="refreshStructure"/><span>显示隐藏文件</span></label></div><div class="form-section"><h2>导出格式</h2><p class="structure-hint">UTF-8 文本（.txt），保留目录层级与完整名称。</p></div></section>
     <section class="preview-panel" aria-label="目录结构预览" :aria-busy="structureLoading"><div class="preview-heading"><div><h2>结果预览</h2><p :title="structureSource">{{structureSource}}</p></div><button type="button" class="button small" :disabled="running||structureLoading||exportingStructure" @click="refreshStructure"><Refresh :class="{spin:structureLoading}"/>刷新预览</button></div><div v-if="structureError" class="inline-error" role="alert">{{structureError}}</div><div v-if="structureLoading" class="empty-state"><Loading class="spin"/><p>正在读取目录结构…</p></div><pre v-scrollbars v-else class="structure-text" aria-label="目录结构文本">{{structureText||'（空目录）'}}</pre></section>
    </div>
    <footer class="merge-footer"><div>目录结构文本</div><button class="button primary" :disabled="running||structureLoading||!!structureError||exportingStructure" @click="exportStructure"><Download/>{{exportingStructure?'正在保存…':'保存 TXT'}}</button></footer>

 <MoveDirectoryPicker ref="picker" purpose="select" @select="structureSource=$event;refreshStructure()"/>
 </div>
</template>
<style scoped>
.structure-page{display:flex;flex:1;flex-direction:column;min-width:0;min-height:0}
</style>
