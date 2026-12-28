/** Opens url in this tab without adding a history entry. The page's own
 * address, fragment included, reloads: location.replace to it would only
 * move to the fragment and leave the page as it was. */
export function openInPlace(url: string): void {
 let target: string | undefined
 try {target = new URL(url, location.href).href} catch {/* location.replace reports it */}
 if(target === location.href) location.reload()
 else location.replace(url)
}

/** DSM's own logout (SYNO.API.Auth logout) on the page's origin, sent with
 * the session's token in the header, never in the URL. It ends the DSM session
 * this browser holds for the address, DSM's desktop in other tabs included. */
export async function dsmLogout(request: typeof globalThis.fetch, webApi: string, token: string): Promise<void> {
 const response = await request(webApi, {method: 'POST', mode: 'same-origin', credentials: 'same-origin', redirect: 'error', cache: 'no-store',
  headers: {'Content-Type': 'application/x-www-form-urlencoded', 'X-SYNO-TOKEN': token},
  body: new URLSearchParams({api: 'SYNO.API.Auth', method: 'logout', version: '6'})})
 if(!response.ok) throw new Error('logout failed')
}

/** The entry's sign-out: DSM's logout, then url in this tab. It opens url
 * even when DSM does not answer, so a sign-out that did not happen shows the
 * App (or its refusal) again rather than a sign-in. */
export function signOutAndOpen(logout: () => Promise<unknown>, url: string, navigate: (url: string) => void): Promise<void> {
 return logout().catch(() => {}).then(() => navigate(url))
}

/** The page's own address without its query and hash: the only place a
 * sign-in started from the entry comes back to. Built from the page's own
 * URL, so it keeps the page's origin; nothing from the query, the hash or
 * another site can choose it. */
export function ownAddress(href: string): string {
 const at = new URL(href)
 at.username = ''; at.password = ''; at.search = ''; at.hash = ''
 return at.href
}
