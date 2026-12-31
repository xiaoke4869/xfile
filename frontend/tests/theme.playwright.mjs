// Run against npm run dev using a Playwright page. All file APIs use the existing read-only fixture.
export default async function(page,origin='http://127.0.0.1:5173'){
 const assert=(value,message)=>{if(!value)throw new Error(message)},checks=[]
 const theme=()=>page.locator('html').getAttribute('data-theme')
 const waitTheme=value=>page.waitForFunction(value=>document.documentElement.dataset.theme===value,value)
 const ready=()=>page.waitForFunction(()=>window.featureFixture?.state?.path==='/feature')
 async function choose(name){
  await page.getByRole('button',{name:'设置',exact:true}).click()
  await page.getByRole('menuitemradio',{name,exact:true}).click()
 }
 await page.setViewportSize({width:1360,height:880})
 await page.goto(origin)
 const original=await page.evaluate(()=>localStorage.getItem('xfile.theme'))
 try{
  await page.evaluate(()=>localStorage.removeItem('xfile.theme'))
  await page.emulateMedia({colorScheme:'dark'})
  await page.goto(origin+'/tests/feature-pages.html');await ready()
  assert(await theme()==='dark','首次启动未读取系统深色')
  await page.emulateMedia({colorScheme:'light'});await waitTheme('light')
  checks.push('默认读取系统及运行期间动态跟随')
  await page.evaluate(()=>window.featureFixture.state.search='theme-state')
  await choose('深色');await waitTheme('dark')
  assert(await page.evaluate(()=>window.featureFixture.state.search)==='theme-state','切换主题丢失页面状态')
  await page.emulateMedia({colorScheme:'dark'});await page.emulateMedia({colorScheme:'light'})
  assert(await theme()==='dark','系统变化覆盖手动深色')
  await page.reload();await ready()
  assert(await theme()==='dark','重载未保留手动深色')
  await page.getByRole('button',{name:'设置',exact:true}).click()
  assert(await page.getByRole('menuitemradio',{name:'深色',checked:true}).count()===1,'选中标记错误')
  await page.getByRole('menuitemradio',{name:'深色',checked:true}).press('Escape')
  await choose('浅色');await page.reload();await ready()
  await page.emulateMedia({colorScheme:'dark'})
  assert(await theme()==='light','手动浅色未保存或被覆盖')
  await choose('跟随系统');await waitTheme('dark')
  await page.emulateMedia({colorScheme:'light'});await waitTheme('light')
  checks.push('手动深浅色、选中状态、重启记忆、页面状态保留及恢复系统跟随')
  const trigger=page.getByRole('button',{name:'设置',exact:true})
  await trigger.focus();await page.keyboard.press('ArrowDown')
  assert(await page.getByRole('menuitemradio',{name:'跟随系统'}).evaluate(el=>el===document.activeElement),'键盘打开菜单未聚焦首项')
  await page.keyboard.press('ArrowDown');await page.keyboard.press('ArrowDown')
  assert(await page.getByRole('menuitemradio',{name:'深色'}).evaluate(el=>el===document.activeElement),'键盘导航跳过主题项')
  await page.keyboard.press('Enter');await waitTheme('dark')
  assert(await trigger.evaluate(el=>el===document.activeElement),'选择主题后未恢复触发按钮焦点')
  await trigger.press('ArrowDown');await page.keyboard.press('End')
  assert(await page.getByRole('menuitem',{name:'系统日志'}).evaluate(el=>el===document.activeElement),'既有菜单键盘导航回归')
  await page.keyboard.press('Escape')
  checks.push('主题单选语义、方向键、Enter、End、Escape和焦点恢复')

  await page.emulateMedia({colorScheme:'dark'})
  for(const query of ['no-media','missing-media','no-media&no-storage']){
   await page.evaluate(()=>localStorage.removeItem('xfile.theme'))
   await page.goto(origin+'/tests/theme-fallback.html?'+query);await page.waitForFunction(()=>!!window.themeFallback)
   assert(await theme()==='light','读取异常未回退浅色：'+query)
   await page.evaluate(()=>window.themeFallback.setThemePreference('dark'));await waitTheme('dark')
  }
  await page.goto(origin+'/tests/feature-pages.html');await ready()
  await page.evaluate(()=>localStorage.setItem('xfile.theme','invalid'))
  await page.reload();await ready()
  assert(await theme()==='dark','无效存储值未回退跟随系统')
  checks.push('系统主题读取抛错／API缺失、存储读写失败、无效偏好回退')

  for(const mode of ['light','dark']){
   await choose(mode==='dark'?'深色':'浅色')
   // Assert readable semantic text pairs in both themes, including status colors and filled actions.
   const contrast=await page.evaluate(()=>{
    const css=getComputedStyle(document.documentElement)
    function luminance(color){
     const el=document.createElement('span');el.style.color=color;document.body.append(el)
     const rgb=getComputedStyle(el).color.match(/[\d.]+/g).slice(0,3).map(Number);el.remove()
     return rgb.map(v=>{v/=255;return v<=.04045?v/12.92:((v+.055)/1.055)**2.4}).reduce((sum,v,i)=>sum+v*[.2126,.7152,.0722][i],0)
    }
    const pairs=[['text','panel'],['text-secondary','panel'],['muted','surface-subtle'],['text-secondary','surface-muted'],['placeholder','panel'],['accent','panel'],['accent-text','accent-selected'],['warning','warning-bg'],['danger','danger-bg'],['success','success-bg'],['on-accent','accent-fill']]
    return pairs.map(([fg,bg])=>{const a=luminance(css.getPropertyValue('--'+fg)),b=luminance(css.getPropertyValue('--'+bg));return {pair:fg+'/'+bg,ratio:(Math.max(a,b)+.05)/(Math.min(a,b)+.05)}})
   })
   assert(contrast.every(pair=>pair.ratio>=4.5),mode+' 对比度不足：'+JSON.stringify(contrast.filter(pair=>pair.ratio<4.5)))
   for(const size of [{width:1000,height:680},{width:1360,height:880}]){
    await page.setViewportSize(size)
    await page.goto(origin+'/tests/feature-pages.html?feature=archive')
    await page.getByRole('textbox',{name:'归档目标目录',exact:true}).waitFor()
    const input=page.getByRole('textbox',{name:'归档目标目录',exact:true})
    await input.click()
    assert(await input.evaluate(el=>getComputedStyle(el).outlineStyle)==='none','鼠标聚焦出现外框')
    await page.keyboard.press('Tab');await page.keyboard.press('Shift+Tab')
    const focus=await input.evaluate(el=>{const s=getComputedStyle(el);return [s.outlineStyle,s.outlineWidth,s.outlineColor]})
    assert(JSON.stringify(focus)===JSON.stringify(['solid','1px',mode==='dark'?'rgb(176, 176, 185)':'rgb(117, 117, 128)']),'表单键盘焦点未使用细灰框')
    await page.locator('.app-select:visible').first().click()
    const menu=page.locator('.app-select-menu')
    assert(await menu.isVisible(),'下拉菜单未打开')
    const menuBackground=await menu.evaluate(el=>getComputedStyle(el).backgroundColor)
    assert(menuBackground===(mode==='dark'?'rgb(30, 30, 32)':'rgb(255, 255, 255)'),'浮层未适配主题')
    await page.keyboard.press('Escape')
    const layout=await page.evaluate(()=>({width:innerWidth,overflow:document.documentElement.scrollWidth,buttons:[...document.querySelectorAll('.settings-trigger,.workspace-header button')].filter(el=>el.getClientRects().length).map(el=>{const r=el.getBoundingClientRect();return {left:r.left,right:r.right,top:r.top,bottom:r.bottom}})}))
    assert(layout.overflow<=layout.width&&layout.buttons.every(r=>r.left>=0&&r.right<=size.width&&r.top>=0&&r.bottom<=size.height),'窗口布局溢出')
    await page.goto(origin+'/tests/feature-pages.html');await ready()
   }
   await page.getByRole('button',{name:'设置',exact:true}).click()
   await page.getByRole('menuitem',{name:'关于 XFile',exact:true}).click()
   const about=page.getByRole('dialog')
   assert(await about.isVisible(),'关于窗口未打开')
   const background=await about.evaluate(el=>getComputedStyle(el).backgroundColor)
   assert(background===(mode==='dark'?'rgb(52, 52, 55)':'rgb(232, 232, 235)'),'弹窗未适配主题')
   await page.keyboard.press('Escape')
  }
  checks.push('深浅色正文、次要文字、状态提示及主按钮对比度≥4.5；表单细蓝编辑边框／键盘灰框、下拉浮层、关于弹窗和1000×680／1360×880布局')
  return checks
 }finally{
  await page.goto(origin)
  await page.evaluate(value=>{if(value===null)localStorage.removeItem('xfile.theme');else localStorage.setItem('xfile.theme',value)},original)
 }
}
