// Run with a Playwright Page and Vite; fixtures only simulate native filesystem reads.
export default async function(page,origin='http://127.0.0.1:5173'){
 const assert=(value,message)=>{if(!value)throw new Error(message)}
 const checks=[]
 const frame=()=>page.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve))))
 const pane=index=>page.locator('.file-panel').nth(index)
 const sort=async(label,index=0)=>{await pane(index).getByRole('button',{name:label,exact:true}).click();await frame()}
 const navigate=async(path,index=0)=>{
  assert(await page.evaluate(async({path,index})=>{const s=window.dragFixture.state;return await s.navigate(path,true,false,s.panes[index])},{path,index}),'导航失败：'+path)
  await frame()
 }
 const expect=async(index,field,direction)=>{
  const actual=await page.evaluate(index=>{const p=window.dragFixture.state.panes[index];return [p.sortField,p.sortDirection]},index)
  assert(actual[0]===field&&actual[1]===direction,'排序状态错误：'+JSON.stringify(actual))
  const label={name:'名称',size:'大小',type:'类型',modified:'修改日期'}[field]
  assert(await pane(index).locator(`th[aria-sort="${direction==='asc'?'ascending':'descending'}"]`).getByRole('button',{name:label,exact:true}).count()===1,'表头指示不一致')
 }
 await page.setViewportSize({width:1300,height:800})
 await page.goto(origin+'/tests/file-drag.html');await page.waitForFunction(()=>window.dragFixture)
 await page.evaluate(async()=>{
  const f=window.dragFixture
  f.setListing(f.listing.filter(e=>!e.name.startsWith('20-scroll')).map(e=>({...e,size:e.name==='10-a.txt'?30:e.name==='11-b.txt'?20:10})))
  await f.state.navigate('/drag')
 });await frame()
 const a='/drag',b='/drag/00-target',c='/drag/01-source'
 await sort('大小');await sort('大小');await expect(0,'size','desc')
 const ordered=['00-target','01-source','02-other','10-a.txt','11-b.txt','13-link','12-c.txt']
 const expectOrder=async()=>assert(JSON.stringify(await pane(0).locator('tbody .file-label').allTextContents())===JSON.stringify(ordered),'大小降序未应用到列表')
 await expectOrder()
 await pane(0).locator(`.file-label[title="${b}"]`).dblclick();await frame();await expect(0,'name','asc')
 await sort('修改日期');await expect(0,'modified','asc')
 await page.getByRole('button',{name:'后退',exact:true}).click();await frame();await expect(0,'size','desc');await expectOrder()
 await page.getByRole('button',{name:'前进',exact:true}).click();await frame();await expect(0,'modified','asc')
 await page.getByRole('button',{name:'上一级',exact:true}).click();await frame();await expect(0,'size','desc')
 await navigate(b);await expect(0,'modified','asc')
 await page.getByRole('button',{name:'文件',exact:true}).click()
 await page.getByRole('menuitemradio',{name:'类型',exact:true}).click();await frame();await expect(0,'type','asc')
 await page.getByRole('button',{name:'文件',exact:true}).click()
 await page.getByRole('menuitemradio',{name:/类型/}).click();await frame();await expect(0,'type','desc')
 await navigate(a);await expect(0,'size','desc');await navigate(b);await expect(0,'type','desc')
 await page.getByRole('button',{name:'刷新当前目录',exact:true}).click();await frame();await expect(0,'type','desc')
 checks.push('表头和菜单一致、不同目录字段与方向隔离、实际列表顺序、双击/上级/直接进入/前进后退恢复、刷新保留')

 await page.evaluate(path=>window.dragFixture.deniedLists.add(path),c)
 assert(!await page.evaluate(async path=>await window.dragFixture.state.navigate(path),c),'失败导航误报成功')
 await expect(0,'type','desc')
 assert(await page.evaluate(()=>window.dragFixture.state.path)==b,'失败导航改变了路径')
 await page.evaluate(()=>window.dragFixture.deniedLists.clear())
 await page.evaluate(path=>{
  const f=window.dragFixture;f.deferList(path);window.sortingLateNavigation=f.state.navigate(path)
 },c)
 await page.waitForFunction(()=>window.dragFixture.calls.at(-1)?.args[0]==='/drag/01-source')
 await navigate(a);await expect(0,'size','desc')
 await page.evaluate(async()=>{window.dragFixture.releaseList();await window.sortingLateNavigation});await frame()
 await expect(0,'size','desc');assert(await page.evaluate(()=>window.dragFixture.state.path)==a,'过期响应改变了路径')
 await navigate(c);await expect(0,'name','asc');await navigate(b);await expect(0,'type','desc')
 checks.push('失败导航保留目录与排序、过期响应隔离、未成功进入过的目录使用默认排序')

 await page.getByRole('button',{name:'分屏',exact:true}).click();await frame();await expect(1,'name','asc')
 await sort('名称',1);await expect(1,'name','desc')
 await navigate(a,1);await expect(1,'name','asc');await sort('修改日期',1)
 await navigate(b,1);await expect(1,'name','desc');await expect(0,'type','desc')
 await navigate(a,0);await expect(0,'size','desc');await expect(1,'name','desc')
 await navigate(a,1);await expect(1,'modified','asc');await expect(0,'size','desc')
 assert(await page.evaluate(()=>!window.dragFixture.unhandled.length),'出现未处理异常')
 await page.reload();await page.waitForFunction(()=>window.dragFixture);await expect(0,'name','asc')
 checks.push('新增分屏默认排序、同目录分屏记忆隔离、重新加载不持久化')

 for(const platform of ['windows','darwin']){
  await page.goto(origin+'/tests/local-disks.html?platform='+platform)
  await page.waitForFunction(()=>window.diskFixture?.state&&!window.diskFixture.state.browserLoading)
  await sort('大小');await sort('大小')
  await page.getByRole('button',{name:'此电脑',exact:true}).click();await frame()
  assert(await page.evaluate(()=>window.diskFixture.state.activePane.location)==='computer','未进入此电脑')
  await page.getByRole('button',{name:'后退',exact:true}).click();await frame()
  assert(await page.evaluate(()=>{const s=window.diskFixture.state;return s.path===window.diskFixture.home&&s.sortField==='size'&&s.sortDirection==='desc'}),'经过此电脑后未恢复排序')
  if(platform==='windows'){
   await page.evaluate(async()=>{const f=window.diskFixture;await f.state.navigate('D:\\');await f.state.navigate(f.home.toUpperCase().replaceAll('\\','/')+'/')})
   assert(await page.evaluate(()=>{const s=window.diskFixture.state;return s.sortField==='size'&&s.sortDirection==='desc'}),'Windows等价路径未恢复排序')
  }
  assert(await page.evaluate(()=>!window.diskFixture.unhandled.length),'磁盘导航出现未处理异常')
 }
 checks.push('Windows/macOS此电脑中转恢复、Windows大小写/斜杠/尾部分隔符等价路径')
 return {checks}
}
