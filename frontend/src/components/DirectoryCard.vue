<script setup lang="ts">
import { Close,FolderOpened } from '@element-plus/icons-vue'
withDefaults(defineProps<{path:string;label?:string;disabled?:boolean;removable?:boolean}>(),{label:'更换来源目录'})
defineEmits<{choose:[];remove:[]}>()
</script>

<template>
 <div class="source-card directory-card">
  <p class="directory-card-path" :title="path">{{path||'尚未选择目录'}}</p>
  <div class="directory-card-actions"><button type="button" class="button small" :disabled="disabled" @click="$emit('choose')"><FolderOpened/>{{label}}</button><button v-if="removable" type="button" class="icon-button" :disabled="disabled" :aria-label="`移除来源 ${path}`" :title="`移除来源 ${path}`" @click="$emit('remove')"><Close/></button></div>
  <slot/>
 </div>
</template>

<style scoped>
.directory-card-path{overflow-wrap:anywhere;color:var(--muted);font-size:12px;line-height:1.6;margin-bottom:10px}
.directory-card-actions{display:flex;align-items:center;justify-content:space-between;gap:8px}
</style>
