import test from 'node:test'
import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import {createRequire} from 'node:module'
import {parse,compileScript} from '@vue/compiler-sfc'
import ts from 'typescript'

// Exercise the real component with Vue's in-memory renderer. Native layout and
// dialogs require separate browser checks; this harness uses no filesystem bridge.
const vue=createRequire(import.meta.url)('vue'),{createRenderer,nextTick,h}=vue
const {descriptor}=parse(readFileSync(new URL('../src/components/GlobalSearch.vue',import.meta.url),'utf8'))
const compiled=compileScript(descriptor,{id:'search-test',inlineTemplate:true})
const code=ts.transpileModule(compiled.content,{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText
let focused
globalThis.ResizeObserver=class {observe(){}disconnect(){}}
class Element {
 constructor(type,text=''){Object.assign(this,{type,text,props:{},children:[],parent:null});vue.markRaw(this)}
 focus(){focused=this}
 showModal(){this.open=true}
 close(){this.open=false}
 querySelector(selector){return find(this,n=>selector.startsWith('#')?n.props.id===selector.slice(1):['button','input'].includes(n.type))}
}
function find(n,p){if(p(n))return n;for(const child of n.children){const found=find(child,p);if(found)return found}}
function content(n){return n.text+n.children.map(content).join('')}
function event(n,name,args={}){assert.ok(n,`missing node for ${name}`);const fn=Object.entries(n.props).find(([k])=>k.toLowerCase()===name.toLowerCase())?.[1];assert.ok(fn,`missing ${name}`);return fn(args)}
const renderer=createRenderer({
 createElement:t=>new Element(t),createText:t=>new Element('#text',t),createComment:t=>new Element('#comment',t),
 setText:(n,t)=>n.text=t,setElementText:(n,t)=>{n.text=t;n.children=[]},patchProp:(n,k,old,v)=>n.props[k]=v,
 insert(n,p,a){if(n.parent)n.parent.children=n.parent.children.filter(c=>c!==n);n.parent=p;const i=a?p.children.indexOf(a):-1;i<0?p.children.push(n):p.children.splice(i,0,n)},
 remove(n){if(n.parent)n.parent.children=n.parent.children.filter(c=>c!==n)},parentNode:n=>n.parent,nextSibling:n=>n.parent?.children[n.parent.children.indexOf(n)+1],
})
const delay=ms=>new Promise(r=>setTimeout(r,ms))
async function settle(){await Promise.resolve();await nextTick();await Promise.resolve();await nextTick()}
function mount(){
 const calls=[],listeners=new Map(),state={roots:[{id:'root',path:'/search',count:100,status:'building',issues:[],scanning:{path:'/search/slow',elapsed:64000,started:1,directories:23,files:456}}],generation:'1',suggestions:[],skipRules:[{id:'preset',path:'/Applications',enabled:true,preset:true}],skipConfiguration:{paths:[],overrides:{}}}
 state.scanHistory=[{...state.roots[0].scanning,id:'scan-1',rootID:'root',batchID:'batch-1',status:'reading'}]
 state.scanTimings=['/search','/search/slow'].map(path=>({rootID:'root',batchID:'batch-1',path,elapsed:64000}))
 const picker={openings:[],select:null}
 let failure=''
 async function api(name,...args){
  calls.push({name,args})
  if(name==='SearchIndexState')return structuredClone(state)
  if(name==='SkipSearchDirectory'){if(failure)throw Error(failure);state.skipConfiguration.paths.push(args[0]);for(const row of state.scanHistory){if(row.path===args[0]||row.path.startsWith(args[0]+'/'))row.status='skipped'};state.generation=String(+state.generation+1)}
  if(name==='SaveSearchSkips'){if(failure)throw Error(failure);state.skipConfiguration=structuredClone(args[0]);state.generation=String(+state.generation+1)}
  if(name==='StartSearch')return 'session'
  if(name==='SearchPage')return {items:[{id:'hit',path:'/search/file.txt',name:'file.txt',kind:'file'}],total:1,complete:true,session:'session',generation:state.generation}
  if(name==='ChooseSearchDirectory')throw Error('不应调用系统选择器')
 }
 const stub={render(){return h('span')}}
 const stubs={vue:{...vue,vModelText:{mounted:(el,b)=>el.props.value=b.value,beforeUpdate:(el,b)=>el.props.value=b.value},vModelCheckbox:{}},'@wailsio/runtime':{Clipboard:{},Events:{On:(n,fn)=>{listeners.set(n,fn);return ()=>listeners.delete(n)}}},
  '@element-plus/icons-vue':new Proxy({},{get:()=>stub}),'../api':{api},'../errors':{friendlyError:e=>String(e.message||e)},'../format':{base:p=>p.replace(/[\\/]+$/,'').split(/[\\/]/).pop()||p,parent:p=>p.slice(0,p.lastIndexOf('/')),pathKey:p=>p.replace(/\/+$/,'')||'/'},'../scrollbars':{vScrollbars:{}},
  './MoveDirectoryPicker.vue':{default:{setup(_,{emit,expose}){expose({async open(initial){picker.openings.push(initial)},cancel(){}});picker.select=path=>emit('select',path);return ()=>h('span')}}},
  './SearchScanControls.vue':{default:stub},'./LargeSearchBar.vue':{default:stub},
  './AppSelect.vue':{default:{props:['modelValue','options'],render(){return h('button',this.$attrs,this.options[0].label)}}},'./FileIcon.vue':{default:stub},
  '../search-results':{sortSearchEntries:entries=>entries},'../marquee-selection':{useMarqueeSelection:()=>({scroll:vue.ref(),box:vue.ref(),start(){},update(){},cancelDrag(){}})},
  './FileRows.vue':{default:{props:['entries'],render(){return h('span',this.entries.map(entry=>entry.name).join(''))}}},'./FileActions.vue':{default:stub},'./TaskCenter.vue':{default:stub},
  './VirtualList.vue':{default:{props:['items'],render(){return h('div',this.items.map(item=>this.$slots.default({item})))}}},
 }
 const module={exports:{}}
 new Function('require','module','exports',code)(name=>{assert.ok(name in stubs,name);return stubs[name]},module,module.exports)
 const root=new Element('root'),app=renderer.createApp(module.exports.default);app.mount(root)
 return {root,calls,state,app,picker,setFailure:v=>failure=v,async changed(){listeners.get('xfile:search-state')?.();await settle()}}
}
const label=(r,v)=>find(r,n=>n.props['aria-label']===v),button=(r,v)=>find(r,n=>n.type==='button'&&content(n)===v)

test('compact metrics, collapsed filters, retained conditions and focus',async()=>{
 const f=mount();try{
  await settle();assert.equal(find(f.root,n=>n.props.id==='search-filters'),undefined)
  assert.equal(find(f.root,n=>n.props.class==='global-search-scans'),undefined)
  event(label(f.root,'索引设置'),'onClick');await settle()
  assert.equal(find(f.root,n=>n.props.id==='search-activity-tab').props['aria-selected'],true)
  for(const text of ['/search/slow','01:04','23 目录','456 文件'])assert.ok(content(f.root).includes(text),text)
  const toggle=label(f.root,'搜索筛选');event(toggle,'onClick');await settle();assert.equal(toggle.props['aria-expanded'],true)
  event(label(f.root,'搜索扩展名'),'onUpdate:modelValue','txt');await settle();assert.ok(label(f.root,'搜索筛选，已启用 1 项条件'))
  event(find(f.root,n=>n.props.id==='search-filters'),'onKeydown',{key:'Escape',stopPropagation(){},preventDefault(){}});await settle()
  assert.equal(find(f.root,n=>n.props.id==='search-filters'),undefined);assert.equal(focused,toggle)
  event(toggle,'onClick');await settle();assert.equal(label(f.root,'搜索扩展名').props.value,'txt')
  event(button(f.root,'重置'),'onClick');await settle();assert.ok(label(f.root,'搜索筛选'))
 }finally{f.app.unmount()}
})
test('skip binds pointer-down path and settings restore persists',async()=>{
 const f=mount();try{
  await settle();event(button(f.root,'正在索引'),'onClick');await settle();event(label(f.root,'跳过 /search/slow'),'onPointerdown',{pointerId:1})
  f.state.scanHistory.push({...f.state.scanHistory[0],id:'scan-2',path:'/search/next'});await f.changed()
  await event(label(f.root,'跳过 /search/slow'),'onClick',{detail:1});await settle()
  assert.deepEqual(f.calls.find(c=>c.name==='SkipSearchDirectory').args,['/search/slow'])
  assert.equal(label(f.root,'跳过 /search/slow').props.disabled,true)
  event(find(f.root,n=>n.props.id==='search-skips-tab'),'onClick');await settle()
  event(button(f.root,'恢复'),'onClick');await settle();await event(button(f.root,'保存跳过'),'onClick');await settle()
  assert.deepEqual(f.calls.find(c=>c.name==='SaveSearchSkips').args,[{paths:[],overrides:{}}])
 }finally{f.app.unmount()}
})
test('index changes preserve result rows and only changed queries restart search',async()=>{
 const f=mount();try{
  await settle();event(label(f.root,'全局搜索名称'),'onUpdate:modelValue','file');await delay(150);await settle();assert.ok(content(f.root).includes('file.txt'))
  const searches=()=>f.calls.filter(call=>call.name==='StartSearch').length
  f.state.generation='2';await f.changed();await delay(150);await settle()
  assert.ok(content(f.root).includes('file.txt'));assert.equal(searches(),1)
  event(label(f.root,'索引设置'),'onClick');await settle()
  await event(label(f.root,'跳过 /search/slow'),'onClick',{});await settle();await delay(150)
  assert.ok(content(f.root).includes('file.txt'));assert.equal(searches(),1)
  event(find(f.root,n=>n.props.id==='search-skips-tab'),'onClick');await settle()
  await event(button(f.root,'保存跳过'),'onClick');await settle();await delay(150)
  assert.ok(content(f.root).includes('file.txt'));assert.equal(searches(),1)
  f.state.roots=[];f.state.generation='5';await f.changed();await delay(150)
  assert.ok(content(f.root).includes('file.txt'));assert.equal(searches(),1)
  event(label(f.root,'全局搜索名称'),'onUpdate:modelValue','new');await delay(150);await settle();assert.equal(searches(),2)
 }finally{f.app.unmount()}
})
test('failed skip shows error and retains results',async()=>{
 const f=mount();try{
  await settle();event(label(f.root,'全局搜索名称'),'onUpdate:modelValue','file');await delay(150);await settle()
  event(label(f.root,'索引设置'),'onClick');await settle()
  f.setFailure('保存失败');await event(label(f.root,'跳过 /search/slow'),'onClick',{});await settle()
  assert.ok(content(f.root).includes('保存失败'));assert.deepEqual(f.state.skipConfiguration.paths,[])
  assert.ok(content(f.root).includes('file.txt'))
 }finally{f.app.unmount()}
})

test('activity tabs and scrolling pause above the bottom and resume at the bottom without buttons',async()=>{
 const f=mount();try{
  await settle();event(label(f.root,'索引设置'),'onClick');await settle()
  const tabs=find(f.root,n=>n.props.role==='tablist')
  event(tabs,'onKeydown',{key:'ArrowRight',preventDefault(){}});await settle()
  assert.equal(find(f.root,n=>n.props.id==='search-roots-tab').props['aria-selected'],true)
  event(tabs,'onKeydown',{key:'End',preventDefault(){}});await settle()
  assert.equal(find(f.root,n=>n.props.id==='search-skips-tab').props['aria-selected'],true)
  event(tabs,'onKeydown',{key:'ArrowRight',preventDefault(){}});await settle()
  assert.equal(find(f.root,n=>n.props.id==='search-activity-tab').props['aria-selected'],true)
  f.state.scanHistory=[{...f.state.scanHistory[0],id:'scan-2',path:'/search/new',status:'finished'}];await f.changed()
  assert.ok(label(f.root,'跳过 /search/new'));assert.equal(label(f.root,'跳过 /search/slow'),undefined)
  assert.equal(button(f.root,'暂停跟随'),undefined);assert.equal(button(f.root,'跟随当前'),undefined);assert.equal(button(f.root,'跟随最新'),undefined)
  const list=label(f.root,'索引目录列表');Object.assign(list,{scrollHeight:1000,clientHeight:200,scrollTop:800})
  event(list,'onScrollPassive');event(list,'onWheelPassive',{deltaY:-100});list.scrollTop=400;event(list,'onScrollPassive');await settle()
  f.state.scanHistory.push({...f.state.scanHistory[0],id:'scan-3',path:'/search/latest'});await f.changed()
  assert.equal(label(f.root,'跳过 /search/latest'),undefined)
  assert.ok(label(f.root,'跳过 /search/new'))
  event(list,'onWheelPassive',{deltaY:100});list.scrollTop=600;event(list,'onScrollPassive');await settle()
  assert.equal(label(f.root,'跳过 /search/latest'),undefined,'downward scroll before the bottom resumed too early')
  list.scrollTop=799;event(list,'onScrollPassive');await settle();assert.ok(label(f.root,'跳过 /search/latest'));assert.equal(list.scrollTop,800)
  event(list,'onKeydown',{key:'Home'});list.scrollTop=0;event(list,'onScrollPassive')
  f.state.scanHistory.push({...f.state.scanHistory[0],id:'scan-4',path:'/search/keyboard'});await f.changed()
  event(list,'onKeydown',{key:'PageDown'});await settle();assert.equal(label(f.root,'跳过 /search/keyboard'),undefined)
  event(list,'onKeydown',{key:'End'});await settle();assert.ok(label(f.root,'跳过 /search/keyboard'));assert.equal(list.scrollTop,800)
  list.scrollTop=300;event(list,'onScrollPassive');await settle()
  f.state.scanHistory.push({...f.state.scanHistory[0],id:'scan-5',path:'/search/scrollbar'});await f.changed()
  assert.equal(label(f.root,'跳过 /search/scrollbar'),undefined)
  list.scrollTop=800;event(list,'onScrollPassive');await settle();assert.ok(label(f.root,'跳过 /search/scrollbar'))
  list.clientHeight=400;list.scrollTop=600;event(list,'onScrollPassive');await settle()
  f.state.scanHistory.push({...f.state.scanHistory[0],id:'scan-6',path:'/search/resized'});await f.changed()
  assert.ok(label(f.root,'跳过 /search/resized'),'viewport resize paused following');assert.equal(list.scrollTop,600)
 }finally{f.app.unmount()}
})

test('ancestor activity groups can skip a whole subtree',async()=>{
 const f=mount();try{
  f.state.roots[0].path='/Users/mico/Documents'
  f.state.scanHistory=[{...f.state.scanHistory[0],path:'/Users/mico/Documents/Codex/2026-10-28/r/work',status:'reading'},{...f.state.scanHistory[0],id:'cache',path:'/Users/mico/Documents/Codex/cache',status:'finished'}]
  await f.changed();event(label(f.root,'索引设置'),'onClick');await settle()
  const group=label(f.root,'跳过 /Users/mico/Documents/Codex')
  assert.ok(group,'Codex ancestor group is visible')
  const select=label(f.root,'查看索引目录 /Users/mico/Documents/Codex')
  assert.equal(content(select),'Codex','tree label repeats the full path')
  event(select,'onClick');await settle()
  assert.equal(content(find(f.root,n=>n.props.class==='search-activity-selection-path')),'/Users/mico/Documents/Codex')
  const toggle=label(f.root,'折叠 /Users/mico/Documents/Codex');event(toggle,'onClick');await settle()
  assert.equal(label(f.root,'跳过 /Users/mico/Documents/Codex/2026-10-28/r/work'),undefined)
  event(label(f.root,'展开 /Users/mico/Documents/Codex'),'onClick');await settle()
  assert.ok(label(f.root,'跳过 /Users/mico/Documents/Codex/2026-10-28/r/work'))
  f.state.scanHistory[0].status='finished';await f.changed()
  await event(label(f.root,'跳过 /Users/mico/Documents/Codex/cache'),'onClick',{});await settle()
  assert.equal(group.props.disabled,false,'skipping a child disabled its parent')
  assert.ok(content(f.root).includes('部分跳过'))
  await event(group,'onClick',{});await settle()
  assert.deepEqual(f.calls.filter(c=>c.name==='SkipSearchDirectory').at(-1).args,['/Users/mico/Documents/Codex'])
  assert.ok(f.state.skipConfiguration.paths.includes('/Users/mico/Documents/Codex'))
  assert.equal(group.props.disabled,true)
 }finally{f.app.unmount()}
})

test('range and skip directory additions reuse picker and only save explicitly',async()=>{
 const f=mount();try{
  await settle();event(label(f.root,'索引设置'),'onClick');await settle()
  event(find(f.root,n=>n.props.id==='search-roots-tab'),'onClick');await settle()
  await event(button(f.root,'添加目录'),'onClick');await settle();assert.deepEqual(f.picker.openings,['/search'])
  f.picker.select('/custom');await settle()
  await event(button(f.root,'添加目录'),'onClick');await settle();assert.equal(f.picker.openings.at(-1),'/custom')
  f.picker.select('/custom/');await settle()
  assert.equal(content(f.root).split('/custom').length-1,1,'duplicate range was added')
  assert.ok(!f.calls.some(c=>c.name==='SaveSearchRoots'))
  await event(button(f.root,'保存范围'),'onClick');await settle()
  assert.deepEqual(f.calls.find(c=>c.name==='SaveSearchRoots').args[0].map(r=>r.path),['/search','/custom'])
  event(label(f.root,'索引设置'),'onClick');await settle();event(find(f.root,n=>n.props.id==='search-skips-tab'),'onClick');await settle()
  await event(button(f.root,'添加目录'),'onClick');await settle();f.picker.select('/excluded');await settle()
  await event(button(f.root,'添加目录'),'onClick');await settle();assert.equal(f.picker.openings.at(-1),'/excluded')
  f.picker.select('/excluded/');await settle();assert.equal(content(f.root).split('/excluded').length-1,1)
  assert.ok(!f.calls.some(c=>c.name==='SaveSearchSkips'||c.name==='ChooseSearchDirectory'))
  await event(button(f.root,'保存跳过'),'onClick');await settle()
  assert.deepEqual(f.calls.find(c=>c.name==='SaveSearchSkips').args,[{paths:['/excluded'],overrides:{}}])
 }finally{f.app.unmount()}
})

test('directory total comes from its latest pass, not the retained recent records',async()=>{
 const f=mount();try{
  f.state.scanHistory=[{...f.state.scanHistory[0],path:'/search/branch/leaf',status:'finished',elapsed:1000}]
  f.state.scanTimings=['/search','/search/branch'].map(path=>({rootID:'root',batchID:'batch-1',path,elapsed:600000}))
  await f.changed();event(label(f.root,'索引设置'),'onClick');await settle()
  const row=path=>label(f.root,'查看索引目录 '+path).parent.parent
  assert.ok(content(row('/search/branch')).includes('10:00'),'total was derived from recent child elapsed')
  assert.ok(content(row('/search/branch/leaf')).includes('—'),'missing total was fabricated')
  const list=label(f.root,'索引目录列表');Object.assign(list,{scrollHeight:1000,clientHeight:200,scrollTop:800});event(list,'onScrollPassive')
  event(list,'onWheelPassive',{deltaY:-10});list.scrollTop=400;event(list,'onScrollPassive');await settle()
  f.state.scanTimings.forEach(t=>t.elapsed=620000);await f.changed()
  assert.ok(content(row('/search/branch')).includes('10:20'),'paused list stopped refreshing total')
  list.scrollTop=800;event(list,'onScrollPassive');await settle()
  f.state.scanHistory.push({...f.state.scanHistory[0],id:'scan-2',batchID:'batch-2',elapsed:10})
  f.state.scanTimings.push(...['/search','/search/branch','/search/branch/leaf'].map(path=>({rootID:'root',batchID:'batch-2',path,elapsed:2000})))
  await f.changed()
  assert.ok(content(row('/search/branch')).includes('00:02'),'new pass inherited previous pass total')
  assert.ok(!content(row('/search/branch')).includes('10:20'))
 }finally{f.app.unmount()}
})
