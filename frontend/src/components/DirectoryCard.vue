<script setup lang="ts">
import { Close,FolderOpened } from '@element-plus/icons-vue'
withDefaults(defineProps<{path:string;label?:string;disabled?:boolean;removable?:boolean}>(),{label:'更换来源目录'})
defineEmits<{choose:[];remove:[]}>()
</script>

<template>
 <div class="source-card directory-card">
  <div class="directory-card-row"><p class="directory-card-path" :title="path">{{path||'尚未选择目录'}}</p>
  <div class="directory-card-actions"><button type="button" class="icon-button" :disabled="disabled" :aria-label="label" :title="label" @click="$emit('choose')"><FolderOpened/></button><button v-if="removable" type="button" class="icon-button" :disabled="disabled" :aria-label="`移除来源 ${path}`" :title="`移除来源 ${path}`" @click="$emit('remove')"><Close/></button></div></div>
  <slot/>
 </div>
</template>

<style scoped>
.directory-card{padding:0}
.directory-card-row{display:flex;align-items:center;gap:8px;padding:0 4px 0 10px;min-width:0}
.directory-card-path{flex:1;min-width:0;overflow-wrap:anywhere;color:var(--muted);font-size:12px;line-height:1.6;padding:10px 0}
.directory-card-actions{display:flex;align-items:center;flex-shrink:0;gap:4px}
.directory-card :deep(.depth-field){margin:0 10px;padding-bottom:10px}
</style>
