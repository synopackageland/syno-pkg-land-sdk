import en from '../../i18n/serverLog/en.json'
import {catalogs} from '../i18n'
export const serverLogCatalogs=/*#__PURE__*/catalogs(import.meta.glob('../../i18n/serverLog/*.json',{eager:true,import:'default'}),en)
