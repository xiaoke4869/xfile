// Uses a read-only Wails transport; every unexpected/write API fails the check.
export default async function(page,origin='http://127.0.0.1:5173'){
 const assert=(value,message)=>{if(!value)throw new Error(message)},checks=[]
 const errors=[];page.on('pageerror',error=>errors.push(error.message))
 const frame=()=>page.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve))))
 const root=()=>page.locator('main'),card=()=>root().locator('.directory-card:visible').first()
 const picker=()=>page.locator('.directory-picker[open]')
 const names=['按属性归档','从文本创建目录','归并目录','递归提取文件','导出目录结构']
 async function open(name){
  await page.goto(origin+'/tests/feature-pages.html')
  await page.waitForFunction(()=>window.featureFixture?.state?.path==='/feature')
  await page.getByRole('button',{name:'功能',exact:true}).click()
  const items=await page.getByRole('menuitem').allTextContents()
  assert(names.every(name=>items.some(item=>item.trim()===name)),'功能菜单命名不完整')
  await page.getByRole('menuitem',{name,exact:true}).click();await frame()
  assert(await root().locator('.workspace-header:visible h1').evaluate(el=>el.firstChild.textContent.trim())===name,'菜单与页头不一致：'+name)
 }
 async function selectPath(path,confirm=true){
  const field=picker().getByRole('textbox',{name:'目标选择路径',exact:true})
  await field.fill(path);await field.press('Enter')
  await picker().getByRole('button',{name:'选择此目录',exact:true}).waitFor()
  if(confirm){await picker().getByRole('button',{name:'选择此目录',exact:true}).click();await frame()}
 }
 for(const name of names){
  await page.setViewportSize({width:1000,height:680});await open(name)
  assert(!(await root().innerText()).includes('预览阶段不修改文件'),'残留预览文案：'+name)
  assert((await card().locator('.directory-card-path').textContent()).trim()==='/feature','目录卡片未使用初始来源：'+name)
  if(name==='归并目录')await page.getByRole('spinbutton',{name:'查找相对深度',exact:true}).fill('3')
  await card().getByRole('button').first().click()
  assert(await picker().getByRole('heading',{name:'选择目录',exact:true}).count()===1,'未使用统一目录选择器')
  await selectPath('/feature/b',false)
  await picker().getByRole('button',{name:'取消',exact:true}).click()
  assert((await card().locator('.directory-card-path').textContent()).trim()==='/feature','取消选择修改了配置')
  await card().getByRole('button').first().click()
  await selectPath('/feature/denied',false)
  await picker().getByRole('alert').filter({hasText:'没有读取权限'}).waitFor()
  assert(await picker().getByRole('button',{name:'选择此目录',exact:true}).isDisabled(),'读取失败仍可确认')
  await selectPath('/feature/a')
  assert((await card().locator('.directory-card-path').textContent()).trim()==='/feature/a','更换目录失败：'+name)
  if(name==='归并目录')assert(await page.getByRole('spinbutton',{name:'查找相对深度',exact:true}).inputValue()==='3','更换丢失查找深度')
  if(name==='从文本创建目录'){
   await page.locator('#directory-text-input').fill('new')
   await page.waitForFunction(()=>featureFixture.calls.some(c=>c.name==='PreviewTextDirectories'&&c.args[0]==='/feature/a'))
  }else if(name==='导出目录结构'){
   await page.waitForFunction(()=>document.querySelector('.structure-text')?.textContent.includes('/feature/a'))
  }
  if(name==='归并目录'||name==='递归提取文件'){
   await page.getByRole('button',{name:'添加',exact:true}).click();await selectPath('/feature/b')
   assert(await root().locator('.directory-card:visible').count()===2,'未保留多来源')
   await card().getByRole('button',{name:'更换来源目录',exact:true}).click();await selectPath('/feature/b')
   assert(await page.evaluate(()=>featureFixture.state.config.sources[0].path)==='/feature/a','替换允许重复来源')
   await page.getByRole('button',{name:'添加',exact:true}).click();await selectPath('/feature/b')
   assert(await root().locator('.directory-card:visible').count()===2,'新增允许重复来源')
   await root().locator('.directory-card:visible').last().getByRole('button',{name:/移除来源/}).click()
   assert(await root().locator('.directory-card:visible').count()===1,'不能移除来源')
   const target=page.getByRole('textbox',{name:'目标目录',exact:true})
   if(name==='递归提取文件')assert((await target.inputValue()).startsWith('/feature/a/result-'),'自动目标未跟随首来源')
   await target.fill('/custom/not-created')
   await page.getByRole('button',{name:'选择目标目录',exact:true}).click();await selectPath('/feature/target')
   assert(await target.inputValue()==='/feature/target','统一目标选择失败')
   await target.fill('/custom/not-created')
   await card().getByRole('button',{name:'更换来源目录',exact:true}).click();await selectPath('/feature/b')
   assert(await target.inputValue()==='/custom/not-created','更换来源覆盖了自定义目标')
  }
  const longPath=await page.evaluate(()=>featureFixture.longPath)
  await card().getByRole('button').first().click();await selectPath(longPath)
  const pathLayout=await card().locator('.directory-card-path').evaluate(el=>({height:el.clientHeight,line:parseFloat(getComputedStyle(el).lineHeight),overflow:el.scrollWidth>el.clientWidth,title:el.title,text:el.textContent}))
  assert(pathLayout.height>pathLayout.line*2&&!pathLayout.overflow&&pathLayout.title===longPath&&pathLayout.text===longPath,'长路径未完整换行：'+name)
  for(const width of [1000,1360]){
   await page.setViewportSize({width,height:width===1000?680:880});await frame()
   const layout=await root().evaluate(el=>{
    const workspace=el.querySelector('.merge-workspace'),[left,right]=workspace.children,footer=[...el.querySelectorAll('.merge-footer')].find(el=>el.getBoundingClientRect().height>0)
    return {left:left.getBoundingClientRect().right,right:right.getBoundingClientRect().left,footer:footer.getBoundingClientRect().bottom,overflow:document.documentElement.scrollWidth>innerWidth,configOverflow:left.scrollWidth>left.clientWidth}
   })
   assert(layout.left<=layout.right+1&&!layout.overflow&&!layout.configOverflow&&layout.footer<= (width===1000?680:880),'小窗口布局溢出：'+name)
   await root().locator('.preview-heading:visible').getByRole('button',{name:'刷新预览',exact:true}).waitFor()
  }
  const calls=await page.evaluate(()=>featureFixture.calls.map(c=>c.name))
  assert(!calls.some(name=>/^(Start|Create|Export|Transfer|Delete|ChooseDirectory)/.test(name)),'配置或预览触发写入或原生选择器')
  assert(!(await page.evaluate(()=>featureFixture.unhandled)).length,'存在未处理异常')
  await root().locator('.workspace-header:visible').getByRole('button',{name:'返回文件浏览',exact:true}).click()
  assert(await page.locator('.browser-toolbar').isVisible(),'无法返回文件浏览')
  checks.push(name+'：命名、共享目录卡片/选择器、更换/取消/错误重试、长路径、小窗口与只读预览')
 }
 assert(!errors.length,errors.join(';'))
 return checks
}
