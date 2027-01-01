// Package serverlog is the one way an App and the SDK write the App's server
// log: quiet on success, exactly one line for a failure or a slow request,
// detail categories an administrator switches on for 30 minutes, and an
// error number (Ref) the browser shows beside the message.
//
// It writes through the log package's current writer (log.Writer(), which the
// App may redirect), one Write per line, so daemonctl's log file, rotation and
// queue stay what they are. A CGI, whose output DSM does not keep, calls
// Persist to write to <dir>/server.log instead. Lines never carry passwords, tokens or user
// content: an error's text never reaches a line, only its code and a safe
// cause (see Cause and CauseOf).
//
// # Line format
//
//	line  = time SP level SP event *(SP key "=" value) LF
//	time  = UTC RFC 3339 with milliseconds, e.g. 2027-01-01T09:30:00.123Z
//	level = "ERROR" / "WARN" / "INFO" / "DETAIL"
//	event = token                      ; request, job, service, detail, …
//	key   = [a-z][a-z0-9_]{0,23}
//	value = 1*[A-Za-z0-9._:/@+-]{1,64} ; anything else is written as ?
//
// A line is at most MaxLine bytes. Keys a request line uses, in this order:
// op (method), code, ref, ms (duration), slow (limit in ms, WARN only), phase
// (where it ended or failed), top (the phase with the most time, name:ms),
// cause, status (HTTP status), n (how many identical lines this one stands
// for, when more than one), refs (other error numbers folded into it).
//
// Examples:
//
//	2027-01-01T09:30:00.123Z ERROR request op=files.list code=internal ref=7K3M-Q9TD ms=1234 phase=db top=db:1100 cause=db.locked status=200
//	2027-01-01T09:30:05.000Z WARN request op=files.list ref=7K3N-0A2B ms=3400 slow=2000 phase=render top=db:3100 status=200
//	2027-01-01T09:31:00.000Z ERROR request op=files.list code=internal ref=7K3M-Q9TD phase=db cause=db.locked n=57 refs=8QZ1-44TX
//	2027-01-01T09:30:00.000Z INFO service event=start version=1.4.0
//	2027-01-01T09:40:00.000Z DETAIL db.query ref=7K3M-Q9TD table=files rows=120 ms=14
//	2027-01-01T10:00:00.000Z INFO detail event=off reason=expired
package serverlog
