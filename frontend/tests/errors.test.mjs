import {test} from 'node:test'
import assert from 'node:assert/strict'
import {friendlyError} from '../src/errors.ts'

test('friendly errors hide raw exception prefixes and paths on macOS and Windows',()=>{
 for(const path of ['/Users/mico/Downloads/temp/result-20261104/合成的文件夹',String.raw`C:\Users\用户\Downloads\合成的文件夹`,String.raw`\\server\共享\合成的文件夹`]){
  assert.equal(friendlyError(`RuntimeError: open ${path}: no such file or directory`,'folder'),'文件夹不存在')
  assert.equal(friendlyError(`RuntimeError: open ${path}: Access is denied.`),'没有操作权限，请检查访问权限')
  assert.equal(friendlyError(`Error: 来源不是目录：${path}`),'来源不是目录')
 }
 assert.equal(friendlyError(new Error('The system cannot find the file specified.'),'file'),'文件不存在')
 assert.equal(friendlyError('RuntimeError: mkdir C:\\temp: Cannot create a file when that file already exists.'),'同名项目已存在，请修改名称')
 assert.equal(friendlyError('write /tmp/file: no space left on device'),'磁盘空间不足')
 assert.equal(friendlyError('open C:\\文件: being used by another process'),'文件正在使用中，请关闭后重试')
 assert.equal(friendlyError('write /tmp/file: read-only file system'),'文件或文件夹为只读，无法修改')
 assert.equal(friendlyError({message:'RuntimeError: unknown native failure'}),'操作失败，请重试')
 assert.equal(friendlyError(null),'操作失败，请重试')
 assert.equal(friendlyError('RuntimeError: panic: internal failure'),'操作失败，请重试')
})

test('Chinese business reasons and recovery instructions survive formatting',()=>{
 for(const message of ['没有读取权限','文件已被其他程序修改，请保留当前内容并重新打开文件','仅支持 UTF-8 纯文本，无法编辑此文件','不能操作 XFile 任务日志或包含日志的目录']){
  assert.equal(friendlyError(new Error(message)),message)
 }
 assert.equal(friendlyError('RuntimeError: 文件操作已结束，但保存结果日志失败，请核对文件：open /tmp/file: permission denied'),'文件操作已结束，但保存结果日志失败，请核对文件')
 assert.equal(friendlyError('改名未完成：permission denied；新内容仍保留在 /Users/用户/新名称：permission denied'),'改名未完成，新内容已保留，请在系统日志中查看位置并核对文件')
})
