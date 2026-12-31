<script setup lang="ts">
import { ref } from 'vue'
import { Close } from '@element-plus/icons-vue'
import { useSortable } from '@dnd-kit/vue/sortable'
import { base } from '../format'
import type { SidebarFavorite } from '../types'
import FileIcon from './FileIcon.vue'

const props=defineProps<{
 favorite:SidebarFavorite
 index:number
 active:boolean
 sortable:boolean
 disabled:boolean
 unpinDisabled:boolean
}>()
defineEmits<{open:[];unpin:[]}>()
const element=ref<HTMLElement>(),handle=ref<HTMLButtonElement>()
const {isDragging}=useSortable({
 id:()=>props.favorite.path,index:()=>props.index,element,handle,
 disabled:()=>!props.sortable,
 transition:()=>matchMedia('(prefers-reduced-motion: reduce)').matches?null:undefined,
})
</script>
<template>
 <div ref="element" class="favorite-location" :class="{sorting:isDragging}">
  <button class="nav-item location" :class="{active}" :data-favorite-path="favorite.path" :aria-label="base(favorite.path)" :title="favorite.path" :disabled="disabled" @click="$emit('open')">
   <FileIcon :name="favorite.path" :dir="favorite.dir"/><span class="nav-label ellipsis">{{base(favorite.path)}}</span>
  </button>
  <button ref="handle" class="icon-button favorite-handle" :disabled="!sortable" :aria-label="'调整收藏顺序 '+favorite.path" title="拖动调整顺序">
   <svg viewBox="0 0 16 16" fill="currentColor" aria-hidden="true"><circle v-for="i in 6" :key="i" :cx="i%2?5:11" :cy="3+5*Math.floor((i-1)/2)" r="1.25"/></svg>
  </button>
  <button class="icon-button unpin-favorite" :aria-label="`取消收藏 ${base(favorite.path)}`" :title="`取消收藏 ${base(favorite.path)}`" :disabled="unpinDisabled" @click="$emit('unpin')"><Close/></button>
 </div>
</template>
<style scoped>
.favorite-location>.nav-item{padding-right:52px}
.favorite-handle{position:absolute;top:50%;transform:translateY(-50%);right:27px;cursor:grab;touch-action:none;color:var(--muted);opacity:0}
.favorite-handle svg{width:14px;height:14px}
.favorite-handle:active{cursor:grabbing}
.favorite-location:is(:hover,:focus-within,.sorting) .favorite-handle:not(:disabled){opacity:1}
.favorite-location.sorting{background:var(--panel);border-radius:6px;box-shadow:0 2px 6px #0002}
</style>
