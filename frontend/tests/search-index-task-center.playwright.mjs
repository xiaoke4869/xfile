// Uses the real main-window subscription and components with a simulated bridge.
export default async function(page,origin='http://127.0.0.1:5173'){
 const assert=(value,message)=>{if(!value)throw Error(message)},errors=[]
 page.on('pageerror',error=>errors.push(error.message))
 await page.setViewportSize({width:1000,height:680})
 await page.goto(origin+'/tests/task-center.html')
 await page.waitForFunction(()=>window.taskCenterResult,{timeout:20000})
 assert((await page.evaluate(()=>window.taskCenterResult)).passed,'现有任务中心回归失败')
 const trigger=page.getByRole('button',{name:'任务中心',exact:true})
 await page.evaluate(()=>{
  const state=window.taskCenterFixture.state
  state.taskCenter.close();state.view='files';state.centerOperation=null;state.task=null;state.sizeTasks=[];state.centerRevision++
  window.searchIndexFixture={calls:0,state:{roots:[],history:[],files:[],error:''},read(){this.calls++;return structuredClone(this.state)}}
 })
 await trigger.click()
 const publish=async()=>{
  const before=await page.evaluate(()=>window.searchIndexFixture.calls)
  await page.evaluate(()=>window.taskCenterFixture.dispatch('xfile:search-state'))
  await page.waitForFunction(before=>window.searchIndexFixture.calls>before,before)
 }
 assert(await page.locator('.center-empty').count()===1,'未启动索引制造了任务')
 await page.evaluate(()=>{
  const f=window.searchIndexFixture,batch={id:'scan',status:'running',reason:'initial'}
  f.state.roots=[{id:'root',path:'/search',status:'building',batch}]
  f.state.history=[batch];f.state.error='索引目录不可用'
 })
 await publish()
 assert(await page.locator('.center-empty').count()===1,'扫描状态制造了任务')
 assert(await page.locator('.task-center-trigger .spin').count()===0,'后台扫描仍驱动任务图标')
 await page.evaluate(()=>{
  window.searchIndexFixture.state.files=[
   {rootID:'root',path:'/search/first.txt',indexedAt:1},
   {rootID:'root',path:'/search/second.txt',indexedAt:2},
  ]
 })
 await publish()
 await page.locator('.indexed-file').nth(1).waitFor()
 assert(await page.locator('.indexed-file-heading strong').allTextContents().then(names=>names.join(',')==='second.txt,first.txt'),'最新文件未排在最前')
 assert((await page.locator('.indexed-files').innerText()).includes('/search/second.txt'),'完整路径缺失')
 assert(await page.locator('.indexed-file-heading span').allTextContents().then(values=>values.every(v=>v==='已加入索引')),'文件完成文案错误')
 const panelText=await page.locator('.task-center-panel').innerText()
 for(const label of ['搜索索引','最近扫描','全部终止','继续扫描','索引目录不可用'])assert(!panelText.includes(label),'任务中心残留：'+label)
 await page.evaluate(()=>{
  const s=window.taskCenterFixture.state
  s.sizeTasks=[{path:'/center/a',status:'running',files:3,folders:1,bytes:20,error:''}]
  s.centerOperation={id:'copy-live',operation:'copy',status:'running',total:5,moved:1}
 })
 assert(await page.locator('.size-activity').count()===1&&await page.locator('.center-operation').count()===1&&await page.locator('.indexed-file').count()===2,'文件记录影响其他任务')
 assert(await page.locator('.task-center-trigger .spin').count()===1,'正常任务的忙碌图标丢失')
 // A completed file update reaches the main window while its panel is closed.
 await page.getByRole('button',{name:'收起任务中心',exact:true}).click()
 await page.evaluate(()=>{
  const s=window.taskCenterFixture.state;s.sizeTasks=[];s.centerOperation=null
  const f=window.searchIndexFixture;f.state.files=[f.state.files[1],{...f.state.files[0],indexedAt:3}]
 })
 await publish()
 assert(await page.locator('.task-center-trigger .spin').count()===0&&await page.locator('.task-center-notice').count()===0,'后台文件更新产生忙碌或完成提醒')
 await trigger.click()
 assert(await page.locator('.indexed-file-heading strong').first().innerText()==='first.txt','已关闭面板的事件更新丢失')
 // Coalesce bridge reads and retain good rows when a later request fails.
 const before=await page.evaluate(()=>{
  const f=window.searchIndexFixture,before=f.calls
  f.read=function(){this.calls++;if(this.hold){this.hold=false;const snapshot=structuredClone(this.state);return new Promise(resolve=>this.release=()=>resolve(snapshot))};if(this.fail)throw Error('模拟桥接失败');return structuredClone(this.state)}
  f.hold=true;window.taskCenterFixture.dispatch('xfile:search-state');return before
 })
 await page.waitForFunction(before=>window.searchIndexFixture.calls===before+1,before)
 await page.evaluate(()=>{
  const f=window.searchIndexFixture
  f.state.files.push({rootID:'root',path:'/search/latest.txt',indexedAt:4})
  window.taskCenterFixture.dispatch('xfile:search-state');window.taskCenterFixture.dispatch('xfile:search-state');f.release()
 })
 await page.waitForFunction(before=>window.searchIndexFixture.calls===before+2&&window.taskCenterFixture.state.searchIndexTask.files.length===3,before)
 await page.evaluate(()=>window.searchIndexFixture.fail=true)
 await publish()
 await page.getByText('无法读取文件变动记录：模拟桥接失败',{exact:true}).waitFor()
 assert(await page.locator('.indexed-file').count()===3,'读取失败清空已有文件记录')
 await page.evaluate(()=>{const f=window.searchIndexFixture;f.fail=false;f.state.files=Array.from({length:50},(_,i)=>({rootID:'root',path:'/search/'+('很长的目录名称/'.repeat(20))+i+'.txt',indexedAt:i+5}))})
 await publish()
 await page.waitForFunction(()=>document.querySelectorAll('.indexed-file').length===50&&!document.querySelector('.index-read-error'))
 for(const mode of ['light','dark']){
  await page.evaluate(mode=>document.documentElement.dataset.theme=mode,mode)
  for(const viewport of [{width:1000,height:680},{width:460,height:360}]){
   await page.setViewportSize(viewport)
   const bounds=await page.locator('.task-center-panel').boundingBox()
   assert(bounds.x>=0&&bounds.y>=0&&bounds.x+bounds.width<=viewport.width+1&&bounds.y+bounds.height<=viewport.height+1,'面板超出窗口')
   assert(await page.locator('.task-center-content').evaluate(el=>el.scrollWidth<=el.clientWidth+1&&el.scrollHeight>el.clientHeight),'长路径溢出或无法内部滚动')
  }
  await page.evaluate(()=>document.querySelector('.task-center-content').scrollTop=0)
  await page.screenshot({path:'/private/tmp/xfile-indexed-files-'+mode+'.png'})
 }
 await page.getByRole('button',{name:'收起任务中心',exact:true}).focus()
 await page.keyboard.press('Escape')
 assert(!await page.locator('.task-center-panel').count()&&await trigger.evaluate(el=>el===document.activeElement),'Escape 未收起并还原焦点')
 assert(errors.length===0,'页面异常：'+errors.join(';'))
 return {passed:true,checks:['仅成功文件记录，无扫描状态或控制','最新优先与完整路径','无索引忙碌动画及完成提示','其他任务回归与并存','主窗口事件合并和关闭时更新','读取失败保留记录','50条长路径明暗主题及小窗口','Escape焦点']}
}
