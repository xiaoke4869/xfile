export default async function(page,origin='http://127.0.0.1:5173'){
 const assert=(value,message)=>{if(!value)throw Error(message)}
 const context=await page.context().browser().newContext()
 page=await context.newPage()
 const main=await context.newPage()
 try{
  await page.goto(origin+'/tests/global-search.html')
  await page.getByRole('searchbox',{name:'全局搜索名称'}).fill('跨窗口')
  const file=page.getByText('跨窗口-000.txt',{exact:true})
  await file.waitFor()
  await main.goto(origin+'/tests/global-search.html?main=1')
  await main.locator('.table-scroll').waitFor()
  for(const action of ['复制','剪切']){
   await file.click({button:'right'})
   await page.getByRole('menuitem',{name:action,exact:true}).click()
   await page.waitForFunction(cut=>window.searchFixture.clipboard.paths.length===1&&window.searchFixture.clipboard.cut===cut,action==='剪切')
   await main.locator('.table-scroll').click({button:'right',position:{x:350,y:200}})
   const paste=main.getByRole('menuitem',{name:'粘贴',exact:true})
   assert(await paste.isEnabled(),'主窗口没有读取搜索窗口剪贴内容')
   await paste.click()
   await main.waitForFunction(count=>window.searchFixture.calls.filter(call=>call.name==='PasteFileClipboard').length===count,action==='复制'?1:2)
   await main.waitForFunction(()=>!window.searchFixture.clipboard.cut||window.searchFixture.clipboard.paths.length===0)
   const clipboard=await page.evaluate(()=>window.searchFixture.clipboard)
   assert(clipboard.paths.length===(action==='复制'?1:0),'粘贴后的共享剪贴状态不正确')
  }
  return ['搜索窗口复制／剪切后，已打开的文件浏览窗口均能读取并粘贴；剪切成功后共享剪贴内容清空']
 }finally{await context.close()}
}
