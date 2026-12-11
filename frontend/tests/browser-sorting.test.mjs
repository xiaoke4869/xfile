import assert from 'node:assert/strict'
import test from 'node:test'
import { sortEntries } from '../src/format.ts'

const entries=[
 {name:'10.txt',size:2,modified:1000,dir:false,link:false},
 {name:'2.png',size:10,modified:3000,dir:false,link:false},
 {name:'Folder',size:0,modified:2000,dir:true,link:false},
 {name:'A Folder',size:0,modified:4000,dir:true,link:false},
].map(entry=>({...entry,path:'/tmp/'+entry.name}))

test('folders stay at the top in name order while each column sorts files',()=>{
 for(const [field,expected] of [
  ['name',['2.png','10.txt']],
  ['size',['10.txt','2.png']],
  ['type',['2.png','10.txt']],
  ['modified',['10.txt','2.png']],
 ]){
  assert.deepEqual(sortEntries(entries,field,'asc').map(entry=>entry.name),['A Folder','Folder',...expected])
  assert.deepEqual(sortEntries(entries,field,'desc').map(entry=>entry.name),['A Folder','Folder',...[...expected].reverse()])
 }
 assert.deepEqual(entries.map(entry=>entry.name),['10.txt','2.png','Folder','A Folder'])
 const many=Array.from({length:205},(_,i)=>({...entries[0],name:`${205-i}.txt`,size:205-i}))
 assert.equal(sortEntries(many,'size','asc').slice(0,200)[0].size,1)
 assert.equal(sortEntries(many,'size','asc').slice(200)[0].size,201)
})

test('calculated directory sizes sort in both directions before unknown sizes and pagination',()=>{
 const folder=name=>({...entries[2],name,path:'/tmp/'+name,size:9999})
 const folders=['unknown','large','empty','small','small2'].map(folder)
 const sizes={'/tmp/large':2048,'/tmp/empty':0,'/tmp/small':20,'/tmp/small2':20}
 assert.deepEqual(sortEntries([...folders,entries[0]],'size','asc',sizes).map(e=>e.name),['empty','small','small2','large','unknown','10.txt'])
 assert.deepEqual(sortEntries([...folders,entries[0]],'size','desc',sizes).map(e=>e.name),['large','small2','small','empty','unknown','10.txt'])
 assert.deepEqual(sortEntries(folders,'name','asc',sizes).map(e=>e.name),['empty','large','small','small2','unknown'])
 assert.deepEqual(sortEntries(folders,'size','asc',{}).map(e=>e.name),['empty','large','small','small2','unknown'])
 const many=Array.from({length:205},(_,i)=>folder(`folder${i}`))
 const calculated=Object.fromEntries(many.map((e,i)=>[e.path,204-i]))
 assert.equal(sortEntries(many,'size','asc',calculated)[0].path,'/tmp/folder204')
 assert.equal(sortEntries(many,'size','asc',calculated).slice(200)[0].path,'/tmp/folder4')
 assert.equal(sortEntries(many,'size','desc',calculated)[0].path,'/tmp/folder0')
})

test('Windows names put Latin before Chinese and keep natural numeric order in files and folders',()=>{
 const names=['中文10.txt','zebra.txt','中文2.txt','Alpha10.txt','alpha2.txt','2.txt','10.txt','阿文.txt']
 const ascending=['2.txt','10.txt','alpha2.txt','Alpha10.txt','zebra.txt','阿文.txt','中文2.txt','中文10.txt']
 for(const root of ['D:\\','C:\\nested\\','C:/nested/','\\\\server\\share\\','//server/share/']){
  const files=names.map(name=>({...entries[0],name,path:root+name,size:10,modified:1000}))
  const folders=files.map(e=>({...e,name:e.name+'.folder',path:e.path+'.folder',dir:true}))
  const original=[...files,...folders]
  const sortedFolders=ascending.map(name=>name+'.folder')
  assert.deepEqual(sortEntries(original,'name','asc').map(e=>e.name),[...sortedFolders,...ascending],root)
  assert.deepEqual(sortEntries(original,'name','desc').map(e=>e.name),[...sortedFolders,...ascending.toReversed()],root)
  // Files with equal size, time or type use the same name ordering.
  for(const field of ['size','modified','type']){
   assert.deepEqual(sortEntries(files,field,'asc').map(e=>e.name),ascending,field)
   assert.deepEqual(sortEntries(files,field,'desc').map(e=>e.name),ascending.toReversed(),field)
  }
  const sizes=Object.fromEntries(folders.map(e=>[e.path,10]))
  assert.deepEqual(sortEntries(folders,'size','asc',sizes).map(e=>e.name),sortedFolders)
  assert.deepEqual(sortEntries(folders,'size','desc',sizes).map(e=>e.name),sortedFolders.toReversed())
  assert.deepEqual(original.map(e=>e.name),[...names,...names.map(name=>name+'.folder')])
 }
 const many=Array.from({length:205},(_,i)=>({...entries[0],name:`file${205-i}.txt`,path:`D:\\file${205-i}.txt`}))
 const sorted=sortEntries([{...many[0],name:'阿文.txt'},...many],'name','asc')
 assert.equal(sorted[0].name,'file1.txt')
 assert.equal(sorted.slice(200)[0].name,'file201.txt')
 assert.equal(sorted.at(-1).name,'阿文.txt')
})

test('non-Windows paths retain the existing Chinese collation for every column',()=>{
 const files=['zebra10.txt','中文.txt','阿文.txt','alpha.txt','zebra2.txt'].map(name=>({...entries[0],name,path:'/Users/example/'+name}))
 const base=(a,b)=>a.name.localeCompare(b.name,'zh-CN',{numeric:true,sensitivity:'base'})
 const exact=(a,b)=>a.name.localeCompare(b.name,'zh-CN',{numeric:true})
 for(const field of ['name','size','modified','type']){
  // Give the non-name columns equal primary values to exercise their tie-breaks.
  const equal=files.map(e=>({...e,size:10,modified:1000}))
  const expected=[...equal].sort(field==='name'?(a,b)=>base(a,b)||exact(a,b):exact).map(e=>e.name)
  assert.deepEqual(sortEntries(equal,field,'asc').map(e=>e.name),expected)
  assert.deepEqual(sortEntries(equal,field,'desc').map(e=>e.name),expected.toReversed())
 }
 const folders=files.map(e=>({...e,dir:true}))
 assert.deepEqual(sortEntries(folders,'name','desc').map(e=>e.name),[...folders].sort(base).map(e=>e.name))
 assert.deepEqual(sortEntries([],'name','asc'),[])
})
