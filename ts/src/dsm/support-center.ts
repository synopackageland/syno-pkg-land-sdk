// Opening DSM Support Center (SYNO.SDS.SupportForm.Application). Its support
// services page generates one file with the system's logs and the packages
// ticked in its list; it ticks the package named by the open config's
// extra.pkg_id. It opens on its contact form, so the administrator goes to
// that page themselves.
import {dispatchDsmApp,type DsmAppLaunchResult,type DsmAppLauncherOptions,type DsmDesktop} from './app-launch'

export const SUPPORT_CENTER_APP='SYNO.SDS.SupportForm.Application'
const packageId=/^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/

/** Whether this page's DSM desktop can open Support Center. */
export function canOpenSupportCenter(options:DsmAppLauncherOptions={}):boolean {
 const desktop:DsmDesktop|undefined='desktop' in options?options.desktop:(globalThis as {SYNO?:{SDS?:DsmDesktop}}).SYNO?.SDS
 const status=desktop?.StatusNotifier
 return typeof desktop?.AppLaunch==='function' && status?.isAppEnabled?.(SUPPORT_CENTER_APP)!==false && status?.isAppLaunchable?.(SUPPORT_CENTER_APP)!==false
}

/** Open Support Center with the package ticked for "generate logs". */
export function openSupportCenter(pkg:string,options:DsmAppLauncherOptions={}):DsmAppLaunchResult {
 if(typeof pkg!=='string' || !packageId.test(pkg)) return {status:'invalid-input'}
 // extra is an object, which a DsmAppTarget's string params cannot carry.
 return dispatchDsmApp({appId:SUPPORT_CENTER_APP,params:{extra:{pkg_id:pkg}} as unknown as Record<string,string>},options)
}
