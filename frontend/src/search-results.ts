import {sortEntries,type SortField} from './format'
import type {Entry} from './types'

export function sortSearchEntries(entries:Entry[],field:SortField,direction:'asc'|'desc',sizes:Record<string,number>){
 if(field!=='size')return sortEntries(entries,field,direction,sizes)
 const bytes=(entry:Entry)=>entry.dir?sizes[entry.path]:entry.size<0?undefined:entry.size
 return [...entries].sort((a,b)=>{
  const left=bytes(a),right=bytes(b)
  if(left===undefined||right===undefined){if(left!==right)return left===undefined?1:-1}
  return ((left??0)-(right??0)||a.name.localeCompare(b.name,'zh-CN',{numeric:true})||a.path.localeCompare(b.path))*(direction==='asc'?1:-1)
 })
}
