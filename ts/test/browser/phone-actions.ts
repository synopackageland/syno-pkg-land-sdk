// Browser fixture for phone-actions.mjs: a page with page actions on a phone.
// ?case=slot (the actions slot), component (PageActions in a page component),
// late (actions shown by window.phoneActions.shown), form (only a sticky
// FormActions), form-actions (a sticky FormActions and the actions slot).
// window.phoneActions.moves counts how often the shell's actions wrapper is
// put somewhere in the document.
import '@synopackageland/ui/themes/dsm7-embedded.css'
import {createApp,defineComponent,h,ref} from 'vue'
import {Button,Form,FormActions} from '@synopackageland/ui'
import AppShell from '../../src/shell/AppShell.vue'
import PageActions from '../../src/shell/PageActions.vue'

const params=new URLSearchParams(location.search),kind=params.get('case')??'slot'
const state={moves:0,shown:ref(kind!=='late')}
new MutationObserver(records=>{
 for(const record of records)for(const node of Array.from(record.addedNodes)){
  if(node instanceof Element&&(node.matches('.app-page-bar-actions')||node.querySelector('.app-page-bar-actions')))state.moves++
 }
}).observe(document,{childList:true,subtree:true})
const action=()=>h(Button,{variant:'secondary','data-page-action':''},()=>'Add')
const form=()=>h(Form,null,{default:()=>[h('p','Fields'),h(FormActions,{sticky:true},{default:()=>h(Button,{type:'submit',variant:'primary','data-save':''},()=>'Save')})]})
const WithPageActions=defineComponent({render:()=>h('div',[h(PageActions,null,{default:()=>state.shown.value?action():null}),h('p','Page')])})
const pages=[{id:'home',title:'Home',...(kind==='component'?{component:WithPageActions}:{})},{id:'other',title:'Other'}]
createApp({render:()=>h(AppShell,{appRoot:true,locale:'en',pages,modelValue:'home',ctx:{fullPage:true,displayName:'Actions'}},{
 ...(kind==='slot'||kind==='late'||kind==='form-actions'?{actions:()=>state.shown.value?action():null}:{}),
 default:()=>kind.startsWith('form')?form():kind==='component'?null:h('p','Page'),
})}).mount('#app')
;(window as unknown as {phoneActions:unknown}).phoneActions=state
