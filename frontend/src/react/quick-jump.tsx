import { createRoot } from 'react-dom/client'
import { Command } from 'cmdk'
import { base,pathKey } from '../format'
import { mountScrollbars } from '../scrollbars'
import type { SidebarFavorite } from '../types'
import folder from '../assets/file-icons/folder.svg'
import './quick-jump.css'

export function mountJump(host:HTMLElement,favorites:SidebarFavorite[],recent:string[],select:(path:string)=>void,resetError:()=>void){
 const seen=new Set<string>()
 function unique(path:string){
  const key=pathKey(path)
  if(seen.has(key))return false
  seen.add(key)
  return true
 }
 const groups=[
  {name:'收藏',paths:favorites.filter(item=>item.dir).map(item=>item.path).filter(unique)},
  {name:'最近目录',paths:recent.filter(unique)}
 ]
 const root=createRoot(host)
 root.render(<Command label="快捷跳转" loop vimBindings={false}>
  <Command.Input autoFocus placeholder="搜索收藏或最近目录" aria-label="搜索目录" onValueChange={resetError}/>
  <div className="jump-scroll" ref={element=>element?mountScrollbars(element,'y'):undefined}>
   <Command.List>
    <Command.Empty>{seen.size?'没有匹配的目录':'暂无收藏或最近目录'}</Command.Empty>
    {groups.filter(group=>group.paths.length).map(group=>
     <Command.Group key={group.name} heading={group.name}>
      {group.paths.map(path=><Command.Item key={path} value={path} title={path} onSelect={()=>select(path)}>
       <img src={folder} width="22" height="22" alt="" draggable={false}/>
       <span><strong>{base(path)}</strong><small>{path}</small></span>
      </Command.Item>)}
     </Command.Group>
    )}
   </Command.List>
  </div>
 </Command>)
 return ()=>root.unmount()
}
