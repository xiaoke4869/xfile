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
 const scoped={WindowMergeTask:'Task',WindowStartArchive:'StartArchive',WindowStartCompare:'StartCompare',WindowPreview:'Preview',WindowPlanPage:'PlanPage',WindowStart:'Start',WindowPrepareRecovery:'PrepareRecovery',WindowCreateTextDirectories:'CreateTextDirectories',WindowExportDirectoryText:'ExportDirectoryText',WindowSaveArchiveTypeRules:'SaveArchiveTypeRules'}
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
