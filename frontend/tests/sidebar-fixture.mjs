import {Call} from '@wailsio/runtime'
// Simulates the native configuration file independently of localStorage.
const key='fixture.sidebar:'+location.pathname
if(new URLSearchParams(location.search).has('seedSidebar'))sessionStorage.removeItem(key)
export const sidebarFixture=window.sidebarFixture={
 failLoad:new URLSearchParams(location.search).has('failLoad')?'侧边栏配置损坏，已保留原文件':'',failSave:new URLSearchParams(location.search).has('failMigration')?'permission denied':'',writes:[],hold:false,pending:[],
 get saved(){return JSON.parse(sessionStorage.getItem(key)||'null')},
 set saved(value){if(value)sessionStorage.setItem(key,JSON.stringify(value));else sessionStorage.removeItem(key)},
 release(){this.hold=false;this.pending.splice(0).forEach(resolve=>resolve())},
}
export function mockSidebar(request){
 const method=request.methodName?.split('.').pop()
 if(method==='SearchIndexTask')return {value:window.searchIndexFixture?.read?.()??{roots:[],history:[],error:''}}
 if(method==='ValidateDirectory'||method==='ValidateTargetDirectory')return {value:(async()=>{
  const path=request.args[0]
  if(window.directoryValidationFixture)return await window.directoryValidationFixture(path,method)
  if(method==='ValidateTargetDirectory')return path
  const entry=await Call.ByName('main.FileService.EntryInfo',path)
  if(!entry.dir)throw new Error('此路径为文件，请选择目录')
  if(entry.link)throw new Error('请选择实际目录，不支持链接')
  await Call.ByName('main.FileService.List',entry.path)
  return entry.path
 })()}
 if(method==='FileClipboard')return {value:structuredClone(window.fileClipboardFixture||{paths:[],cut:false})}
 if(method==='SetFileClipboard'){window.fileClipboardFixture={paths:[...request.args[0]],cut:request.args[1]};return {value:structuredClone(window.fileClipboardFixture)}}
 if(method==='PasteFileClipboard')return {value:(async()=>{
  const clipboard=window.fileClipboardFixture||{paths:[],cut:false}
  const result=await Call.ByName('main.FileService.TransferEntries',clipboard.paths,request.args[0],clipboard.cut)
  if(clipboard.cut){const successful=new Set(result.items.filter(item=>!item.error).map(item=>item.source));clipboard.paths=clipboard.paths.filter(path=>!successful.has(path))}
  return result
 })()}
 const feature=new URLSearchParams(location.search).get('feature')
 if(method==='FeatureWindowContext'){
  const directory=location.pathname.endsWith('/archive.html')?'/archive':location.pathname.endsWith('/compare-directories.html')?'/compare/left':location.pathname.endsWith('/text-directories.html')?'/text':'/feature'
  return {value:{kind:feature,name:'feature-'+feature,directory,otherDirectory:'',sources:[{path:directory,depth:0}],recoveryId:''}}
 }
 if(method==='WindowState'){
  const task=window.archiveFixture?.task||window.compareFixture?.task||{}
  return {value:feature?{running:task.status==='running',task,filesVersion:task.id&&task.status!=='running'?1:0,logsVersion:0}:null}
 }
 if(method==='ShowMainWindow')return {value:undefined}
 const scoped={WindowMergeTask:'Task',WindowStartArchive:'StartArchive',WindowStartCompare:'StartCompare',WindowPreview:'Preview',WindowPlanPage:'PlanPage',WindowStart:'Start',WindowPrepareRecovery:'PrepareRecovery',WindowCreateTextDirectories:'CreateTextDirectories',WindowExportDirectoryText:'ExportDirectoryText',WindowExportDirectoryCSV:'ExportDirectoryCSV',WindowSaveArchiveTypeRules:'SaveArchiveTypeRules'}
 if(scoped[method])request.methodName=request.methodName.replace(method,scoped[method])
 if(method==='Theme')return {value:request.args[0]}
 if(method==='SetTheme')return {value:undefined}
 if(method==='WindowCancel')request.methodName=request.methodName.replace('WindowCancel','Cancel')
 if(method==='WindowExportReports')request.methodName=request.methodName.replace('WindowExportReports','ExportReports')
 if(method==='LoadSidebar'){
  if(sidebarFixture.failLoad)throw new Error(sidebarFixture.failLoad)
  return {value:sidebarFixture.saved}
 }
 if(method==='SaveSidebar')return {value:(async()=>{
  if(sidebarFixture.hold)await new Promise(resolve=>sidebarFixture.pending.push(resolve))
  if(sidebarFixture.failSave)throw new Error(sidebarFixture.failSave)
  const saved=structuredClone(request.args[0]);sidebarFixture.saved=saved;sidebarFixture.writes.push(saved);return saved
 })()}
}
