import { sortEntries,type SortField } from './format'
import type { Entry } from './types'

export function createBrowserPane(id:number,path='',directorySizes:Record<string,number>={}){
 return {
  id,path,location:'directory' as 'directory'|'computer',entries:[] as Entry[],selected:[] as Entry[],search:'',showHidden:false,
  expandedDirectories:{} as Record<string,boolean>,history:(path?[path]:[]) as (string|null)[],historyIndex:path?0:-1,
  page:0,browserLoading:false,browserVersion:0,navRevision:0,navigationError:'',refreshPending:false,
  sortField:'name' as SortField,sortDirection:'asc' as 'asc'|'desc',
  directorySorts:new Map<string,{field:SortField;direction:'asc'|'desc'}>(),
  directorySizes,sizeLoading:{} as Record<string,boolean>,revealFolder:'',
 }
}
export type BrowserPane=ReturnType<typeof createBrowserPane>
export function paneEntries(pane:BrowserPane){
 return sortEntries(pane.entries.filter(entry=>(pane.showHidden||!entry.name.startsWith('.'))&&entry.name.toLowerCase().includes(pane.search.toLowerCase())),pane.sortField,pane.sortDirection,pane.directorySizes)
}
