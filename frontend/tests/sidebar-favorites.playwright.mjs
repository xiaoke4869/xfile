// Real pointer interaction with simulated native paths and an independent configuration file.
export default async function(page,origin='http://127.0.0.1:5173'){
 const assert=(value,message)=>{if(!value)throw new Error(message)}
 const frame=()=>page.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve))))
 const ready=async()=>{await page.waitForFunction(()=>window.dragFixture?.state.path==='/drag');await frame()}
 const favorite=path=>page.locator(`[data-favorite-path="${path}"]`)
 const row=path=>page.locator('.file-panel').first().locator(`.file-label[title="${path}"]`)
 const center=async locator=>{const box=await locator.boundingBox();assert(box,'Missing target');return {x:box.x+Math.min(16,box.width/2),y:box.y+box.height/2}}
 const saved=()=>page.evaluate(()=>window.sidebarFixture.saved)
 const keys=()=>page.evaluate(()=>window.dragFixture.state.favorites.map(entry=>entry.path))
 const checks=[]
 const a='/drag/10-a.txt',b='/drag/11-b.txt',folder='/drag/01-source',target='/drag/00-target'
 async function drag(paths,to,release=true){
  await page.evaluate(paths=>{const f=window.dragFixture;f.state.selected=paths.map(path=>f.listing.find(e=>e.path===path))},paths);await frame()
  const from=await center(row(paths[0])),point=await center(to)
  await page.mouse.move(from.x,from.y);await page.mouse.down();await page.mouse.move(point.x,point.y,{steps:8});await frame()
  assert(await page.locator('#sidebar-favorites.collecting').count()===1,'收藏区没有高亮')
  assert((await page.locator('.file-drag-preview').textContent()).includes(`收藏 ${paths.length} 个项目`),'收藏拖动提示错误')
  if(release){await page.mouse.up();await frame();await page.waitForFunction(()=>!window.dragFixture.state.favoriteBusy)}
 }
 async function external(paths,locator=page.locator('#sidebar-favorites .locations-heading')){
  const point=await center(locator)
  await page.evaluate(({paths,point})=>{
   window._wails.flags={...window._wails.flags,enableFileDrop:true}
   window._wails.handleDragEnter();window._wails.handleDragOver(point.x,point.y)
   const target=document.elementFromPoint(point.x,point.y)?.closest('[data-file-drop-target]')
   if(target&&!target.classList.contains('file-drop-target-active'))throw new Error('原生拖入没有高亮')
   window._wails.handlePlatformFileDrop(paths,point.x,point.y)
  },{paths,point})
  await frame();await page.waitForFunction(()=>!window.dragFixture.state.favoriteBusy)
 }
 await page.setViewportSize({width:1100,height:760})
 await page.addInitScript(()=>{
  if(!new URLSearchParams(location.search).has('seedFavorites'))return
  sessionStorage.removeItem('fixture.sidebar:'+location.pathname)
  localStorage.setItem('xfile.favorites',JSON.stringify(['/drag/00-target','/missing','/drag/00-target']))
  localStorage.setItem('xfile.sidebarWidth','72');localStorage.setItem('xfile.sidebarHidden','false')
 })
 await page.goto(origin+'/tests/file-drag.html?seedFavorites=1');await ready()
 await page.evaluate(()=>history.replaceState(null,'',location.pathname))
 assert(JSON.stringify(await keys())===JSON.stringify([target,'/missing']),'旧收藏没有迁移或去重')
 assert((await saved()).width===180,'旧宽度没有规范到最小值')
 assert(await page.evaluate(()=>['xfile.favorites','xfile.sidebarWidth','xfile.sidebarHidden'].every(key=>localStorage.getItem(key)===null)),'成功迁移后旧键未清理')
 checks.push('旧目录收藏、重复记录和宽度迁移到独立配置')

 for(const paths of [[a],[b,folder],[target]]){
  await drag(paths,favorite(target))
  assert(await page.evaluate(paths=>paths.every(path=>window.dragFixture.state.favorites.some(entry=>entry.path===path)),paths),'拖到已有收藏项没有添加收藏')
 }
 assert(await page.evaluate(()=>window.dragFixture.state.path==='/drag'&&!window.dragFixture.request&&window.dragFixture.calls.every(call=>!['TransferEntries','GroupFiles','DeleteEntries'].includes(call.name))),'收藏触发了移动或导航')
 assert((await saved()).favorites.find(f=>f.path===a)?.dir===false&&(await saved()).favorites.find(f=>f.path===folder)?.dir===true,'文件/目录类型未保存')
 const count=(await keys()).length
 await drag([a,folder],page.locator('#sidebar-favorites .locations-heading'))
 assert((await keys()).length===count,'重复拖入产生重复收藏')
 assert(await favorite(a).getAttribute('title')===a&&await favorite(a).locator('img').getAttribute('src')!==await favorite(folder).locator('img').getAttribute('src'),'图标或完整路径错误')
 await drag(['/drag/02-other'],favorite(target),false);await page.keyboard.press('Escape');await page.mouse.up();await frame()
 assert(!(await keys()).includes('/drag/02-other')&&!await page.locator('.collecting,.file-drag-preview').count(),'取消仍添加或高亮残留')
 checks.push('文件/混选/目录/重复拖入已有收藏、图标、路径、原地完成、取消与无源文件操作')

 await page.evaluate(()=>{
  const f=window.dragFixture,entry=f.initial.find(e=>!e.dir)
  f.setListing([...f.listing,{...entry,path:'/outside/同名.txt',name:'同名.txt'},{...entry,path:'/other/同名.txt',name:'同名.txt'},{...entry,path:'/outside/目录',name:'目录',dir:true}])
 })
 await external(['/outside/同名.txt','/other/同名.txt','/outside/目录','/drag/13-link','/not-found'])
 assert((await keys()).includes('/outside/同名.txt')&&(await keys()).includes('/other/同名.txt')&&(await keys()).includes('/outside/目录'),'原生文件/目录或同名异路径收藏丢失')
 assert((await page.locator('.toast-container').textContent()).includes('不支持链接'),'无效外部项目没有反馈')
 assert(!await page.locator('.file-drop-target-active').count(),'外部拖入高亮未清理')
 const externalCount=(await keys()).length
 await external(['/drag/02-other'],page.locator('.toolbar'))
 assert((await keys()).length===externalCount,'收藏区外原生拖入也收藏了')
 await page.evaluate(()=>{window.dragFixture.state.fileBusy=true})
 await external(['/drag/02-other'])
 assert(!(await keys()).includes('/drag/02-other'),'忙碌时仍接收外部拖入')
 await page.evaluate(()=>{window.dragFixture.state.fileBusy=false})
 checks.push('Wails 原生拖入路由、目录/多选/同名异路径、非法项目、错误落点和忙碌保护')

 await favorite(a).click();await frame()
 assert(await page.evaluate(a=>window.dragFixture.calls.some(c=>c.name==='OpenFile'&&c.args[0]===a),a),'普通文件未系统打开')
 await page.evaluate(b=>window.dragFixture.textFiles.set(b,{path:b,content:'收藏的文本',version:'1'}),b)
 await favorite(b).click();await page.locator('.text-editor[open]').waitFor()
 assert(await page.locator('.text-editor textarea').inputValue()==='收藏的文本','文本收藏没有复用编辑器')
 await page.locator('.text-editor').getByRole('button',{name:'关闭文本编辑器',exact:true}).click();await frame()
 await page.getByRole('button',{name:'分屏',exact:true}).click();await frame()
 await favorite(target).click();await frame()
 assert(await page.evaluate(target=>{const p=window.dragFixture.state.panes;return p[0].path==='/drag'&&p[1].path===target},target),'目录收藏没有导航当前分屏')
 await favorite('/missing').click();await frame()
 assert((await keys()).includes('/missing')&&(await page.locator('.toast-container').textContent()).includes('无法打开收藏'),'失效收藏被删除或没有反馈')
 await page.getByRole('button',{name:'取消收藏 10-a.txt',exact:true}).click();await frame()
 assert(!(await keys()).includes(a)&&await page.evaluate(a=>window.dragFixture.listing.some(e=>e.path===a),a),'取消收藏删除了源文件或未保存')
 checks.push('普通文件系统打开、文本编辑器、目录导航当前分屏、失效收藏保留及取消收藏')

 await page.evaluate(()=>{window.sidebarFixture.failSave='permission denied'})
 const before=JSON.stringify(await saved())
 await page.evaluate(()=>window.dragFixture.state.collectFavorites(['/drag/02-other']))
 assert(!(await keys()).includes('/drag/02-other')&&JSON.stringify(await saved())===before,'保存失败仍更新了收藏')
 assert((await page.locator('.toast-container').textContent()).includes('保存侧边栏失败'),'保存失败没有反馈')
 await page.evaluate(()=>{window.sidebarFixture.failSave='';window.sidebarFixture.hold=true})
 await page.evaluate(()=>{const s=window.dragFixture.state;s.collectFavorites(['/drag/02-other']);s.setSidebarWidth(300);s.saveSidebarWidth();s.toggleSidebar()})
 await page.waitForFunction(()=>window.sidebarFixture.pending.length===1)
 await page.evaluate(()=>window.sidebarFixture.release());await page.waitForFunction(()=>window.sidebarFixture.saved?.hidden===true&&window.sidebarFixture.saved?.favorites.some(f=>f.path==='/drag/02-other'))
 assert((await saved()).width===300,'排队写入丢失了宽度或收藏')
 await page.evaluate(()=>{localStorage.clear();localStorage.setItem('xfile.favorites','["/stale"]');localStorage.setItem('xfile.sidebarWidth','180')})
 await page.reload();await ready()
 assert(!await page.locator('#app-sidebar').isVisible()&&(await saved()).width===300&&(await keys()).includes('/drag/02-other')&&!(await keys()).includes('/stale'),'重启丢失收藏/状态或旧存储覆盖新文件')
 await page.locator('.sidebar-toggle').click();await frame()
 checks.push('保存失败保留原状态、收藏/宽度/显隐并发保存、独立文件优先和重新加载恢复')

 await page.evaluate(()=>{window.sidebarFixture.saved={version:2};localStorage.setItem('xfile.favorites','["/legacy"]')})
 // The backend Go tests verify actual corrupt-file protection; simulate its load error here.
 await page.goto(origin+'/tests/file-drag.html?failLoad=1');await ready()
 assert(await page.evaluate(()=>!window.dragFixture.state.sidebarReady&&window.sidebarFixture.writes.length===0&&localStorage.getItem('xfile.favorites')==='["/legacy"]'),'读取失败仍写入或删除迁移数据')
 assert((await page.locator('.toast-container').textContent()).includes('读取侧边栏配置失败'),'配置读取失败没有提示')
 checks.push('读取失败禁用写入、保留原配置与旧迁移数据并提示')
 await page.goto(origin+'/tests/file-drag.html?seedFavorites=1&failMigration=1');await ready()
 assert(await page.evaluate(()=>!window.dragFixture.state.sidebarReady&&!window.sidebarFixture.saved&&localStorage.getItem('xfile.favorites')?.includes('/missing')),'迁移写入失败仍删除了旧数据或创建空配置')
 assert((await keys()).includes('/missing')&&(await page.locator('.toast-container').textContent()).includes('保存侧边栏配置失败'),'迁移失败时旧收藏不可见或没有提示')
 checks.push('迁移写入失败保留旧收藏与迁移键，不创建空配置')
 assert(await page.evaluate(()=>window.dragFixture.unhandled.length===0),'存在未处理异常')
 return checks
}
