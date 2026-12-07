// The browser route between an App's daemon ingress and its CGI. Plain ES5
// with JSDoc so a CLI-generated DSM window can embed this file as is, the way
// it embeds batch.js, and both entry hosts make the same decision.

/** Statuses at which the daemon cannot have answered: nginx has no such
 * location (404) or could not reach the daemon (502–504). */
var DAEMON_UNAVAILABLE = [404, 502, 503, 504];
/** The subset a call that may write still falls back on: no location, or no
 * daemon to connect to. A gateway timeout (504) or a broken connection may
 * follow a request the daemon already ran, so those stay final. */
var DAEMON_ABSENT = [404, 502, 503];

/** Methods that keep the CGI even with a daemon ingress, the same set as the
 * CLI's ctl: the descriptor and the SDK's own identity, executor, delegate
 * and portal state, which a CGI narrowed to an allowlist still answers.
 * app.status has its own route (ingress first, CGI fallback). */
export var CGI_METHODS = ['synopkgland.describe', 'identity.status', 'identity.session', 'identity.logout',
  'executor.status', 'delegate.status', 'portal.status'];

/**
 * One page's route between the daemon ingress and the CGI. Each send is a
 * fetch with the client's own init: the body is a string built once, so a
 * second send carries the same bytes, SynoToken header and signal.
 *
 * - status (app.status, read-only): any reply the daemon did not give, and
 *   any network failure, is sent again to the CGI.
 * - business (every other call and batch): the CGI only when nginx has no
 *   location or no daemon to reach. A reply in the App's JSON envelope (the
 *   daemon's own, a refusal included) is final, and a failure that may follow
 *   a run (504, a broken connection) rejects.
 * - endpoint() is where a raw transfer (ctx.files.endpoint) goes now: the
 *   ingress, or the CGI while the last ingress attempt found no daemon.
 *
 * A missing location keeps the CGI for the rest of the page; an absent
 * daemon only until the ingress answers again.
 * @param {typeof globalThis.fetch} request
 * @param {string} ingress
 * @param {string} cgi
 */
export function createIngressRoute(request, ingress, cgi) {
  var missing = false, down = false;
  /** @param {number} status */
  var fallback = function (status) { if (status === 404) missing = true; else down = true; };
  /** @param {Response} response */
  var appReply = function (response) { return /\bjson\b/i.test((response.headers && response.headers.get('Content-Type')) || ''); };
  /** @param {boolean} business
   * @returns {typeof globalThis.fetch} */
  var send = function (business) {
    return function (_input, init) {
      if (missing) return request(cgi, init);
      var aborted = function () { return !!(init && init.signal && init.signal.aborted); };
      return request(ingress, init).then(function (response) {
        if (aborted() || (business ? DAEMON_ABSENT : DAEMON_UNAVAILABLE).indexOf(response.status) < 0 || (business && appReply(response))) {
          down = false;
          return response;
        }
        fallback(response.status);
        return request(cgi, init);
      }, function (error) {
        if (business || aborted()) throw error;
        return request(cgi, init);
      });
    };
  };
  return {
    status: send(false),
    business: send(true),
    /** @returns {string} */
    endpoint: function () { return missing || down ? cgi : ingress; },
    /** @param {string} method
     * @returns {'status' | 'cgi' | 'business'} */
    route: function (method) { return method === 'app.status' ? 'status' : CGI_METHODS.indexOf(method) >= 0 ? 'cgi' : 'business'; }
  };
}
