// Native file operations are simulated; Go checks cover disk creation and file safety.
export default async function run(page,origin='http://127.0.0.1:5173'){
 const checks=[],errors=[],assert=(value,message)=>{if(!value)throw Error(message)}
 page.on('pageerror',error=>errors.push(error.message))
 await page.setViewportSize({width:1000,height:680})
 for(const kind of ['archive','merge','extract']){
  await page.goto(origin+'/tests/independent-windows.html?feature='+kind)
  const action=page.locator('.merge-footer>.button.primary')
  await page.waitForFunction(()=>document.querySelector('.merge-footer>.button.primary')?.disabled===false)
  await page.evaluate(()=>{
   window.directoryValidationCalls=[]
   window.directoryValidationFixture=async(path,method)=>{
    window.directoryValidationCalls.push({path,method})
    if(path.endsWith('file.txt'))throw Error('此路径为文件，请选择目录')
    if(path.includes('denied'))throw Error('permission denied')
    if(path.includes('missing')&&method==='ValidateDirectory')throw Error('no such file or directory')
    return path
   }
  })
  const target=page.getByRole('textbox',{name:kind==='archive'?'归档目标目录':'目标目录',exact:true})
  const source=page.locator('.directory-card input').first(),original=await source.inputValue()
  const destination='/feature/missing/nested/'+kind
  await target.fill(destination);await target.press('Tab')
  await page.waitForFunction(path=>window.windowFixture.plans.at(-1)?.config.target===path,destination)
  assert(await target.getAttribute('aria-invalid')==='false'&&!await action.isDisabled(),kind+' 不存在的目标被阻止')
  assert(await page.evaluate(path=>window.directoryValidationCalls.some(call=>call.path===path&&call.method==='ValidateTargetDirectory'),destination),kind+' 未使用目标校验')
  assert(await page.locator('.directory-card').last().locator('..').locator(':scope > p').count()===0,kind+' 目标目录下仍有小字')
  if(kind!=='archive'){
   await page.getByRole('button',{name:'目标目录说明',exact:true}).hover()
   await page.getByRole('tooltip').filter({hasText:'目标目录不存在时将在执行时自动创建'}).waitFor()
   assert(!(await page.getByRole('tooltip').allTextContents()).join('').includes('请选择已存在且可访问的目标目录'),kind+' 帮助仍要求已有目录')
  }
  await source.fill('/feature/missing-source');await source.press('Tab')
  await page.getByRole('alert').filter({hasText:'目录不存在，请检查路径'}).waitFor()
  assert(await action.isDisabled(),kind+' 不存在的来源仍可执行')
  await source.fill(original);await source.press('Tab')
  await page.waitForFunction(()=>document.querySelector('.merge-footer>.button.primary')?.disabled===false)
  for(const [path,message] of [['/feature/file.txt','此路径为文件，请选择目录'],['/feature/denied/target','无法访问此目录，请检查权限']]){
   await target.fill(path);await target.press('Tab')
   await page.getByRole('alert').filter({hasText:message}).waitFor()
   assert(await action.isDisabled(),kind+' 错误目标仍可执行')
  }
  await target.fill(destination);await target.press('Tab')
  await page.waitForFunction(()=>document.querySelector('.merge-footer>.button.primary')?.disabled===false)
  await action.click()
  await page.getByRole('button',{name:kind==='archive'?'确认归档':'确认移动',exact:true}).click()
  await page.waitForFunction(kind=>window.windowFixture.calls.some(call=>call.name===(kind==='archive'?'WindowStartArchive':'WindowStart')),kind)
  assert(await page.evaluate(()=>window.windowFixture.unhandled.length===0),kind+' 未处理错误')
  checks.push(kind+'：多级新目标可预览和提交、来源/文件/权限错误阻止、目标小字移除')
 }
 assert(!errors.length,errors.join('\n'))
 return checks
}
