import { Call } from '@wailsio/runtime'
import { native } from './api'
import type { App } from 'vue'

function detail(value:unknown):string{
 if(value instanceof Error)return value.stack||`${value.name}: ${value.message}`
 if(typeof value==='string')return value
 try{return JSON.stringify(value)??String(value)}catch{return String(value)}
}

export function recordSystemLog(level:'error'|'warning',source:string,error:unknown){
 if(!native)return
 const message=error instanceof Error?`${error.name}: ${error.message}`:detail(error)
 const stack=error instanceof Error?error.stack||'':''
 // Use the transport directly: logging failures must never log themselves.
 try{void Call.ByName('main.FileService.RecordSystemLog',level,source,message,stack).catch(()=>{})}catch{}
}

export function installSystemLogging(app:App){
 window.addEventListener('error',event=>recordSystemLog('error','window.error',event.error||event.message))
 window.addEventListener('unhandledrejection',event=>recordSystemLog('error','unhandledrejection',event.reason))
 app.config.errorHandler=(error,_instance,info)=>recordSystemLog('error',`vue: ${info}`,error)
 app.config.warnHandler=(message,_instance,trace)=>recordSystemLog('warning','vue',message+'\n'+trace)
 for(const name of ['warn','error'] as const){
  const original=console[name].bind(console)
  console[name]=(...values:unknown[])=>{original(...values);recordSystemLog(name==='warn'?'warning':'error',`console.${name}`,values.map(detail).join(' '))}
 }
}
