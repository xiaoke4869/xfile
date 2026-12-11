<script setup lang="ts">
import {ref,onUnmounted} from 'vue'
import {Close,Refresh} from '@element-plus/icons-vue'
import {api} from '../api'
import {friendlyError} from '../errors'
import type {DiskLocation} from '../local-disks'
type Device={device:string;status:string;message:string;fields:{key:string;label:string;value:string}[]}
const dialog=ref<HTMLDialogElement>(),disk=ref<DiskLocation>(),devices=ref<Device[]>([]),loading=ref(false),error=ref('')
let revision=0,opener:HTMLElement|null=null
const fields=[['model','型号'],['serial','序列号'],['firmware','固件版本'],['smart','SMART状态（系统报告）'],['temperature','当前温度'],['warm','警告温度累计时间'],['hot','临界温度累计时间'],['used','寿命已消耗（厂商估计）'],['read','累计主机读取'],['written','累计主机写入'],['hours','通电时间（小时）'],['cycles','通电次数'],['unsafe','异常断电次数'],['errors','介质与数据完整性错误'],['logs','错误日志条目数'],['spare','可用备用空间'],['warning','关键告警']]
function value(d:Device,key:string){return d.fields?.find(f=>f.key===key)?.value||'未提供'}
function display(d:Device,key:string){
 const v=value(d,key);if(!['read','written'].includes(key)||!/^\d+ B$/.test(v))return v
 const n=BigInt(v.slice(0,-2));const units=['B','KiB','MiB','GiB','TiB','PiB','EiB'];let scale=1n,i=0;while(n>=scale*1024n&&i<units.length-1){scale*=1024n;i++}
 return i===0?v:`${n/scale}.${String((n%scale)*100n/scale).padStart(2,'0')} ${units[i]}`
}
async function refresh(){
 const id=++revision;loading.value=true;error.value='';devices.value=[]
 if(disk.value?.diskImage){devices.value=[{device:'磁盘映像',status:'unsupported',message:'磁盘映像不提供物理硬件健康信息',fields:[]}];loading.value=false;return}
 let timeout:ReturnType<typeof setTimeout>|undefined
 try{const result=await Promise.race([api<{devices:Device[]}>('DiskHealth',disk.value!.path),new Promise<never>((_,reject)=>{timeout=setTimeout(()=>reject(Error('读取超时，请重试')),12000)})]);if(id===revision)devices.value=result.devices||[]}
 catch(e){if(id===revision)error.value=friendlyError(e)}
 finally{clearTimeout(timeout);if(id===revision)loading.value=false}
}
function open(target:DiskLocation){opener=document.activeElement as HTMLElement;disk.value=target;dialog.value?.showModal();void refresh()}
function closed(){revision++;loading.value=false;opener?.focus({preventScroll:true})}
onUnmounted(()=>revision++)
defineExpose({open})
</script>
<template>
 <dialog ref="dialog" class="confirm-dialog disk-information" aria-labelledby="disk-information-title" @close="closed">
  <div class="info-heading"><h2 id="disk-information-title">磁盘详细信息</h2><button type="button" class="icon-button" aria-label="关闭磁盘详细信息" autofocus @click="dialog?.close()"><Close/></button></div>
  <p class="disk-information-path">{{disk?.name}} · {{disk?.path}}</p>
  <div class="disk-information-body" :aria-busy="loading">
   <p v-if="loading" role="status">正在读取原生设备信息…</p>
   <p v-else-if="error" role="alert" class="error-text">{{error}}</p>
   <section v-for="(device,index) in devices" :key="device.device||index" :aria-label="device.device||'设备'">
    <h3>{{device.device||'设备'}}</h3>
    <p v-if="device.message" role="status" :class="{'error-text':device.status==='error'||device.status==='permission'}">{{device.status==='permission'?'权限不足':device.status==='error'?'读取失败':device.status==='unsupported'?'不支持完整健康读取':''}} · {{device.message}}</p>
    <dl><template v-for="[key,label] in fields" :key="key"><dt>{{label}}</dt><dd :title="value(device,key)">{{display(device,key)}}</dd></template></dl>
   </section>
  </div>
  <p class="disk-information-note">数据属于物理设备，同盘分区共享。寿命消耗可超过100%，不代表精确剩余寿命；读写量以设备报告的主机数据单位估算，错误日志数不等于坏块数。未提供表示接口未返回该信息。</p>
  <div class="dialog-actions"><button type="button" class="button" :disabled="loading" @click="refresh"><Refresh/>刷新</button><button type="button" class="button" @click="dialog?.close()">关闭</button></div>
 </dialog>
</template>
<style scoped>
.disk-information{width:660px;max-width:calc(100vw - 32px);max-height:calc(100vh - 32px);box-sizing:border-box;overflow:hidden}
.disk-information[open]{display:flex;flex-direction:column;gap:12px}
.disk-information-path,.disk-information-note{margin:0;color:var(--text-secondary);font-size:12px;overflow-wrap:anywhere}
.disk-information-body{min-height:100px;overflow:auto;min-width:0}
h3{font-size:13px;margin:4px 0 8px}
section+section{border-top:1px solid var(--line);padding-top:12px;margin-top:12px}
section p{font-size:12px;margin:0 0 10px;overflow-wrap:anywhere}
dl{display:grid;grid-template-columns:minmax(140px,1fr) minmax(0,1.5fr);gap:0;margin:0;font-size:13px}
dt,dd{padding:7px 4px;border-bottom:1px solid var(--line);margin:0;overflow-wrap:anywhere}
dt{color:var(--text-secondary)}dd{font-variant-numeric:tabular-nums;user-select:text}
.dialog-actions{flex-shrink:0}
button:focus-visible{outline:1px solid #888;outline-offset:2px}
@media(max-width:480px){dl{grid-template-columns:minmax(0,1fr) minmax(0,1fr)}}
</style>
