<script setup lang="ts">
import {useId} from 'vue'
import {Close,FolderOpened} from '@element-plus/icons-vue'
withDefaults(defineProps<{path:string;label?:string;inputLabel?:string;disabled?:boolean;removable?:boolean;error?:string;pending?:boolean}>(),{label:'更换来源目录',inputLabel:'目录路径'})
const emit=defineEmits<{'update:path':[value:string];edit:[];commit:[];choose:[];remove:[]}>()
const id=useId()
function input(event:Event){emit('edit');emit('update:path',(event.target as HTMLInputElement).value)}
function commit(event:Event){const el=event.target as HTMLInputElement;if(el.value!==el.value.trim())emit('update:path',el.value.trim());emit('commit')}
</script>
<template>
 <div class="directory-card">
  <div class="directory-card-row" :class="{'has-error':!!error}" :aria-busy="pending||undefined">
   <input :id="id" :value="path" :title="path" :aria-label="inputLabel" :aria-invalid="!!error" :aria-describedby="error?`${id}-error`:undefined" :disabled="disabled" placeholder="选择或输入目录路径" autocomplete="off" spellcheck="false" @input="input" @blur="commit" @keydown.enter.prevent="commit"/>
   <button type="button" class="icon-button" :disabled="disabled" :aria-label="label" :title="label" @click="emit('choose')"><FolderOpened/></button>
   <button v-if="removable" type="button" class="icon-button remove-source" :disabled="disabled" :aria-label="`移除来源 ${path}`" :title="`移除来源 ${path}`" @click="emit('remove')"><Close/></button>
  </div>
  <p v-if="error" :id="`${id}-error`" class="directory-field-error" role="alert">{{error}}</p>
  <slot/>
 </div>
</template>
<style scoped>
.directory-card{min-width:0;margin-top:12px}.directory-card-row{display:flex;align-items:center;min-width:0;height:32px;padding-right:1px;background:var(--field-bg);border:1px solid transparent;border-radius:5px}
.directory-card-row:hover:not(:has(input:disabled)){background:var(--field-hover)}.directory-card-row:focus-within{border-color:var(--directory-field-border)}.directory-card-row.has-error{border-color:var(--field-error)}
.directory-card-row input{flex:1;min-width:0;width:0;height:30px;padding:5px 9px;border:0;background:transparent!important;font-size:13px;line-height:20px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;border-radius:4px}
.directory-card-row .icon-button{width:28px;height:28px;min-width:28px;min-height:28px;padding:6px;flex-shrink:0}.directory-card-row svg{width:16px;height:16px}.directory-card-row:has(input:disabled){background:var(--field-disabled-bg)}
.directory-field-error{margin:5px 0 0;font-size:11px;line-height:1.5;color:var(--field-error);overflow-wrap:anywhere}
.directory-card :deep(.depth-field){margin:8px 0 0;padding:0;border:0}.remove-source{color:var(--muted)}
</style>
