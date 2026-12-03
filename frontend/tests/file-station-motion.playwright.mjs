// Run with a Playwright Page and Vite. The controlled clock checks the shared animation timeline.
export default async function(page,origin='http://127.0.0.1:5173'){
 const assert=(value,message)=>{if(!value)throw new Error(message)}
 const errors=[];page.on('pageerror',error=>errors.push(error.message))
 await page.setViewportSize({width:1100,height:760})
 await page.goto(origin+'/tests/file-drag.html');await page.waitForFunction(()=>window.dragFixture)
 const clockTime=new Date('2026-12-03T04:00:00Z')
 await page.clock.install({time:clockTime});await page.clock.pauseAt(new Date(clockTime.getTime()+100))
 const preview=async(fromStation=false)=>page.evaluate(async fromStation=>{
  const f=window.dragFixture
  f.state.dragPreview={x:450,y:250,sources:[f.initial[0]],count:1,fromStation}
  await f.flush()
 },fromStation)
 const cancel=()=>page.evaluate(async()=>{const f=window.dragFixture;f.state.dragPreview=undefined;await f.flush()})
 const snapshot=()=>page.locator('.station-drop-zone').evaluate(el=>{
  const fill=el.querySelector('.station-glow-fill'),rect=el.getBoundingClientRect()
  return {width:rect.width,height:rect.height,progress:fill?1-Number(fill.getAttribute('stroke-dashoffset')):0,head:!!el.querySelector('.station-glow-head')}
 })
 const expected=t=>t**3.8/(t**3.8+(1-t)**3.4)
 await preview()
 let sample=await snapshot()
 assert(sample.width===150&&sample.height===64&&sample.progress===0,'动效没有立即从小卡片开始')
 await page.clock.runFor(250);sample=await snapshot()
 assert(Math.abs(sample.progress-expected(.25))<.01&&sample.head,'250ms 起步参数或领跑光点错误')
 assert(Math.abs(sample.width-(150+50*sample.progress))<.05&&Math.abs(sample.height-(64+36*sample.progress))<.05,'放大与描边没有共用进度')
 await preview();await page.clock.runFor(250);sample=await snapshot()
 assert(Math.abs(sample.progress-expected(.5))<.03,'鼠标更新重启动效或中段缓动错误')
 await page.clock.runFor(500);sample=await snapshot()
 assert(sample.progress>.9999&&Math.abs(sample.width-200)<.05&&Math.abs(sample.height-100)<.05,'1000ms 没有到达放大和描边终点：'+JSON.stringify(sample))
 // The terminal frame is delivered on the next display refresh, within one 16ms frame.
 await page.clock.runFor(16);sample=await snapshot()
 assert(sample.progress===1&&sample.width===200&&sample.height===100&&!sample.head,'1000ms 没有同步完成放大和描边')
 await page.clock.runFor(2000)
 assert(JSON.stringify(await snapshot())===JSON.stringify(sample),'完成后边框重新循环')
 await cancel();await page.clock.runFor(350)
 assert(await page.locator('.station-glow').count()===0,'取消后遗留边框')
 await preview();await page.clock.runFor(250)
 assert((await snapshot()).progress<.1,'第二次拖动没有重新开始')
 await page.emulateMedia({reducedMotion:'reduce'});await page.clock.runFor(32)
 assert((await snapshot()).progress===1&&(await snapshot()).width===200,'播放中减少动态效果没有立即生效')
 await cancel();await preview()
 assert((await snapshot()).progress===1,'减少动态效果下仍播放边框动画')
 await cancel();await preview(true)
 assert(await page.locator('.station-glow:visible').count()===0,'中转站拖出误触发动效')
 await cancel();await preview()
 await page.evaluate(async()=>{document.querySelector('.station-trigger').click();await window.dragFixture.flush()})
 await page.clock.runFor(350)
 assert(await page.locator('.station-panel').count()===1&&await page.locator('.station-glow').count()===0,'展开面板后卡片或光效未清理')
 await page.evaluate(()=>document.querySelector('#app').__vue_app__.unmount());await page.clock.runFor(1200)
 assert(await page.locator('.station-glow').count()===0&&!errors.length,'组件卸载后残留动效或发生异常：'+errors.join(','))
 await page.clock.resume()
 return {passed:true,checks:['1000ms / 3.8 / 3.4 共用时间轴与光点','鼠标更新不重播、完成后保持、取消及重复拖动','减少动态效果即时生效、拖出不触发、展开及卸载清理']}
}
