import { Call } from '@wailsio/runtime'
import { featureKind } from './feature-window'
import { recordSystemLog } from './system-log'
export const native=!!((window as any).chrome?.webview?.postMessage||(window as any).webkit?.messageHandlers?.external?.postMessage)
const scoped:Record<string,string>={MergeTask:'WindowMergeTask',SaveArchiveTypeRules:'WindowSaveArchiveTypeRules',Preview:'WindowPreview',PlanPage:'WindowPlanPage',Start:'WindowStart',PrepareRecovery:'WindowPrepareRecovery',StartArchive:'WindowStartArchive',StartCompare:'WindowStartCompare',CreateTextDirectories:'WindowCreateTextDirectories',ExportDirectoryText:'WindowExportDirectoryText',ExportDirectoryCSV:'WindowExportDirectoryCSV',ExportReports:'WindowExportReports'}
export async function api<T>(method:string,...args:unknown[]):Promise<T>{
 if(!native){throw new Error('请在 XFile 桌面窗口中使用本地文件功能。浏览器预览不具备本地权限。')}
 const target=method==='Cancel'&&args.length?'WindowCancel':method==='ExportReports'?'WindowExportReports':featureKind?(scoped[method]||method):method
 try{return await Call.ByName(`main.FileService.${target}`,...args) as T}
 catch(error){const expectedSearch=(method==='StartSearch'||method==='SearchPage')&&/搜索已取消|搜索会话不可用/.test(String((error as any)?.message||error));if(!expectedSearch)recordSystemLog('error',method,error);throw error}
}
