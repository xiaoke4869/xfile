export default async function(page,origin='http://127.0.0.1:5173'){
 const assert=(value,message)=>{if(!value)throw new Error(message)}
 const fresh=async()=>{await page.goto(origin+'/tests/system-log.html');await page.waitForFunction(()=>window.logFixture?.state.path==='/home')}
 const settings=page.getByRole('button',{name:'设置',exact:true}),logs=page.getByRole('menuitem',{name:'系统日志',exact:true})
 const openLogs=async mode=>{await page.evaluate(mode=>window.logFixture.setMode(mode),mode);await settings.click();await logs.click()}
 await fresh()
 await page.evaluate(()=>window.logFixture.state.navigate('/missing'))
 assert(await page.locator('.toast-error .toast-message').textContent()==='文件夹不存在','目录不存在提示不够简洁')
 await page.waitForFunction(()=>window.logFixture.logs.some(record=>record[1]==='List'))
 // WebKit's stack begins with the call site and omits the Error header.
 assert(await page.evaluate(()=>window.logFixture.logs.some(record=>record[1]==='List'&&record[2].includes(window.logFixture.raw)&&/system-log\.html.*:\d+:\d+/.test(record[3]))),'原始异常或堆栈未记录')
 assert(await page.evaluate(()=>window.logFixture.state.path==='/home'),'失败导航改变目录')
 await page.evaluate(()=>{
  const error=new Error('window failure /Users/private/path')
  window.dispatchEvent(new ErrorEvent('error',{error,message:error.message}))
  window.dispatchEvent(new PromiseRejectionEvent('unhandledrejection',{promise:Promise.resolve(),reason:new Error('promise failure')}))
  console.warn('warning details')
  console.error(new Error('console failure'))
  window.logFixture.app.config.errorHandler(new Error('vue failure'),null,'test')
 })
 await page.waitForFunction(()=>['window.error','unhandledrejection','console.warn','console.error','vue: test'].every(source=>window.logFixture.logs.some(record=>record[1]===source)))
 await settings.focus();await settings.press('ArrowDown');assert(await page.getByRole('menuitemradio',{name:'跟随系统'}).evaluate(el=>el===document.activeElement),'设置键盘打开失效')
 await page.keyboard.press('End');assert(await logs.evaluate(el=>el===document.activeElement),'系统日志不能键盘选择')
 await page.keyboard.press('Enter');await page.waitForFunction(()=>window.logFixture.calls.includes('OpenSystemLogs'))
 assert(await page.locator('.toast-success').count()===0,'打开目录不应显示保存成功')
 assert(!await page.locator('[aria-label=设置菜单]').count(),'点击后未关闭设置菜单')
 assert(await page.evaluate(()=>!window.logFixture.calls.some(name=>name==='ExportSystemLogs'||name==='ChooseDirectory')),'点击后仍在选择目录或导出')
 await fresh();await openLogs('failure');await page.waitForSelector('.toast-error')
 assert(await page.locator('.toast-error .toast-message').textContent()==='没有操作权限，请检查访问权限','打开失败泄漏路径或原始异常')
 await page.waitForFunction(()=>window.logFixture.logs.some(record=>record[1]==='OpenSystemLogs'&&record[2].includes('C:\\Users')))
 await fresh();await openLogs('hold');await page.waitForFunction(()=>window.logFixture.held)
 await settings.click();assert(await logs.isDisabled(),'打开中可重复提交')
 assert(await page.evaluate(()=>window.logFixture.calls.filter(name=>name==='OpenSystemLogs').length)===1,'重复打开调用')
 await page.evaluate(()=>window.logFixture.release());await page.waitForFunction(()=>!document.querySelector('.settings-trigger').parentElement.querySelector('[role=menuitem]:disabled'))
 assert(await page.locator('.app-toast').count()===0,'打开目录成功出现了保存提示')
 return {passed:true,checks:['目录不存在简洁提示与原始错误/堆栈日志','前端异常、Promise、Vue、warning/error','设置键盘导航','直接打开目录、失败提示与防重复']}
}
