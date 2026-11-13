// Run with a Playwright Page and Vite; reuses the simulated desktop filesystem.
export default async function(page,origin='http://127.0.0.1:5173'){
 const assert=(value,message)=>{if(!value)throw new Error(message)}
 const near=(actual,expected,message)=>assert(Math.abs(actual-expected)<1,`${message}: ${actual} / ${expected}`)
 const frame=()=>page.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve))))
 const toggle=()=>page.locator('.sidebar-toggle')
 const sidebar=()=>page.locator('#app-sidebar')
 const separator=()=>page.locator('.sidebar-resizer')
 const width=()=>sidebar().evaluate(element=>element.getBoundingClientRect().width)
 const checks=[]
 await page.addInitScript(()=>{
  const query=new URL(location.href).searchParams
  Object.defineProperty(navigator,'platform',{value:query.get('platform')==='windows'?'Win32':'MacIntel',configurable:true})
  if(query.has('seedSidebar')){
   localStorage.setItem('xfile.sidebarWidth',query.get('width'))
   localStorage.setItem('xfile.sidebarHidden',query.get('hidden'))
  }
  if(query.has('blockStorage'))Object.defineProperty(window,'localStorage',{get(){throw new Error('Storage unavailable')}})
 })
 async function fresh(platform='mac',savedWidth='220',hidden='false',blockStorage=false){
  await page.goto(`${origin}/tests/file-drag.html?platform=${platform}&seedSidebar=1&width=${savedWidth}&hidden=${hidden}${blockStorage?'&blockStorage=1':''}`)
  await page.waitForFunction(()=>window.dragFixture?.state.path==='/drag')
  await page.evaluate(()=>history.replaceState(null,'',location.pathname+'?platform='+new URL(location.href).searchParams.get('platform')))
  await frame()
 }
 async function drag(delta){
  const bounds=await separator().boundingBox(),x=bounds.x+bounds.width/2,y=bounds.y+160
  await page.mouse.move(x,y);await page.mouse.down();await page.mouse.move(x+delta,y,{steps:8});await page.mouse.up();await frame()
 }
 await page.setViewportSize({width:1000,height:680})
 await fresh('mac','72')
 near(await width(),180,'旧配置没有迁移到最小宽度')
 assert(await page.evaluate(()=>localStorage.getItem('xfile.sidebarWidth'))==='180','迁移宽度未保存')
 assert(!await page.locator('.sidebar-compact').count(),'仍存在图标栏模式')
 await drag(-1)
 near(await width(),180,'最小宽度左拖 1px 改变了侧栏宽度')
 assert(await sidebar().isVisible(),'最小宽度左拖 1px 就隐藏')
 await drag(-90);near(await width(),180,'刚好左拖 90px 没有保持最小宽度')
 assert(await sidebar().isVisible(),'刚好左拖 90px 就隐藏')
 await drag(-1)
 assert(await sidebar().isVisible(),'多次拖动累加了上次位移')
 await drag(-91)
 assert(!await sidebar().isVisible()&&!await separator().isVisible(),'最小宽度重新左拖超过 90px 没有隐藏')
 assert(!await page.locator('.sidebar-resizing').count(),'拖动隐藏后调整状态残留')
 assert(await toggle().evaluate(element=>element===document.activeElement),'拖动隐藏后焦点未移到切换按钮')
 await page.reload();await page.waitForFunction(()=>window.dragFixture?.state.path==='/drag')
 assert(!await sidebar().isVisible(),'拖动隐藏状态没有持久保存')
 await toggle().click();near(await width(),180,'拖动隐藏后未恢复最小展开宽度')
 await drag(40);near(await width(),220,'不能从最小宽度右拖展开')
 {
  const bounds=await separator().boundingBox(),x=bounds.x+bounds.width/2,y=bounds.y+160
  await page.mouse.move(x,y);await page.mouse.down();await page.mouse.move(x-40,y);await frame()
  near(await width(),180,'首次到达下限没有保持 180px')
  assert(await sidebar().isVisible(),'首次到达下限就隐藏')
  for(const delta of [41,100,129,130]){
   await page.mouse.move(x-delta,y);await frame()
   assert(await sidebar().isVisible(),'没有超过 90px 就隐藏')
   near(await width(),180,'阈值区间内侧栏宽度发生变化')
   near(await page.locator('main').evaluate(element=>element.getBoundingClientRect().left),180,'阈值区间内主内容位置发生变化')
  }
  await page.mouse.move(x-70,y);await frame();near(await width(),180,'阈值区间内回拖改变了侧栏宽度')
  await page.mouse.move(x-39,y);await frame();near(await width(),181,'回到下限位置后不能继续右拖扩宽')
  await page.mouse.move(x-40,y);await frame();near(await width(),180,'再次返回下限宽度错误')
  await page.mouse.move(x-131,y);await frame()
  assert(!await sidebar().isVisible(),'同一次拖动超过 90px 没有隐藏')
  assert(!await separator().evaluate(element=>element.hasPointerCapture(1)),'隐藏后未释放指针捕获')
  await page.mouse.move(x-160,y);await page.mouse.up();await toggle().click()
  near(await width(),180,'后续移动改变了隐藏时保存的宽度')
 }
 await drag(120);near(await width(),300,'鼠标不能调整宽度')
 await separator().focus();await page.keyboard.press('Home');near(await width(),180,'Home 下限错误')
 await page.keyboard.press('ArrowLeft');near(await width(),180,'左键突破下限')
 await page.keyboard.press('End');near(await width(),360,'End 上限错误')
 await page.keyboard.press('ArrowRight');near(await width(),360,'右键突破上限')
 await drag(-80);near(await width(),280,'拖动后宽度错误')
 checks.push('旧配置迁移、180px 固定宽度与超过 1/2 宽度（90px）隐藏、回拖/重新计距、释放/持久化/恢复、键盘边界')

 for(const cancel of ['Escape','blur','hide']){
  const bounds=await separator().boundingBox(),x=bounds.x+bounds.width/2,y=bounds.y+160
  await page.mouse.move(x,y);await page.mouse.down();await page.mouse.move(x+16,y)
  if(cancel==='Escape')await page.keyboard.press('Escape')
  else await page.evaluate(cancel=>{if(cancel==='blur')window.dispatchEvent(new FocusEvent('blur'));else window.dragFixture.state.toggleSidebar()},cancel)
  assert(!await page.locator('.sidebar-resizing').count(),`${cancel} 没有结束侧栏调整`)
  const stopped=await page.evaluate(()=>window.dragFixture.state.sidebarWidth)
  await page.mouse.move(x+40,y);await page.mouse.up();await frame()
  assert(await page.evaluate(()=>window.dragFixture.state.sidebarWidth)===stopped,`${cancel} 后仍继续调整`)
  if(cancel==='hide')await toggle().click()
 }
 await drag(280-await width())
 checks.push('Esc、窗口失焦和隐藏时释放侧栏拖拽状态')

 const buttonBounds=await toggle().boundingBox()
 await toggle().click()
 assert(!await sidebar().isVisible()&&!await separator().isVisible(),'隐藏后侧栏或分隔线仍可见')
 near(await page.locator('main').evaluate(element=>element.getBoundingClientRect().width),1000,'主内容未铺满')
 assert(await toggle().getAttribute('aria-label')==='显示侧边栏'&&await toggle().getAttribute('aria-expanded')==='false','隐藏后可访问状态错误')
 near((await toggle().boundingBox()).x,buttonBounds.x,'按钮隐藏后位置改变')
 assert(await toggle().evaluate(element=>element===document.activeElement),'切换后按钮失焦')
 for(let i=0;i<14;i++){
  await page.keyboard.press('Tab')
  assert(!await sidebar().evaluate(element=>element.contains(document.activeElement)),'隐藏侧栏进入了 Tab 顺序')
 }
 await page.reload();await page.waitForFunction(()=>window.dragFixture?.state.path==='/drag')
 assert(!await sidebar().isVisible(),'重新加载没有恢复隐藏状态')
 await toggle().focus();await page.keyboard.press('Enter');await frame()
 near(await width(),280,'重新加载后恢复宽度丢失')
 assert(await toggle().getAttribute('aria-expanded')==='true','键盘恢复状态错误')
 await page.reload();await page.waitForFunction(()=>window.dragFixture?.state.path==='/drag')
 near(await width(),280,'重新加载没有恢复展开宽度')
 for(const [saved,expected] of [['bad',220],['9999',360]]){await fresh('mac',saved,'invalid');near(await width(),expected,'异常配置处理错误')}
 await fresh('mac','220','false',true);await toggle().click();await toggle().click();near(await width(),220,'存储不可用阻止切换')
 checks.push('按钮与键盘隐藏/恢复、固定位置、Tab 排除、重新加载记忆及异常/不可用存储')

 for(const platform of ['mac','windows']){
  for(const viewportWidth of [1000,1360]){
   await page.setViewportSize({width:viewportWidth,height:760});await fresh(platform,'180')
   assert(await page.evaluate(()=>document.documentElement.classList.contains('native-mac'))===(platform==='mac'),'平台外观识别错误')
   const button=await toggle().boundingBox()
   assert(button.x===(platform==='mac'?100:16)&&button.x+button.width<180,'按钮侵入侧栏边界或红绿灯预留空间')
   near(button.y+button.height/2,platform==='mac'?26:30,'侧栏按钮垂直中心错误')
   for(const view of ['files','tasks','merge','structure','archive','directories']){
    await page.evaluate(view=>{window.dragFixture.state.view=view},view);await frame()
    for(const hidden of [false,true]){
     await page.evaluate(hidden=>{const state=window.dragFixture.state;if(state.sidebarHidden!==hidden)state.toggleSidebar()},hidden);await frame()
     const layout=await page.evaluate(()=>{
      const main=document.querySelector('main'),toggle=document.querySelector('.sidebar-toggle').getBoundingClientRect()
      const header=[...main.querySelectorAll('.browser-toolbar,.workspace-header,.tasks-heading')].find(element=>element.getBoundingClientRect().height>0)
      const controls=[...header.querySelectorAll('button,h1,.badge'),document.querySelector('.settings-trigger')].map(element=>{const rect=element.getBoundingClientRect();return {name:element.textContent||element.getAttribute('aria-label'),left:rect.left,right:rect.right,top:rect.top,bottom:rect.bottom}})
      return {mainLeft:main.getBoundingClientRect().left,controls,button:{left:toggle.left,right:toggle.right,top:toggle.top,bottom:toggle.bottom},overflow:document.documentElement.scrollWidth>innerWidth}
     })
     near(layout.mainLeft,hidden?0:180,`${platform}/${view} 主内容位置错误`)
     assert(!layout.overflow,`${platform}/${view} 页面横向溢出`)
     for(const control of layout.controls){
      assert(control.left>=0&&control.right<=viewportWidth+1,`${platform}/${view} 顶部控件越界: ${control.name}`)
      assert(control.left>=layout.button.right||control.top>=layout.button.bottom||control.bottom<=layout.button.top,`${platform}/${view} 顶部按钮重叠: ${control.name}`)
     }
    }
   }
   if(platform==='mac')assert(await page.locator('.window-drag-region').evaluate(element=>getComputedStyle(element).getPropertyValue('--wails-draggable').trim()==='drag'),'macOS 窗口拖拽区域丢失')
  }
 }
 checks.push('macOS/Windows、1000px/1360px、全部六类页面展开/隐藏时顶部避让及内容铺满')

 await page.setViewportSize({width:1800,height:860});await fresh()
 await page.evaluate(async()=>{const f=window.dragFixture;await f.compact();await f.state.splitPane();f.state.panes[0].selected=[f.initial.find(entry=>entry.path==='/drag/10-a.txt')];f.state.panes[1].search='receiver';f.state.config.target='/kept-target'})
 const before=await page.evaluate(()=>{const s=window.dragFixture.state;return JSON.stringify({panes:s.panes,active:s.activePaneId,config:s.config})})
 await toggle().click();await toggle().click()
 assert(await page.evaluate(()=>{const s=window.dragFixture.state;return JSON.stringify({panes:s.panes,active:s.activePaneId,config:s.config})})===before,'隐藏恢复改变了分屏、目录、选择或配置')
 const bounds=await page.locator('.pane-resizer').boundingBox()
 await page.mouse.move(bounds.x+3,bounds.y+150);await page.mouse.down();await page.mouse.move(bounds.x+40,bounds.y+150)
 await page.evaluate(()=>window.dragFixture.state.toggleSidebar());await page.mouse.up();await frame()
 assert(!await page.locator('.pane-resizing,.sidebar-resizing,.file-drag-preview').count(),'隐藏后布局调整状态残留')
 assert((await page.locator('.file-panel').evaluateAll(elements=>elements.map(element=>element.getBoundingClientRect().width))).every(width=>width>=480),'隐藏后分屏小于最小宽度')
 assert(await page.evaluate(()=>window.dragFixture.calls.every(call=>!['TransferEntries','GroupFiles','DeleteEntries'].includes(call.name))),'侧栏切换触发文件操作')
 checks.push('分屏/目录/选择/配置保留、布局调整取消和无文件写入')
 return checks
}
