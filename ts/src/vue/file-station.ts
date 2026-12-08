// File Station components: the files page, the folder browser and the NAS picker
// dialog. A separate module so an App can load them on demand:
// defineAsyncComponent(() => import('@synopackageland/sdk/vue/file-station').then(m => m.FilesPage)).
export {default as FilesPage} from '../files/FilesPage.vue'
export {default as FileBrowser} from '../files/FileBrowser.vue'
export {default as NasPicker} from '../nas/NasPicker.vue'
