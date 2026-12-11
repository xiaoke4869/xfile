<script setup lang="ts">
import {computed,ref} from 'vue'
import {VideoPause,VideoPlay} from '@element-plus/icons-vue'
import {api} from '../api'
import {friendlyError} from '../errors'

const props=withDefaults(defineProps<{roots:{id:string;status:string}[];stopped?:boolean;rootId?:string;stopLabel?:string;disabled?:boolean}>(),{rootId:'',stopLabel:'终止扫描'})
const emit=defineEmits<{changed:[]}>()
const working=ref<'stop'|'continue'|''>(''),error=ref('')
const roots=computed(()=>props.rootId?props.roots.filter(root=>root.id===props.rootId):props.roots)
const stopping=computed(()=>roots.value.some(root=>root.status==='stopping'))
const canContinue=computed(()=>props.stopped||roots.value.some(root=>root.status==='stopped'))
const canStop=computed(()=>!props.stopped&&roots.value.some(root=>['building','catching_up'].includes(root.status)))
async function control(running:boolean){
 if(working.value||stopping.value||props.disabled)return
 working.value=running?'continue':'stop';error.value=''
 try{await api(running?'ContinueSearchIndex':'StopSearchIndex',props.rootId);emit('changed')}
 catch(e){error.value=friendlyError(e)}
 finally{working.value=''}
}
</script>

<template>
 <div class="search-scan-control-group">
  <div class="search-scan-controls" :aria-busy="!!working||stopping">
   <button v-if="working||stopping" class="button" disabled>{{working==='continue'?'正在继续…':'正在停止…'}}</button>
   <template v-else>
    <button v-if="canStop" class="button" :disabled="disabled" @click="control(false)"><VideoPause aria-hidden="true"/>{{stopLabel}}</button>
    <button v-if="canContinue" class="button" :disabled="disabled" @click="control(true)"><VideoPlay aria-hidden="true"/>继续扫描</button>
   </template>
  </div>
  <p v-if="error" class="search-scan-control-error" role="alert">{{error}}</p>
 </div>
</template>

<style scoped>
.search-scan-control-group{min-width:0}.search-scan-controls{display:flex;flex-wrap:wrap;align-items:center;gap:6px}.search-scan-controls .button{height:28px;min-height:28px;padding:3px 9px;font-size:12px;border-radius:5px;white-space:nowrap;box-shadow:none}.search-scan-controls svg{width:14px;height:14px}.search-scan-control-error{font-size:11px;color:var(--danger);margin-top:6px;overflow-wrap:anywhere}
</style>
