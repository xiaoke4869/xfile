<script setup lang="ts" generic="T">
import { computed,onMounted,onUnmounted,ref,watch } from 'vue'
import { vScrollbars } from '../scrollbars'
const props=defineProps<{items:T[];rowHeight:number;resetKey?:string}>()
const viewport=ref<HTMLElement>(),height=ref(400),offset=ref(0)
let observer:ResizeObserver|undefined,frame=0
const count=computed(()=>Math.ceil(height.value/props.rowHeight)+16)
const start=computed(()=>Math.max(0,Math.min(Math.floor(offset.value/props.rowHeight)-8,props.items.length-count.value)))
const visible=computed(()=>props.items.slice(start.value,start.value+count.value))
function scroll(){if(!frame)frame=requestAnimationFrame(()=>{offset.value=viewport.value?.scrollTop||0;frame=0})}
watch(()=>props.resetKey,()=>{if(viewport.value)viewport.value.scrollTop=0;offset.value=0})
onMounted(()=>{observer=new ResizeObserver(()=>{height.value=viewport.value?.clientHeight||400});observer.observe(viewport.value!)})
onUnmounted(()=>{observer?.disconnect();cancelAnimationFrame(frame)})
</script>
<template>
 <div ref="viewport" v-scrollbars class="virtual-list" tabindex="0" @scroll="scroll">
  <div class="virtual-space" :style="{height:items.length*rowHeight+'px'}">
   <div v-for="(item,index) in visible" :key="start+index" class="virtual-row" :style="{height:rowHeight+'px',top:(start+index)*rowHeight+'px'}"><slot :item="item" :index="start+index"/></div>
  </div>
 </div>
</template>
<style scoped>
.virtual-list{flex:1;min-height:0;overflow:auto;position:relative;overflow-anchor:none}.virtual-space{position:relative;min-width:0}.virtual-row{position:absolute;left:0;right:0;overflow:hidden}
</style>
