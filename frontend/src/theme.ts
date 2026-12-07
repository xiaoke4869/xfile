import { readonly,ref } from 'vue'
import { Call,Events } from '@wailsio/runtime'
import { native } from './api'

export type ThemePreference='system'|'light'|'dark'
const storageKey='xfile.theme'
const preference=ref<ThemePreference>('system')
export const themePreference=readonly(preference)
let media:MediaQueryList|undefined
let preferenceRevision=0

function applyTheme(){
 let dark=false
 try{dark=media?.matches===true}catch{}
 document.documentElement.dataset.theme=preference.value==='system'?(dark?'dark':'light'):preference.value
}

function applyPreference(value:ThemePreference){
 preferenceRevision++
 preference.value=value
 applyTheme()
 try{localStorage.setItem(storageKey,value)}catch{}
}

export function setThemePreference(value:ThemePreference){
 applyPreference(value)
 if(native)void Call.ByName('main.FileService.SetTheme',value).catch(()=>{})
}
export function initializeTheme(){
 try{
  const saved=localStorage.getItem(storageKey)
  if(saved==='light'||saved==='dark'||saved==='system')preference.value=saved
 }catch{}
 try{media=window.matchMedia('(prefers-color-scheme: dark)')}catch{}
 applyTheme()
 let disposed=false
 const off=native?Events.On('xfile:theme',event=>{if(event.data==='light'||event.data==='dark'||event.data==='system')applyPreference(event.data)}):undefined
 const initialRevision=preferenceRevision
 if(native)void Call.ByName('main.FileService.Theme',preference.value).then(value=>{if(!disposed&&initialRevision===preferenceRevision&&(value==='light'||value==='dark'||value==='system'))applyPreference(value)}).catch(()=>{})
 const onStorage=(event:StorageEvent)=>{if(event.key===storageKey&&(event.newValue==='light'||event.newValue==='dark'||event.newValue==='system'))applyPreference(event.newValue)}
 window.addEventListener('storage',onStorage)
 const onChange=()=>{if(preference.value==='system')applyTheme()}
 try{media?.addEventListener('change',onChange)}catch{}
 return ()=>{disposed=true;off?.();window.removeEventListener('storage',onStorage);try{media?.removeEventListener('change',onChange)}catch{}}
}
