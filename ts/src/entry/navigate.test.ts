// @vitest-environment jsdom
// @vitest-environment-options {"url":"https://localhost/"}
import {afterEach, expect, test, vi} from 'vitest'
import {openInPlace} from './navigate'

const page = 'https://localhost/webman/3rdparty/ExampleApp/app/entry.html'

function stubLocation(href: string) {
 const reload = vi.fn(), replace = vi.fn()
 vi.spyOn(window, 'location', 'get').mockReturnValue({...window.location, href, reload, replace} as Location)
 return {reload, replace}
}

afterEach(() => {vi.restoreAllMocks()})

test.each([
 ['with a hash', `${page}#/notes/42`],
 ['without a hash', `${page}?link=%2Fnotes%2F42`],
])('the address the page shows %s reloads', (_name, href) => {
 const {reload, replace} = stubLocation(href)
 openInPlace(href)
 expect(reload).toHaveBeenCalledOnce()
 expect(replace).not.toHaveBeenCalled()
})

test.each([
 ['another page', 'https://localhost/webman/index.cgi?launchApp=ExampleApp'],
 ['another hash on this page', `${page}#/notes/7`],
])('%s replaces this one', (_name, url) => {
 const {reload, replace} = stubLocation(`${page}#/notes/42`)
 openInPlace(url)
 expect(replace).toHaveBeenCalledWith(url)
 expect(reload).not.toHaveBeenCalled()
})
