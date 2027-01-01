// Node SDK for Synology Package Land Apps (channel spec/bridge/v1).
//
// The Go runtime checks the request's origin, the DSM session, the entry
// gate, the route policy and the deadline; a handler here only sees calls
// that passed them, and asks the runtime for services with ctx.runtime. No
// dependencies; Node 22 or later.
export { App, SDK, VERSION } from './app.js';
export { AppError, ServiceError } from './errors.js';
export { MAX_WEBAPI_REPLY, MAX_REPLY_FRAME } from './limits.js';
export { SharedFolderConfig } from './shared-folder.js';
export * as serverlog from './serverlog.js';
