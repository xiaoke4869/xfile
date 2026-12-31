// Run against Vite with a Playwright Page. Only the simulated Wails transport is used.
export default async function(page,origin='http://127.0.0.1:5173'){
 const assert=(ok,message)=>{if(!ok)throw new Error(message)}
 const errors=[]
 page.on('pageerror',error=>errors.push(error.message))
 const press=key=>page.keyboard.press(key)
 const button=name=>page.getByRole('button',{name,exact:true})
 const focused=locator=>locator.evaluate(el=>document.activeElement===el)
 const frames=()=>page.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve))))
 const inside=async selector=>{
  const box=await page.locator(selector).boundingBox(),view=page.viewportSize()
  assert(box&&box.x>=0&&box.y>=0&&box.x+box.width<=view.width+1&&box.y+box.height<=view.height+1,selector+' 越界')
 }
 await page.setViewportSize({width:1000,height:680})
 await page.goto(origin+'/tests/task-history.html')
 await page.waitForSelector('[data-task-id="rename"]')
 const combinations=await page.evaluate(async()=>{
  const {state}=window.historyFixture
  const root=document.querySelector('.task-history')
  const filters=root.__vueParentComponent.setupState
  const {taskName}=await import('/src/format.ts')
  const tasks=[...state.tasks,
   {...state.tasks[0],id:'no-time',started:'',source:'/case/测试',rollback:{status:'completed'}},
   {...state.tasks[1],id:'same-time',status:'failed',rollback:{status:'needs_review'}},
   {...state.tasks[2],id:'resume',rollback:{status:'interrupted'}}]
  state.tasks=tasks
  let checked=0
  for(const query of ['','  Needle ','/CASE','归并','rename','/logs','找不到'])
  for(const status of ['','succeeded','failed','partial_failed','recovery_required','running','rolled_back','rollback_interrupted'])
  for(const kind of ['','copy','move','rename','merge']){
   Object.assign(filters,{query,status,kind})
   await Promise.resolve()
   const q=query.trim().toLocaleLowerCase()
   const expected=tasks.filter(t=>
    [taskName(t),t.id,t.source,t.target,t.searchText,t.directory].join('\n').toLocaleLowerCase().includes(q)
    &&(!kind||(t.operation||'merge')===kind)
    &&(!status||(status==='rolled_back'?t.rollback?.status==='completed':status==='rollback_interrupted'?['interrupted','needs_review'].includes(t.rollback?.status):t.status===status))
   ).sort((a,b)=>(Date.parse(b.started)||0)-(Date.parse(a.started)||0)||b.id.localeCompare(a.id)).map(t=>t.id)
   const actual=[...root.querySelectorAll('[data-task-id]')].map(row=>row.dataset.taskId)
   if(expected.join()!==actual.join()||state.taskVisibleCount!==expected.length)throw Error(JSON.stringify({query,status,kind,actual,expected}))
   checked++
  }
  filters.resetFilters()
  await state.loadTasks()
  return checked
 })
 const dateButton=page.locator('.task-date-filter')
 const input=page.getByRole('searchbox',{name:'搜索任务'})
 const ids=()=>page.locator('[data-task-id]').evaluateAll(rows=>rows.map(row=>row.dataset.taskId).join())
 const day=n=>page.locator('.rdp-day_button').nth(n-1)
 const pick=async(label,name)=>{
  await page.getByRole('combobox',{name:label}).click()
  await page.getByRole('option',{name,exact:true}).click()
 }
 const last=await page.evaluate(()=>{
  const {state}=window.historyFixture,now=new Date(),y=now.getFullYear(),m=now.getMonth()
  const date=(day,ms=0)=>new Date(y,m,day,0,0,0,ms).toISOString()
  const task={...state.tasks.find(t=>t.id==='rename'),total:1200,moved:1000}
  const rows=[date(1,-1),date(1),date(2,-1),date(2)].map((started,i)=>({...task,id:'row'+i,started}))
  state.tasks=[{...task,started:date(1)},...rows,
   {...task,id:'end',started:new Date(y,m+1,2,0,0,0,-1).toISOString()},
   {...task,id:'after',started:new Date(y,m+1,2).toISOString()},
   {...task,id:'missing',started:''},{...task,id:'invalid',started:'invalid'}]
  return new Date(y,m+1,0).getDate()
 })
 assert(await page.locator('td.task-count-cell').first().evaluate(cell=>{
  const range=new Range();range.selectNodeContents(cell)
  return range.getClientRects().length===1
 }),'四位数完成计数意外换行')
 await dateButton.click()
 await day(2).focus();await press('ArrowLeft');await press('Enter')
 assert(await focused(day(1)),'日历方向键未定位到前一天')
 await button('应用').click()
 assert(await ids()==='row2,row1,rename','本地单日首尾范围、缺失时间或同时间倒序不正确')
 await dateButton.click();await day(3).click();await press('Escape')
 assert(await ids()==='row2,row1,rename'&&await focused(dateButton),'放弃日期草稿或归还焦点失败')
 await page.locator('[data-task-id="rename"] button').click()
 await page.waitForSelector('.task-detail-dialog[open]');await press('Escape')
 assert(await ids()==='row2,row1,rename','详情返回丢失日期筛选')
 await input.fill('RoW')
 await pick('筛选任务状态','已完成');await pick('筛选操作类型','重命名')
 assert(await ids()==='row2,row1','组合筛选失败')
 await page.evaluate(()=>{
  const s=window.historyFixture.state
  window._wails.dispatchWailsEvent({name:'xfile:operation',data:{...s.tasks.find(t=>t.id==='row1'),status:'failed'}})
 })
 await page.waitForFunction(()=>window.historyFixture.state.taskVisibleCount===1)
 assert(await ids()==='row2','任务进度刷新后列表未更新')
 await dateButton.click();await button('清除日期').click()
 assert(await ids()==='row3,row2,row0'&&await input.inputValue()==='RoW','清除日期影响其他条件')
 await dateButton.click();await day(last).click();await button('下个月').click();await day(1).click();await button('应用').click()
 await button('重置筛选').click()
 assert(await input.inputValue()===''&&await dateButton.textContent()==='开始日期','重置未清空日期或关键字')
 await page.setViewportSize({width:650,height:380})
 await page.evaluate(()=>document.documentElement.dataset.theme='dark')
 await dateButton.click();await day(last).click();await button('下个月').click();await day(1).click()
 await inside('.task-calendar');await inside('.calendar-actions')
 await button('应用').click()
 assert(await ids()==='end','跨月区间或结束日期次日零点错误')
 await inside('.task-date-filter')

 await page.setViewportSize({width:1000,height:680})
 const ready=()=>page.waitForFunction(()=>window.dragFixture?.state.path==='/drag')
 await page.goto(origin+'/tests/file-drag.html')
 await ready()
 const a='/drag/01-source',b='/drag/10-a.txt',c='/drag/00-target',missing='/old/01-source'
 await page.evaluate(([a,b,c,missing])=>{
  window.sidebarFixture.saved={version:1,width:180,hidden:false,favorites:[a,b,c,missing].map(path=>({path,dir:path!==b}))}
  localStorage.setItem('xfile.recentDirectories',JSON.stringify([c+'/',a,'/drag/02-other','/test/'+('目录'.repeat(90))]))
 },[a,b,c,missing])
 await page.reload();await ready()
 const order=async expected=>{
  await page.waitForFunction(expected=>{
   const actual=[...document.querySelectorAll('.favorite-location [data-favorite-path]')].map(e=>e.dataset.favoritePath)
   return !window.dragFixture.state.favoriteBusy&&actual.join()===expected.join()&&window.sidebarFixture.saved.favorites.map(e=>e.path).join()===expected.join()
  },expected)
 }
 const grip=path=>button('调整收藏顺序 '+path)
 const keyboardSort=async(path,cancel=false)=>{
  await grip(path).focus();await press('Space')
  await page.waitForFunction(()=>!!window.dragFixture.state.favoriteDrag)
  await press('ArrowDown');await frames()
  await press(cancel?'Escape':'Space')
  await page.waitForFunction(()=>!window.dragFixture.state.favoriteDrag)
  await frames()
 }
 await order([a,b,c,missing])
 await keyboardSort(a,true);await order([a,b,c,missing])
 assert(await page.evaluate(()=>!window.sidebarFixture.writes.length),'取消排序写入了配置')
 await grip(a).focus();await press('Space');await frames();await press('ArrowDown');await frames()
 await page.evaluate(()=>window.dispatchEvent(new FocusEvent('blur')));await order([a,b,c,missing])
 assert(await page.evaluate(()=>!window.dragFixture.state.favoriteDrag&&!window.sidebarFixture.writes.length),'失焦后排序未取消')
 await keyboardSort(a);await order([b,a,c,missing])
 await page.reload();await ready();await order([b,a,c,missing])
 await page.evaluate(()=>window.sidebarFixture.failSave='permission denied')
 await keyboardSort(b);await order([b,a,c,missing])
 await page.getByText(/保存侧边栏失败/).first().waitFor()
 await page.evaluate(()=>{window.sidebarFixture.failSave='';window.sidebarFixture.hold=true})
 const start=await grip(b).boundingBox(),end=await grip(c).boundingBox()
 await page.mouse.move(start.x+8,start.y+8);await page.mouse.down()
 await page.mouse.move(end.x+8,end.y+14,{steps:16});await frames();await page.mouse.up()
 await page.waitForFunction(()=>window.sidebarFixture.pending.length===1)
 await page.evaluate(()=>{
  const s=window.dragFixture.state
  s.setSidebarWidth(216);s.saveSidebarWidth();window.sidebarFixture.release()
 })
 await order([a,c,b,missing])
 await page.waitForFunction(()=>window.sidebarFixture.saved.width===216)
 assert(await page.evaluate(()=>window.dragFixture.calls.every(call=>!['TransferEntries','GroupFiles','DeleteEntries','OpenFile'].includes(call.name))),'调整收藏顺序触发文件操作')

 const jump=page.locator('.quick-jump-trigger'),search=page.locator('[cmdk-input]')
 const option=path=>page.locator('[cmdk-item][title="'+path+'"]')
 await button('分屏').click()
 await page.waitForFunction(()=>window.dragFixture.state.panes.length===2&&!window.dragFixture.state.browserLoading)
 await page.setViewportSize({width:720,height:600})
 await inside('.quick-jump-trigger')
 await press('Control+k');await search.waitFor();await inside('.quick-jump')
 assert(await focused(search)&&await page.locator('[cmdk-group]').count()===2,'快捷键或初始焦点错误')
 assert(await page.locator('[cmdk-item]').count()===6&&await option(b).count()===0&&await option(c+'/').count()===0,'收藏去重或文件排除错误')
 await page.setViewportSize({width:1000,height:680})
 await search.fill('01-source')
 assert(await page.locator('[cmdk-item]').count()===2,'同名异路径未保留')
 await search.dispatchEvent('keydown',{key:'Enter',isComposing:true})
 await frames()
 assert(await search.isVisible()&&await page.evaluate(()=>window.dragFixture.state.path==='/drag'),'输入法组合时误跳转')
 await option(missing).click();await page.locator('.quick-jump > p[role=alert]').waitFor()
 assert(await option(missing).count()===1&&await page.evaluate(()=>window.dragFixture.state.path==='/drag'),'失效目录改变路径或被移除')
 await search.fill('无法匹配的搜索词');await page.getByText('没有匹配的目录',{exact:true}).waitFor()
 await search.fill('');await press('ArrowDown');await press('Enter')
 await page.waitForFunction(c=>window.dragFixture.state.path===c,c)
 assert(await page.evaluate(c=>window.dragFixture.state.panes[0].path==='/drag'&&JSON.parse(localStorage.getItem('xfile.recentDirectories'))[0]===c,c),'其他分屏改变或最近记录错误')
 await button('后退').first().click();await ready()
 await page.evaluate(()=>window.dragFixture.state.isMac=true)
 await press('Meta+k');await search.waitFor();await press('Escape')
 await jump.click();await search.waitFor();await press('Escape')
 assert(await focused(jump),'关闭快捷跳转未还焦点')
 await page.evaluate(a=>window.dragFixture.deniedLists.add(a),a)
 await jump.click();await option(a).click();await page.locator('.quick-jump > p[role=alert]').waitFor()
 assert(await page.evaluate(()=>window.dragFixture.state.path==='/drag'),'无权限路径跳转')
 await option('/drag/02-other').click()
 await page.waitForFunction(()=>window.dragFixture.state.path==='/drag/02-other')
 await page.evaluate(c=>window.dragFixture.deferList(c),c)
 await jump.click();await option(c).click()
 await page.waitForFunction(()=>window.dragFixture.state.browserLoading)
 await press('Escape');await frames()
 await jump.click();await search.fill('01-source')
 await page.evaluate(()=>window.dragFixture.releaseList());await frames()
 assert(await search.inputValue()==='01-source'&&await page.evaluate(()=>window.dragFixture.state.path==='/drag/02-other'),'已取消的迟到响应改变目录或下次跳转')
 await press('Escape')
 await page.evaluate(()=>window.dragFixture.state.openJump())
 await press('Meta+k');assert(!await search.count(),'已有路径弹窗时抢占快捷键')
 await press('Escape')
 await page.evaluate(()=>{
  window.dragFixture.state.favorites=[]
  document.querySelector('[aria-label="最近访问目录"]').click()
 })
 await button('清空记录').click();await jump.click()
 await page.getByText('暂无收藏或最近目录',{exact:true}).waitFor()
 await press('Escape')

 const publish=(id,moved,status='running')=>page.evaluate(({id,moved,status})=>{
  window._wails.dispatchWailsEvent({name:'xfile:operation',data:{id,operation:'copy',status,moved,total:1100}})
 },{id,moved,status})
 const count=page.locator('.center-operation small').first()
 await publish('first',999);await button('任务中心').click()
 await count.locator('number-flow-vue').waitFor()
 await publish('first',1000)
 assert((await count.textContent()).includes('1000 / 1100'),'进位时辅助文字未更新')
 await publish('second',0)
 assert((await count.textContent()).includes('0 / 1100'),'切换任务时计数未重置')
 await button('收起任务中心').click();await publish('second',10,'failed');await button('任务中心').click()
 assert((await count.textContent()).includes('10 / 1100'),'任务中心重开未保留实际失败进度')
 await page.emulateMedia({reducedMotion:'reduce'});await frames()
 await count.locator('number-flow-vue').waitFor({state:'detached'})
 assert((await count.textContent()).includes('10 / 1100'),'减少动态效果下丢失数字')
 assert(!errors.length&&await page.evaluate(()=>!window.dragFixture.unhandled.length),'界面异常 '+errors.join())
 return {combinations,calendar:true,favorites:true,quickJump:true,taskCount:true}
}
