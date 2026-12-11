// Run with a Playwright Page and Vite. Reuses the simulated file transport.
export default async function(page,origin='http://127.0.0.1:5173'){
 const assert=(value,message)=>{if(!value)throw new Error(message)}
 const errors=[];page.on('pageerror',error=>errors.push(error.message))
 const settle=async()=>{await page.waitForTimeout(350);await page.waitForFunction(()=>!document.querySelector('.station-morph-surface'))}
 const selectors=['.station-panel','.task-center-panel','.recent-panel']
 const labels=['文件中转站','任务中心','最近访问目录']
 const chrome=locator=>locator.evaluate(el=>{
  const s=getComputedStyle(el),header=el.querySelector('header'),h=getComputedStyle(header),close=header.querySelector('.tool-panel-close'),c=getComputedStyle(close)
  return {surface:s.backgroundColor,color:s.color,border:s.borderColor,radius:s.borderRadius,shadow:s.boxShadow,headerHeight:header.getBoundingClientRect().height,headerBackground:h.backgroundColor,headerBorder:h.borderBottomColor,closeSize:[c.width,c.height],noNativeDrag:h.getPropertyValue('--wails-draggable').trim()}
 })
 const within=async locator=>{
  // Fixed positioning uses the layout viewport, excluding any browser scrollbar.
  const box=await locator.boundingBox(),view=await page.evaluate(()=>({width:document.documentElement.clientWidth,height:innerHeight}))
  assert(box.x>=0&&box.y>=0&&box.x+box.width<=view.width&&box.y+box.height<=view.height,'面板超出窗口')
  assert(Math.abs(view.width-box.x-box.width-16)<1&&Math.abs(view.height-box.y-box.height-48)<1,'面板未保持右下固定间距')
  return box
 }
 const open=async index=>{
  // The compact station card sits beneath other anchored panels; switch through the status bar.
  await page.getByRole('button',{name:labels[index],exact:true}).click()
  await settle();assert(await page.locator('.anchored-tool-panel').count()===1,'多个固定面板同时展开');return page.locator(selectors[index])
 }
 await page.setViewportSize({width:1100,height:760})
 await page.goto(origin+'/tests/file-drag.html');await page.waitForFunction(()=>window.dragFixture?.state.path==='/drag')
 await page.evaluate(()=>{
  const s=window.dragFixture.state
  s.stationEntries=window.dragFixture.initial.slice(0,60)
  s.sizeTasks=Array.from({length:40},(_,i)=>({path:'/drag/任务 '+i,status:'succeeded',files:3,bytes:100,folders:1}))
  for(let i=0;i<50;i++)s.recentDirectories.record('/drag/最近目录 '+i)
 })
 const snapshots=[]
 // Exercise all six directed switches, including opening another tool from the station.
 for(const index of [0,1,0,2,1,2,0]){
  const panel=await open(index),box=await within(panel)
  assert(box.width===440&&box.height===460,'三个面板尺寸不一致')
  const snapshot=await chrome(panel);snapshots[index]=snapshot
  assert(snapshot.headerHeight===48&&snapshot.noNativeDrag==='no-drag','标题栏高度或原生拖动设置不正确')
  const header=await panel.locator('header').boundingBox()
  await page.mouse.move(header.x+70,header.y+24);await page.mouse.down();await page.mouse.move(header.x-120,header.y-100,{steps:8});await page.mouse.up()
  const after=await within(panel);assert(after.x===box.x&&after.y===box.y,'固定标题栏仍可拖动')
  const content=panel.locator(index===0?'.station-grid':index===1?'.task-center-content':'.recent-list')
  const scroll=await content.evaluate(el=>{el.scrollTop=el.scrollHeight;return {top:el.scrollTop,overflow:el.scrollHeight>el.clientHeight}})
  assert(scroll.overflow&&scroll.top>0,'长内容不能内部滚动')
  assert((await panel.locator('header').boundingBox()).y===header.y,'内容滚动带走了标题栏')
  await content.evaluate(el=>{el.scrollTop=0})
  await page.screenshot({path:`/private/tmp/xfile-unified-${index}.png`})
 }
 assert(snapshots.every(s=>JSON.stringify(s)===JSON.stringify(snapshots[0])),'三个面板共用外观不一致')
 await page.getByRole('button',{name:'收起文件中转站',exact:true}).click();await settle()
 for(const viewport of [{width:1000,height:680},{width:360,height:280}]){
  await page.setViewportSize(viewport)
  for(let i=0;i<3;i++){
   // In very short windows the app status bar is below the viewport; open via its exposed component.
   await page.evaluate(index=>{const s=window.dragFixture.state;if(index===0)document.querySelector('.station-trigger').click();else if(index===1)s.taskCenter.open();else document.querySelector('[aria-label="最近访问目录"]').click()},i)
   await settle();await within(page.locator(selectors[i]))
   assert(await page.locator('.anchored-tool-panel').count()===1,'缩窗切换出现多个面板')
  }
 }
 await page.setViewportSize({width:1100,height:760})
 await page.getByRole('button',{name:'关闭最近目录',exact:true}).focus();await page.keyboard.press('Escape')
 assert(await page.locator('.recent-panel').count()===0&&await page.getByRole('button',{name:'最近访问目录',exact:true}).evaluate(el=>el===document.activeElement),'Esc未关闭并恢复焦点')
 const reopened=await open(0);await within(reopened)
 await page.getByRole('button',{name:'收起文件中转站',exact:true}).click();await settle()
 await page.goto(origin+'/tests/text-editor.html');await page.waitForFunction(()=>window.textFixture?.state.path==='/text')
 assert(await page.locator('.text-editor').isVisible()===false,'关闭的编辑器被共用样式显示')
 const scroll=page.locator('.file-panel.pane-active .table-scroll'),bounds=await scroll.boundingBox()
 await scroll.click({button:'right',position:{x:50,y:bounds.height-30}})
 await page.getByRole('menuitem',{name:'新建文本文件',exact:true}).click()
 const editor=page.locator('.text-editor');await editor.waitFor({state:'visible'})
 const editorChrome=await chrome(editor)
 assert(JSON.stringify(editorChrome)===JSON.stringify(snapshots[0]),'编辑器未使用同一套外观')
 await page.getByRole('textbox',{name:'文本内容',exact:true}).fill('统一面板验证')
 const save=editor.getByRole('button',{name:'保存',exact:true})
 assert(await save.evaluate(el=>{const s=getComputedStyle(el),dark=document.documentElement.dataset.theme==='dark';return s.color==='rgb(255, 255, 255)'&&s.backgroundColor===(dark?'rgb(53, 111, 192)':'rgb(0, 107, 214)')&&s.height==='28px'}),'保存按钮未使用统一主按钮')
 await page.screenshot({path:'.playwright-mcp/panels-unified-editor.png'})
 assert(errors.length===0,'页面异常：'+errors.join(';'))
 return {passed:true,checks:['四处共用48px标题栏、颜色、边框、圆角、阴影和关闭按钮','三个固定面板440×460与右16/下48间距、标题栏不可拖动','六种入口切换互斥、收起重开、Esc恢复焦点','三个面板长内容内部滚动、标题栏固定','1000×680和360×280视口边界','编辑器关闭时隐藏、统一蓝色保存按钮']}
}
