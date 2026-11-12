export type ErrorSubject='folder'|'file'|'item'

// Presentation only: retain the original exception for system logging.
export function friendlyError(error:unknown,subject:ErrorSubject='item'):string{
 const raw:string=error instanceof Error?error.message:typeof error==='string'?error:typeof (error as any)?.message==='string'?(error as any).message:''
 const text=raw.replace(/^(?:(?:RuntimeError|Error|TypeError|ReferenceError|UnknownError|DOMException):\s*)+/i,'').trim()
 if(!text)return '操作失败，请重试'
 if(text.includes('改名未完成')&&text.includes('新内容仍保留'))return '改名未完成，新内容已保留，请在系统日志中查看位置并核对文件'
 // Preserve instructions that prevent a completed operation from being repeated.
 for(const message of ['文件操作已结束，但保存结果日志失败，请核对文件','文件操作和结果已保存，但生成报告失败','无法创建操作日志，操作未执行','无法保存操作日志，操作未执行'])if(text.includes(message))return message
 if(/panic:|stack trace|runtime error:/i.test(text))return '操作失败，请重试'
 if(/no such file or directory|cannot find the (?:file|path)|could not find (?:file|.*path)|\bENOENT\b|系统找不到指定的[文件路径]+|(?:文件夹|目录)不存在/i.test(text))return subject==='folder'||/(?:文件夹|目录)不存在/.test(text)?'文件夹不存在':subject==='file'?'文件不存在':'文件或文件夹不存在'
 if(/permission denied|access (?:is )?denied|operation not permitted|\bEACCES\b|\bEPERM\b|拒绝访问/i.test(text))return '没有操作权限，请检查访问权限'
 if(/no space left|disk (?:is )?full|not enough space|\bENOSPC\b|磁盘空间不足/i.test(text))return '磁盘空间不足'
 if(/file exists|already exists|\bEEXIST\b/i.test(text))return '同名项目已存在，请修改名称'
 if(/read-only file system|\bEROFS\b/i.test(text))return '文件或文件夹为只读，无法修改'
 if(/being used by another process|resource busy|sharing violation|\bEBUSY\b/i.test(text))return '文件正在使用中，请关闭后重试'
 if(/not a directory|\bENOTDIR\b/i.test(text))return '所选位置不是文件夹'
 if(/is a directory|\bEISDIR\b/i.test(text))return '所选项目是文件夹，请选择文件'
 if(/directory not empty|\bENOTEMPTY\b/i.test(text))return '文件夹不是空的'
 if(/filename.*too long|file name too long|\bENAMETOOLONG\b/i.test(text))return '文件名或路径过长，请缩短后重试'
 if(/quota exceeded|\bEDQUOT\b/i.test(text))return '存储空间配额已用完'
 if(/cancel(?:led|ed)|已取消/i.test(text))return '操作已取消'
 // Existing Chinese business messages remain useful; strip embedded paths and low-level details.
 const clean=text.replace(/(?:[A-Za-z]:[\\/]|\\\\|\/)[^：；，\n]*/g,'').replace(/\b(?:RuntimeError|TypeError|ReferenceError|Error):\s*/g,'').split(/\n\s*at\s/)[0]!.trim()
 const clauses=clean.split(/[：:]/).map(part=>part.trim()).filter(part=>/[\u3400-\u9fff]/.test(part))
 return clauses.join('：').replace(/[：:；;\s]+$/,'')||'操作失败，请重试'
}
