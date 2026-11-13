<script setup lang="ts">
import { ArrowLeft } from '@element-plus/icons-vue'
import HelpTip from './HelpTip.vue'
defineProps<{title:string;titleId?:string;help?:string;disabled?:boolean}>()
defineEmits<{back:[]}>()
</script>

<template>
 <header class="workspace-header"><button type="button" class="icon-button" aria-label="返回文件浏览" :disabled="disabled" @click="$emit('back')"><ArrowLeft/></button><h1 :id="titleId" class="with-help">{{title}}<HelpTip v-if="help" :label="title+'说明'" :text="help"/></h1></header>
</template>
