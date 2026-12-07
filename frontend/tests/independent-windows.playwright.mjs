// Native calls are simulated here; Go tests cover real preview isolation and locks.
export default async function(page,origin='http://127.0.0.1:5173'){
 const assert=(value,message)=>{if(!value)throw new Error(message)},checks=[],errors=[]
 const kinds={archive:'按属性归档',compare:'双目录对比与合并',directories:'从文本创建目录',merge:'归并目录',extract:'递归提取文件',structure:'导出目录结构'}
 page.on('pageerror',error=>errors.push(error.message))
 await page.setViewportSize({width:1000,height:680})
 await page.goto(origin+'/tests/independent-windows.html')
 await page.waitForFunction(()=>window.windowFixture?.state?.path==='/feature/a')
 for(const name of Object.values(kinds)){
  await page.getByRole('button',{name:'功能',exact:true}).click()
  await page.getByRole('menuitem',{name,exact:true}).click()
 }
 assert(await page.evaluate(()=>window.windowFixture.state.view)==='files','主窗口切换了功能页')
 assert(await page.locator('.workspace-header').count()===0,'主窗口出现功能工作区')
 assert((await page.evaluate(()=>window.windowFixture.opened)).join(',')===Object.keys(kinds).join(','),'六项入口未调用独立窗口')
 checks.push('六项菜单均请求独立窗口，主窗口保持文件浏览及当前目录')
 const windows=[]
 try{
  for(const [kind,title] of Object.entries(kinds)){
   const target=await page.context().newPage();windows.push(target)
   target.on('pageerror',error=>errors.push(error.message))
   await target.setViewportSize({width:1000,height:680})
   await target.goto(origin+'/tests/independent-windows.html?feature='+kind)
   await target.locator('.workspace-header h1').waitFor()
   assert(await target.locator('.workspace-header h1').evaluate(el=>el.firstChild.textContent.trim())===title,'标题不正确 '+kind)
   assert(await target.locator('.sidebar,.browser-toolbar,.browser-status').count()===0,'功能窗口加载了文件浏览器 '+kind)
   assert(await target.locator('.workspace-header > .icon-button').count()===0,'独立窗口标题旁残留导航按钮 '+kind)
   const heading=await target.locator('.workspace-header').evaluate(el=>({first:el.firstElementChild.tagName,inset:el.querySelector('h1').getBoundingClientRect().left-el.getBoundingClientRect().left,padding:parseFloat(getComputedStyle(el).paddingLeft)}))
   assert(heading.first==='H1'&&Math.abs(heading.inset-heading.padding)<1,'标题前残留按钮占位 '+kind)
   const bounds=await target.locator('.merge-workspace').evaluate(el=>{const [left,right]=el.children;return {left:left.getBoundingClientRect().right,right:right.getBoundingClientRect().left,width:document.documentElement.scrollWidth}})
   assert(bounds.left<=bounds.right+1&&bounds.width<=1000,'左右布局溢出 '+kind)
   assert(await target.locator('.merge-footer').evaluate(el=>{const r=el.getBoundingClientRect();return r.top>=0&&r.bottom<=innerHeight+1}),'底部主要操作不可见 '+kind)
   const unrelated=await target.evaluate(()=>window.windowFixture.calls.filter(c=>c.name==='Home'||c.name==='LoadSidebar'))
   assert(!unrelated.length,'功能窗口初始化了无关浏览状态 '+kind)
  }
  checks.push('六个功能同时挂载，标题旁无首页按钮及占位，初始上下文、1000×680 左右布局和底部操作正常')
  const merge=windows[3],extract=windows[4]
  await merge.getByRole('textbox',{name:'目标目录',exact:true}).fill('/feature/merge-draft')
  await extract.getByRole('textbox',{name:'目标目录',exact:true}).fill('/feature/extract-draft')
  await merge.waitForFunction(()=>window.windowFixture.plans.at(-1)?.config.target==='/feature/merge-draft')
  await extract.waitForFunction(()=>window.windowFixture.plans.at(-1)?.config.target==='/feature/extract-draft')
  assert(await merge.getByRole('textbox',{name:'目标目录',exact:true}).inputValue()==='/feature/merge-draft','提取覆盖了归并配置')
  await extract.getByRole('button',{name:'执行移动',exact:true}).click()
  await extract.getByRole('button',{name:'确认移动',exact:true}).click()
  await extract.getByRole('button',{name:'取消任务',exact:true}).waitFor()
  await extract.getByRole('button',{name:'取消任务',exact:true}).click()
  await extract.waitForFunction(()=>window.windowFixture.calls.some(c=>c.name==='WindowCancel'&&c.args[0]===window.windowFixture.task.id))
  checks.push('归并与提取分别保留草稿，执行调用窗口专属接口，取消携带本任务标识')
  await merge.evaluate(()=>{window.windowFixture.running=true;window.windowFixture.task={id:'other-task',status:'running'};window._wails.dispatchWailsEvent({name:'xfile:state-changed',data:null})})
  await merge.getByRole('status').filter({hasText:'其他窗口正在处理文件'}).waitFor()
  assert(await merge.getByRole('button',{name:'执行移动',exact:true}).isDisabled(),'其他窗口写入时仍可执行')
  await merge.getByRole('textbox',{name:'目标目录',exact:true}).fill('/feature/edited-during-write')
  await merge.evaluate(()=>{window.windowFixture.running=false;window.windowFixture.filesVersion++;window._wails.dispatchWailsEvent({name:'xfile:state-changed',data:null})})
  await merge.waitForFunction(()=>window.windowFixture.plans.at(-1)?.config.target==='/feature/edited-during-write')
  assert(!(await merge.getByRole('button',{name:'执行移动',exact:true}).isDisabled()),'写入结束未重新预览')
  checks.push('全局写入期间可编辑草稿、执行受限，结束后以当前配置重新预览')
  const previews=await merge.evaluate(()=>window.windowFixture.plans.length)
  await merge.evaluate(()=>{window.windowFixture.filesVersion++;window._wails.dispatchWailsEvent({name:'xfile:state-changed',data:null})})
  await merge.waitForFunction(count=>window.windowFixture.plans.length>count,previews)
  checks.push('未观察到运行态的快速写入也会使旧预览更新')
  const structure=windows[5]
  await structure.getByLabel('显示隐藏文件').check()
  await structure.locator('.structure-text').filter({hasText:'.secret'}).waitFor()
  await structure.getByRole('button',{name:'保存 TXT',exact:true}).click()
  await structure.waitForFunction(()=>window.windowFixture.calls.some(c=>c.name==='WindowExportDirectoryText'&&c.args[1]===true))
  await windows[2].locator('#directory-text-input').fill('new')
  await windows[2].getByRole('button',{name:'创建目录（1）',exact:true}).click()
  await windows[2].waitForFunction(()=>window.windowFixture.calls.some(c=>c.name==='WindowCreateTextDirectories'))
  await structure.evaluate(()=>window._wails.dispatchWailsEvent({name:'xfile:theme',data:'dark'}))
  await structure.waitForFunction(()=>document.documentElement.dataset.theme==='dark')
  await structure.evaluate(()=>window._wails.dispatchWailsEvent({name:'xfile:close-blocked',data:'feature-structure'}))
  await structure.getByRole('alert').filter({hasText:'操作尚未结束'}).waitFor()
  checks.push('文本建目录与 TXT 保存使用窗口接口，隐藏参数、主题广播和关闭保护提示正常')
  assert(!errors.length,errors.join('; '))
  for(const target of windows)assert(!(await target.evaluate(()=>window.windowFixture.unhandled.length)),'存在未处理错误')
 }finally{for(const target of windows)await target.close()}
 return checks
}
