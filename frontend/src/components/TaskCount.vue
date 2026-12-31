<script setup lang="ts">
import NumberFlow,{ useCanAnimate } from '@number-flow/vue'

defineProps<{value:number}>()
const animate=useCanAnimate({respectMotionPreference:true})
const format={useGrouping:false}
</script>
<template>
 <span v-if="animate" class="task-count">
  <span class="count-text">{{value}}</span>
  <NumberFlow aria-hidden="true" locales="zh-CN" :value="value" :format="format"/>
 </span>
 <template v-else>{{value}}</template>
</template>
<style scoped>
.task-count{position:relative;font-variant-numeric:tabular-nums}
.count-text{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%);white-space:nowrap}
</style>
