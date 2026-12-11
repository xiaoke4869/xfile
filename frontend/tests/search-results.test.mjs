import test from 'node:test'
import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import ts from 'typescript'

function load(name){
 const code=ts.transpileModule(readFileSync(new URL('../src/'+name+'.ts',import.meta.url),'utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText
 const module={exports:{}}
 new Function('require','module','exports',code)(path=>load(path.replace('./','')),module,module.exports)
 return module.exports
}
const {sortSearchEntries}=load('search-results')
const entry=(name,size,dir=false)=>({path:'/search/'+name,name,size,dir,link:false,modified:1})
test('size sorts all loaded files and calculated directories and keeps unknown sizes last',()=>{
 const first=[entry('a',20),entry('b',10),entry('unknown',0,true),entry('known',0,true),entry('unreadable',-1)]
 const sizes={'/search/known':15}
 assert.deepEqual(sortSearchEntries(first,'size','asc',sizes).map(item=>item.name),['b','known','a','unknown','unreadable'])
 assert.deepEqual(sortSearchEntries(first,'size','desc',sizes).slice(0,3).map(item=>item.name),['a','known','b'])
 const appended=[...first,entry('new',25)]
 assert.equal(sortSearchEntries(appended,'size','desc',sizes)[0].name,'new')
 assert.equal(first.length,5,'sort mutated loaded entries')
 sizes['/search/unknown']=30
 assert.equal(sortSearchEntries(appended,'size','desc',sizes)[0].name,'unknown')
})
