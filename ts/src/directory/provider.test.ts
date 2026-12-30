import {expect,test,vi} from 'vitest'
import {createDirectoryProvider,type DirectoryAnswer} from './provider'

const reply={options:[
 {key:'dsmref1.abc',kind:'user',name:'alice',displayName:'Alice Chen',source:'local',disabled:false,access:'allowed'},
 {key:'dsmref1.def',kind:'group',name:'staff',source:'local',members:3,access:'unknown'},
 {key:'dsmref1.ghi',kind:'user',name:'EXAMPLE\\dave',source:'domain'}],
 truncated:true,unsearched:['ldap'],displayNames:{local:true,domain:false}}

test('search calls the SDK route and returns the PeoplePicker shape with unsearched sources',async()=>{
 const call=vi.fn(async()=>reply)
 const p=createDirectoryProvider({call} as any,{kinds:['user','group'],access:true,limit:10})
 const signal=new AbortController().signal
 const a:DirectoryAnswer=await p.search('Alice C',signal)
 expect(call).toHaveBeenCalledExactlyOnceWith('nas.directory.search',{query:'Alice C',limit:10,kinds:['user','group'],access:true},{signal})
 expect(a).toEqual(reply)
 await p.lookup('alice',signal)
 expect(call).toHaveBeenLastCalledWith('nas.directory.search',{query:'alice',limit:10,exact:true,kinds:['user','group'],access:true},{signal})
})

test('two characters at least, counted as characters; nothing is sent before',async()=>{
 const call=vi.fn(async()=>reply),p=createDirectoryProvider({call} as any)
 const signal=new AbortController().signal
 await expect(p.search('王',signal)).rejects.toEqual({code:'directory_query_too_short'})
 await expect(p.search(' a ',signal)).rejects.toEqual({code:'directory_query_too_short'})
 expect(call).not.toHaveBeenCalled()
 await p.search('王小',signal)
 expect(call).toHaveBeenCalledOnce()
 const aborted=new AbortController();aborted.abort()
 await expect(p.search('alice',aborted.signal)).rejects.toEqual({code:'canceled'})
})

test('route errors pass through; a malformed answer is refused',async()=>{
 const signal=new AbortController().signal
 const refused=createDirectoryProvider({call:vi.fn(async()=>{throw {code:'directory_not_allowed'}})} as any)
 await expect(refused.search('alice',signal)).rejects.toEqual({code:'directory_not_allowed'})
 for(const bad of [
  {...reply,options:[{...reply.options[0],key:'alice'}]},
  {...reply,options:[{...reply.options[0],disabled:'no'}]},
  {...reply,options:[{...reply.options[1],disabled:true}]},
  {...reply,options:[{...reply.options[0],members:2}]},
  {...reply,unsearched:['nis']},
  {...reply,displayNames:{local:'yes'}},
  {...reply,truncated:undefined},
  {...reply,options:Array(26).fill(reply.options[0])},
 ]){
  const p=createDirectoryProvider({call:vi.fn(async()=>bad)} as any)
  await expect(p.search('alice',signal)).rejects.toEqual({code:'invalid_response'})
 }
 expect(()=>createDirectoryProvider({call:vi.fn()} as any,{limit:26})).toThrow(RangeError)
})
