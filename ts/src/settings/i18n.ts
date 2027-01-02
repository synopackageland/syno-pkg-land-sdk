import en from '../../i18n/settings/en.json'
import {catalogs,uiLocale} from '../i18n'
export type SettingsCopy = typeof en
export const settingsCatalogs =/*#__PURE__*/catalogs(import.meta.glob('../../i18n/settings/*.json',{eager:true,import:'default'}), en)
export function settingsCopy(locale: string): SettingsCopy {return settingsCatalogs[uiLocale(locale)]}
