// Run with a Playwright Page and Vite; files and native results are simulated.
export default async function(page,origin='http://127.0.0.1:5173'){
 const assert=(value,message)=>{if(!value)throw new Error(message)}
 const errors=[];page.on('pageerror',error=>errors.push(error.message))
 await page.setViewportSize({width:1100,height:760})
 await page.emulateMedia({reducedMotion:'no-preference'})
 await page.goto(origin+'/tests/group-selection.html?manual')
 await page.waitForFunction(()=>window.groupSelectionFixture)
 const start=()=>page.evaluate(async()=>{const f=window.groupSelectionFixture;await f.reset();await f.start(f.initial.slice(2,5))})
 const finish=failed=>page.evaluate(failed=>window.groupSelectionFixture.finish(failed),failed)
 const sources=()=>page.locator('.group-folder-source').evaluateAll(nodes=>nodes.map(node=>node.dataset.source))
 const end=async()=>{await page.evaluate(()=>document.getAnimations().filter(a=>a.timeline instanceof DocumentTimeline&&a.effect.target.closest('.group-folder-motion,tbody')).forEach(animation=>animation.finish()));await page.waitForFunction(()=>!document.querySelector('.group-folder-motion'))}
 const checks=[]
 await start();assert(await page.locator('.group-folder-motion').count()===0,'操作未完成就播放收纳')
 const folder=await finish();await page.waitForSelector('.group-folder-motion')
 assert((await sources()).length===3,'成功后未为三个可见项目播放动画')
 const receipt=await page.locator('.group-folder-motion').evaluate(el=>({pointer:getComputedStyle(el).pointerEvents,hidden:el.getAttribute('aria-hidden'),width:el.getBoundingClientRect().width,end:Math.max(...el.getAnimations({subtree:true}).map(a=>a.effect.getComputedTiming().endTime))}))
 assert(receipt.pointer==='none'&&receipt.hidden==='true'&&receipt.width>0&&receipt.end===760,'浮层交互属性或760ms时间轴错误')
 await page.evaluate(()=>document.getAnimations().filter(a=>a.timeline instanceof DocumentTimeline&&a.effect.target.closest('.group-folder-motion,tbody')).forEach(animation=>{animation.pause();animation.currentTime=250}))
 const middle=await page.locator('.group-folder-source').first().evaluate(el=>({opacity:Number(getComputedStyle(el).opacity),transform:getComputedStyle(el).transform}))
 assert(middle.opacity>0&&middle.transform!=='none','归拢中间帧没有可见轨迹')
 await end()
 assert(await page.evaluate(folder=>{const s=window.groupSelectionFixture.state;return s.path==='/group'&&s.selected.length===1&&s.selected[0].path===folder},folder),'动画后未原地选中新文件夹')
 assert(await page.locator('tbody .selected .file-icon').evaluate(el=>Number(getComputedStyle(el).opacity)===1),'完成后目标图标没有恢复')
 checks.push('真实结果后播放、弧线中间帧、浮层不拦截、760ms 清理并保持选中')

 await start();await finish('/group/file-b.txt');await page.waitForSelector('.group-folder-motion')
 const partial=await sources();assert(partial.length===2&&!partial.includes('/group/file-b.txt'),'部分失败仍把失败项目收入文件夹')
 assert(await page.locator('tbody .file-label[title="/group/file-b.txt"]').count()===1,'失败来源没有保留')
 await end()
 await start();await page.evaluate(()=>window.groupSelectionFixture.setFailCreate(true));await finish()
 assert(await page.locator('.group-folder-motion').count()===0,'创建失败仍播放动画')
 await start();await page.evaluate(()=>window.groupSelectionFixture.state.navigate('/other'));await finish()
 assert(await page.locator('.group-folder-motion').count()===0&&await page.evaluate(()=>window.groupSelectionFixture.state.path)==='/other','导航后播放或被拉回旧目录')
 checks.push('部分失败只归拢成功项目、创建失败不播放、导航不拉回')

 await page.emulateMedia({reducedMotion:'reduce'});await start();await finish()
 assert(await page.locator('.group-folder-motion').count()===0,'减少动态效果下仍播放')
 await page.emulateMedia({reducedMotion:'no-preference'});await start();await finish();await page.waitForSelector('.group-folder-motion')
 await page.emulateMedia({reducedMotion:'reduce'});await page.waitForFunction(()=>!document.querySelector('.group-folder-motion'))
 await page.emulateMedia({reducedMotion:'no-preference'})
 for(const mode of ['pointer','scroll','sort','view','resize']){
  await start();await finish();await page.waitForSelector('.group-folder-motion')
  await page.evaluate(mode=>{
   const s=window.groupSelectionFixture.state
   if(mode==='pointer')document.body.dispatchEvent(new PointerEvent('pointerdown',{bubbles:true}))
   if(mode==='scroll')document.querySelector('.table-scroll').dispatchEvent(new Event('scroll'))
   if(mode==='sort')s.sortDirection='desc'
   if(mode==='view')s.view='tasks'
   if(mode==='resize')window.dispatchEvent(new Event('resize'))
  },mode)
  await page.waitForFunction(()=>!document.querySelector('.group-folder-motion'))
  await page.evaluate(()=>{window.groupSelectionFixture.state.view='files'})
 }
 checks.push('减少动态效果初始/即时生效，鼠标、滚动、排序、视图、窗口变化清理')

 await page.evaluate(async()=>{
  const f=window.groupSelectionFixture;await f.reset()
  const entries=Array.from({length:12},(_,i)=>({...f.initial[2],name:`extra-${i}.txt`,path:`/group/extra-${i}.txt`}))
  f.setListing(entries);await f.state.navigate('/group');await f.start(entries)
 })
 await finish();await page.waitForSelector('.group-folder-motion')
 assert((await sources()).length===8,'大量选择没有限制为八个可见项目')
 await page.evaluate(()=>document.querySelector('#app').__vue_app__.unmount())
 assert(await page.locator('.group-folder-motion').count()===0,'卸载后残留图层')
 assert(!errors.length,'发生页面异常：'+errors.join(','))
 checks.push('大量选择至多8个可见项目、组件卸载清理、无页面异常')
 return {passed:true,checks}
}
