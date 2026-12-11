<script setup lang="ts">
import { computed } from 'vue'
import { CircleCheck,Warning,Loading,Remove,RefreshLeft } from '@element-plus/icons-vue'
const props=defineProps<{status:string;label:string}>()
const tone=computed(()=>['succeeded','completed','rolled_back'].includes(props.status)?'success':['failed','partial_failed','interrupted'].includes(props.status)?'danger':['running','in_progress'].includes(props.status)?'running':['needs_review','recovery_required','stale_plan'].includes(props.status)?'warning':'neutral')
</script>
<template><span :class="['task-status-tag',tone]"><Loading v-if="tone==='running'"/><RefreshLeft v-else-if="status==='rolled_back'"/><CircleCheck v-else-if="tone==='success'"/><Warning v-else-if="tone==='danger'||tone==='warning'"/><Remove v-else/><span>{{label}}</span></span></template>
<style scoped>
.task-status-tag{display:inline-flex;align-items:center;justify-content:center;gap:4px;min-height:22px;padding:1px 6px;border:1px solid transparent;border-radius:4px;font-size:11px;font-weight:500;line-height:18px;white-space:nowrap;vertical-align:middle;color:var(--muted);background:var(--surface-subtle)}.task-status-tag svg{width:12px;height:12px;flex:none}.success{color:var(--success);background:var(--success-bg)}.danger{color:var(--danger);background:var(--danger-bg)}.warning{color:var(--warning);background:var(--warning-bg)}.running{color:var(--accent);background:var(--accent-soft)}
</style>
