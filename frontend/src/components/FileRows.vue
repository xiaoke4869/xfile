<script setup lang="ts">
import { friendlyError } from '../errors'
import { computed,onUnmounted,ref,watch } from 'vue'
import { ArrowRight, Loading } from '@element-plus/icons-vue'
import FileIcon from './FileIcon.vue'
import { api } from '../api'
import { size,entryType,sortEntries,pathKey,parent,type SortField } from '../format'
import type { Entry } from '../types'
const props=withDefaults(defineProps<{entries:Entry[];selected:string[];expanded:Record<string,boolean>;depth?:number;sortField?:SortField;sortDirection?:'asc'|'desc';showHidden?:boolean;directorySizes:Record<string,number>;sizeLoading:Record<string,boolean>;sizeDisabled:boolean;session?:number;dropTarget?:string;dropGroup?:boolean;dragging?:string[];revealPath?:string;flat?:boolean;showLocation?:boolean;preserveOrder?:boolean;loadingPaths?:Record<string,boolean>;rowIndex?:number}>(),{depth:0,sortField:'name',sortDirection:'asc',showHidden:false,session:0})
const emit=defineEmits<{row:[entry:Entry,element:HTMLElement|null];select:[entry:Entry,event:MouseEvent];navigate:[path:string];openFile:[entry:Entry];error:[message:string];context:[event:MouseEvent,entry:Entry];calculateSize:[path:string];expanded:[path:string,value:boolean];listed:[path:string,entries:Entry[]]}>()
const children=ref<Record<string,Entry[]>>({}),loading=ref<Record<string,boolean>>({})
const hoveredPath=ref('')
let disposed=false
onUnmounted(()=>{disposed=true})
const ordered=computed(()=>props.preserveOrder?props.entries:sortEntries(props.entries.filter(e=>props.showHidden||!e.name.startsWith('.')),props.sortField,props.sortDirection,props.directorySizes))
watch(()=>ordered.value.filter(entry=>entry.dir&&!entry.link&&props.expanded[entry.path]),entries=>{for(const entry of entries)void loadChildren(entry)},{immediate:true})
watch(()=>props.revealPath,async path=>{
 if(!path)return
 const ancestor=ordered.value.find(entry=>entry.dir&&!entry.link&&pathKey(path).startsWith(pathKey(entry.path)+'/'))
 if(ancestor&&!props.expanded[ancestor.path])expand(ancestor)
},{immediate:true})
function open(entry:Entry){
 if(entry.link)return
 if(entry.dir){emit('navigate',entry.path);return}
 emit('openFile',entry)
}
function expand(e:Entry){emit('expanded',e.path,!props.expanded[e.path])}
async function loadChildren(e:Entry){
 if(props.flat)return
 if(children.value[e.path])return
 if(loading.value[e.path])return
 const session=props.session
 loading.value[e.path]=true
 try{
  const result=await api<Entry[]>('List',e.path)
  if(disposed||session!==props.session)return
  emit('listed',e.path,result)
  children.value[e.path]=result
 }catch(err){if(!disposed&&session===props.session){emit('error',friendlyError(err,'folder'));emit('expanded',e.path,false);emit('listed',e.path,[])}}
 finally{
  loading.value[e.path]=false
  if(!disposed&&session!==props.session&&props.expanded[e.path])void loadChildren(e)
 }
}
</script>
<template>
 <template v-for="entry in ordered" :key="entry.path">
  <tr :aria-selected="selected.includes(entry.path)" :aria-rowindex="rowIndex" :ref="el=>emit('row',entry,el as HTMLElement|null)" :class="{selected:selected.includes(entry.path),hovered:hoveredPath===entry.path,'drag-source':dragging?.includes(entry.path),'drop-folder':dropTarget===entry.path&&!dropGroup,'drop-group':dropTarget===entry.path&&dropGroup}" @pointerenter="hoveredPath=entry.path" @pointerleave="hoveredPath=''" @click="emit('select',entry,$event)" @contextmenu.prevent.stop="emit('context',$event,entry)" @dblclick="open(entry)">
   <td class="file-name" :style="{paddingLeft:`${16+depth*22}px`}">
    <button v-if="entry.dir&&!entry.link" class="icon-button disclosure" :aria-label="`${expanded[entry.path]?'收起':'展开'} ${entry.name}`" @click.stop="expand(entry)" @dblclick.stop><Loading v-if="loading[entry.path]||loadingPaths?.[entry.path]" class="spin"/><ArrowRight v-else :class="{rotated:expanded[entry.path]}"/></button><span v-else class="disclosure-spacer"></span>
    <input type="checkbox" :checked="selected.includes(entry.path)" :disabled="entry.link" :aria-label="`选择 ${entry.name}`" @click.stop="emit('select',entry,$event)" @dblclick.stop />
    <span class="file-entry-target"><span class="file-drag-icon"><FileIcon :name="entry.name" :dir="entry.dir"/></span><span class="ellipsis file-label" :title="entry.path">{{entry.name}}</span></span><span v-if="entry.link" class="badge neutral">链接</span>
   </td>
   <td><template v-if="entry.dir"><button v-if="sizeLoading[entry.path]||directorySizes[entry.path]===undefined" class="text-button folder-size-button" :aria-label="`计算文件夹 ${entry.name} 的大小`" :aria-busy="!!sizeLoading[entry.path]" :disabled="entry.link||sizeDisabled||sizeLoading[entry.path]" @click.stop="emit('calculateSize',entry.path)" @dblclick.stop>{{sizeLoading[entry.path]?'计算中…':'计算'}}</button><button v-else class="text-button folder-size-button folder-size-result" :aria-label="`重新计算文件夹 ${entry.name} 的大小`" title="上次计算结果，点击重新计算" :disabled="entry.link||sizeDisabled" @click.stop="emit('calculateSize',entry.path)" @dblclick.stop><span>{{size(directorySizes[entry.path]!)}}</span></button></template><template v-else>{{entry.size<0?'—':size(entry.size)}}</template></td><td>{{entryType(entry)}}</td><td>{{entry.modified?new Date(entry.modified).toLocaleDateString('zh-CN'):'—'}}</td><td v-if="showLocation" :title="parent(entry.path)">{{parent(entry.path)}}</td>
  </tr>
  <FileRows v-if="!flat&&expanded[entry.path]&&children[entry.path]" :entries="children[entry.path]" :selected="selected" :expanded="expanded" :depth="depth+1" :sort-field="sortField" :sort-direction="sortDirection" :show-hidden="showHidden" :directory-sizes="directorySizes" :size-loading="sizeLoading" :size-disabled="sizeDisabled" :session="session" :drop-target="dropTarget" :drop-group="dropGroup" :dragging="dragging" :reveal-path="revealPath" :show-location="showLocation" @row="(entry,el)=>emit('row',entry,el)" @expanded="(path,value)=>emit('expanded',path,value)" @listed="(path,entries)=>emit('listed',path,entries)" @calculate-size="emit('calculateSize',$event)" @select="(e,event)=>emit('select',e,event)" @navigate="emit('navigate',$event)" @open-file="emit('openFile',$event)" @context="(event,entry)=>emit('context',event,entry)" @error="emit('error',$event)"/>
 </template>
</template>
