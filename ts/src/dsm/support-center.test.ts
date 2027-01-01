import {afterEach,expect,test,vi} from 'vitest'
import {canOpenSupportCenter,openSupportCenter,SUPPORT_CENTER_APP} from './support-center'
import type {DsmDesktop} from './app-launch'

afterEach(()=>vi.unstubAllGlobals())

test('opens Support Center with the package in extra.pkg_id',()=>{
 const calls:unknown[]=[]
 const desktop:DsmDesktop={AppLaunch:(...args)=>{calls.push(args)}}
 expect(canOpenSupportCenter({desktop})).toBe(true)
 expect(openSupportCenter('ExampleApp',{desktop})).toEqual({status:'requested'})
 expect(calls).toEqual([[SUPPORT_CENTER_APP,{extra:{pkg_id:'ExampleApp'}}]])
 expect(SUPPORT_CENTER_APP).toBe('SYNO.SDS.SupportForm.Application')
})

test('outside the DSM desktop, or where Support Center cannot open, it is not offered',()=>{
 expect(canOpenSupportCenter()).toBe(false)
 expect(openSupportCenter('ExampleApp')).toEqual({status:'unsupported'})
 vi.stubGlobal('SYNO',{SDS:{AppLaunch:()=>{}}})
 expect(canOpenSupportCenter()).toBe(true)
 const desktop:DsmDesktop={AppLaunch:()=>{},StatusNotifier:{isAppLaunchable:()=>false}}
 expect(canOpenSupportCenter({desktop})).toBe(false)
 expect(openSupportCenter('ExampleApp',{desktop})).toEqual({status:'unavailable'})
})

test('refuses a package id that is not one',()=>{
 const desktop:DsmDesktop={AppLaunch:()=>{throw new Error('called')}}
 for(const id of ['','../x','a b','x'.repeat(65)])expect(openSupportCenter(id,{desktop})).toEqual({status:'invalid-input'})
})
