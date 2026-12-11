import {computed,nextTick,onUnmounted,reactive,watch} from 'vue'
import {api} from './api'
import {friendlyError} from './errors'

// Validation never creates a directory. A late reply cannot validate edited text.
export function useDirectoryValidation(getPaths:()=>Record<string,string>,targetKeys:readonly string[]=[]){
 const errors=reactive<Record<string,string>>({}),checked=reactive<Record<string,string>>({}),pending=reactive<Record<string,boolean>>({})
 const editing=new Set<string>(),versions=new Map<string,number>()
 let disposed=false
 function reset(key:string){versions.set(key,(versions.get(key)||0)+1);delete checked[key];delete errors[key];delete pending[key]}
 watch(()=>({...getPaths()}),(next,old)=>{
  for(const key of new Set([...Object.keys(next),...Object.keys(old||{})]))if(next[key]!==old?.[key]){reset(key);if(!(key in next))editing.delete(key)}
 },{flush:'sync',immediate:true})
 function edit(key:string){editing.add(key);reset(key)}
 async function check(key:string,force=false):Promise<boolean>{
  const path=getPaths()[key]
  if(path===undefined||editing.has(key)||disposed)return false
  if(!force&&checked[key]===path)return !errors[key]
  const id=(versions.get(key)||0)+1;versions.set(key,id);pending[key]=true
  let message=''
  if(!path.trim())message='请输入目录路径'
  else try{await api<string>(targetKeys.includes(key)?'ValidateTargetDirectory':'ValidateDirectory',path.trim())}catch(error){
   const text=friendlyError(error,'folder')
   message=text==='文件夹不存在'?'目录不存在，请检查路径':/权限/.test(text)?'无法访问此目录，请检查权限':text
  }
  if(disposed||versions.get(key)!==id||getPaths()[key]!==path||editing.has(key))return false
  errors[key]=message;checked[key]=path;pending[key]=false
  return !message
 }
 async function validate(force=false){
  const keys=Object.keys(getPaths()),result=keys.length>0&&(await Promise.all(keys.map(key=>check(key,force)))).every(Boolean)
  if(force&&!result&&!disposed){await nextTick();document.querySelector<HTMLInputElement>('.directory-card input[aria-invalid="true"]')?.focus()}
  return result
 }
 async function commit(key:string){editing.delete(key);return check(key,true)}
 const valid=computed(()=>{const paths=getPaths(),keys=Object.keys(paths);return keys.length>0&&keys.every(key=>checked[key]===paths[key]&&!errors[key]&&!pending[key])})
 onUnmounted(()=>{disposed=true;versions.clear()})
 return reactive({errors,pending,valid,edit,commit,validate})
}
