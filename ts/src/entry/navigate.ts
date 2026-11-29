/** Opens url in this tab without adding a history entry. The page's own
 * address, fragment included, reloads: location.replace to it would only
 * move to the fragment and leave the page as it was. */
export function openInPlace(url: string): void {
 let target: string | undefined
 try {target = new URL(url, location.href).href} catch {/* location.replace reports it */}
 if(target === location.href) location.reload()
 else location.replace(url)
}
