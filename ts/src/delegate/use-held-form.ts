import {readonly,ref,watch,type Ref} from 'vue'
// Which form a panel shows, held while the user may be typing in it. One
// state decides the view: wanted() names the form the latest status asks for
// (undefined: none, or a status that says nothing about it: a stopped or
// starting package, an unreadable status, an error). A background read can
// open a form or switch it to another one the status really asks for, but an
// answer that names none leaves the open form mounted, with what was typed.
// It closes once done() (the approval is really there), or when decide()
// lets the latest status decide: after the user's own submit or cancel.
export function useHeldForm<T extends string>(wanted:()=>T|undefined,done:()=>boolean):{form:Readonly<Ref<T|undefined>>;decide():void}{
 const form=ref<T>()
 // Synchronous: a status that asks for the form opens it even when the next
 // read, a moment later, answers starting.
 watch([wanted,done],([next,finished])=>{if(finished)form.value=undefined;else if(next!==undefined)form.value=next},{immediate:true,flush:'sync'})
 return {form:readonly(form) as Readonly<Ref<T|undefined>>,decide(){form.value=done()?undefined:wanted()}}
}
