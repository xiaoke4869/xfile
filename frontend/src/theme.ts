import { readonly,ref } from 'vue'

export type ThemePreference='system'|'light'|'dark'
const storageKey='xfile.theme'
const preference=ref<ThemePreference>('system')
export const themePreference=readonly(preference)
let media:MediaQueryList|undefined

function applyTheme(){
 let dark=false
 try{dark=media?.matches===true}catch{}
 document.documentElement.dataset.theme=preference.value==='system'?(dark?'dark':'light'):preference.value
}

export function setThemePreference(value:ThemePreference){
 preference.value=value
 applyTheme()
 try{localStorage.setItem(storageKey,value)}catch{}
}

export function initializeTheme(){
 try{
  const saved=localStorage.getItem(storageKey)
  if(saved==='light'||saved==='dark'||saved==='system')preference.value=saved
 }catch{}
 try{media=window.matchMedia('(prefers-color-scheme: dark)')}catch{}
 applyTheme()
 const onChange=()=>{if(preference.value==='system')applyTheme()}
 try{media?.addEventListener('change',onChange)}catch{}
 return ()=>{try{media?.removeEventListener('change',onChange)}catch{}}
}
