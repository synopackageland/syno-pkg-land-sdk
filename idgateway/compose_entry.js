(async function () {
  const { package: pkg, ping, target, timeout: timeoutMs } = document.documentElement.dataset;
  async function check() {
    const request = new AbortController();
    const timeout = setTimeout(() => request.abort(), Number(timeoutMs));
    try {
      const response = await fetch(ping, {
        cache: "no-store", credentials: "omit", redirect: "error", signal: request.signal,
      });
      if (response.ok && (await response.json())?.package === pkg) {
        location.replace(target);
        return;
      }
    } catch {
      // nginx may still be applying the route.
    } finally {
      clearTimeout(timeout);
    }
    setTimeout(check, 2000);
  }
  await check();
})();
