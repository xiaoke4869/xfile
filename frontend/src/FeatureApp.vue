<script setup lang="ts">
import {computed,nextTick,onMounted,onUnmounted,provide,ref} from 'vue'
import {Events} from '@wailsio/runtime'
import {api} from './api'
import {friendlyError} from './errors'
import {useWindowState} from './window-state'
import type {FeatureContext} from './feature-window'
import AppToast from './components/AppToast.vue'
import ArchiveFiles from './components/ArchiveFiles.vue'
import CompareDirectories from './components/CompareDirectories.vue'
import TextDirectories from './components/TextDirectories.vue'
import MergeFiles from './components/MergeFiles.vue'
import DirectoryStructure from './components/DirectoryStructure.vue'
import GlobalSearch from './components/GlobalSearch.vue'
import FeatureHeader from './components/FeatureHeader.vue'
provide('feature-window',true)
const context=ref<FeatureContext>(),error=ref(''),working=ref(false),toast=ref<InstanceType<typeof AppToast>>()
const archive=ref<InstanceType<typeof ArchiveFiles>>(),compare=ref<InstanceType<typeof CompareDirectories>>(),directories=ref<InstanceType<typeof TextDirectories>>()
const merge=ref<InstanceType<typeof MergeFiles>>(),structure=ref<InstanceType<typeof DirectoryStructure>>()
function notice(message:string,type:'success'|'error'='success'){toast.value?.show(message,type)}
const {state,refresh}=useWindowState((next,previous)=>{
 if(context.value&&previous&&next.filesVersion!==previous.filesVersion&&!next.running&&!working.value){
  archive.value?.refresh();compare.value?.refresh();directories.value?.refresh();merge.value?.refresh();structure.value?.refresh()
 }
})
const running=computed(()=>!state.value||state.value.running)
let disposed=false,offClose:(()=>void)|undefined,offRecovery:(()=>void)|undefined
async function initialize(){
 error.value=''
 try{
  const initial=await api<FeatureContext>('FeatureWindowContext')
  if(initial.platform==='darwin')document.documentElement.classList.add('native-mac')
  await refresh()
  if(disposed)return
  context.value=initial
  await nextTick()
  if(disposed)return
  if(initial.kind==='archive')await archive.value?.open(initial.directory)
  if(initial.kind==='compare')compare.value?.open(initial.directory,initial.otherDirectory)
  if(initial.kind==='directories')await directories.value?.open(initial.directory)
  if(initial.kind==='merge'||initial.kind==='extract')merge.value?.open(initial)
  if(initial.kind==='structure')structure.value?.open(initial.directory)
 }catch(e){error.value=friendlyError(e)}
}
onMounted(()=>{
 offClose=Events.On('xfile:close-blocked',event=>{if(event.data===context.value?.name)notice('操作尚未结束，请等待完成或先取消任务后再关闭。','error')})
 offRecovery=Events.On('xfile:recovery-request',event=>{const value=event.data as {window:string;id:string};if(value.window===context.value?.name)void merge.value?.prepareRecovery(value.id)})
 void initialize()
})
onUnmounted(()=>{disposed=true;offClose?.();offRecovery?.()})
</script>

<template>
 <AppToast ref="toast"/>
 <main class="feature-shell" :aria-busy="!context&&!error">
  <div v-if="error" class="feature-start-error" role="alert"><p>{{error}}</p><button class="button" @click="initialize">重新加载</button></div>
  <div v-else-if="!context" class="empty-state"><p>正在打开功能…</p></div>
  <template v-else>
   <FeatureHeader v-if="context.kind==='search'||context.kind==='large'" :title="context.kind==='large'?'查找大文件':'全局搜索'"/>
   <GlobalSearch v-if="context.kind==='search'||context.kind==='large'" :large="context.kind==='large'" :platform="context.platform" :files-version="state?.filesVersion" :running="running" @notice="notice"/>
   <ArchiveFiles v-else-if="context.kind==='archive'" ref="archive" active :running="running" @busy="working=$event" @saving="working=$event" @changed="refresh"/>
   <CompareDirectories v-else-if="context.kind==='compare'" ref="compare" active :running="running" @busy="working=$event" @changed="refresh"/>
   <TextDirectories v-else-if="context.kind==='directories'" ref="directories" active :running="running" @busy="working=$event" @changed="refresh"/>
   <MergeFiles v-else-if="context.kind==='merge'||context.kind==='extract'" ref="merge" :running="running" @busy="working=$event" @notice="notice"/>
   <DirectoryStructure v-else ref="structure" :running="running" @busy="working=$event" @notice="notice"/>
   <div v-if="context.kind!=='search'&&context.kind!=='large'&&running&&!working" class="feature-global-status" role="status">其他窗口正在处理文件，完成后更新预览。</div>
  </template>
 </main>
</template>

<style>

.feature-shell{position:relative;display:flex;flex-direction:column;height:100dvh;min-height:0;min-width:0;overflow:hidden;background:var(--panel)}
.feature-shell>.empty-state{flex:1}.feature-start-error{padding:32px;overflow-wrap:anywhere}.feature-start-error>.button{margin-top:16px}
.feature-shell .workspace-header{padding-right:20px}.native-mac .feature-shell .workspace-header{padding-left:104px}
.feature-global-status{position:absolute;bottom:78px;left:20px;max-width:280px;padding:8px 12px;border:1px solid var(--line);border-radius:6px;background:var(--surface-subtle);color:var(--muted);font-size:11px;pointer-events:none}
</style>
