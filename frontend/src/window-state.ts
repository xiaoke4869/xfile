import { onMounted,onUnmounted,shallowRef } from 'vue'
import { Events } from '@wailsio/runtime'
import { api,native } from './api'
import type { Task } from './types'

export interface WindowState {running:boolean;task:Task;filesVersion:number;logsVersion:number}
export function useWindowState(changed?:(state:WindowState,previous:WindowState|null)=>void){
 const state=shallowRef<WindowState|null>(null)
 let disposed=false,checking=false,timer:ReturnType<typeof setInterval>|undefined,off:(()=>void)|undefined,again=false
 async function refresh(){
  if(!native||disposed)return
  if(checking){again=true;return}
  checking=true
  try{
   const next=await api<WindowState>('WindowState')
   if(!disposed&&next&&typeof next.running==='boolean'){const previous=state.value;state.value=next;changed?.(next,previous)}
  }catch{/* Service errors are recorded by api; keep the last authoritative snapshot. */}
  finally{checking=false;if(again&&!disposed){again=false;void refresh()}}
 }
 onMounted(()=>{if(native){off=Events.On('xfile:state-changed',()=>void refresh());void refresh();timer=setInterval(refresh,500)}})
 onUnmounted(()=>{disposed=true;off?.();clearInterval(timer)})
 return {state,refresh}
}
