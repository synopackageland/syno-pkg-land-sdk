import {describe,expect,it} from 'vitest'
import {errorRef,errorNumberText,withErrorNumber,logCategoryLabel,logCategoryDescription,createLogDetailAccess} from './server-log'

describe('server log error number', () => {
 it('reads only a well-formed ref', () => {
  expect(errorRef({code: 'internal', message: 'x', ref: '7K3M-Q9TD'})).toBe('7K3M-Q9TD')
  expect(errorRef({code: 'internal', message: 'x', ref: '<b>7K3M</b>'})).toBeUndefined()
  expect(errorRef({code: 'bad_request', message: 'x'})).toBeUndefined()
  expect(errorRef(undefined)).toBeUndefined()
 })
 it('shows the number after the message in the locale', () => {
  const e = {code: 'internal', message: 'x', ref: '7K3M-Q9TD'}
  expect(withErrorNumber('Could not save', e, 'en')).toBe('Could not save. Error number 7K3M-Q9TD')
  expect(withErrorNumber('Could not save.', e, 'en')).toBe('Could not save. Error number 7K3M-Q9TD')
  expect(errorNumberText(e, 'de')).toBe('Fehlernummer 7K3M-Q9TD')
  expect(withErrorNumber('No permission', {code: 'admin_required'}, 'en')).toBe('No permission')
  expect(withErrorNumber('無法儲存', e, 'zh-TW')).toBe('無法儲存。錯誤編號 7K3M-Q9TD')
  expect(withErrorNumber('無法儲存。', e, 'zh-TW')).toBe('無法儲存。錯誤編號 7K3M-Q9TD')
  expect(withErrorNumber('保存できません', e, 'ja')).toBe('保存できません。エラー番号 7K3M-Q9TD')
 })
 it('labels standard categories and keeps an App label', () => {
  expect(logCategoryLabel({id: 'db'}, 'fr')).toBe('Base de données')
  expect(logCategoryLabel({id: 'sync', label: {en: 'Sync', de: 'Synchronisierung'}}, 'de')).toBe('Synchronisierung')
  expect(logCategoryLabel({id: 'sync', label: {en: 'Sync'}}, 'ja')).toBe('Sync')
 })
 it('describes standard categories and keeps an App description', () => {
  expect(logCategoryDescription({id: 'db'}, 'en')).toBe("Slow queries, waits and retries, without the query's content")
  expect(logCategoryDescription({id: 'db'}, 'zh-TW')).toBe('緩慢的查詢、等待與重試，不含查詢內容')
  expect(logCategoryDescription({id: 'db', description: {en: 'Own', de: 'Eigene'}}, 'de')).toBe('Eigene')
  expect(logCategoryDescription({id: 'db', description: {en: 'Own'}}, 'ja')).toBe('Own')
  expect(logCategoryDescription({id: 'sync'}, 'en')).toBe('')
 })
 it('carries the package id for Support Center', () => {
  const call = async () => ({})
  expect(createLogDetailAccess({call, locale: 'en', packageId: 'ExampleApp'}).packageId).toBe('ExampleApp')
  expect('packageId' in createLogDetailAccess({call, locale: 'en'})).toBe(false)
 })
})
